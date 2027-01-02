package main

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net"

	"slices"
	"sort"
	"strings"
	"time"
)

const (
	inspectionPath = "playbooks/system-inspection.yml"
	modulePath     = "playbooks/library/cmdb_system_inspection.py"
	inspectionHash = "7c40b7b84b666d0b006dc82069f10a29fb41cd4c8d7405a49644d4829fcd3fee"
	moduleHash     = "14d2aa0832cd6d6defae5d46e92e6a85014fb8147f2be1f63235822e9073a834"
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
	Baseline                             bool
	SecurityRunID                        uint `gorm:"index"`
	Forks                                int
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
	rows, err := automationResources(tx, scopes, ids)
	if err != nil {
		return nil, err
	}
	targets := make([]AutoTarget, 0, len(rows))
	for _, r := range rows {
		targets = append(targets, targetFromResource(r, keys))
	}
	return targets, nil
}
func automationResources(tx *gorm.DB, scopes []uint, ids []string) ([]Resource, error) {
	q := tx.Select("id,scope,generation,name,native,missing,paused,hold,fields,sources").Where("scope IN ? AND kind = ? AND scope IN (SELECT id FROM scopes WHERE NOT demo)", scopes, "compute.instance")
	if ids != nil {
		q = q.Where("id IN ?", ids)
	}
	var rows []Resource
	if err := q.Order("name,id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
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
	_, keyErr := automationCipher()
	online := runner.Capability == runnerVersion && keyErr == nil
	var templates []GitLabTemplate
	if len(operationScopes(who(c), "playbook")) > 0 && gitCommit.MatchString(s.Commit) {
		for _, p := range s.Playbooks {
			if p.ID == p.Path {
				templates = append(templates, p)
			}
		}
	}
	c.JSON(200, M{"templates": templates, "hosts": hosts, "online": online, "verified": approvedInspection(s), "commit": s.Commit, "revision": s.Revision})
}
func visibleAutoTasks(u principal) *gorm.DB {
	return db.Model(&AutoTask{}).Where("uid=? AND scope IN ? AND (operation<>? OR scope IN ?)", u.ID, autoScopes(u, false), securityInspect, u.scopes("security.read"))
}
func autoHistory(c *gin.Context) {
	u := who(c)
	scopes := autoScopes(u, false)
	if len(scopes) == 0 {
		fail(c, 403)
		return
	}
	q := visibleAutoTasks(u).Omit("Output")
	if batch := c.Query("batch"); batch != "" {
		q = q.Where("batch=?", batch)
	}
	var tasks []AutoTask
	must(q.Order("id DESC").Limit(200).Find(&tasks).Error)
	c.JSON(200, M{"items": tasks})
}
func operationScopes(u principal, op string) []uint {
	switch op {
	case "shell":
		return allowedScopes(u, "automation.shell.run", "automation.output.read")
	case "playbook", "custom":
		return allowedScopes(u, "automation.custom.run", "automation.output.read")
	case securityInspect:
		return securityScopes(u, false)
	case "ping", "inspect":
		return autoScopes(u, true)
	}
	return nil
}
func autoLog(c *gin.Context) {
	u := who(c)
	batch := c.Param("batch")
	var tasks []AutoTask
	must(db.Select("scope,operation").Where("batch=? AND uid=?", batch, u.ID).Find(&tasks).Error)
	if len(tasks) == 0 || !covers(operationScopes(u, tasks[0].Operation), tasks) || !covers(allowedScopes(u, "automation.output.read"), tasks) {
		fail(c, 403)
		return
	}
	var b AutoBatch
	if db.Select("log").Where("batch=? AND uid=?", batch, u.ID).Take(&b).Error != nil {
		fail(c, 404)
		return
	}
	var data []byte
	if len(b.Log) > 0 {
		var e error
		data, e = openAuto(b.Log, "log/"+batch)
		if e != nil {
			fail(c, 409)
			return
		}
	}
	c.JSON(200, M{"log": string(data)})
}
func autoSubmit(c *gin.Context) { submitAutomation(c, false, false) }
func submitAutomation(c *gin.Context, security, scheduled bool) {
	var r AutoInput
	if c.ShouldBindJSON(&r) != nil || uuid.Validate(r.Request) != nil || len(r.Request) != 36 || strings.ToLower(r.Request) != r.Request || len(r.Hosts) == 0 || len(r.Hosts) > 50 || r.Forks < 0 || r.Forks > 20 {
		fail(c, 400)
		return
	}
	if r.Forks == 0 {
		r.Forks = 5
	}
	u := who(c)
	scopes := operationScopes(u, r.Operation)
	if r.Daily != "" {
		if r.Operation != "inspect" || !dailyTime.MatchString(r.Daily) {
			fail(c, 400)
			return
		}
		scopes = allowedScopes(u, "automation.schedule", "automation.playbook.run")
	}
	operation := r.Operation
	if security {
		if operation != "inspect" || scheduled != (r.Daily != "") {
			fail(c, 400)
			return
		}
		operation = securityInspect
		scopes = scanScopes(u, scheduled, r.Baseline)
	}
	var content batchInput
	if r.Operation != "playbook" && (len(r.Params) > 0 || r.Template != "") || r.Operation != "shell" && r.Script != "" {
		fail(c, 400)
		return
	}
	switch r.Operation {
	case "shell":
		content.Script = strings.ReplaceAll(r.Script, "\r\n", "\n")
		if msg := validateScript(content.Script); msg != "" {
			c.JSON(400, M{"error": msg})
			return
		}
	case "playbook":
		if r.Template == "" || len(encoded(r.Params)) > 65536 {
			fail(c, 400)
			return
		}
		content.Params = r.Params
	case "inspect":
		if r.Disk < 1 || r.Disk > 100 || r.Memory < 1 || r.Memory > 100 {
			fail(c, 400)
			return
		}
	case "ping":
	default:
		fail(c, 400)
		return
	}
	key, err := automationCipher()
	if err != nil || len(scopes) == 0 {
		fail(c, 403)
		return
	}
	batch := uuid.NewString()
	conflict := errors.New("stale submission")
	err = db.Transaction(func(tx *gorm.DB) error {
		if !matchesSnapshot(tx, r.Hosts, scopes) {
			return conflict
		}
		if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", r.Request).Error; e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&AutoTask{}).Where("uid=? AND request=?", u.ID, r.Request).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return conflict
		}
		var s GitLabSource
		var title string
		if r.Operation == "inspect" || r.Operation == "playbook" {
			if e := tx.Where("id=1 AND revision=?", r.Revision).Take(&s).Error; e != nil {
				return e
			}
			if r.Operation == "inspect" {
				if !approvedInspection(s) {
					return conflict
				}
			} else {
				for _, p := range s.Playbooks {
					if p.ID == r.Template && p.ID == p.Path && safeProjectPath(p.Path) {
						content.Path = p.Path
						title = p.Title
					}
				}
				if content.Path == "" || !gitCommit.MatchString(s.Commit) {
					return conflict
				}
				if e := tx.Select("id").Where("id=1 AND revision=?", s.Revision).Take(&AutoProject{}).Error; e != nil {
					return e
				}
			}
		}
		tasks := make([]AutoTask, 0, len(r.Hosts))
		for _, h := range r.Hosts {
			tasks = append(tasks, AutoTask{UID: u.ID, Batch: batch, Request: r.Request, Target: h, Baseline: security && r.Baseline, Operation: operation, Title: title, Disk: r.Disk, Memory: r.Memory, Forks: r.Forks, Revision: s.Revision, Commit: s.Commit, State: "queued"})
		}
		if r.Daily != "" {
			return saveSchedule(tx, u, r, s, tasks)
		}
		payload := []byte(encoded(content))
		b := AutoBatch{Batch: batch, UID: u.ID, Payload: key.Seal(nil, nil, payload, []byte("input/"+batch))}
		if e := tx.Create(&b).Error; e != nil {
			return e
		}
		if e := tx.Create(&tasks).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("automation.%s batch=%s hosts=%d forks=%d commit=%s path=%s sha256=%s", operation, batch, len(tasks), r.Forks, s.Commit, content.Path, digest(string(payload)))}).Error
	})
	if errors.Is(err, conflict) || errors.Is(err, errScheduleConflict) || errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 409)
		return
	}
	must(err)
	if r.Daily != "" {
		c.JSON(202, M{"scheduled": true})
		return
	}
	c.JSON(202, M{"batch": batch})
}
