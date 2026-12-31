package main

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	inspectionPath = "playbooks/system-inspection.yml"
	modulePath     = "playbooks/library/cmdb_system_inspection.py"
	inspectionHash = "191bdcf005ba2d045ed76c2583bfac2aab21de1660d24a24fcfd5250ad315a6d"
	moduleHash     = "780a4e7d45424f709cbe6a9f395fda1da218388e7a6304f493ae91d26706e2bd"
)

// One execution zone per deployment. Publish only verified public-key fingerprints.
type AutoRunner struct {
	Capability string
	HostKeys   map[string]string `gorm:"serializer:json;type:jsonb"`
	Bundle     string
	ID         uint
	UpdatedAt  time.Time
}
type AutoTarget struct {
	ResourceID                     string `gorm:"index;uniqueIndex:submission"`
	Alias, Fingerprint, Tags, OS   string
	Scope, Generation              uint
	Name, Native, IP, VPC, Blocked string
}
type AutoTask struct {
	Output                               []byte `json:"-"`
	Seen                                 bool   `gorm:"default:false"`
	HasOutput                            bool
	ScheduleID                           uint
	Title                                string
	ID                                   uint
	Batch                                string     `gorm:"index"`
	UID                                  uint       `gorm:"index;uniqueIndex:submission"`
	Request                              string     `gorm:"uniqueIndex:submission"`
	Target                               AutoTarget `gorm:"embedded"`
	Operation, Revision, Commit, Message string
	State                                string `gorm:"index"`
	Disk, Memory                         int
	Summary                              M `gorm:"serializer:json;type:jsonb"`
	CreatedAt, UpdatedAt                 time.Time
}

func autoScopes(u principal, run bool) []uint {
	var ids []uint
	for _, id := range u.scopes("automation.read") {
		if !run || slices.Contains(u.Perm[id], "automation.playbook.run") {
			ids = append(ids, id)
		}
	}
	return ids
}

func singleAddress(v any) string {
	if list, ok := v.([]any); ok {
		if len(list) != 1 {
			return ""
		}
		v = list[0]
	}
	ip, _ := v.(string)
	if !gitAddressAllowed(net.ParseIP(ip), true) {
		return ""
	}
	return ip
}

func targetFromResource(r Resource, keys map[string]string) AutoTarget {
	alias := fmt.Sprintf("host_%s_g%d", r.ID, r.Generation)
	f := r.Fields
	ip := singleAddress(f["private_ip"])
	osName := txt(f["os_name"])
	if osName == "" {
		osName = txt(f["os_version"])
	}
	tags := []string{}
	if items, ok := f["tags"].(M); ok && r.Sources["tags"]["retained"] != true {
		for k, v := range items {
			tags = append(tags, k+"="+txt(v))
		}
		sort.Strings(tags)
	}
	a := AutoTarget{ResourceID: r.ID, Generation: r.Generation, Scope: r.Scope, Name: r.Name, Native: r.Native, IP: ip, VPC: txt(f["vpc_ref"]), OS: osName, Tags: strings.Join(tags, " · "), Alias: alias, Fingerprint: keys[alias]}
	switch {
	case r.Paused || r.Missing != 0 || r.Hold != "" || r.Sources["state"]["retained"] == true || r.Sources["private_ip"]["retained"] == true || r.Sources["vpc_ref"]["retained"] == true:
		a.Blocked = "资产待核实"
	case !strings.EqualFold(txt(f["state"]), "running"):
		a.Blocked = "未确认运行中"
	case ip == "":
		a.Blocked = "私网地址缺失或不唯一"
	case strings.Contains(strings.ToLower(osName+" "+txt(f["os_version"])), "windows"):
		a.Blocked = "仅支持 Linux"
	case uuid.Validate(r.ID) != nil:
		a.Blocked = "无效资产标识"
	case a.Fingerprint == "":
		a.Blocked = "待登记主机公钥"
	}
	return a
}

func autoTargets(tx *gorm.DB, scopes []uint, ids []string, keys map[string]string) ([]AutoTarget, error) {
	q := tx.Select("id,scope,generation,name,native,missing,paused,hold,fields,sources").Where("scope IN ? AND kind = ? AND scope IN (SELECT id FROM scopes WHERE NOT demo)", scopes, "compute.instance")
	if ids != nil {
		q = q.Where("id IN ?", ids)
	}
	var rows []Resource
	if err := q.Order("name,id").Find(&rows).Error; err != nil {
		return nil, err
	}
	targets := make([]AutoTarget, 0, len(rows))
	for _, r := range rows {
		targets = append(targets, targetFromResource(r, keys))
	}
	return targets, nil
}

const inspectionBundle = inspectionHash + "." + moduleHash

func approvedInspection(s GitLabSource) bool {
	for _, p := range s.Playbooks {
		if p.ID == "system-inspection" && p.Bundle == inspectionBundle && p.Path == inspectionPath && gitCommit.MatchString(s.Commit) {
			return true
		}
	}
	return false
}
func autoRunner(tx *gorm.DB) (AutoRunner, error) {
	var r AutoRunner
	err := tx.Where("id=1 AND updated_at > now()-interval '30 seconds' AND bundle=?", inspectionBundle).Find(&r).Error
	return r, err
}

