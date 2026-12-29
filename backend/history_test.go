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
	for _, products := range []string{"rds,redis,dns,vpn,object,cdn,cert,waf,firewall,dedicated,interconnect,kafka", "redis,dns,vpn,object,cdn,cert,waf,firewall,dedicated,interconnect,kafka", "rds,redis,dns,vpn,object,cdn,cert,waf,firewall,dedicated,interconnect,kafka", "empty", "empty", "empty", "rds,redis,dns,vpn,object,cdn,cert,waf,firewall,dedicated,interconnect,kafka"} {
		f := collector.Replay(b.Provider)
		t.Setenv("WORKER_PRODUCTS", products)
		if products == "empty" {
			t.Setenv("WORKER_PRODUCTS", "rds,redis,dns,vpn,object,cdn,cert,waf,firewall,dedicated,interconnect,kafka")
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
	checkGeneration(t)
	must(db.Exec("update releases set published=now()-interval '90 days'").Error)
	stats, err := maintainHistory(db, 30, false)
	must(err)
	if stats["expired_batches"].(int64) == 0 {
		t.Fatal(stats)
	}
	before := count(&Release{}, "true")
	applied, err := maintainHistory(db, 30, true)
	must(err)
	if count(&Release{}, "true") != before-applied["expired_batches"].(int64) || count(&Edition{}, "archived") == 0 || count(&Release{}, "baseline") != 2 {
		t.Fatal("unsafe retention")
	}

}
func checkGeneration(t *testing.T) {
	publishTest := func(edit func(map[string]*collector.Asset)) uint {
		items, c, e := collector.Collect("baidu", collector.Replay("baidu"))
		must(e)
		edit(items)
		now := time.Now()
		run := Run{Started: now, Finished: &now, Status: "complete", Scope: 1, Counts: c}
		must(db.Create(&run).Error)
		must(db.Transaction(func(tx *gorm.DB) error { return publish(tx, run, items, nil) }))
		return run.ID
	}
	var r Resource
	must(db.Where("scope=1 and native='i-demo-01'").Take(&r).Error)
	id := publishTest(func(m map[string]*collector.Asset) { m[r.Key].Fields["tags"] = M{"team": "support"} })
	var event Change
	must(db.Where("batch=? and resource=? and jsonb_exists(diff,'fields')", id, r.ID).Take(&event).Error)
	if event.Risk != "普通" {
		t.Error("metadata risk", event.Risk)
	}
	publishTest(func(m map[string]*collector.Asset) {})
	id = publishTest(func(m map[string]*collector.Asset) { delete(m[r.Key].Fields, "tags"); delete(m[r.Key].Sources, "tags") })
	var after Resource
	must(db.First(&after, "id=?", r.ID).Error)

	if after.Sources["tags"]["retained"] != true {
		t.Error("missing provenance")
	}
	id = publishTest(func(m map[string]*collector.Asset) { m[r.Key].Fields["created_at"] = "2026-03-02T08:00:00Z" })
	var replacement Resource
	must(db.Where("scope=1 and native='i-demo-01'").Take(&replacement).Error)
	if r.ID == replacement.ID || replacement.Generation != 2 {
		t.Error("generation")
	}
	var rds Resource
	must(db.Where("scope=1 and kind='data.database' and native<>'other'").Take(&rds).Error)
	var ep Resource
	must(db.Where("scope=1 and kind='data.endpoint' and product='RDS'").Take(&ep).Error)
	t.Log("RDS original time", rds.Fields["created_at"])

	var pre Resource
	must(db.First(&pre, "scope=1 and kind='data.database' and native<>'other'").Error)
	must(db.Create(&Assignment{Resource: ep.ID, Version: 1, Service: "old-system"}).Error)
	publishTest(func(m map[string]*collector.Asset) { m[rds.Key].Fields["created_at"] = "2026-06-01T08:00:00Z" })
	var post Resource
	must(db.First(&post, "scope=1 and kind='data.database' and native<>'other'").Error)
	var ep2 Resource
	must(db.Where("scope=1 and kind='data.endpoint' and product='RDS'").Take(&ep2).Error)
	t.Log("parent recreated", pre.ID != post.ID, "child retained original UUID", ep.ID == ep2.ID)
	var latest Edition
	must(db.Where("resource=? and until=0", ep2.ID).Take(&latest).Error)
	if pre.ID == post.ID || ep.ID == ep2.ID || latest.Owner.Service != "" {
		t.Error("child inherited old identity or owner")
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

func TestRiskFields(t *testing.T) {
	for _, test := range []struct {
		kind, field string
		old, next   any
		high        bool
	}{
		{"policy.group", "description", "a", "public port", false},
		{"compute.instance", "tags", M{}, M{"app": "support"}, false},
		{"net.route", "hop_id", "a", "b", true},
		{"policy.rule", "source_ip", "10.0.0.0/8", "0.0.0.0/0", true},
		{"lb.listener", "port", 443, 443, false},
		{"lb.listener", "port", 443, 8443, true},
	} {
		risk := classify(Resource{Kind: test.kind}, M{"fields": M{test.field: []any{test.old, test.next}}})
		if (risk == "高风险") != test.high {
			t.Error(test, risk)
		}
	}
}
