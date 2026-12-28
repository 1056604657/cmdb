package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("provide isolated PostgreSQL TEST_DATABASE_URL")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	root, e := gorm.Open(postgres.Open(url), cfg)
	must(e)
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	must(root.Exec("create schema " + schema).Error)
	defer root.Exec("drop schema " + schema + " cascade")
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	db, e = gorm.Open(postgres.Open(url+sep+"search_path="+schema), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(e)
	sql, _ := db.DB()
	sql.SetMaxOpenConns(20)
	sql.SetMaxIdleConns(10)
	defer sql.Close()
	t.Setenv("CMDB_DEMO", "1")
	pw := uuid.NewString()
	t.Setenv("CMDB_BOOTSTRAP", pw)
	must(bootstrap(db))
	var b, v Scope
	must(db.First(&b, 1).Error)
	must(db.First(&v, 2).Error)
	get := func(scope uint, kind, product string) Resource {
		var r Resource
		must(db.Where("scope=? and kind=? and product=?", scope, kind, product).Take(&r).Error)
		return r
	}
	endpoint := get(2, "data.endpoint", "RDS MySQL")
	replay := collector.Replay(v.Provider)
	_, e = syncScope(db, v, func(k string, p M) (M, error) {
		x, e := replay(k, p)
		if k == "vrdsdetail" {
			x["Result"].(M)["Endpoints"].([]any)[0].(M)["Addresses"].([]any)[0].(M)["IPAddress"] = "10.20.1.99"
		}
		return x, e
	}, "test")
	must(e)
	if get(2, "data.endpoint", "RDS MySQL").ID != endpoint.ID {
		t.Fatal("endpoint UUID changed")
	}
	r := get(1, "data.database", "RDS")
	var n int64
	count := func(m any, where string, args ...any) int64 {
		must(db.Model(m).Where(where, args...).Count(&n).Error)
		return n
	}
	b.Demo = false
	for _, products := range []string{"rds,redis,dns", "redis,dns", "rds,redis,dns", "empty", "empty", "empty", "rds,redis,dns"} {
		f := collector.Replay(b.Provider)
		t.Setenv("WORKER_PRODUCTS", products)
		if products == "empty" {
			t.Setenv("WORKER_PRODUCTS", "rds,redis,dns")
			orig := f
			f = func(k string, p M) (M, error) {
				if k == "brds" {
					return M{"instances": []any{}, "isTruncated": false}, nil
				}
				return orig(k, p)
			}
		}
		run, err := syncScope(db, b, f, "test")
		must(err)
		if count(&Change{}, "batch=? and jsonb_exists(diff,'target')", run.ID) > 0 {
			t.Fatal("false link change", products)
		}
		if run.ID == 4 && count(&Edition{}, "first=?", run.ID) > 0 {
			t.Fatal("unchanged versions", n)
		}
		if get(1, "data.database", "RDS").ID != r.ID {
			t.Fatal("lost identity")
		}
	}
	must(db.Create(&Assignment{Resource: r.ID, Service: "test", Version: 1}).Error)
	t.Setenv("CMDB_MISSING_MINUTES", "0")
	// Keep a second instance to distinguish loss from an empty product inventory.
	issue := func(missing bool) uint {
		items, c, err := collector.Collect("baidu", collector.Replay("baidu"))
		must(err)
		x := &collector.Asset{Kind: r.Kind, Product: r.Product, Fields: M{"native_id": "other", "groups": []string{"a", "b"}}}
		items[x.Key()] = x
		if missing {
			delete(items, r.Key)
		}
		now := time.Now()
		run := Run{Started: now, Finished: &now, Status: "complete", Scope: 1, Counts: c}
		must(db.Create(&run).Error)
		must(db.Transaction(func(tx *gorm.DB) error { return publish(tx, run, items, nil) }))
		return run.ID
	}
	issue(false)
	issue(true)
	issue(true)
	for _, absent := range []bool{false, true} {
		probes := map[string]M{"brds": {}, "brdsdetail": {}}
		held, err := verifyMissing(db, b, func(op string, args M) (M, error) {
			if absent {
				return nil, collector.ErrResourceAbsent
			}
			return M{}, nil
		}, nil, probes)
		must(err)
		if held[r.ID] == absent {
			t.Fatal("bad deletion confirmation")
		}
	}
	issue(true)
	if count(&Edition{}, "resource=? and archived and until=0", r.ID) != 1 {
		t.Fatal("no archive")
	}
	id := issue(false)
	if count(&Resource{}, "id=? and native=?", r.ID, r.Native) != 1 || count(&Edition{}, "resource=? and first=? and owner->>'service'='test'", r.ID, id) != 1 {
		t.Fatal("restore")
	}
	if os.Getenv("CMDB_REPEAT_TEST") == "1" {
		for i := 0; i < 100; i++ {
			id := issue(false)
			if count(&Edition{}, "first=?", id) != 0 || count(&Change{}, "batch=?", id) != 0 {
				t.Fatal("noisy publication", i, n)
			}
		}
	}
	must(db.Exec("truncate editions,releases").Error)
	must(bootstrap(db))
	must(bootstrap(db))
	if count(&Release{}, "baseline") != 2 || count(&Edition{}, "resource=?", r.ID) != 1 {
		t.Fatal("baseline")
	}
}

func TestIdentityNormalization(t *testing.T) {
	if norm("groups", []string{"a", "b"}) != norm("groups", []any{"b", "a"}) {
		t.Fatal("set order")
	}
	if norm("rules", []string{"a", "b"}) == norm("rules", []any{"b", "a"}) {
		t.Fatal("ordered rules")
	}
	if recreated("2025-01-01T08:00:00+08:00", "2025-01-01T00:00:00Z") || !recreated("2026-01-01T00:00:00Z", "2025-01-01T00:00:00Z") {
		t.Fatal("creation times")
	}
}
