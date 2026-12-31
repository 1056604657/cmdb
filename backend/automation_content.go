package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
	"mvdan.cc/sh/v3/syntax"
)

// Only parse data. Never load a repository as an Ansible project. In particular,
// repository plugins, lookup expressions, local connections and roles cannot run.
type CommandPlay struct {
	Name   string        `yaml:"name"`
	Hosts  string        `yaml:"hosts"`
	Facts  *bool         `yaml:"gather_facts"`
	Become bool          `yaml:"become"`
	User   string        `yaml:"remote_user"`
	Tasks  []CommandStep `yaml:"tasks"`
	Hash   string        `yaml:"-"`
}
type CommandStep struct {
	Name    string `yaml:"name"`
	Command struct {
		Argv []string `yaml:"argv"`
	} `yaml:"ansible.builtin.command"`
}

var paramName = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,39}$")
var paramValue = regexp.MustCompile("^[a-zA-Z0-9_./:@%+=-]{1,128}$")
var paramSlot = regexp.MustCompile(`^\{\{ *([a-zA-Z][a-zA-Z_0-9]*) *\}\}$`)

func hasDirectionOverride(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 }) >= 0
}
func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsAny(s, "\x00\r\n\t") && strings.IndexFunc(s, func(r rune) bool {
		return r < 32 || r == 127 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
	}) < 0
}
func parseCommandPlay(raw []byte, params map[string][]string) *CommandPlay {
	if len(raw) > 32768 || len(params) > 12 {
		return nil
	}
	for name, options := range params {
		if !paramName.MatchString(name) || len(options) == 0 || len(options) > 30 {
			return nil
		}
		for _, v := range options {
			if !paramValue.MatchString(v) {
				return nil
			}
		}
	}
	var list []CommandPlay
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	if d.Decode(&list) != nil || d.Decode(new(yaml.Node)) != io.EOF || len(list) != 1 {
		return nil
	}
	p := list[0]
	if p.Hosts != "cmdb_targets" || p.Facts == nil || *p.Facts || p.Become || (p.User != "" && p.User != "ansible") || len(p.Tasks) == 0 || len(p.Tasks) > 8 || !printable(p.Name) {
		return nil
	}
	used := map[string]bool{}
	for _, task := range p.Tasks {
		args := task.Command.Argv
		if len(args) == 0 || len(args) > 32 || !strings.HasPrefix(args[0], "/") || !printable(task.Name) {
			return nil
		}
		for i, s := range args {
			if len(s) > 1024 || !printable(s) {
				return nil
			}
			slot := paramSlot.FindStringSubmatch(s)
			if slot != nil && i > 0 && len(params[slot[1]]) > 0 {
				used[slot[1]] = true
				continue
			}
			if strings.ContainsAny(s, "{}") {
				return nil
			}
		}
	}
	if len(used) != len(params) {
		return nil
	}
	p.Hash = digest(string(raw))
	return &p
}

type AutoInput struct {
	Operation, Revision, Request, Script, Template, Hash, Daily string
	Params                                                      map[string]string
	Hosts                                                       []AutoTarget
	Disk, Memory                                                int
}

type ChangeContent struct {
	Script                          string            `json:",omitempty"`
	Template, Title, Path, FileHash string            `json:",omitempty"`
	Params                          map[string]string `json:",omitempty"`
	Commands                        [][]string        `json:",omitempty"`
}

func compileContent(req AutoInput, s GitLabSource) (ChangeContent, string) {
	if req.Operation == "shell" {
		code := strings.ReplaceAll(req.Script, "\r\n", "\n")
		if hasDirectionOverride(code) {
			return ChangeContent{}, "脚本含有可能改变显示顺序的双向控制字符，请先移除。"
		}
		if len(code) > 65536 || !utf8.ValidString(code) || strings.ContainsAny(code, "\x00\r") || strings.TrimSpace(code) == "" || len(req.Params) > 0 || req.Template != "" {
			return ChangeContent{}, "请输入非空的 UTF-8 Bash 脚本，最多 64 KiB，不允许 NUL 或单独的 CR。"
		}
		file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(code), "")
		if err != nil {
			var parse syntax.ParseError
			if errors.As(err, &parse) {
				return ChangeContent{}, fmt.Sprintf("Bash 语法错误，请检查第 %d 行第 %d 列。", parse.Pos.Line(), parse.Pos.Col())
			}
			return ChangeContent{}, "请检查 Bash 语法。"
		}
		if len(file.Stmts) == 0 {
			return ChangeContent{}, "脚本中没有可执行的语句。"
		}
		return ChangeContent{Script: code}, ""
	}
	if req.Operation == "custom" && req.Script == "" && s.Revision == req.Revision && gitCommit.MatchString(s.Commit) {
		for _, p := range s.Playbooks {
			if p.ID != req.Template || p.Program == nil || len(req.Params) != len(p.Parameters) {
				continue
			}
			for name, opts := range p.Parameters {
				if !slices.Contains(opts, req.Params[name]) {
					return ChangeContent{}, "请从模板提供的选项中选择参数。"
				}
			}
			c := ChangeContent{Template: p.ID, Title: p.Title, Path: p.Path, FileHash: p.Program.Hash, Params: req.Params}
			for _, task := range p.Program.Tasks {
				argv := slices.Clone(task.Command.Argv)
				for i, v := range argv {
					if slot := paramSlot.FindStringSubmatch(v); slot != nil {
						argv[i] = req.Params[slot[1]]
					}
				}
				c.Commands = append(c.Commands, argv)
			}
			return c, ""
		}
	}
	return ChangeContent{}, "模板不可用，请核对 GitLab 版本及参数后刷新。"
}

// This key is independent from cloud and GitLab credentials.
func automationCipher() (cipher.AEAD, error) {
	key, err := hex.DecodeString(os.Getenv("CMDB_AUTOMATION_KEY"))
	if err != nil || len(key) != 32 || os.Getenv("CMDB_DEMO") != "0" {
		return nil, errors.New("automation key unavailable")
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(b)
}
func openAuto(data []byte, aad string) ([]byte, error) {
	a, e := automationCipher()
	if e != nil || len(data) < a.Overhead() {
		return nil, errors.New("automation payload unavailable")
	}
	return a.Open(nil, nil, data, []byte(aad))
}
