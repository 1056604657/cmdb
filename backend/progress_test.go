package main

import (
	"errors"
	"github.com/1056604657/cmdb/backend/collector"
	"strings"
	"testing"
)

// Prove that verifying read access, publishing assets and completing every
// product are independent outcomes, even with a single readable resource.
func testAccessEvidence(t *testing.T) {
	tx := db.Begin()
	defer tx.Rollback()
	for _, p := range []string{"baidu", "volcengine"} {
		s := Scope{Provider: p, Account: "single-vpc", Region: "bj", Demo: true}
		must(tx.Create(&s).Error)
		replay := collector.Replay(p)
		only := func(op string) collector.Fetch {
			return func(k string, args M) (M, error) {
				if k == op {
					return replay(k, args)
				}
				return nil, errors.New("PRIVATE")
			}
		}
		run, err := syncScope(tx, s, only(p[:1]+"vpcs"), "test")
		if err != nil || run.Status != "complete" || run.Progress.VerifiedBy != "私有网络 · VPC" || run.Results["VPC"].Count != 1 || strings.Contains(encoded(run), "PRIVATE") || len(run.Progress.Recent) > 40 {
			t.Fatalf("%s: %s %s %v %v", p, run.Status, run.Progress.VerifiedBy, run.Results["VPC"], err)
		}
		var n int64
		must(tx.Model(&Resource{}).Where("scope=? AND kind='net.vpc'", s.ID).Count(&n).Error)
		if n != 1 {
			t.Fatal("readable VPC not published")
		}
		if p == "baidu" {
			// The instance list worked but none of the detail calls did. Prove access
			// without replacing inventory with an incomplete product.
			incomplete, err := syncScope(tx, s, only("blist"), "test")
			if err == nil || incomplete.displayStatus() != "unpublished" || incomplete.Progress.VerifiedBy == "" {
				t.Fatal(incomplete.Status, incomplete.Progress.VerifiedBy, err)
			}
		}
		failed, err := syncScope(tx, s, only(p[:1]+"regions"), "test")
		if err == nil || failed.Progress.VerifiedBy != "" || failed.displayStatus() != "failed" {
			t.Fatal(failed.Status, failed.Progress.VerifiedBy)
		}
	}
}
