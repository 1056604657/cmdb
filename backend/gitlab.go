package main

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

// One Ansible source. Synced entries describe the catalog only. They do not
// authorize code execution and contain neither raw playbooks nor credentials.
type GitLabSource struct {
	ID            uint      `json:"-" gorm:"primaryKey;autoIncrement:false"`
	Revision      string    `json:"revision"`
	URL           string    `json:"url"`
	Project       string    `json:"project"`
	Branch        string    `json:"branch"`
	Directory     string    `json:"directory"`
	CA            string    `json:"ca"`
	Sealed        []byte    `json:"-"`
	UpdatedAt     time.Time `json:"updated_at"`
	GitLabCatalog `gorm:"embedded"`
}

func (GitLabSource) TableName() string { return "gitlab_sources" }

type GitLabCatalog struct {
	Commit    string           `json:"commit"`
	SyncedAt  *time.Time       `json:"synced_at"`
	Playbooks []GitLabTemplate `json:"playbooks" gorm:"serializer:json;type:jsonb"`
}
type GitLabTemplate struct {
	Program    *CommandPlay        `json:"program,omitempty" yaml:"-"`
	Parameters map[string][]string `json:"parameters,omitempty" yaml:"parameters"`
	Bundle     string              `json:"bundle,omitempty" yaml:"-"`
	ID         string              `json:"id" yaml:"id"`
	Title      string              `json:"title" yaml:"title"`
	Path       string              `json:"path" yaml:"path"`
	Group      string              `json:"group" yaml:"group"`
}

func (s GitLabSource) aad() []byte {
	b, _ := json.Marshal([]string{"cmdb/gitlab/v1", s.Revision, s.URL, s.Project, s.Branch, s.Directory, s.CA})
	return b
}
func (s GitLabSource) token(a cipher.AEAD) (string, error) {
	if len(s.Sealed) < a.Overhead() {
		return "", errors.New("missing token")
	}
	b, err := a.Open(nil, nil, s.Sealed, s.aad())
	return string(b), err
}

var gitComponent = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
var gitCommit = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var gitProjectID = regexp.MustCompile(`^[1-9][0-9]*$`)

