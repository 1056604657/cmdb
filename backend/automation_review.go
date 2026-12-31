package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const runnerVersion = "review-v1"

var staleChange = errors.New("stale plan")

type AutoChange struct {
	Batch                                                        string `gorm:"primaryKey"`
	UID, Reviewer                                                uint
	Author, ReviewedBy, Hash, Operation, Title, Commit, Revision string
	CreatedAt                                                    time.Time
	ApprovedAt, ContinuedAt                                      *time.Time
	Sealed                                                       []byte `json:"-"`
}

func isChange(op string) bool { return op == "shell" || op == "custom" }
func allowedScopes(u principal, actions ...string) []uint {
	ids := u.scopes("automation.read")
	for _, action := range actions {
		ids = slices.DeleteFunc(ids, func(id uint) bool { return !slices.Contains(u.Perm[id], action) })
	}
	return ids
}
func changeScopes(u principal, op string) []uint {
	if !isChange(op) {
		return nil
	}
	return allowedScopes(u, "automation."+op+".run", "automation.output.read")
}
func covers(scopes []uint, tasks []AutoTask) bool {
	for _, t := range tasks {
		if !slices.Contains(scopes, t.Target.Scope) {
			return false
		}
	}
	return len(tasks) > 0
}
func reloadUser(tx *gorm.DB, id uint) principal {
	var u User
	var p Policy
	if id == 0 || tx.Where("id=? AND NOT disabled", id).Take(&u).Error != nil || tx.First(&p).Error != nil {
		return principal{}
	}
	return principal{User: u, Perm: permissionsFor(u.Name, p)}
}

func matchesSnapshot(tx *gorm.DB, targets []AutoTarget, scopes []uint) bool {
	runner, e := autoRunner(tx)
	if e != nil || runner.Capability != runnerVersion {
		return false
	}
	ids := make([]string, len(targets))
	for i, h := range targets {
		ids[i] = h.ResourceID
	}
	rows, e := autoTargets(tx, scopes, ids, runner.HostKeys)
	if e != nil || len(rows) != len(ids) {
		return false
	}
	for _, h := range rows {
		if h.Blocked != "" || !slices.Contains(targets, h) {
			return false
		}
	}
	return true
}

func (a AutoChange) fingerprint(content ChangeContent, targets []AutoTarget) string {
	return digest(encoded([]any{runnerVersion, a.UID, a.Operation, a.Commit, a.Revision, content, targets}))
}
func (a AutoChange) aad() string { return "change/" + a.Batch + "/" + a.Hash }
func previewChange(c *gin.Context) {
	var req AutoInput
	if c.ShouldBindJSON(&req) != nil || !isChange(req.Operation) {
		fail(c, 400)
		return
	}
	handleChange(c, req, true)
}
func handleChange(c *gin.Context, req AutoInput, preview bool) {
	u := who(c)
	if len(req.Hosts) < 1 || len(req.Hosts) > 50 || req.Daily != "" || !preview && (len(req.Hash) != 64 || uuid.Validate(req.Request) != nil || strings.ToLower(req.Request) != req.Request || len(req.Request) != 36) {
		fail(c, 400)
		return
	}
	scopes := changeScopes(u, req.Operation)
	key, e := automationCipher()
	if len(scopes) == 0 || e != nil {
		fail(c, 403)
		return
	}
	if !matchesSnapshot(db, req.Hosts, scopes) {
		fail(c, 409)
		return
	}
	a := AutoChange{UID: u.ID, Author: u.Name, Operation: req.Operation, Title: "Bash 脚本"}
	var source GitLabSource
	if req.Operation == "custom" {
		source = gitLabCurrent()
		a.Commit = source.Commit
		a.Revision = source.Revision
	}
	content, msg := compileContent(req, source)
	if msg != "" {
		if preview {
			c.JSON(200, M{"error": msg})
		} else {
			fail(c, 400)
		}
		return
	}
	if content.Title != "" {
		a.Title = content.Title
	}
	a.Hash = a.fingerprint(content, req.Hosts)
	if preview {
		c.JSON(200, M{"hash": a.Hash, "content": content, "commit": a.Commit})
		return
	}
	if req.Hash != a.Hash {
		fail(c, 409)
		return
	}
	a.Batch = uuid.NewString()
	a.Sealed = key.Seal(nil, nil, []byte(encoded(content)), []byte(a.aad()))
	tasks := []AutoTask{}
	for _, h := range req.Hosts {
		tasks = append(tasks, AutoTask{UID: u.ID, Batch: a.Batch, Request: req.Request, Target: h, Operation: a.Operation, Title: a.Title, Commit: a.Commit, Revision: a.Revision, State: "pending", Message: "等待另一位授权人员审批"})
	}
	e = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", req.Request).Error; err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&AutoTask{}).Where("uid=? AND request=?", u.ID, req.Request).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return staleChange
		}
		if e := tx.Create(&a).Error; e != nil {
			return e
		}
		if e := tx.Create(&tasks).Error; e != nil {
			return e
		}
		return auditChange(tx, u.Name, "submit", a, len(tasks))
	})
	if errors.Is(e, staleChange) {
		fail(c, 409)
		return
	}
	must(e)
	c.JSON(202, M{"batch": a.Batch})
}
func auditChange(tx *gorm.DB, actor, action string, a AutoChange, n int) error {
	return tx.Create(&Audit{Actor: actor, Action: fmt.Sprintf("automation.%s.%s batch=%s hosts=%d sha256=%s commit=%s", a.Operation, action, a.Batch, n, a.Hash, a.Commit)}).Error
}