func autoView(c *gin.Context) {
	scopes := autoScopes(who(c), false)
	if len(scopes) == 0 {
		fail(c, 403)
		return
	}
	runner, err := autoRunner(db)
	must(err)
	hosts, err := autoTargets(db, scopes, nil, runner.HostKeys)
	must(err)
	s := gitLabCurrent()
	var templates []GitLabTemplate
	_, keyErr := automationCipher()
	canChange := runner.Capability == runnerVersion && keyErr == nil
	if len(allowedScopes(who(c), "automation.custom.run", "automation.output.read")) > 0 {
		for _, p := range s.Playbooks {
			if p.Program != nil {
				templates = append(templates, p)
			}
		}
	}
	c.JSON(200, M{"templates": templates, "changes": canChange, "hosts": hosts, "online": runner.ID != 0 && os.Getenv("CMDB_DEMO") == "0", "verified": approvedInspection(s), "commit": s.Commit, "revision": s.Revision})
}
func autoHistory(c *gin.Context) {
	u := who(c)
	scopes := autoScopes(u, false)
	if len(scopes) == 0 {
		fail(c, 403)
		return
	}
	q := db.Omit("Output").Where("uid=? AND scope IN ?", u.ID, scopes)
	if batch := c.Query("batch"); batch != "" {
		q = q.Where("batch=?", batch)
	}
	var tasks []AutoTask
	must(q.Order("id DESC").Limit(200).Find(&tasks).Error)
	c.JSON(200, M{"items": tasks})
}
func autoSubmit(c *gin.Context) {
	conflict := errors.New("automation conflict")
	u := who(c)
	var req AutoInput
	if c.ShouldBindJSON(&req) != nil {
		fail(c, 400)
		return
	}
	if isChange(req.Operation) {
		handleChange(c, req, false)
		return
	}
	scopes := autoScopes(u, true)
	if req.Daily != "" {
		scopes = allowedScopes(u, "automation.schedule", "automation.playbook.run")
		if req.Operation != "inspect" || !dailyTime.MatchString(req.Daily) {
			fail(c, 400)
			return
		}
	}
	if len(scopes) == 0 || os.Getenv("CMDB_DEMO") != "0" {
		fail(c, 403)
		return
	}
	if req.Script != "" || req.Template != "" || len(req.Params) > 0 || uuid.Validate(req.Request) != nil || len(req.Request) != 36 || strings.ToLower(req.Request) != req.Request || (req.Operation != "ping" && req.Operation != "inspect") || len(req.Hosts) == 0 || len(req.Hosts) > 50 || req.Disk < 1 || req.Disk > 100 || req.Memory < 1 || req.Memory > 100 {
		fail(c, 400)
		return
	}
	ids := []string{}
	for _, a := range req.Hosts {
		ids = append(ids, a.ResourceID)
	}

	batch := uuid.NewString()
	err := db.Transaction(func(tx *gorm.DB) error {
		runner, e := autoRunner(tx)
		if e != nil {
			return e
		}
		if runner.ID == 0 {
			return conflict
		}
		hosts, e := autoTargets(tx, scopes, ids, runner.HostKeys)
		if e != nil {
			return e
		}
		if len(hosts) != len(ids) {
			return conflict
		}
		var s GitLabSource
		if req.Operation == "inspect" {
			if e := tx.Where("id=1").Take(&s).Error; e != nil {
				return e
			}
			if s.Revision != req.Revision || !approvedInspection(s) {
				return conflict
			}
		}
		if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", req.Request).Error; e != nil {
			return e
		}
		var submitted int64
		if e := tx.Model(&AutoTask{}).Where("uid=? AND request=?", u.ID, req.Request).Count(&submitted).Error; e != nil {
			return e
		}
		if submitted > 0 {
			return conflict
		}
		tasks := []AutoTask{}
		for _, a := range hosts {
			if a.Blocked != "" || !slices.Contains(req.Hosts, a) {
				return conflict
			}
			tasks = append(tasks, AutoTask{UID: u.ID, Batch: batch, Request: req.Request, Target: a, Operation: req.Operation, Disk: req.Disk, Memory: req.Memory, Revision: s.Revision, Commit: s.Commit, State: "queued"})
		}
		if req.Daily != "" {
			return saveSchedule(tx, u, req, s, tasks)
		}
		if e := tx.Create(&tasks).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("automation.%s %s hosts=%d commit=%s", req.Operation, batch, len(tasks), s.Commit)}).Error
	})
	if errors.Is(err, conflict) || errors.Is(err, errScheduleConflict) || errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 409)
		return
	}
	must(err)
	if req.Daily != "" {
		c.JSON(202, M{"scheduled": true})
		return
	}
	c.JSON(202, M{"batch": batch})
}
