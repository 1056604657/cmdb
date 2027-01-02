package main

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FixChange struct {
	Name, Arch, Current, Required, Candidate, Repo, SHA256 string
	CVEs                                                   []string
}
type FixHost struct {
	Target                                                  AutoTarget
	Provider, Account, Region, OS, Version, Kernel, Manager string
	TaskID                                                  uint
	Feed, FeedRevision, InventoryDigest                     string
	Changes                                                 []FixChange
}
type FixPlan struct {
	ID                                               string `gorm:"primaryKey"`
	UID                                              uint   `gorm:"index"`
	Operator, State, Message, Commit, Revision, Hash string
	Hosts                                            []FixHost `gorm:"serializer:json;type:jsonb"`
	Index                                            int
	Verification                                     uint
	Stop                                             bool
	Expires, CreatedAt, UpdatedAt                    time.Time
	Permit                                           []byte `json:"-"`
}

func canFix(u principal, scope uint, confirm bool) bool {
	required := []string{"security.read", "security.packages.read", "security.inspect.run", "security.fix.plan", "automation.playbook.run", "asset.read"}
	if confirm {
		required = append(required, "security.fix.confirm")
	}
	return slices.Contains(allowedScopes(u, required...), scope)
}
func fixVisible(u principal, p FixPlan) bool {
	if u.ID != p.UID || len(p.Hosts) == 0 {
		return false
	}
	for _, h := range p.Hosts {
		if !canFix(u, h.Target.Scope, false) {
			return false
		}
	}
	return true
}

const patchHelperHash = "ec6e1c754efcab78d974edc831fee7e499ee3a6cbaa9941c65730f9ee1937758"