// The ordered host list is part of the approval. Index zero is always the
// canary, independent of database ordering by name or IP.
func readChange(tx *gorm.DB, batch string, lock bool) (AutoChange, []AutoTask, error) {
	var a AutoChange
	var ts []AutoTask
	q := tx
	if lock {
		q = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.Where("batch=?", batch).Take(&a).Error; e != nil {
		return a, nil, e
	}
	q = tx.Omit("Output")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.Where("batch=?", batch).Order("id").Find(&ts).Error; e != nil {
		return a, nil, e
	}
	if len(ts) == 0 {
		return a, nil, staleChange
	}
	return a, ts, nil
}
func targetsOf(ts []AutoTask) []AutoTarget {
	targets := make([]AutoTarget, len(ts))
	for i, t := range ts {
		targets[i] = t.Target
	}
	return targets
}
func (a AutoChange) content(ts []AutoTask) (ChangeContent, error) {
	var body ChangeContent
	raw, e := openAuto(a.Sealed, a.aad())
	if e != nil || json.Unmarshal(raw, &body) != nil || a.fingerprint(body, targetsOf(ts)) != a.Hash {
		return ChangeContent{}, staleChange
	}
	for _, t := range ts {
		if t.UID != a.UID || t.Batch != a.Batch || t.Operation != a.Operation || t.Commit != a.Commit || t.Revision != a.Revision {
			return ChangeContent{}, staleChange
		}
	}
	return body, nil
}
func (a AutoChange) valid(tx *gorm.DB, ts []AutoTask) bool {
	scopes := changeScopes(reloadUser(tx, a.UID), a.Operation)
	if !matchesSnapshot(tx, targetsOf(ts), scopes) {
		return false
	}
	if a.Reviewer > 0 && (a.Reviewer == a.UID || !covers(allowedScopes(reloadUser(tx, a.Reviewer), "automation.approve"), ts)) {
		return false
	}
	if a.Operation == "custom" {
		var source GitLabSource
		if tx.Select("commit,revision").Where("id=1").Take(&source).Error != nil || a.Commit != source.Commit || a.Revision != source.Revision {
			return false
		}
	}
	return true
}
func reviewList(c *gin.Context) {
	u := who(c)
	ids := allowedScopes(u, "automation.approve")
	if len(ids) == 0 {
		fail(c, 403)
		return
	}
	var list []AutoChange
	must(db.Omit("Sealed").Where(`uid<>? AND EXISTS (SELECT 1 FROM auto_tasks t WHERE t.batch=auto_changes.batch AND state='pending')
 AND NOT EXISTS (SELECT 1 FROM auto_tasks t WHERE t.batch=auto_changes.batch AND t.scope NOT IN ?)`, u.ID, ids).Order("created_at").Limit(100).Find(&list).Error)
	c.JSON(200, M{"items": list})
}
func changeDetail(c *gin.Context) {
	u := who(c)
	a, ts, err := readChange(db, c.Param("batch"), false)
	if err != nil {
		fail(c, 404)
		return
	}
	owner := u.ID == a.UID
	if owner && !covers(changeScopes(u, a.Operation), ts) || !owner && (ts[0].State != "pending" || !covers(allowedScopes(u, "automation.approve"), ts)) {
		fail(c, 403)
		return
	}
	body, e := a.content(ts)
	if e != nil {
		fail(c, 409)
		return
	}
	c.JSON(200, M{"plan": a, "content": body, "tasks": ts, "owner": owner})
}

func transition(tx *gorm.DB, batch, from, to, msg string) error {
	return tx.Model(&AutoTask{}).Where("batch=? AND state IN ?", batch, strings.Split(from, ",")).Updates(M{"state": to, "message": msg}).Error
}
func decideChange(c *gin.Context) {
	u := who(c)
	action := c.Param("decision")
	var req struct{ Hash string }
	if c.ShouldBindJSON(&req) != nil || len(req.Hash) != 64 {
		fail(c, 400)
		return
	}
	denied := errors.New("forbidden")
	err := db.Transaction(func(tx *gorm.DB) error {
		a, ts, err := readChange(tx, c.Param("batch"), true)
		if err != nil {
			return err
		}
		if a.Hash != req.Hash {
			return staleChange
		}
		if action == "approve" || action == "reject" {
			if u.ID == a.UID || !covers(allowedScopes(u, "automation.approve"), ts) {
				return denied
			}
			if ts[0].State != "pending" || a.Reviewer != 0 {
				return staleChange
			}
		} else if u.ID != a.UID || !covers(changeScopes(u, a.Operation), ts) {
			return denied
		}
		now := time.Now()
		switch action {
		case "approve", "continue":
			if now.Sub(a.CreatedAt) > 24*time.Hour || !a.valid(tx, ts) {
				return staleChange
			}
			if _, e := a.content(ts); e != nil {
				return e
			}
			if action == "approve" {
				a.Reviewer = u.ID
				a.ReviewedBy = u.Name
				a.ApprovedAt = &now
				if e := transition(tx, a.Batch, "pending", "held", "等待首台验证并确认继续"); e != nil {
					return e
				}
				if e := tx.Model(&ts[0]).Updates(M{"state": "queued", "message": "首台试跑"}).Error; e != nil {
					return e
				}
			} else {
				if a.ApprovedAt == nil || a.ContinuedAt != nil || len(ts) < 2 || ts[0].State != "success" || ts[1].State != "held" {
					return staleChange
				}
				a.ContinuedAt = &now
				if e := transition(tx, a.Batch, "held", "queued", "按确认顺序逐台执行"); e != nil {
					return e
				}
			}
			if e := tx.Save(&a).Error; e != nil {
				return e
			}
		case "reject":
			if e := transition(tx, a.Batch, "pending", "rejected", "审批未通过"); e != nil {
				return e
			}
		case "cancel":
			if !slices.ContainsFunc(ts, func(t AutoTask) bool { return slices.Contains([]string{"pending", "held", "queued"}, t.State) }) {
				return staleChange
			}
			if e := transition(tx, a.Batch, "pending,held,queued", "cancelled", "发起人已取消未执行目标"); e != nil {
				return e
			}
		default:
			return staleChange
		}
		return auditChange(tx, u.Name, action, a, len(ts))
	})
	if errors.Is(err, denied) {
		fail(c, 403)
		return
	}
	if errors.Is(err, staleChange) || errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 409)
		return
	}
	must(err)
	c.Status(204)
}

