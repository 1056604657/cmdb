package main

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"slices"
)

func allowedScopes(u principal, actions ...string) []uint {
	ids := u.scopes("automation.read")
	for _, action := range actions {
		ids = slices.DeleteFunc(ids, func(id uint) bool { return !slices.Contains(u.Perm[id], action) })
	}
	return ids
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

func targetsOf(ts []AutoTask) []AutoTarget {
	targets := make([]AutoTarget, len(ts))
	for i, t := range ts {
		targets[i] = t.Target
	}
	return targets
}
func outputAAD(t AutoTask) string { return fmt.Sprintf("output/%s/%d/%d", t.Batch, t.UID, t.ID) }
func autoOutput(c *gin.Context) {
	u := who(c)
	var t AutoTask
	if db.Where("id=? AND uid=? AND scope IN ? AND has_output", c.Param("id"), u.ID, allowedScopes(u, "automation.output.read")).Take(&t).Error != nil {
		fail(c, 404)
		return
	}
	if !slices.Contains(operationScopes(u, t.Operation), t.Target.Scope) {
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
