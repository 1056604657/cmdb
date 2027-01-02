package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

var errProjectKey = errors.New("missing project key")

type AutoProject struct {
	ID               uint
	Revision, Commit string
	Data             []byte `json:"-"`
}

func (p AutoProject) aad() []byte { return []byte("project/" + p.Revision + "/" + p.Commit) }

const maxArchive = 16 << 20

// Ask GitLab for a single snapshot. Its archive prefix carries the resolved
// commit. Never combine files fetched from different branch heads.
func (s GitLabSource) snapshot(ctx context.Context, client *http.Client, token string) (GitLabCatalog, []byte, string) {
	endpoint := s.URL + "/api/v4/projects/" + url.PathEscape(s.Project) + "/repository/archive.tar.gz?sha=" + url.QueryEscape(s.Branch)
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	var zero GitLabCatalog
	if e != nil {
		return zero, nil, "GitLab 地址无效"
	}
	req.Header.Set("PRIVATE-TOKEN", token)
	resp, e := client.Do(req)
	if e != nil {
		if errors.Is(e, errGitLabAddress) {
			return zero, nil, errGitLabAddress.Error()
		}
		return zero, nil, "无法下载 GitLab 项目，请核对内网连接、证书和超时设置。"
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return zero, nil, "GitLab 拒绝访问，请授予该项目只读 API 权限 read_api。"
	case 404:
		return zero, nil, "找不到 GitLab 项目归档，请检查项目、分支和令牌权限。"
	default:
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return zero, nil, "GitLab 返回重定向，请直接填写最终服务地址。"
		}
		return zero, nil, fmt.Sprintf("下载 GitLab 归档失败，HTTP %d", resp.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if e != nil || len(raw) > maxArchive {
		return zero, nil, "下载失败或压缩包超过 16 MiB，请使用独立的 Ansible 仓库。"
	}
	return parseProject(raw, s.Directory)
}

func safeProjectPath(name string) bool {
	return name != "" && name != "." && path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../") && !path.IsAbs(name) && len(name) < 512 && utf8.ValidString(name) && !strings.ContainsAny(name, "\\\r\n\x00")
}

func parseProject(raw []byte, dir string) (GitLabCatalog, []byte, string) {
	var zero GitLabCatalog
	fail := func(msg string) (GitLabCatalog, []byte, string) { return zero, nil, msg }
	gz, e := gzip.NewReader(bytes.NewReader(raw))
	if e != nil {
		return fail("GitLab 返回的归档不是 tar.gz 文件")
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: 72 << 20}
	tr := tar.NewReader(limited)
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	tw := tar.NewWriter(zw)
	root, commit := "", ""
	files := map[string][]byte{}
	var total int64
	for i := 0; ; i++ {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || i >= 10000 {
			return fail("无法解析归档或文件数超过 10000")
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			if c := h.PAXRecords["comment"]; gitCommit.MatchString(c) {
				commit = c
			}
			continue
		}
		name := strings.TrimSuffix(h.Name, "/")
		if !safeProjectPath(name) {
			return fail("项目包含不安全的相对路径")
		}
		base, rel, _ := strings.Cut(name, "/")
		if root == "" {
			root = base
			parts := strings.Split(base, "-")
			id := parts[len(parts)-1]
			if gitCommit.MatchString(id) {
				if commit != "" && id != commit {
					return fail("归档提交版本不一致")
				}
				commit = id
			}
		}
		if root != base {
			return fail("项目目录不一致")
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if dir != "" {
			if !strings.HasPrefix(rel, dir+"/") {
				continue
			}
			rel = strings.TrimPrefix(rel, dir+"/")
		}
		if _, seen := files[rel]; seen || !safeProjectPath(rel) || h.Typeflag != tar.TypeReg {
			return fail("项目包含重复路径、链接或特殊文件，请改用普通文件。")
		}
		total += h.Size
		if h.Size < 0 || total > 64<<20 {
			return fail("项目解压后超过 64 MiB")
		}
		data, e := io.ReadAll(tr)
		if e != nil {
			return fail("项目归档不完整")
		}
		files[rel] = data
		if tw.WriteHeader(&tar.Header{Name: rel, Mode: 0600 | h.Mode&0111, Size: h.Size}) != nil {
			return fail("归档写入失败")
		}
		if _, err := tw.Write(data); err != nil {
			return fail("归档写入失败")
		}
	}
	if _, err := io.Copy(io.Discard, limited); err != nil || limited.N == 0 || tw.Close() != nil || zw.Close() != nil || packed.Len() > maxArchive {
		return fail("项目归档损坏或过大")
	}
	if !gitCommit.MatchString(commit) {
		return fail("无法从 GitLab 归档确定提交号")
	}
	// The optional catalog scopes entry discovery and supplies titles. Inventory and CLI
	// arguments are never taken from the repository manifest.
	var manifest struct {
		EntryDir  string           `yaml:"entry_dir"`
		Playbooks []GitLabTemplate `yaml:"playbooks"`
	}
	titles := map[string]string{}
	entryDir := ""
	if data := files["catalog.yml"]; len(data) > 0 {
		if len(data) > 65536 || yaml.Unmarshal(data, &manifest) != nil {
			// Never widen a scoped catalog to the entire project on a parse error.
			if bytes.Contains(data, []byte("entry_dir")) {
				return fail("请检查 catalog.yml 格式，文件不能超过 64 KiB")
			}
			manifest.Playbooks = nil
		} else {
			entryDir = manifest.EntryDir
		}
		if entryDir != "" && !safeProjectPath(entryDir) {
			return fail("catalog.yml 的 entry_dir 必须是项目内的相对目录")
		}
		for _, item := range manifest.Playbooks {
			if len(item.Title) <= 240 {
				titles[item.Path] = item.Title
			}
		}
	}
	now := time.Now().UTC()
	cat := GitLabCatalog{Commit: commit, SyncedAt: &now}
	for name, data := range files {
		if entryDir != "" && path.Dir(name) != entryDir {
			continue
		}
		if !(strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) || len(data) > 2<<20 {
			continue
		}
		if _, ok := titles[name]; !ok && !playEntry(data) {
			continue
		}
		title := titles[name]
		if title == "" {
			title = name
		}
		entry := GitLabTemplate{ID: name, Path: name, Title: title, Group: "cmdb_targets"}
		if name == inspectionPath && digest(string(data)) == inspectionHash && digest(string(files[modulePath])) == moduleHash {
			entry.ID = "system-inspection"
			entry.Bundle = inspectionBundle
		}
		cat.Playbooks = append(cat.Playbooks, entry)
	}
	if len(cat.Playbooks) == 0 {
		return fail("没有找到包含 hosts 或 import_playbook 的 YAML 文件，请检查仓库子目录。")
	}
	sort.Slice(cat.Playbooks, func(i, j int) bool { return cat.Playbooks[i].Path < cat.Playbooks[j].Path })
	return cat, packed.Bytes(), ""
}
func playEntry(data []byte) bool {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.SequenceNode {
		return false
	}
	for _, p := range doc.Content[0].Content {
		if p.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(p.Content); i += 2 {
			switch p.Content[i].Value {
			case "hosts", "import_playbook", "ansible.builtin.import_playbook":
				return true
			}
		}
	}
	return false
}
