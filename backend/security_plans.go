package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Dynamic plans are always read-only and resolve exactly one account/region.
type SecurityFilter struct {
	Baseline                bool
	Scope                   uint
	TagKey, TagValue, Daily string
}
type SecurityPlan struct {
	ID               uint
	UID              uint   `gorm:"uniqueIndex:security_request"`
	Request          string `gorm:"uniqueIndex:security_request"`
	SecurityFilter   `gorm:"embedded"`
	Commit, Revision string
	Next             time.Time `gorm:"index"`
	Stopped          bool
	Note             string
	CreatedAt        time.Time
}
type SecurityRun struct {
	ID        uint
	PlanID    uint      `gorm:"uniqueIndex:security_slot"`
	Slot      time.Time `gorm:"uniqueIndex:security_slot"`
	Note      string
	Batches   int
	CreatedAt time.Time
}

func resolveSecurity(tx *gorm.DB, f SecurityFilter) ([]AutoTarget, error) {
	runner, e := autoRunner(tx)
	if e != nil {
		return nil, e
	}
	if runner.Capability != runnerVersion {
		return nil, errScheduleConflict
	}
	rows, e := automationResources(tx, []uint{f.Scope}, nil)
	if e != nil {
		return nil, e
	}
	counts := map[string]int{}
	all := make([]AutoTarget, 0, len(rows))
	for _, r := range rows {
		h := targetFromResource(r, runner.HostKeys)
		counts[h.IP]++
		if f.TagKey != "" {
			tags, _ := r.Fields["tags"].(M)
			value, ok := tags[f.TagKey].(string)
			if !ok || value != f.TagValue || r.Sources["tags"]["retained"] == true {
				continue
			}
		}
		all = append(all, h)
	}
	for i, h := range all {
		if h.Blocked == "" && counts[h.IP] > 1 {
			all[i].Blocked = "同一范围内私网地址重复"
		}
	}
	return all, nil
}

func planSecurity(c *gin.Context, preview bool) {
	var req struct {
		SecurityFilter
		Request, Preview string
		IncludeFuture    bool
	}
	if c.ShouldBindJSON(&req) != nil || req.Scope == 0 || req.Daily != "" && !dailyTime.MatchString(req.Daily) || req.TagKey == "" && req.TagValue != "" || strings.TrimSpace(req.TagKey) != req.TagKey || len(req.TagKey) > 256 || len(req.TagValue) > 512 || strings.ContainsRune(req.TagKey+req.TagValue, 0) {
		fail(c, 400)
		return
	}

	if !preview && (req.IncludeFuture != (req.Daily != "") || uuid.Validate(req.Request) != nil || len(req.Request) != 36 || req.Request != strings.ToLower(req.Request) || req.Preview == "") {
		fail(c, 400)
		return
	}
	u := who(c)
	if !slices.Contains(scanScopes(u, req.Daily != "", req.Baseline), req.Scope) {
		fail(c, 403)
		return
	}
	var response M
	err := db.Transaction(func(tx *gorm.DB) error {
		var src GitLabSource
		if e := tx.Where("id=1").Find(&src).Error; e != nil {
			return e
		}
		if !approvedInspection(src) {
			return errScheduleConflict
		}
		hosts, e := resolveSecurity(tx, req.SecurityFilter)
		if e != nil {
			return e
		}
		hash := digest(encoded([]any{u.ID, req.SecurityFilter, src.Commit, src.Revision, hosts}))
		if preview {
			public := make([]M, 0, len(hosts))
			for _, h := range hosts {
				public = append(public, M{"Name": h.Name, "Native": h.Native, "IP": h.IP, "Blocked": h.Blocked})
			}
			response = M{"preview": hash, "commit": src.Commit, "hosts": public}
			return nil
		}
		if hash != req.Preview || len(hosts) == 0 {
			return errScheduleConflict
		}
		plan := SecurityPlan{UID: u.ID, SecurityFilter: req.SecurityFilter, Request: req.Request, Revision: src.Revision, Commit: src.Commit, Stopped: req.Daily == ""}
		now := time.Now()
		if !plan.Stopped {
			plan.Next = nextDaily(now, plan.Daily)
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&plan)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errScheduleConflict
		}
		if plan.Stopped {
			if e := queueSecurity(tx, plan, now, hosts, ""); e != nil {
				return e
			}
		}
		response = M{"id": plan.ID}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("security.plan.create id=%d scope=%d daily=%s matches=%d preview=%s", plan.ID, plan.Scope, plan.Daily, len(hosts), hash)}).Error
	})
	if errors.Is(err, errScheduleConflict) {
		fail(c, 409)
		return
	}
	must(err)
	if preview {
		c.JSON(200, response)
	} else {
		c.JSON(202, response)
	}
}

