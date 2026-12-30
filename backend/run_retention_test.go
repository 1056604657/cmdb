package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"slices"
	"testing"
	"time"
)

// Run in the isolated platform test schema. Roll back fixture changes before
// the other API and scheduling checks.
func testRunRetention(t *testing.T) {
	tx := db.Begin()
	defer tx.Rollback()
	scopes := []Scope{{Provider: "baidu", Account: "same", Region: "bj"}, {Provider: "baidu", Account: "same", Region: "gz"}, {Provider: "volcengine", Account: "same", Region: "cn-beijing"}}
	must(tx.Create(&scopes).Error)
	add := func(i int, status string) uint {
		now := time.Now()
		r := Run{Scope: scopes[i].ID, Status: status, Started: now, Counts: map[string]M{"test": {"records": 3, "url": "private"}}, Results: collector.Report{"cdn": {Status: "failed", Label: "CDN", Reason: "private"}}}
		must(tx.Create(&r).Error)
		return r.ID
	}
	old := add(1, "complete")
	add(1, "expired")
	add(0, "complete")
	a := add(0, "failed")
	b := add(0, "complete")
	c := add(1, "running")
	add(2, "complete")
	d := add(2, "cancelled")
	e := add(2, "failed")
	f := add(2, "queued")
	for i := 0; i < 2; i++ {
		must(trimRuns(tx))
	}
	var ids []uint
	must(tx.Model(&Run{}).Where("scope IN ?", []uint{scopes[0].ID, scopes[1].ID, scopes[2].ID}).Order("id").Pluck("id", &ids).Error)
	if !slices.Equal(ids, []uint{a, b, c, d, e, f}) {
		t.Fatal(ids)
	}
	var published Run
	must(tx.Table("inventory_states").Where("scope=? AND slot='published'", scopes[1].ID).Find(&published).Error)
	if published.ID != old || published.Counts["test"]["records"] != float64(3) || published.Counts["test"]["url"] != nil || published.Results["cdn"].Reason != "" || published.Results["cdn"].Status != "failed" {
		t.Fatal(published)
	}
	var state InventoryState
	must(tx.Where("scope=? AND slot='freshness'", scopes[1].ID).Take(&state).Error)
	if state.Status != "expired" {
		t.Fatal(state)
	}
}