func verifiedRun(tx *gorm.DB, t AutoTask) (ChangeContent, error) {
	a, ts, e := readChange(tx, t.Batch, false)
	if e != nil || a.Reviewer == 0 || a.ApprovedAt == nil || a.CreatedAt.Before(time.Now().Add(-24*time.Hour)) || !a.valid(tx, ts) {
		return ChangeContent{}, staleChange
	}
	for i, row := range ts {
		if t.ID == row.ID && row.State == "running" && row.Target == t.Target && (i == 0 || a.ContinuedAt != nil) {
			return a.content(ts)
		}
		if row.State != "success" {
			break
		}
	}
	return ChangeContent{}, staleChange
}
func outputAAD(t AutoTask) string { return fmt.Sprintf("output/%s/%d/%d", t.Batch, t.UID, t.ID) }
func autoOutput(c *gin.Context) {
	u := who(c)
	var t AutoTask
	if db.Where("id=? AND uid=? AND scope IN ? AND has_output", c.Param("id"), u.ID, allowedScopes(u, "automation.output.read")).Take(&t).Error != nil {
		fail(c, 404)
		return
	}
	if !slices.Contains(changeScopes(u, t.Operation), t.Target.Scope) {
		fail(c, 403)
		return
	}
	raw, e := openAuto(t.Output, outputAAD(t))
	if e != nil {
		fail(c, 409)
		return
	}
	must(db.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("automation.output.read task=%d", t.ID)}).Error)
	c.JSON(200, M{"output": string(raw)})
}