func fixDigest(p FixPlan) string {
	return digest(encoded([]any{"package-upgrade-v1", patchHelperHash, p.ID, p.UID, p.Operator, p.Hosts, p.Commit, p.Revision, inspectionBundle, p.Expires.UTC().Unix()}))
}
func fixHostValid(tx *gorm.DB, u principal, h FixHost, confirm bool) bool {
	if !canFix(u, h.Target.Scope, confirm) || h.Target.Blocked != "" {
		return false
	}
	var scope Scope
	if tx.Where("id=? AND NOT demo", h.Target.Scope).Take(&scope).Error != nil || scope.Provider != h.Provider || scope.Account != h.Account || scope.Region != h.Region {
		return false
	}
	var inv SecurityInventory
	if tx.Where("resource_id=? AND task_id=? AND generation=? AND scope=?", h.Target.ResourceID, h.TaskID, h.Target.Generation, h.Target.Scope).Take(&inv).Error != nil || inv.Assessed == "" || inv.Assessed != h.FeedRevision || inv.Digest != h.InventoryDigest || inv.Feed != h.Feed || time.Since(inv.ReceivedAt) > 36*time.Hour {
		return false
	}
	var f SecurityFeed
	if tx.Omit("Data").Where("key=?", h.Feed).Take(&f).Error != nil || !f.current() || f.Revision != h.FeedRevision {
		return false
	}
	var task AutoTask
	if tx.Omit("Output").Where("resource_id=? AND operation=?", h.Target.ResourceID, securityInspect).Order("id DESC").Take(&task).Error != nil || task.State != "success" || task.ID != h.TaskID || task.Target != h.Target {
		return false
	}
	candidates, e := resolveSecurity(tx, SecurityFilter{Scope: h.Target.Scope})
	return e == nil && slices.Contains(candidates, h.Target)
}
func fixValid(tx *gorm.DB, p FixPlan, confirm bool, one bool) bool {
	var src GitLabSource
	if tx.Where("id=1").Take(&src).Error != nil || !approvedInspection(src) || src.Commit != p.Commit || src.Revision != p.Revision {
		return false
	}
	u := reloadUser(tx, p.UID)
	if u.Name != p.Operator || p.Index >= len(p.Hosts) || p.Stop || !p.Expires.After(time.Now()) {
		return false
	}
	if confirm && (p.Hash == "" || p.Hash != fixDigest(p)) {
		return false
	}
	if one {
		return fixHostValid(tx, u, p.Hosts[p.Index], confirm)
	}
	for _, h := range p.Hosts {
		if !fixHostValid(tx, u, h, confirm) {
			return false
		}
	}
	return true
}
func strictInput(c *gin.Context, v any) bool {
	decoder := json.NewDecoder(io.LimitReader(c.Request.Body, 65536))
	decoder.DisallowUnknownFields()
	return decoder.Decode(v) == nil && decoder.Decode(new(any)) == io.EOF
}
func createFix(c *gin.Context) {
	var req struct{ Findings []uint }
	if !strictInput(c, &req) || len(req.Findings) < 1 || len(req.Findings) > 250 {
		fail(c, 400)
		return
	}
	u := who(c)
	var rows []SecurityFinding
	must(db.Where("id IN ?", req.Findings).Order("resource_id,name,arch,id").Find(&rows).Error)
	if len(rows) != len(req.Findings) {
		fail(c, 404)
		return
	}
	var src GitLabSource
	if db.Where("id=1").Take(&src).Error != nil {
		fail(c, 409)
		return
	}
	p := FixPlan{ID: uuid.NewString(), UID: u.ID, Operator: u.Name, State: "checking", Message: "等待读取仓库候选版本", Expires: time.Now().Add(15 * time.Minute), Commit: src.Commit, Revision: src.Revision}
	for _, r := range rows {
		if len(p.Hosts) == 0 || p.Hosts[len(p.Hosts)-1].Target.ResourceID != r.ResourceID {
			var inv SecurityInventory
			if db.Where("resource_id=? AND task_id=? AND assessed=?", r.ResourceID, r.TaskID, r.FeedRevision).Take(&inv).Error != nil || !canFix(u, inv.Scope, false) {
				fail(c, 404)
				return
			}
			var t AutoTask
			var s Scope
			if db.Omit("Output").Take(&t, r.TaskID).Error != nil || db.Take(&s, inv.Scope).Error != nil {
				fail(c, 409)
				return
			}
			p.Hosts = append(p.Hosts, FixHost{Target: t.Target, Provider: s.Provider, Account: s.Account, Region: s.Region, OS: inv.OS, Version: inv.Version, Manager: inv.Manager, Kernel: inv.Kernel, TaskID: r.TaskID, Feed: inv.Feed, FeedRevision: r.FeedRevision, InventoryDigest: inv.Digest})
		}
		h := &p.Hosts[len(p.Hosts)-1]
		if len(p.Hosts) > 50 || h.TaskID != r.TaskID || h.FeedRevision != r.FeedRevision {
			fail(c, 409)
			return
		}
		n := len(h.Changes)
		if n == 0 || h.Changes[n-1].Name != r.Name || h.Changes[n-1].Arch != r.Arch {
			h.Changes = append(h.Changes, FixChange{Name: r.Name, Arch: r.Arch, Current: r.Installed, Required: r.Fixed})
		}
		change := &h.Changes[len(h.Changes)-1]
		if change.Current != r.Installed {
			fail(c, 409)
			return
		}
		if v, e := versionOrder(h.Manager, r.Fixed, change.Required); e != nil {
			fail(c, 409)
			return
		} else if v > 0 {
			change.Required = r.Fixed
		}
		change.CVEs = append(change.CVEs, r.CVEs...)
		slices.Sort(change.CVEs)
		change.CVEs = slices.Compact(change.CVEs)
	}
	if !fixValid(db, p, false, false) {
		fail(c, 409)
		return
	}
	must(db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&p).Error; e != nil {
			return e
		}
		return auditFix(tx, p, "precheck")
	}))
	c.JSON(202, p)
}
func auditFix(tx *gorm.DB, p FixPlan, event string) error {
	return tx.Create(&Audit{Actor: p.Operator, Action: fmt.Sprintf("security.fix.%s plan=%s digest=%s step=%d state=%s", event, p.ID, p.Hash, p.Index, p.State)}).Error
}
func listFix(c *gin.Context) {
	var rows, visible []FixPlan
	u := who(c)
	must(db.Omit("Permit").Where("uid=?", u.ID).Order("created_at DESC").Limit(50).Find(&rows).Error)
	for _, p := range rows {
		if fixVisible(u, p) {
			visible = append(visible, p)
		}
	}
	c.JSON(200, M{"items": visible, "enabled": len(patchKey()) != 0})
}
func patchKey() ed25519.PrivateKey {
	if os.Getenv("CMDB_DEMO") != "0" {
		return nil
	}
	key, e := hex.DecodeString(os.Getenv("CMDB_PATCH_SEED"))
	if e != nil || len(key) != ed25519.SeedSize || strings.EqualFold(os.Getenv("CMDB_PATCH_SEED"), os.Getenv("CMDB_AUTOMATION_KEY")) || strings.EqualFold(os.Getenv("CMDB_PATCH_SEED"), os.Getenv("CMDB_CREDENTIAL_KEY")) {
		return nil
	}
	return ed25519.NewKeyFromSeed(key)
}

