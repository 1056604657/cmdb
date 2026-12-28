package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// Run against disposable schemas only. Two publishers overlap 50 sessions.
func TestMixedPublication(t *testing.T) {
	if os.Getenv("CMDB_SCALE_TEST") != "1" {
		t.Skip("set CMDB_SCALE_TEST=1")
	}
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
	server := httptest.NewServer(routes())
	defer server.Close()
	var scopes []Scope
	must(db.Order("id").Find(&scopes).Error)
	replay := func(s Scope, phase string) {
		start := time.Now()
		items, c, e := collector.Collect(s.Provider, collector.Replay(s.Provider))
		must(e)
		var host *collector.Asset
		for _, a := range items {
			if a.Kind == "compute.instance" && a.ID() == "i-demo-01" {
				host = a
			}
		}
		var group, subnet string
		for key, v := range items {
			if v.Kind == "policy.group" && (group == "" || key < group) {
				group = key
			}
			if v.Kind == "net.subnet" && (subnet == "" || key < subnet) {
				subnet = key
			}
		}
		for i := 7; i <= 300; i++ {
			var a collector.Asset
			must(json.Unmarshal([]byte(encoded(host)), &a))
			a.Fields["native_id"] = fmt.Sprintf("extra-%03d", i)
			a.Fields["name"] = fmt.Sprintf("host-%03d", i)
			a.Fields["private_ip"] = fmt.Sprintf("10.55.%d.%d", i/250, i%250+1)
			a.Fields["tags"] = M{"round": phase}
			if os.Getenv("CMDB_DENSE_TEST") == "1" {
				nic := &collector.Asset{Kind: "net.eni", Product: "ENI", Fields: M{"native_id": fmt.Sprintf("nic-%03d", i), "private_ip": a.Fields["private_ip"]}, Links: []collector.Link{{Relation: "挂载主机", Target: a.Key()}, {Relation: "绑定安全组", Target: group}, {Relation: "所属子网", Target: subnet}}}
				items[nic.Key()] = nic
				a.Links = []collector.Link{{Relation: "挂载网卡", Target: nic.Key()}, {Relation: "所属子网", Target: subnet}}
			}
			items[a.Key()] = &a
		}
		now := time.Now()
		run := Run{Started: start, Finished: &now, Status: "complete", Scope: s.ID, Counts: c}
		must(db.Create(&run).Error)
		must(db.Transaction(func(tx *gorm.DB) error { return publish(tx, run, items, nil) }))
		t.Log("publish", phase, s.Provider, len(items), time.Since(start))
	}
	for _, s := range scopes {
		replay(s, "a")
	}
	var u User
	must(db.First(&u).Error)
	var ids []Resource
	must(db.Select("id,scope").Where("native like 'extra-%'").Order("native,scope").Limit(50).Find(&ids).Error)
	if len(ids) != 50 {
		t.Fatal(len(ids))
	}
	tokens := make([]string, 50)
	for i := range tokens {
		tokens[i] = uuid.NewString()
		must(db.Create(&Session{ID: digest(tokens[i]), UID: u.ID, Expires: time.Now().Add(time.Hour)}).Error)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	timings := map[string][]int64{}
	begin := make(chan struct{})
	for _, s := range scopes {
		wg.Add(1)
		go func() { defer wg.Done(); <-begin; replay(s, "b") }()
	}
	for i, a := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-begin
			for j := 0; j < 10; j++ {
				method, path, body := "GET", "resources/"+a.ID, ""
				kind := []string{"list", "detail", "relation", "events", "write"}[(i+j)%5]
				switch kind {
				case "list":
					path = "resources?scope=" + txt(a.Scope) + "&kind=compute.instance"
				case "relation":
					path += "/relations"
				case "events":
					path = "scopes/" + txt(a.Scope) + "/history?mode=events"
				case "write":
					method = "PUT"
					path += "/assignment"
					body = encoded(M{"service": "gate", "version": j / 5})
				}
				start := time.Now()
				r, _ := http.NewRequest(method, server.URL+"/api/v1/"+path, bytes.NewBufferString(body))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Authorization", "Bearer "+tokens[i])
				resp, e := http.DefaultClient.Do(r)
				must(e)
				var result M
				err := json.NewDecoder(resp.Body).Decode(&result)
				resp.Body.Close()
				if resp.StatusCode != 200 || err != nil {
					t.Errorf("%s %d %v", path, resp.StatusCode, err)
				}
				if kind == "detail" && result["id"] != a.ID {
					t.Error("wrong detail")
				}
				mu.Lock()
				timings[kind] = append(timings[kind], time.Since(start).Milliseconds())
				mu.Unlock()
			}
		}()
	}
	close(begin)
	wg.Wait()
	for k, x := range timings {
		sort.Slice(x, func(i, j int) bool { return x[i] < x[j] })
		t.Log("p95", k, len(x), x[94])
	}
	var n int64
	must(db.Model(&Assignment{}).Where("version=2").Count(&n).Error)
	if n != 50 {
		t.Fatalf("only %d completed assignments", n)
	}
}
