package main

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"regexp"
	"time"
)

var dailyTime = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

type AutoSchedule struct {
	Baseline                      bool
	Packages                      bool `gorm:"default:false"`
	ID                            uint
	UID                           uint   `gorm:"uniqueIndex:daily_request"`
	Request                       string `gorm:"uniqueIndex:daily_request"`
	Daily, Commit, Revision, Note string
	Forks                         int
	Disk, Memory                  int
	Targets                       []AutoTarget `gorm:"serializer:json;type:jsonb"`
	Next                          time.Time    `gorm:"index"`
	Stopped                       bool
	CreatedAt                     time.Time
}

func nextDaily(now time.Time, daily string) time.Time {
	at, _ := time.ParseInLocation("2006-01-02 15:04", now.In(chinaTime).Format("2006-01-02 ")+daily, chinaTime)
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return at
}
func saveSchedule(tx *gorm.DB, u principal, r AutoInput, s GitLabSource, tasks []AutoTask) error {
	plan := AutoSchedule{Baseline: tasks[0].Baseline, Packages: tasks[0].Operation == securityInspect, UID: u.ID, Request: r.Request, Daily: r.Daily, Commit: s.Commit, Revision: s.Revision, Forks: r.Forks, Disk: r.Disk, Memory: r.Memory, Targets: targetsOf(tasks), Next: nextDaily(time.Now(), r.Daily)}
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&plan)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errScheduleConflict
	}
	return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("automation.schedule.create id=%d daily=%s hosts=%d commit=%s", plan.ID, plan.Daily, len(plan.Targets), plan.Commit)}).Error
}

var errScheduleConflict = errors.New("schedule conflict")

func visibleSchedules(tx *gorm.DB, u principal) *gorm.DB {
	return tx.Model(&AutoSchedule{}).Where(`uid=? AND (NOT stopped OR note<>'') AND NOT EXISTS (
   SELECT 1 FROM jsonb_array_elements(targets) h
   WHERE ((h->>'Scope')::bigint IN ?) IS NOT TRUE
   OR (packages AND ((h->>'Scope')::bigint IN ?) IS NOT TRUE)
 )`, u.ID, allowedScopes(u, "automation.schedule", "automation.playbook.run"), securityScopes(u, true))
}
func autoSchedules(c *gin.Context) {
	u := who(c)
	ids := allowedScopes(u, "automation.schedule", "automation.playbook.run")
	if len(ids) == 0 {
		fail(c, 403)
		return
	}
	var list []AutoSchedule
	must(visibleSchedules(db, u).Order("id DESC").Find(&list).Error)
	c.JSON(200, M{"items": list})
}
func stopSchedule(c *gin.Context) {
	u := who(c)
	id := c.Param("id")
	err := db.Transaction(func(tx *gorm.DB) error {
		result := visibleSchedules(tx, u).Where("id=?", id).Updates(M{"stopped": true, "note": ""})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if e := tx.Model(&AutoTask{}).Where("schedule_id=? AND uid=? AND state='queued'", id, u.ID).Updates(M{"state": "cancelled", "message": "定时巡检已停止"}).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: "automation.schedule.stop id=" + id}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 404)
		return
	}
	must(err)
	c.Status(204)
}

// Each due slot is advanced atomically with the new batch. A long outage
// produces one notice instead of running accumulated inspections on restart.
func dispatchSchedule(now time.Time) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var plan AutoSchedule
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("NOT stopped AND next<=?", now).Order("next,id").Take(&plan).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		owner := reloadUser(tx, plan.UID)
		scopes := allowedScopes(owner, "automation.schedule", "automation.playbook.run")
		op := "inspect"
		if plan.Packages {
			op = securityInspect
			scopes = scanScopes(owner, true, plan.Baseline)
		}
		var src GitLabSource
		if e := tx.Where("id=1").Find(&src).Error; e != nil {
			return e
		}
		state, msg := "queued", "定时巡检"
		if src.Commit != plan.Commit || !approvedInspection(src) || !matchesSnapshot(tx, plan.Targets, scopes) {
			state, msg = "failed", "授权、主机或巡检版本变化，计划已停用，请重新创建"
			plan.Stopped = true
			plan.Note = msg
		} else if now.Sub(plan.Next) > 30*time.Minute {
			state, msg = "failed", "错过执行窗口，本次已跳过"
		}
		batch, request := uuid.NewString(), uuid.NewString()
		var rows []AutoTask
		for _, h := range plan.Targets {
			rows = append(rows, AutoTask{UID: plan.UID, ScheduleID: plan.ID, Batch: batch, Request: request, Target: h, Baseline: plan.Baseline, Operation: op, Commit: src.Commit, Revision: src.Revision, Forks: max(plan.Forks, 1), Disk: plan.Disk, Memory: plan.Memory, State: state, Message: msg})
		}
		if e := tx.Create(&AutoBatch{Batch: batch, UID: plan.UID}).Error; e != nil {
			return e
		}
		if e := tx.Create(&rows).Error; e != nil {
			return e
		}
		plan.Next = nextDaily(now, plan.Daily)
		if e := tx.Save(&plan).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: fmt.Sprintf("scheduler/%d", plan.UID), Action: fmt.Sprintf("automation.schedule.dispatch id=%d batch=%s status=%s", plan.ID, batch, state)}).Error
	})
}

func alertsFor(u principal) *gorm.DB {
	return visibleAutoTasks(u).Where("NOT seen AND (state IN ('failed','unknown','rejected') OR summary->>'health'='warning')")
}
func autoAlerts(c *gin.Context) {
	u := who(c)
	var list []AutoTask
	must(alertsFor(u).Omit("Output").Order("id DESC").Limit(100).Find(&list).Error)
	c.JSON(200, M{"items": list})
}
func readAlerts(c *gin.Context) {
	var r struct{ IDs []uint }
	if c.ShouldBindJSON(&r) != nil || len(r.IDs) < 1 || len(r.IDs) > 100 {
		fail(c, 400)
		return
	}
	must(alertsFor(who(c)).Where("id IN ?", r.IDs).UpdateColumn("seen", true).Error)
	c.Status(204)
}