func gitPath(path string) bool {
	if len(path) > 320 {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if !gitComponent.MatchString(part) || strings.Contains(part, "..") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// Accept only PEM certificates. Never persist or echo an accidentally pasted key.
func gitRoots(ca string) (*x509.CertPool, error) {
	if ca == "" {
		return nil, nil
	}
	if strings.Count(ca, "-----BEGIN ") != strings.Count(ca, "-----BEGIN CERTIFICATE-----") {
		return nil, errors.New("unexpected PEM block")
	}
	pool := x509.NewCertPool()
	for ca != "" {
		block, rest := pem.Decode([]byte(ca))
		if !strings.HasPrefix(ca, "-----BEGIN CERTIFICATE-----") || block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 ||
			strings.Count(ca[:len(ca)-len(rest)], "-----BEGIN ") != 1 {
			return nil, errors.New("invalid PEM")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA {
			return nil, errors.New("invalid CA")
		}
		pool.AddCert(cert)
		ca = strings.TrimSpace(string(rest))
	}
	return pool, nil
}

func (s *GitLabSource) validate(allowHTTP bool) string {
	s.URL = strings.TrimRight(strings.TrimSpace(s.URL), "/")
	s.Project = strings.TrimSuffix(strings.TrimSpace(s.Project), ".git")
	s.Branch = strings.TrimSpace(s.Branch)
	s.Directory = strings.Trim(strings.TrimSpace(s.Directory), "/")
	s.CA = strings.TrimSpace(s.CA)
	u, err := url.Parse(s.URL)
	if err != nil || len(s.URL) > 512 || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(s.URL, "?#%\\") || strings.HasSuffix(u.Host, ":") || (u.Path != "" && !gitPath(strings.TrimPrefix(u.Path, "/"))) {
		return "请填写 GitLab 服务地址，支持 HTTPS 或内网 HTTP。不要包含项目名、账号或查询参数。"
	}
	if u.Scheme == "http" {
		if !allowHTTP {
			return "HTTP 会明文传输令牌。仅限内网测试，请先勾选允许内网 HTTP 测试。"
		}
		if s.CA != "" {
			return "HTTP 不使用 CA 证书，请清空证书或改用 HTTPS。"
		}
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && !gitAddressAllowed(ip, u.Scheme == "http") {
		return errGitLabAddress.Error()
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "端口必须在 1 到 65535 之间。"
		}
	}
	if !gitPath(s.Project) || (!gitProjectID.MatchString(s.Project) && !strings.Contains(s.Project, "/")) {
		return "请填写项目 ID 或组名/项目名。"
	}
	if !gitPath(s.Branch) || s.Directory != "" && !gitPath(s.Directory) {
		return "请核对分支和子目录，路径不能包含上级目录或特殊字符。"
	}
	if len(s.CA) > 65536 {
		return "CA 证书过大，请上传 64 KiB 以内的 PEM。"
	}
	if _, err := gitRoots(s.CA); err != nil {
		return "请只提供 PEM 格式的 CA 公共证书，不要提供私钥。"
	}
	return ""
}

var errGitLabAddress = errors.New("GitLab 目标地址不允许访问。HTTP 仅限私有内网地址，禁止回环、链路本地和云元数据地址。")

func gitAddressAllowed(ip net.IP, privateOnly bool) bool {
	return ip.IsGlobalUnicast() && (!privateOnly || ip.IsPrivate()) &&
		!ip.Equal(net.ParseIP("100.100.100.200")) && !ip.Equal(net.ParseIP("fd00:ec2::254"))
}

func (s GitLabSource) client() (*http.Client, error) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	roots, err := gitRoots(s.CA)
	if err != nil {
		return nil, err
	}
	// Enforce the scheme's policy on every actual dial, including after DNS changes.
	dialer := net.Dialer{Timeout: 4 * time.Second, Control: func(_, addr string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(addr)
		if err != nil || !gitAddressAllowed(net.ParseIP(host), u.Scheme != "https") {
			return errGitLabAddress
		}
		return nil
	}}
	transport := &http.Transport{DialContext: dialer.DialContext, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 65536}
	return &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func (s GitLabSource) file(ctx context.Context, client *http.Client, token, path, ref string) ([]byte, string, string) {
	if s.Directory != "" {
		path = s.Directory + "/" + path
	}
	endpoint := s.URL + "/api/v4/projects/" + url.PathEscape(s.Project) + "/repository/files/" + url.PathEscape(path) + "?ref=" + url.QueryEscape(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", "地址格式错误"
	}
	req.Header.Set("PRIVATE-TOKEN", token)
	resp, err := client.Do(req)
	if err != nil {
		var certErr *tls.CertificateVerificationError
		var netErr net.Error
		switch {
		case errors.Is(err, errGitLabAddress):
			return nil, "", errGitLabAddress.Error()
		case errors.As(err, &certErr):
			return nil, "", "证书校验失败，请核对地址与证书名称，或配置签发该证书的公司 CA。"
		case errors.As(err, &netErr) && netErr.Timeout():
			return nil, "", "访问超时，请检查 CMDB 到 GitLab 的内网路由、安全组和端口。"
		default:
			return nil, "", "无法连接 GitLab，请核对 DNS、服务端口及内网连通性。"
		}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return nil, "", "GitLab 拒绝访问，请检查令牌有效期及 read_repository 权限。"
	case 404:
		return nil, "", "找不到 " + path + "，请核对项目、分支、目录和令牌可见范围。"
	case 429:
		return nil, "", "GitLab 已限流，请稍后再试。"
	default:
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return nil, "", "GitLab 返回重定向，请直接填写最终服务地址。"
		}
		return nil, "", "GitLab 返回 HTTP " + strconv.Itoa(resp.StatusCode)
	}
	var file struct {
		Commit   string `json:"commit_id"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
		Path     string `json:"file_path"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &file) != nil || file.Encoding != "base64" || file.Path != path || !gitCommit.MatchString(file.Commit) {
		return nil, "", "无法识别 GitLab 文件响应，请检查 API v4 路径及文件大小。"
	}
	body, err := base64.StdEncoding.DecodeString(file.Content)
	if err != nil || len(body) == 0 || len(body) > 512<<10 {
		return nil, "", "文件为空、编码错误或超过 512 KiB。"
	}
	return body, file.Commit, ""
}

func (s GitLabSource) catalog(ctx context.Context, client *http.Client, token string) (GitLabCatalog, string) {
	var out GitLabCatalog
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	raw, commit, msg := s.file(ctx, client, token, "catalog.yml", s.Branch)
	if msg != "" {
		return out, msg
	}
	var catalog struct {
		Version   int              `yaml:"version"`
		Playbooks []GitLabTemplate `yaml:"playbooks"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	if len(raw) > 64<<10 || decoder.Decode(&catalog) != nil || decoder.Decode(new(yaml.Node)) != io.EOF || catalog.Version != 1 || len(catalog.Playbooks) == 0 || len(catalog.Playbooks) > 50 {
		return out, "catalog.yml 必须为版本 1，最多 64 KiB，包含 1 至 50 个 Playbook。"
	}
	seen := map[string]bool{}
	for _, p := range catalog.Playbooks {
		if !gitComponent.MatchString(p.ID) || len(p.ID) > 80 || seen[p.ID] || strings.TrimSpace(p.Title) == "" || len(p.Title) > 240 || p.Group != "cmdb_targets" || !gitPath(p.Path) || !strings.HasPrefix(p.Path, "playbooks/") || !(strings.HasSuffix(p.Path, ".yml") || strings.HasSuffix(p.Path, ".yaml")) {
			return out, "请检查模板 ID、名称、playbooks/ 相对路径及 cmdb_targets 主机组，ID 不能重复。"
		}
		seen[p.ID] = true
	}
	// Resolve the branch exactly once. Only inspect file metadata and source;
	// Ansible, shell and repository hooks are never run by this service.
	for i, p := range catalog.Playbooks {
		body, id, msg := s.file(ctx, client, token, p.Path, commit)
		if msg != "" {
			return out, msg
		}
		if id != commit {
			return out, "GitLab 返回的提交版本不一致，请重新同步。"
		}
		if p.ID != "system-inspection" {
			catalog.Playbooks[i].Program = parseCommandPlay(body, p.Parameters)
		}
		if p.ID == "system-inspection" && p.Path == inspectionPath && digest(string(body)) == inspectionHash {
			module, rev, msg := s.file(ctx, client, token, modulePath, commit)
			if msg != "" {
				return out, msg
			}
			if rev != commit {
				return out, "GitLab 返回的模块提交版本不一致，请重新同步。"
			}
			if digest(string(module)) == moduleHash {
				catalog.Playbooks[i].Bundle = inspectionBundle
			}
		}
	}
	now := time.Now().UTC()
	return GitLabCatalog{Commit: commit, SyncedAt: &now, Playbooks: catalog.Playbooks}, ""
}

func gitLabCurrent() (row GitLabSource) {
	must(db.Where("id=1").Find(&row).Error)
	return
}
func gitLabView(c *gin.Context) {
	_, err := keyCipher()
	var source *GitLabSource
	if row := gitLabCurrent(); row.ID != 0 && err == nil {
		source = &row
	}
	c.JSON(200, M{"enabled": err == nil, "demo": os.Getenv("CMDB_DEMO") == "1", "source": source})
}
func gitLabUpdate(c *gin.Context) {
	a, err := keyCipher()
	if err != nil {
		fail(c, 403)
		return
	}
	action := c.Param("action")
	var in struct {
		Revision, URL, Project, Branch, Directory, CA, Token string
		AllowHTTP                                            bool `json:"allow_http"`
	}
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400)
		return
	}
	old := gitLabCurrent()
	if old.Revision != in.Revision {
		fail(c, 409)
		return
	}
	source := old
	token := in.Token
	reject := func(message string) { c.JSON(200, M{"ok": false, "message": message}) }
	switch action {
	case "save", "test":
		source = GitLabSource{ID: 1, URL: in.URL, Project: in.Project, Branch: in.Branch, Directory: in.Directory, CA: in.CA}
	case "remove", "sync":
		if old.ID == 0 || token != "" {
			fail(c, 400)
			return
		}
	default:
		fail(c, 404)
		return
	}
	if action != "remove" {
		if msg := source.validate(in.AllowHTTP); msg != "" {
			reject(msg)
			return
		}
		if token == "" && (old.ID == 0 || old.URL != source.URL || old.Project != source.Project || old.CA != source.CA) {
			reject("首次配置或更换 GitLab 地址、项目、CA 时，请重新输入只读令牌。")
			return
		}
		if token == "" {
			token, err = old.token(a)
			if err != nil {
				reject("无法解密，请检查 CMDB 主密钥或重新输入令牌。")
				return
			}
		}
		if !secretPattern.MatchString(token) {
			reject("请输入有效的 GitLab 访问令牌。")
			return
		}
	}
	audit := Audit{Actor: who(c).Name, Action: "gitlab." + action}
	if strings.HasPrefix(strings.ToLower(source.URL), "http://") {
		audit.Action += " (HTTP)"
	}
	if action == "test" || action == "sync" {
		client, err := source.client()
		if err != nil {
			reject("CA 证书无效")
			return
		}
		defer client.CloseIdleConnections()
		result, msg := source.catalog(c.Request.Context(), client, token)
		if msg != "" {
			audit.Action += " failed"
			must(db.Create(&audit).Error)
			reject(msg)
			return
		}
		source.GitLabCatalog = result
		audit.Action += " commit=" + result.Commit
		if action == "test" {
			must(db.Create(&audit).Error)
			c.JSON(200, M{"ok": true, "catalog": result})
			return
		}
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('cmdb/gitlab/source'))").Error; err != nil {
			return err
		}
		var current GitLabSource
		if err := tx.Where("id=1").Find(&current).Error; err != nil {
			return err
		}
		if current.Revision != in.Revision {
			return gorm.ErrInvalidTransaction
		}
		if action == "remove" {
			if err := tx.Delete(&current).Error; err != nil {
				return err
			}
		} else {
			source.Revision = uuid.NewString()
			source.Sealed = a.Seal(nil, nil, []byte(token), source.aad())
			if err := tx.Save(&source).Error; err != nil {
				return err
			}
		}
		return tx.Create(&audit).Error
	})
	if errors.Is(err, gorm.ErrInvalidTransaction) {
		fail(c, 409)
		return
	}
	must(err)
	c.JSON(200, M{"ok": true})
}
