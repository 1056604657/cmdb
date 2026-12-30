package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/1056604657/cmdb/backend/collector"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Plan struct {
	Scope    uint       `json:"scope" gorm:"primaryKey;autoIncrement:false"`
	Minutes  int        `json:"minutes"`
	Next     *time.Time `json:"next"`
	Owner    string     `json:"owner"`
	Revision uint       `json:"revision"`
}

func plans(c *gin.Context) {
	var rows []Plan
	must(db.Where("scope IN ?", who(c).scopes("coverage.read")).Find(&rows).Error)
	c.JSON(200, M{"items": rows})
}

func syncRequest(c *gin.Context) {
	u := who(c)
	schedule := c.Request.Method == http.MethodPut
	action := "cloud.sync.run"
	if schedule {
		action = "cloud.sync.schedule"
	}
	var s Scope
	if db.Where("id=? AND id IN ?", c.Param("id"), u.scopes(action)).Take(&s).Error != nil || s.Demo && os.Getenv("CMDB_DEMO") != "1" {
		fail(c, 404)
		return
	}
	var in struct {
		Minutes  *int
		Revision *uint
	}
	if schedule && (c.ShouldBindJSON(&in) != nil || in.Minutes == nil || in.Revision == nil || (*in.Minutes != 0 && (*in.Minutes < 5 || *in.Minutes > 10080))) {
		fail(c, 400)
		return
	}
	var plan Plan
	var run Run
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := lockScope(tx, s.ID); e != nil {
			return e
		}
		now := time.Now().UTC()
		if !schedule {
			if e := expire(tx, s.ID, now); e != nil {
				return e
			}
			run = Run{Scope: s.ID, Actor: u.Name, Trigger: "manual", Started: now, Status: "queued", Progress: queuedProgress()}
			return tx.Create(&run).Error
		}
		if e := tx.Where("scope=?", s.ID).Find(&plan).Error; e != nil {
			return e
		}
		if plan.Revision != *in.Revision {
			return errors.New("revision conflict")
		}
		plan = Plan{Scope: s.ID, Owner: u.Name, Minutes: *in.Minutes, Revision: plan.Revision + 1}
		if plan.Minutes > 0 {
			plan.Next = after(now, plan.Minutes)
		}
		if e := tx.Save(&plan).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: "schedule scope=" + txt(s.ID) + " minutes=" + txt(plan.Minutes)}).Error
	})
	if err != nil {
		fail(c, 409)
		return
	}
	if schedule {
		c.JSON(200, plan)
	} else {
		log.Printf("collection batch=%d scope=%d status=queued", run.ID, run.Scope)
		c.JSON(202, M{"batch": run.ID, "status": run.Status})
	}
}
func lockScope(tx *gorm.DB, id uint) error {
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&Scope{}, id).Error
}

var chinaTime = time.FixedZone("Asia/Shanghai", 8*3600)

func after(now time.Time, minutes int) *time.Time {
	t := now.Add(time.Duration(minutes) * time.Minute)
	if minutes == 1440 {
		d := now.In(chinaTime)
		t = time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, chinaTime)
	}
	return &t
}
func expire(tx *gorm.DB, id uint, now time.Time) error {
	return tx.Model(&Run{}).Where("scope=? AND status IN ('running','queued') AND heartbeat IS NULL AND started<?", id, now.Add(-4*time.Hour)).Updates(M{"status": "expired", "finished": now}).Error
}

// Lock only while claiming. Network calls run outside the transaction.
func claim(db *gorm.DB, s Scope, now time.Time) (Run, error) {
	return claimMode(db, s, now, false)
}
func claimMode(db *gorm.DB, s Scope, now time.Time, managed bool) (Run, error) {
	var run Run
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockScope(tx, s.ID); err != nil {
			return err
		}
		if !s.Demo {
			var n int64
			if err := tx.Model(&CloudCredential{}).Where("provider=? AND account=?", s.Provider, s.Account).Count(&n).Error; err != nil {
				return err
			}
			if managed != (n > 0) {
				return nil
			}
		}
		if err := expire(tx, s.ID, now); err != nil {
			return err
		}
		if err := tx.Where("scope=? AND status IN ('queued','running')", s.ID).Find(&run).Error; err != nil {
			return err
		}
		if run.Status == "running" {
			run = Run{}
			return nil
		}
		var plan Plan
		if err := tx.Where("scope=? AND next<=?", s.ID, now).Find(&plan).Error; err != nil {
			return err
		}
		if run.ID == 0 && plan.Scope == 0 {
			return nil
		}
		action := "cloud.sync.run"
		if run.ID == 0 {
			action = "cloud.sync.schedule"
			run = Run{Scope: s.ID, Actor: plan.Owner, Trigger: "scheduled"}
		}
		var policy Policy
		var user User
		if e := tx.First(&policy).Error; e != nil {
			return e
		}
		if e := tx.Where("name=? AND NOT disabled", run.Actor).Find(&user).Error; e != nil {
			return e
		}
		allowed := user.ID != 0 && slices.Contains(effective(user.Name, policy)[s.ID], action)
		if plan.Scope != 0 && run.Trigger == "scheduled" {
			plan.Next = after(now, plan.Minutes)
			if !allowed {
				plan.Next = nil
				plan.Minutes = 0
				plan.Revision++
			}
			if e := tx.Save(&plan).Error; e != nil {
				return e
			}
		}
		run.Started = now
		run.Status = "running"
		if allowed {
			run.Heartbeat = &now
		}
		if !allowed {
			run.Status = "cancelled"
			run.Error = "执行权限已失效"
			if run.Progress == nil {
				run.Progress = &CollectionProgress{}
			}
			run.Progress.stage("授权已失效，任务取消")
			run.Finished = &now
		}
		return tx.Save(&run).Error
	})
	if err == nil && run.Status == "cancelled" {
		cleanRuns(db)
	}
	return run, err
}
func poll(scopes []Scope, fetch func(Scope) collector.Fetch) {
	log.Print("worker ready: polling collection queue every 5s")
	go recoverRuns()
	for {
		for _, s := range scopes {
			run, err := claim(db, s, time.Now().UTC())
			if err == nil && run.Status == "running" {
				_, err = execute(db, s, fetch(s), run)
			}
			if err != nil {
				log.Printf("collection error scope=%d batch=%d", s.ID, run.ID)
			}
		}
		time.Sleep(5 * time.Second)
	}
}
