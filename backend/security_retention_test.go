package main

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func testSecurityRetention(t *testing.T, scope uint) {
	old := time.Now().AddDate(0, 0, -95)
	target := AutoTarget{Scope: scope, ResourceID: uuid.NewString(), Generation: 1}
	run := SecurityRun{PlanID: 9000000, Slot: old}
	must(db.Create(&run).Error)
	var rows []AutoTask
	for i, state := range []string{"failed", "unknown", "success", "success", "skipped", "failed"} {
		b := uuid.NewString()
		must(db.Create(&AutoBatch{UID: 1, Batch: b}).Error)
		defer db.Where("batch=?", b).Delete(&AutoBatch{})
		task := AutoTask{UID: 1, Target: target, Operation: securityInspect, Request: b, Batch: b, CreatedAt: old, UpdatedAt: old, State: state}
		if i < 2 {
			task.SecurityRunID = run.ID
		}
		if i == 4 {
			task.Operation = "inspect"
		}
		must(db.Create(&task).Error)
		rows = append(rows, task)
	}
	defer db.Where("resource_id=?", target.ResourceID).Delete(&AutoTask{})
	inv := SecurityInventory{ResourceID: target.ResourceID, Scope: scope, Generation: 1, TaskID: rows[3].ID, SnapshotID: rows[2].ID}
	must(db.Create(&inv).Error)
	defer db.Delete(&inv)
	for _, apply := range []bool{false, true, true} {
		var before, after int64
		must(db.Model(&AutoTask{}).Where("resource_id=?", target.ResourceID).Count(&before).Error)
		result, err := maintainSecurity(db, 90, apply)
		must(err)
		must(db.Model(&AutoTask{}).Where("resource_id=?", target.ResourceID).Count(&after).Error)
		if result["tasks"] != before-4 || (!apply && after != before) || (apply && after != 4) {
			t.Fatal(result, before, after)
		}
	}
	var n int64
	must(db.Model(&SecurityRun{}).Where("id=?", run.ID).Count(&n).Error)
	if n != 0 {
		t.Fatal("expired run still exists")
	}
	must(db.Model(&AutoBatch{}).Where("batch IN ?", []string{rows[0].Batch, rows[1].Batch}).Count(&n).Error)
	if n != 0 {
		t.Fatal("expired logs still exist")
	}
}
