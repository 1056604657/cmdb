package main

import (
	"crypto/cipher"
	"crypto/tls"
	"crypto/x509"

	"encoding/json"
	"encoding/pem"
	"errors"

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

	"gorm.io/gorm"
)

// One configured source. The encrypted repository is kept separately from public metadata.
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
	Bundle string `json:"bundle,omitempty" yaml:"-"`
	ID     string `json:"id" yaml:"id"`
	Title  string `json:"title" yaml:"title"`
	Path   string `json:"path" yaml:"path"`
	Group  string `json:"group" yaml:"group"`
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
	return &http.Client{Transport: transport, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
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
	var archive []byte
	if action == "test" || action == "sync" {
		client, err := source.client()
		if err != nil {
			reject("CA 证书无效")
			return
		}
		defer client.CloseIdleConnections()
		result, data, msg := source.snapshot(c.Request.Context(), client, token)
		archive = data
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
		if err := tx.Where("id=?", 1).Delete(&AutoProject{}).Error; err != nil {
			return err
		}
		if action == "remove" {
			if err := tx.Delete(&current).Error; err != nil {
				return err
			}
		} else {
			source.Revision = uuid.NewString()
			if action == "sync" {
				key, e := automationCipher()
				if e != nil {
					return errProjectKey
				}
				project := AutoProject{ID: 1, Revision: source.Revision, Commit: source.Commit}
				project.Data = key.Seal(nil, nil, archive, project.aad())
				if e := tx.Create(&project).Error; e != nil {
					return e
				}
			}
			source.Sealed = a.Seal(nil, nil, []byte(token), source.aad())
			if err := tx.Save(&source).Error; err != nil {
				return err
			}
		}
		return tx.Create(&audit).Error
	})
	if errors.Is(err, errProjectKey) {
		reject("请先升级公司版 API 并配置自动化密钥。")
		return
	}
	if errors.Is(err, gorm.ErrInvalidTransaction) {
		fail(c, 409)
		return
	}
	must(err)
	c.JSON(200, M{"ok": true})
}