var recheckLimit loginLimiter

func confirmFix(c *gin.Context) {
	var r struct {
		Hash, Password string
		Checked        bool
	}
	if !strictInput(c, &r) || !r.Checked || r.Password == "" || len(r.Hash) != 64 {
		fail(c, 400)
		return
	}
	u := who(c)
	if len(patchKey()) == 0 {
		fail(c, 409)
		return
	}
	if _, e := automationCipher(); e != nil {
		fail(c, 409)
		return
	}
	release, ok := recheckLimit.reserve(digest(u.Name), time.Now())
	if !ok {
		fail(c, 429)
		return
	}
	if u.Subject != nil || bcrypt.CompareHashAndPassword([]byte(u.Hash), []byte(r.Password)) != nil {
		fail(c, 403)
		return
	}
	release()
	var plan FixPlan
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND uid=?", c.Param("id"), u.ID).Take(&plan).Error; e != nil {
			return e
		}
		if plan.State != "ready" || plan.Hash != r.Hash || !fixValid(tx, plan, true, false) {
			return errScheduleConflict
		}
		plan.State = "approved"
		plan.Message = "已确认，等待执行器领取"
		if e := tx.Save(&plan).Error; e != nil {
			return e
		}
		return auditFix(tx, plan, "confirmed")
	})
	if err != nil {
		fail(c, 409)
		return
	}
	c.JSON(202, plan)
}
func stopFix(c *gin.Context) {
	err := db.Transaction(func(tx *gorm.DB) error {
		var p FixPlan
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND uid=?", c.Param("id"), who(c).ID).Take(&p).Error; e != nil {
			return e
		}
		if !fixVisible(who(c), p) || p.Stop {
			return errScheduleConflict
		}
		switch p.State {
		case "running", "verifying":
			p.Message = "当前主机完成后停止"
		case "approved", "checking", "preparing", "ready", "requested", "signed":
			p.State = "stopped"
			p.Permit = nil
			p.Message = "计划已取消"
		default:
			return errScheduleConflict
		}
		p.Stop = true
		if e := tx.Save(&p).Error; e != nil {
			return e
		}
		return auditFix(tx, p, "stop")
	})
	if err != nil {
		fail(c, 409)
		return
	}
	c.Status(204)
}

// A permit can only be issued by the API after an explicit confirmation.
type patchPayload struct {
	Plan, Hash, Alias, Kernel, Manager, Version, Helper string
	Deadline                                            int64
	Changes                                             []FixChange
}

