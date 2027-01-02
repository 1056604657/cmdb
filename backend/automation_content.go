package main

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"

	"os"

	"strings"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

func hasDirectionOverride(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 }) >= 0
}

const runnerVersion = "native-v2"

type AutoInput struct {
	Baseline                                              bool
	Operation, Revision, Request, Script, Template, Daily string
	Params                                                M
	Hosts                                                 []AutoTarget
	Disk, Memory, Forks                                   int
}
type AutoBatch struct {
	Batch        string `gorm:"primaryKey"`
	UID          uint
	Payload, Log []byte `json:"-"`
}
type batchInput struct {
	Script string
	Params M
	Path   string
}

func validateScript(code string) string {
	if hasDirectionOverride(code) {
		return "脚本含有可能改变显示顺序的双向控制字符，请先移除。"
	}
	if len(code) > 65536 || !utf8.ValidString(code) || strings.ContainsAny(code, "\x00\r") || strings.TrimSpace(code) == "" {
		return "请输入非空的 UTF-8 Bash 脚本，最多 64 KiB，不允许 NUL 或单独的 CR。"
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(code), "")
	if err != nil {
		var parse syntax.ParseError
		if errors.As(err, &parse) {
			return fmt.Sprintf("Bash 语法错误，请检查第 %d 行第 %d 列。", parse.Pos.Line(), parse.Pos.Col())
		}
		return "请检查 Bash 语法。"
	}
	if len(file.Stmts) == 0 {
		return "脚本中没有可执行的语句。"
	}
	return ""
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