func queueSecurity(tx *gorm.DB, p SecurityPlan, slot time.Time, hosts []AutoTarget, note string) error {
	var eligible, skipped []AutoTarget
	for _, h := range hosts {
		if h.Blocked != "" {
			skipped = append(skipped, h)
		} else {
			eligible = append(eligible, h)
		}
	}
	run := SecurityRun{PlanID: p.ID, Slot: slot, Note: note, Batches: (len(eligible) + 49) / 50}
	if e := tx.Create(&run).Error; e != nil {
		return e
	}
	for _, group := range [][]AutoTarget{eligible, skipped} {
		for part := range slices.Chunk(group, 50) {
			batch := uuid.NewString()
			if e := tx.Create(&AutoBatch{Batch: batch, UID: p.UID}).Error; e != nil {
				return e
			}
			tasks := make([]AutoTask, 0, len(part))
			for _, h := range part {
				state, msg := "queued", "等待安全巡检"
				if h.Blocked != "" {
					state, msg = "skipped", h.Blocked
				}
				tasks = append(tasks, AutoTask{Baseline: p.Baseline, SecurityRunID: run.ID, UID: p.UID, Batch: batch, Request: batch, Target: h, Operation: securityInspect, Commit: p.Commit, Revision: p.Revision, Forks: 5, Disk: 85, Memory: 90, State: state, Message: msg})
			}
			if e := tx.Create(&tasks).Error; e != nil {
				return e
			}
		}
	}
	return tx.Create(&Audit{Actor: fmt.Sprintf("scheduler/%d", p.UID), Action: fmt.Sprintf("security.run id=%d plan=%d batches=%d skipped=%d note=%s", run.ID, p.ID, run.Batches, len(skipped), note)}).Error
}

func dispatchSecurity(now time.Time) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var p SecurityPlan
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("NOT stopped AND next<=?", now).Order("next,id").Take(&p).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		var src GitLabSource
		if e = tx.Where("id=1").Find(&src).Error; e != nil {
			return e
		}
		var hosts []AutoTarget
		p.Note = ""
		switch {
		case !slices.Contains(scanScopes(reloadUser(tx, p.UID), true, p.Baseline), p.Scope) || src.Commit != p.Commit || src.Revision != p.Revision || !approvedInspection(src):
			p.Stopped = true
			p.Note = "权限或巡检版本变化，已停止"
		case now.Sub(p.Next) > 30*time.Minute:
			p.Note = "错过执行窗口，本次已跳过"
		default:
			hosts, e = resolveSecurity(tx, p.SecurityFilter)
			if errors.Is(e, errScheduleConflict) {
				return nil
			}
			if e != nil {
				return e
			}
			if len(hosts) == 0 {
				p.Note = "没有匹配的主机"
			}
		}
		if e = queueSecurity(tx, p, p.Next, hosts, p.Note); e != nil {
			return e
		}
		p.Next = nextDaily(now, p.Daily)
		return tx.Save(&p).Error
	})
}

func securityPlanQuery(tx *gorm.DB, u principal) *gorm.DB {
	return tx.Model(&SecurityPlan{}).Where("uid=? AND ((daily='' AND scope IN ?) OR (daily<>'' AND scope IN ?))", u.ID, securityScopes(u, false), securityScopes(u, true))
}

func securityPlans(c *gin.Context) {
	u := who(c)
	if len(securityScopes(u, false)) == 0 {
		fail(c, 403)
		return
	}
	var plans []SecurityPlan
	must(securityPlanQuery(db, u).Where("daily<>'' AND (NOT stopped OR note<>'')").Order("id DESC").Find(&plans).Error)
	var runs []struct {
		ID, Scope                                                  uint
		Slot                                                       time.Time
		TagKey, TagValue, Daily, Note                              string
		Batches, Total, Pending, Running, Success, Skipped, Failed int
	}
	must(db.Table("(?) p", securityPlanQuery(db, u).Select("id,scope,tag_key,tag_value,daily")).Joins("JOIN security_runs r ON r.plan_id=p.id").Joins("LEFT JOIN LATERAL (SELECT count(*) total,count(*) FILTER (WHERE state='queued') pending,count(*) FILTER (WHERE state='running') running,count(*) FILTER (WHERE state='success') success,count(*) FILTER (WHERE state IN ('skipped','cancelled')) skipped,count(*) FILTER (WHERE state IN ('failed','unknown','rejected')) failed FROM auto_tasks WHERE security_run_id=r.id) stats ON true").Select("p.scope,p.tag_key,p.tag_value,p.daily,r.id,r.slot,r.note,r.batches,stats.*").Order("r.id DESC").Limit(30).Scan(&runs).Error)
	c.JSON(200, M{"plans": plans, "runs": runs})
}

func securityRunItems(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		fail(c, 400)
		return
	}
	if len(securityScopes(who(c), false)) == 0 {
		fail(c, 403)
		return
	}
	u := who(c)
	var items []struct{ Name, Native, IP, State, Message, Batch string }
	q := db.Model(&AutoTask{}).Where("security_run_id IN (?)", db.Model(&SecurityRun{}).Select("id").Where("id=? AND plan_id IN (?)", id, securityPlanQuery(db, u).Select("id"))).Select("name,native,ip,state,message,batch")
	securityPage(c, q, "id", &items)
}

func stopSecurityPlan(c *gin.Context) {
	id, e := strconv.ParseUint(c.Param("id"), 10, 63)
	if e != nil || id == 0 {
		fail(c, 400)
		return
	}
	if len(securityScopes(who(c), true)) == 0 {
		fail(c, 403)
		return
	}
	u := who(c)
	err := db.Transaction(func(tx *gorm.DB) error {
		var p SecurityPlan
		if e := securityPlanQuery(tx, u).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND daily<>'' AND (NOT stopped OR note<>'')", id).Take(&p).Error; e != nil {
			return e
		}
		if e := tx.Model(&p).Updates(M{"stopped": true, "note": ""}).Error; e != nil {
			return e
		}
		if e := tx.Model(&AutoTask{}).Where("state='queued' AND security_run_id IN (?)", tx.Model(&SecurityRun{}).Select("id").Where("plan_id=?", p.ID)).Updates(M{"state": "cancelled", "message": "计划已停止"}).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("security.plan.stop id=%d", p.ID)}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 404)
		return
	}
	must(err)
	c.Status(204)
}