func payload(p FixPlan, h FixHost, deadline int64) patchPayload {
	return patchPayload{p.ID, p.Hash, h.Target.Alias, h.Kernel, h.Manager, h.Version, patchHelperHash, deadline, h.Changes}
}
func issueFix(tx *gorm.DB, p *FixPlan, key ed25519.PrivateKey) error {
	if p.State != "requested" || len(key) != ed25519.PrivateKeySize || !fixValid(tx, *p, true, true) {
		return errScheduleConflict
	}
	box, e := automationCipher()
	if e != nil {
		return e
	}
	data := []byte(encoded(payload(*p, p.Hosts[p.Index], min(time.Now().Unix()+60, p.Expires.Unix()))))
	signed := encoded(M{"Data": data, "Signature": ed25519.Sign(key, data)})
	p.Permit = box.Seal(nil, nil, []byte(signed), []byte("security/"+p.ID))
	p.State = "signed"
	p.Message = "已签发单机短时授权"
	if e := tx.Save(p).Error; e != nil {
		return e
	}
	return auditFix(tx, *p, "signed")
}
func patchSigner() {
	key := patchKey()
	if key == nil {
		return
	}
	for {
		time.Sleep(time.Second)
		db.Transaction(func(tx *gorm.DB) error {
			var p FixPlan
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state='requested'").Take(&p).Error; e != nil {
				return e
			}
			return issueFix(tx, &p, key)
		})
	}
}

func remotePatch(ctx context.Context, h FixHost, input string) ([]FixChange, error) {
	keys, e := registeredKeys()
	key := keys[h.Target.Alias]
	if e != nil || key.fingerprint == "" || key.fingerprint != h.Target.Fingerprint {
		return nil, errors.New("主机公钥不匹配")
	}
	file, e := os.CreateTemp("", "patch-known-*")
	if e != nil {
		return nil, e
	}
	defer os.Remove(file.Name())
	_, e = file.WriteString(key.line + "\n")
	file.Close()
	if e != nil {
		return nil, e
	}
	cmd := exec.CommandContext(ctx, "ssh", "-T", "-F", "/dev/null", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UserKnownHostsFile="+file.Name(), "-o", "HostKeyAlias="+h.Target.Alias, "-i", "/run/ssh/fix_id", "cmdbpatch@"+h.Target.IP, "cmdb-patch-v1")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	cmd.Stdin = strings.NewReader(input + "\n")
	out, e := cmd.Output()
	if e != nil || len(out) > 1<<20 {
		return nil, errors.New("专用 SSH 通道不可用，请核对 fix_id、主机公钥和受限安装程序")
	}
	var result struct {
		Changes []FixChange
		Error   string
	}
	if json.Unmarshal(out, &result) != nil {
		return nil, errors.New("无法核实执行结果")
	}
	if msg, ok := map[string]string{
		"identity": "主机标识、内核或安装程序版本不匹配", "unsupported": "未启用安装或目标包不受支持", "untrusted": "软件源或签名不可信", "drift": "版本或变更清单已变化", "transaction": "存在额外依赖变更或事务冲突", "locked": "软件包已锁定", "expired": "执行授权已过期", "signature": "执行签名无效", "package": "无可用的合规候选版本", "storage": "磁盘空间不足", "replay": "执行授权已使用", "failed": "包管理器或本机环境异常，请核对实际版本",
	}[result.Error]; ok {
		return nil, errors.New(msg)
	}
	if result.Error != "" || len(result.Changes) != len(h.Changes) {
		return nil, errors.New("变更范围无法验证")
	}
	for i, x := range result.Changes {
		expected := h.Changes[i]
		if x.Name != expected.Name || x.Arch != expected.Arch || x.Current != expected.Current || x.Required != expected.Required || !slices.Equal(x.CVEs, expected.CVEs) || !packageField.MatchString(x.Repo) || len(x.SHA256) != 64 || !packageField.MatchString(x.Candidate) {
			return nil, errors.New("候选版本或来源无效")
		}
		if _, e := hex.DecodeString(x.SHA256); e != nil {
			return nil, errors.New("软件包摘要无效")
		}
		if v, e := versionOrder(h.Manager, x.Candidate, x.Required); e != nil || v < 0 {
			return nil, errors.New("候选版本低于修复要求")
		}
	}
	return result.Changes, nil
}
