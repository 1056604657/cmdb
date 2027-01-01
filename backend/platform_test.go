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
	urlpkg "net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPolicy(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	p := Policy{Roles: map[string][]string{"viewer": {"asset.read"}, "all": actions}, Groups: map[string][]string{"ops": {"a"}}, Grants: []Grant{
		{User: "a", Role: "all", Scope: 1}, {User: "a", Role: "viewer", Scope: 1, Deny: true}, {Group: "ops", Scope: 2, Role: "viewer"}, {User: "a", Scope: 2, Role: "all", Expires: &past}}}
	a := effective("a", p)
	if len(a) != 1 || !slices.Equal(a[2], []string{"asset.read"}) {
		t.Fatal(a)
	}
}
func TestPlatform(t *testing.T) {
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
	call := func(method, path, token string, data any, status int) M {
		b, _ := json.Marshal(data)
		r, _ := http.NewRequest(method, server.URL+"/api/v1/"+path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Error(err)
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s HTTP %d expected %d", path, resp.StatusCode, status)
		}
		var out M
		if status != 204 {
			json.NewDecoder(resp.Body).Decode(&out)
		}
		return out
	}
	login := func(name string) string {
		return txt(call("POST", "auth/login", "", M{"name": name, "password": pw}, 200)["token"])
	}
	admin := login("ops")
	t.Run("automation", func(t *testing.T) { testAutomation(t, call, admin) })
	t.Run("per account collection retention", testRunRetention)
	t.Run("credential evidence", testAccessEvidence)
	t.Run("live progress and interrupted worker recovery", func(t *testing.T) {
		scope := Scope{ID: 1, Region: "bj", Provider: "baidu"}
		run := Run{Scope: 1, Status: "running", Started: time.Now()}
		must(db.Create(&run).Error)
		defer db.Delete(&run)
		reporter := startReport(db, scope, run)
		reporter.Request("云服务器", "blist", 1)
		// A slow first page must show activity before any product completes.
		time.Sleep(1300 * time.Millisecond)
		waiting := call("GET", fmt.Sprintf("runs?batch=%d", run.ID), admin, nil, 200)["items"].([]any)[0].(M)["progress"].(M)
		if waiting["awaiting"] != true || waiting["verified_by"] != nil || !strings.Contains(encoded(waiting["recent"]), "请求 #1") {
			reporter.finish()
			t.Fatal(waiting)
		}
		reporter.Page(8)
		reporter.Product("BCC", collector.Result{Label: "云服务器", Status: "ok", Count: 8})
		reporter.Request("云盘", "bdisk", 2)
		time.Sleep(2300 * time.Millisecond)
		reporter.finish()
		data := call("GET", fmt.Sprintf("runs?batch=%d", run.ID), admin, nil, 200)["items"].([]any)[0].(M)
		p := data["progress"].(M)
		if p["product"] != "云盘" || p["page"] != 2.0 || p["records"] != 8.0 || data["results"].(M)["BCC"] == nil || data["heartbeat"] == nil || p["verified_by"] != "云服务器" || p["awaiting"] != true || !strings.Contains(encoded(p["recent"]), "请求 #2") || !strings.Contains(encoded(p["recent"]), "响应 #1") {
			t.Fatal(data)
		}
		expireInterrupted(db)
		var found Run
		must(db.First(&found, run.ID).Error)
		if found.Status != "running" {
			t.Fatal(found.Status)
		}
		must(db.Model(&run).Update("heartbeat", time.Now().Add(-6*time.Minute)).Error)
		expireInterrupted(db)
		snapshot, results := reporter.snapshot()
		reporter.write(db, run.ID, snapshot, results)
		found = Run{}
		must(db.First(&found, run.ID).Error)
		if found.Status != "expired" || found.Finished == nil || found.Progress.Product != "云盘" {
			t.Fatal(found)
		}
	})
	t.Run("shared proxy login limits", func(t *testing.T) {
		for i := range 50 {
			call("POST", "auth/login", "", M{"name": fmt.Sprintf("missing-%d", i)}, 401)
		}
		for range 29 {
			call("POST", "auth/login", "", M{"name": "missing-0"}, 401)
		}
		call("POST", "auth/login", "", M{"name": "missing-0"}, 429)
		call("POST", "auth/login", "", M{"name": "missing-1"}, 401)
	})
	var staleTag Resource
	must(db.Where("scope=1 AND kind='compute.instance' AND native='i-demo-01'").Take(&staleTag).Error)
	must(db.Exec("update resources set sources=jsonb_set(sources,'{tags,retained}','true') where id=?", staleTag.ID).Error)
	options := call("GET", "resources?options=1&scope=1", admin, nil, 200)
	if strings.Contains(encoded(options), "service=api-gateway") || !strings.Contains(encoded(options), "BCC") {
		t.Fatal("options", options)
	}
	tagsResult := call("GET", "resources?scope=1&tag=service%3Dapi-gateway", admin, nil, 200)
	if len(tagsResult["items"].([]any)) != 0 {
		t.Error("retained tag matched")
	}
	must(db.Model(&staleTag).Update("sources", gorm.Expr("sources #- '{tags,retained}'")).Error)

	historyAPI := func(route string) M { return call("GET", "scopes/1/history?"+route, admin, nil, 200) }
	if len(historyAPI("mode=events")["items"].([]any)) == 0 {
		t.Fatal("no events")
	}
	historyAPI("mode=archive")
	assets := historyAPI("mode=assets")["items"].([]any)
	if len(assets) == 0 || assets[0].(M)["resource"] == nil {
		t.Fatal("asset contract")
	}
	historyAPI("mode=batches&at=2099-01-01T00:00:00Z")
	historyAPI("mode=events&field=port")
	historyAPI("mode=quality")
	historyAPI("mode=batches")
	historyAPI("mode=export")
	var initial Resource
	must(db.Where("scope=1 and kind='compute.instance'").Take(&initial).Error)
	snap := "mode=snapshot&id=" + initial.ID + "&batch=" + txt(initial.Batch)
	if historyAPI(snap)["links"] == nil {
		t.Fatal("no historical edges")
	}
	call("GET", "scopes/2/history?"+snap, admin, nil, 404)

	// This export only ever reads the newly initialized, isolated test schema.
	if path := os.Getenv("CMDB_MOCK_OUT"); path != "" {
		get := func(route string) M { return call("GET", route, admin, nil, 200) }
		me := get("me/permissions")
		me["admin"] = true
		me["name"] = "ops"
		var rows []any
		for page := 1; ; page++ {
			batch := get(fmt.Sprintf("resources?limit=100&page=%d", page))["items"].([]any)
			rows = append(rows, batch...)
			if len(batch) < 100 {
				break
			}
		}
		iam := get("iam")
		iam["users"] = append(iam["users"].([]any), M{"ID": 2, "Name": "viewer", "Admin": false, "Disabled": false})
		policy := iam["policy"].(M)
		policy["Groups"] = M{"研发组": []string{"viewer"}}
		policy["Grants"] = append(policy["Grants"].([]any), Grant{Group: "研发组", Role: "观察者", Scope: 1})
		snap := M{"iam": iam, "me/permissions": me, "runs": get("runs"), "rows": rows}
		for _, mode := range []string{"mode=events", "mode=assets", "mode=archive", "mode=quality", "mode=batches", "mode=export", "mode=snapshot&id=" + initial.ID + "&batch=" + txt(initial.Batch)} {
			snap["scopes/1/history?"+mode] = historyAPI(mode)
		}
		for _, id := range []string{"1", "2"} {
			path := "scopes/" + id + "/atlas"
			snap[path] = get(path)
		}
		for _, x := range rows {
			root := "resources/" + txt(x.(M)["id"])
			for _, suffix := range []string{"", "/relations", "/changes", "/impact", "/assignment"} {
				snap[root+suffix] = get(root + suffix)
				if suffix == "" {
					obj := snap[root].(M)
					totals, _ := obj["path_counts"].(M)
					for title, n := range totals {
						for offset := pathSize; offset < int(n.(float64)); offset += pathSize {
							path := root + "/paths?title=" + urlpkg.QueryEscape(title) + "&offset=" + txt(offset) + "&batch=" + txt(obj["batch"])
							snap[path] = get(path)
						}
					}
				}
			}
		}
		data, e := json.Marshal(snap)
		must(e)
		must(os.WriteFile(path, data, 0600))
	}
	call("GET", "resources", "", nil, 401)
	call("POST", "iam/users", admin, M{"Name": "limited", "Password": pw}, 204)
	token := login("limited")
	call("GET", "scopes/1/history?"+snap, token, nil, 404)

	call("GET", "iam", token, nil, 403)
	call("PUT", "iam/policy", token, M{}, 403)
	call("POST", "iam/users", token, M{}, 403)
	call("GET", "iam/audit", token, nil, 403)
	call("GET", "resources?account=demo-bce", admin, nil, 400)
	var p Policy
	must(db.First(&p).Error)
	p.Grants = append(p.Grants, Grant{User: "limited", Role: "观察者", Scope: 1})
	call("PUT", "iam/policy", admin, p, 204)
	call("PUT", "iam/policy", admin, p, 409)
	for path, want := range map[string]int{
		"provider=baidu&account=demo-bce":         1,
		"provider=volcengine&account=demo-volc":   0,
		"provider=baidu&account=demo-bce&scope=2": 0,
		"provider=volcengine&account=demo-bce":    0,
	} {
		result := call("GET", "resources?q=i-demo-01&kind=compute.instance&"+path, token, nil, 200)
		if len(result["items"].([]any)) != want {
			t.Fatal("account filter", path)
		}
	}
	var hosts []Resource
	must(db.Where("kind='compute.instance' and native=?", "i-demo-01").Order("scope").Find(&hosts).Error)
	if len(hosts) != 2 {
		t.Fatal("identity")
	}
	own, other := "resources/"+hosts[0].ID, "resources/"+hosts[1].ID
	for _, h := range hosts {
		if h.PathCounts["伸缩成员"] != 1 {
			t.Fatal("wrong scaling membership", h.Native, h.PathCounts)
		}
		var group Resource
		must(db.Where("scope=? AND kind='compute.scaling'", h.Scope).Take(&group).Error)
		if group.PathCounts["伸缩接入"] != 1 || group.PathCounts["伸缩成员"] != 1 {
			t.Fatal(group.PathCounts)
		}
		var mongo Resource
		must(db.Where("scope=? AND kind='data.mongodb'", h.Scope).Take(&mongo).Error)
		if mongo.PathCounts["实例与节点"] != 1 || mongo.PathCounts["网络归属"] != 1 {
			t.Fatal(mongo.PathCounts)
		}
		counts := map[string]int{}
		for _, path := range h.Paths {
			counts[path.Title]++
			if path.Title == "负载转发" {
				if path.Steps[0].Kind != "net.eip" || path.Steps[len(path.Steps)-1].ID != h.ID {
					t.Fatal(path)
				}
				for _, s := range path.Steps {
					if s.Name == "r-2" || s.Kind == "lb.ip_member" {
						t.Fatal("misdirected", path)
					}
				}
			}
		}
		if counts["SNAT 候选"] != 1 || counts["主机配置"] < 1 || counts["后端健康"] < 1 || counts["DNAT 候选"] != 1 || counts["负载转发"] != map[string]int{"BCC": 1, "ECS": 2}[h.Product] || counts["容器归属"] != 1 || counts["安全策略"] != 2 || counts["网络归属"] != 2 || counts["存储依赖"] != 1 {
			t.Fatal(counts)
		}
	}
	call("GET", "resources?tag=broken", token, nil, 400)
	tagged := call("GET", "resources?tag=service%3Dapi-gateway", token, nil, 200)["items"].([]any)
	if len(tagged) != 1 || tagged[0].(M)["id"] != hosts[0].ID || tagged[0].(M)["paths"] != nil {
		t.Fatal("tag scope")
	}
	full := call("GET", own, token, nil, 200)
	fields := call("GET", own+"?view=fields", token, nil, 200)
	if encoded(fields["fields"]) != encoded(full["fields"]) || encoded(fields["field_meta"]) != encoded(full["field_meta"]) {
		t.Fatal("field preview altered resource fields or metadata")
	}
	for _, key := range []string{"paths", "profiles", "path_counts", "summary", "unresolved", "graph_pending", "sources"} {
		if fields[key] != nil {
			t.Fatal("field preview returned unexpected data", key)
		}
	}
	overview := call("GET", own+"?view=overview", token, nil, 200)
	deferred := call("GET", own+"/relations?include_path_profiles=1", token, nil, 200)
	if _, ok := deferred["network_gaps"]; ok {
		t.Fatal("network product coverage requires coverage.read")
	}
	if overview["profiles"] != nil || encoded(overview["paths"]) != encoded(full["paths"]) || deferred["batch"] != overview["batch"] {
		t.Fatal("deferred profiles changed the overview or batch")
	}
	for id, v := range full["profiles"].(M) {
		if encoded(deferred["profiles"].(M)[id]) != encoded(v) {
			t.Fatal("missing deferred path profile", id)
		}
		n := v.(M)
		if id != n["id"] || n["fields"] == nil || n["sources"] != nil {
			t.Fatal("profile metadata")
		}
	}
	if call("GET", own, token, nil, 200)["sources"] != nil {
		t.Fatal("source leak")
	}
	if call("GET", own, token, nil, 200)["field_meta"].(M)["memory"].(M)["unit"] != "GB" {
		t.Fatal("unit hidden with source")
	}
	for _, session := range []string{admin, token} {
		found := false
		for _, raw := range call("GET", own+"/relations", session, nil, 200)["items"].([]any) {
			row := raw.(M)
			if session == token && (row["api"] != nil || row["field_path"] != nil) {
				t.Fatal("relation source leak")
			}
			if row["relation"] == "挂载主机" && row["kind"] == "storage.disk" {
				found = true
				if row["basis"] != "两端一致" || session == admin && (row["api"] != "bvolume" || row["field_path"] == nil) {
					t.Fatal(row)
				}
			}
		}
		if !found {
			t.Fatal("missing attachment")
		}
	}
	for _, raw := range historyAPI(snap)["links"].([]any) {
		if raw.(M)["basis"] == nil {
			t.Fatal("missing historical evidence")
		}
	}
	for _, scope := range []string{"1", "2"} {
		board := call("GET", "scopes/"+scope+"/atlas", admin, nil, 200)
		found := map[string]bool{}
		for _, raw := range board["nodes"].([]any) {
			node := raw.(M)
			paths, _ := node["flows"].([]any)
			for _, value := range paths {
				title := txt(value.(M)["title"])
				if flowAnchors[title] != node["kind"] {
					t.Fatal("wrong anchor", title)
				}
				found[title] = true
			}
			if node["name"] == map[string]string{"1": "bj-api-gateway-01", "2": "cn-api-gateway-01"}[scope] {
				paths := call("GET", "resources/"+txt(node["id"]), admin, nil, 200)["paths"].([]any)
				for _, raw := range paths {
					path := raw.(M)
					if path["title"] == "网关防护候选" {
						for _, st := range path["steps"].([]any) {
							if st.(M)["kind"] == "policy.firewall" {
								found["host-firewall"] = true
							}
						}
					}
				}
			}
		}
		for _, key := range []string{"负载转发", "边界防护", "SNAT 候选", "DNAT 候选", "host-firewall"} {
			if !found[key] {
				t.Fatal(scope, key, found)
			}
		}
	}
	// Simulate an upgrade with a v0.10 path cache until the next publication.
	must(db.Exec("UPDATE resources SET path_counts=NULL WHERE id=?", hosts[0].ID).Error)
	legacy := call("GET", own, token, nil, 200)
	if legacy["graph_pending"] != true || legacy["paths"] != nil || legacy["summary"] != nil {
		t.Fatal("legacy paths visible")
	}
	must(db.Model(&hosts[0]).Select("PathCounts").Updates(&hosts[0]).Error)
	if call("GET", own, token, nil, 200)["graph_pending"] != nil {
		t.Fatal("current paths hidden")
	}
	var empty []Resource
	must(db.Where("native=?", "disk-7").Find(&empty).Error)
	if len(empty) != 2 {
		t.Fatal("missing unattached disks")
	}
	for _, r := range empty {
		if x, ok := call("GET", "resources/"+r.ID+"/relations", admin, nil, 200)["items"].([]any); !ok || len(x) > 0 {
			t.Fatal("empty relations must be []")
		}
	}
	call("POST", "scopes/1/sync", token, nil, 404)
	call("PUT", "scopes/1/schedule", token, M{"minutes": 30, "revision": 0}, 404)
	call("GET", other, token, nil, 404)
	call("GET", "scopes/2/atlas", token, nil, 404)
	if call("GET", "scopes/1/atlas", token, nil, 200)["coverage"] != nil {
		t.Fatal("coverage leak")
	}
	if len(call("GET", "scopes/1/atlas", admin, nil, 200)["coverage"].(M)["operations"].([]any)) != 80 {
		t.Fatal("coverage missing")
	}
	assignment := own + "/assignment"
	change := M{"service": "test-app", "team": "qa", "version": 0}
	call("PUT", assignment, token, change, 404)
	call("PUT", assignment, admin, change, 200)
	call("PUT", assignment, admin, change, 409)
	if len(call("GET", "resources?q=test-app", admin, nil, 200)["items"].([]any)) != 1 {
		t.Fatal("ownership search")
	}
	call("GET", other+"/relations", token, nil, 404)
	call("GET", other+"/impact", token, nil, 404)
	impactData := call("GET", own+"/impact", token, nil, 200)
	if impactData["hosts"].([]any)[0].(M)["service"] != "test-app" {
		t.Fatal("manual ownership not reflected in impact")
	}
	deps := impactData["items"].([]any)
	seen := map[string]bool{}
	snapshot := false
	for _, v := range deps {
		d := v.(M)
		steps := d["steps"].([]any)
		first := steps[0].(M)
		id := txt(first["id"])
		if seen[id] || id == hosts[0].ID || steps[len(steps)-1].(M)["id"] != hosts[0].ID || int(d["depth"].(float64)) != len(steps)-1 {
			t.Fatal(d)
		}
		seen[id] = true
		if first["kind"] == "net.nat" || first["kind"] == "net.dnat" {
			t.Fatal("candidate counted as dependency")
		}
		if first["kind"] == "storage.snapshot" && len(steps) == 3 {
			snapshot = true
		}
	}
	if !snapshot {
		t.Fatal("missing disk to snapshot dependency")
	}
	if len(call("GET", "resources?q="+hosts[0].ID, token, nil, 200)["items"].([]any)) != 1 {
		t.Fatal("uuid search")
	}
	call("POST", "scopes/1/replay", token, nil, 404)
	call("POST", "scopes/2/replay", admin, nil, 200)
	p.Version++
	p.Grants = p.Grants[:len(p.Grants)-1]
	call("PUT", "iam/policy", admin, p, 204)
	call("GET", own, token, nil, 404)
	call("POST", "auth/logout", token, nil, 204)
	call("GET", "resources", token, nil, 401)
	var s Scope
	must(db.First(&s).Error)
	_, err := syncScope(db, s, func(string, M) (M, error) { return nil, fmt.Errorf("failed") }, "test")
	if err == nil {
		t.Fatal("accepted incomplete")
	}
	call("GET", own, admin, nil, 200)
	_, err = syncScope(db, s, collector.Replay("baidu"), "test")
	must(err)
	var n int64
	must(db.Model(&Resource{}).Count(&n).Error)
	if call("GET", assignment, admin, nil, 200)["team"] != "qa" {
		t.Fatal("lost ownership")
	}
	if n != 200 {
		t.Fatal(n)
	}
	// Even repeated detail failures must not archive prior inventory.
	var saved Resource
	must(db.Where("scope=1 AND kind='data.database'").Take(&saved).Error)
	live := s
	live.Demo = false
	replay := collector.Replay("baidu")
	for i := 0; i < 2; i++ {
		partial, err := syncScope(db, live, func(op string, args M) (M, error) {
			if op == "brdsdetail" {
				return nil, fmt.Errorf("private error")
			}
			return replay(op, args)
		}, "test")
		if partial.displayStatus() != "partial" || partial.Results["rds"].Status != "failed" || partial.Results["object"].Status != "ok" {
			t.Fatal(partial.Results)
		}
		must(err)
	}
	verifyAtlas := func(status string, failed bool) {
		atlas := call("GET", "scopes/1/atlas", admin, nil, 200)
		coverage := atlas["coverage"].(M)
		failures := coverage["published_failures"].([]any)
		if coverage["status"] != status || failed && (len(failures) != 2 || failures[0] != "RDS 数据库" || failures[1] != "百度 RDS 参数") || !failed && len(failures) != 0 {
			t.Fatal(coverage["status"], failures)
		}
		for _, raw := range atlas["nodes"].([]any) {
			node := raw.(M)
			if node["id"] == saved.ID {
				if node["paused"] != failed || failed && txt(node["observed_batch"]) != txt(saved.Batch) || !failed && node["observed_batch"] != atlas["batch"] {
					t.Fatal("incorrect last observation")
				}
				return
			}
		}
		t.Fatal("missing retained database")
	}
	verifyAtlas("partial", true)
	if _, err := syncScope(db, live, func(string, M) (M, error) { return nil, fmt.Errorf("failed") }, "test"); err == nil {
		t.Fatal("accepted failed run")
	}
	verifyAtlas("failed", true)
	var paused Resource
	must(db.Where("id=?", saved.ID).Take(&paused).Error)
	if !paused.Paused || paused.Missing != 0 || len(paused.Paths) != 0 {
		t.Fatal("failed product lost or stale graph")
	}
	_, err = syncScope(db, s, collector.Replay("baidu"), "test")
	must(err)
	verifyAtlas("complete", false)
	var resumed Resource
	must(db.Where("id=?", saved.ID).Take(&resumed).Error)
	if resumed.Paused || resumed.PathCounts["连接端点"] == 0 {
		t.Fatal("resume failed")
	}
	schedule := "scopes/1/schedule"
	call("PUT", schedule, admin, M{"minutes": 1, "revision": 0}, 400)
	call("PUT", schedule, admin, M{"minutes": 5, "revision": 0}, 200)
	call("PUT", schedule, admin, M{"minutes": 5, "revision": 0}, 409)
	if len(call("GET", "schedules", admin, nil, 200)["items"].([]any)) != 1 {
		t.Fatal("plan")
	}
	now := time.Now()
	inactive, e := claim(db, s, now)
	must(e)
	if inactive.ID != 0 {
		t.Fatal("early claim")
	}
	call("POST", "scopes/1/sync", admin, nil, 202)
	call("POST", "scopes/1/sync", admin, nil, 409)
	manual, e := claim(db, s, now.Add(6*time.Minute))
	must(e)
	if manual.Trigger != "manual" || manual.Status != "running" {
		t.Fatal(manual)
	}
	_, e = execute(db, s, collector.Replay(s.Provider), manual)
	must(e)
	due := now.Add(6 * time.Minute)
	scheduled, e := claim(db, s, due)
	must(e)
	if scheduled.Trigger != "scheduled" || scheduled.Status != "running" {
		t.Fatal(scheduled)
	}
	duplicate, e := claim(db, s, due)
	must(e)
	if duplicate.ID != 0 {
		t.Fatal("duplicate")
	}
	sample := collector.Replay(s.Provider)
	_, e = execute(db, s, func(op string, args M) (M, error) {
		if op == "bcdninfo" {
			return nil, fmt.Errorf("private")
		}
		return sample(op, args)
	}, scheduled)
	must(e)
	day := due.In(chinaTime).Format("2006-01-02")
	for _, path := range []string{"runs?day=" + day, "runs?batch=" + txt(scheduled.ID)} {
		list := call("GET", path, admin, nil, 200)["items"].([]any)
		if len(list) != 1 {
			t.Fatal(path, len(list))
		}
		row := list[0].(M)
		if row["status"] != "partial" || row["results"].(M)["cdn"].(M)["status"] != "failed" {
			t.Fatal(path, row["status"])
		}
	}
	call("GET", "runs?day=invalid", admin, nil, 400)
	if midnight := after(time.Date(2026, 12, 31, 15, 59, 59, 0, time.UTC), 1440); midnight.In(chinaTime).Format("2006-01-02 15:04") != "2027-01-01 00:00" {
		t.Fatal(midnight)
	}
	call("PUT", schedule, admin, M{"minutes": 0, "revision": 1}, 200)
	stopped, e := claim(db, s, due.Add(time.Hour))
	must(e)
	if stopped.ID != 0 {
		t.Fatal("paused")
	}
	must(db.Create(&Run{Scope: s.ID, Actor: "limited", Status: "queued", Trigger: "manual", Started: time.Now()}).Error)
	revoked, e := claim(db, s, time.Now())
	must(e)
	if revoked.Status != "cancelled" {
		t.Fatal("revoked user executed queued work")
	}
	if os.Getenv("CMDB_SCALE_TEST") == "1" {
		must(db.Exec(`INSERT INTO resources (id,scope,key,kind,native,name,product,missing,batch,fields)
			SELECT 'load-'||i, 1+i%2,'load-'||i,'compute.instance','load-'||i,'load-'||i,
				CASE WHEN i%2=0 THEN 'BCC' ELSE 'ECS' END,0,1,
				jsonb_build_object('native_id','load-'||i,'tags',jsonb_build_object('service','load-test'))
			FROM generate_series(1,10000) i`).Error)
		seen := map[string]bool{}
		for cursor := ""; ; {
			page := call("GET", "scopes/1/atlas?after="+cursor, admin, nil, 200)
			rows := page["nodes"].([]any)
			if len(rows) > 500 {
				t.Fatal("oversize atlas page")
			}
			for _, row := range rows {
				id := row.(M)["id"].(string)
				if seen[id] || id <= cursor {
					t.Fatal("invalid atlas cursor")
				}
				seen[id] = true
			}
			cursor, _ = page["after"].(string)
			if cursor == "" {
				break
			}
		}
		for i := 1; i <= 10000; i++ {
			if seen[fmt.Sprintf("load-%d", i)] != (i%2 == 0) {
				t.Fatal("missing or out-of-scope atlas entry")
			}
		}
	}
	tokens := make([]string, 50)
	for i := range tokens {
		u := User{Name: fmt.Sprintf("reader%d", i)}
		must(db.Create(&u).Error)
		tokens[i] = uuid.NewString()
		must(db.Create(&Session{digest(tokens[i]), u.ID, time.Now().Add(time.Hour)}).Error)
		p.Grants = append(p.Grants, Grant{User: u.Name, Role: "观察者", Scope: uint(i%2 + 1)})
	}
	p.Version++
	call("PUT", "iam/policy", admin, p, 204)
	times := make([][]int64, 4)
	for j := 0; j < 12; j++ {
		start := make(chan struct{})
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i, tok := range tokens {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a, b := own, other
				if i%2 == 1 {
					a, b = b, a
				}
				k := (j + i) % 4
				status := 200
				if k == 3 {
					status = 404
				}
				path := []string{"resources?kind=compute.instance&q=i-demo-01", a, a + "/relations", b}[k]
				<-start
				now := time.Now()
				data := call("GET", path, tok, nil, status)
				elapsed := time.Since(now).Milliseconds()
				if k == 0 || k == 2 {
					rows := data["items"].([]any)
					if k == 0 && len(rows) != 1 || len(rows) == 0 {
						t.Error("wrong count")
					}
					for _, row := range rows {
						if row.(M)["scope"] != float64(i%2+1) {
							t.Error("scope leak")
						}
					}
				}
				mu.Lock()
				times[k] = append(times[k], elapsed)
				mu.Unlock()
			}()
		}
		close(start)
		wg.Wait()
	}
	for k, v := range times {
		slices.Sort(v)
		t.Log([]string{"list", "detail", "relations", "outside"}[k], len(v), "p95 ms", v[142])
	}

	// Use a group published by the collector, including its real second page.
	var current Resource
	must(db.Where("scope=1 AND kind=? AND name=?", "policy.group", "web-access").Take(&current).Error)
	pagePath := "resources/" + current.ID + "/paths?title=安全策略&offset="
	pageURL := pagePath + "12&batch=" + txt(current.Batch)
	call("GET", pageURL, tokens[1], nil, 404)
	call("GET", pagePath+"12&batch=0", tokens[0], nil, 409)
	call("GET", pagePath+"11&batch="+txt(current.Batch), tokens[0], nil, 400)
	page := call("GET", pageURL, tokens[0], nil, 200)
	if page["total"] != float64(16) || len(page["items"].([]any)) != 4 || len(page["profiles"].(M)) == 0 {
		t.Fatal("path pagination")
	}
	// Removing relation.read must also block impact without revoking asset.read.
	must(db.First(&p).Error)
	p.Roles["观察者"] = []string{"asset.read", "asset.history.read"}
	call("PUT", "iam/policy", admin, p, 204)
	restricted := call("GET", "scopes/1/history?"+snap, tokens[0], nil, 200)
	a := restricted["asset"].(M)
	if restricted["links"] != nil || restricted["nodes"] != nil || a["paths"] != nil || a["sources"] != nil {
		t.Fatal("history grant leak")
	}
	call("GET", "scopes/1/history?mode=export", tokens[0], nil, 404)
	must(db.First(&p).Error)
	p.Roles["观察者"] = []string{"asset.read"}
	call("PUT", "iam/policy", admin, p, 204)
	call("GET", own, tokens[0], nil, 200)
	call("GET", "scopes/1/history?"+snap, tokens[0], nil, 404)
	call("GET", "scopes/1/atlas", tokens[0], nil, 404)
	call("GET", own+"/impact", tokens[0], nil, 404)
	call("GET", pageURL, tokens[0], nil, 404)
	call("GET", own+"/relations?include_path_profiles=1", tokens[0], nil, 404)
	denied := call("GET", own+"?view=overview", tokens[0], nil, 200)
	if denied["profiles"] != nil || denied["path_counts"] != nil || denied["paths"] != nil {
		t.Fatal("graph leak")
	}
	// Add a cycle plus more dependents than the bounded result can hold.
	var rootAsset Resource
	must(db.Where("id=?", hosts[0].ID).First(&rootAsset).Error)
	var additions []Resource
	var refs []Edge
	for i := 0; i <= impactLimit; i++ {
		id := uuid.NewString()
		additions = append(additions, Resource{ID: id, Scope: rootAsset.Scope, Batch: rootAsset.Batch, Name: id, Key: id, Kind: "net.eni"})
		refs = append(refs, Edge{rootAsset.Scope, id, rootAsset.ID, "挂载主机"})
	}
	refs = append(refs, Edge{rootAsset.Scope, rootAsset.ID, additions[0].ID, "关联"})
	must(db.Create(&additions).Error)
	must(db.Create(&refs).Error)
	limited := call("GET", own+"/impact", admin, nil, 200)
	if limited["truncated"] != true || len(limited["items"].([]any)) != impactLimit {
		t.Fatal("impact limit")
	}

	region := Scope{Provider: "baidu", Account: "demo-bce", Region: "gz", Name: "业务中台"}
	must(db.Create(&region).Error)
	must(db.Create(&Resource{ID: uuid.NewString(), Scope: region.ID, Native: "i-demo-01", Kind: "compute.instance", Key: "sample"}).Error)
	must(db.First(&p).Error)
	p.Grants = append(p.Grants, Grant{User: "ops", Role: "运维", Scope: region.ID})
	call("PUT", "iam/policy", admin, p, 204)
	for session, want := range map[string]int{admin: 2, tokens[0]: 1} {
		result := call("GET", "resources?provider=baidu&account=demo-bce&q=i-demo-01&kind=compute.instance", session, nil, 200)
		scopes := map[float64]bool{}
		for _, c := range result["counts"].([]any) {
			scopes[c.(M)["scope_id"].(float64)] = true
		}
		if len(result["items"].([]any)) != want || len(scopes) != want {
			t.Fatal("cross-region account permissions", want, len(result["items"].([]any)), result["counts"])
		}
	}

	must(bindAccount(db, region, "example-a", false))
	same := region
	same.Region = "bj"
	must(bindAccount(db, same, "example-a", false))
	otherAccount := region
	otherAccount.Account = "other"
	if bindAccount(db, otherAccount, "example-a", false) == nil || bindAccount(db, same, "example-b", false) == nil {
		t.Fatal("credential binding not unique")
	}
	must(bindAccount(db, same, "example-b", true))
	if checkAccount(db, region, digest("example-a")) == nil {
		t.Fatal("old access id still accepted")
	}
	must(bindAccount(db, otherAccount, "example-c", false))
	if bindAccount(db, otherAccount, "example-b", true) == nil {
		t.Fatal("rotation used another account's key")
	}
	must(checkAccount(db, otherAccount, digest("example-c")))
	t.Run("gitlab", func(t *testing.T) {
		t.Setenv("CMDB_CREDENTIAL_KEY", strings.Repeat("ab", 32))
		const base = "iam/gitlab"
		const token = "mock-read-only-secret"
		data := M{"url": "https://git.internal:8443/", "project": "ops/cmdb-ansible.git", "branch": "main", "token": token}
		call("POST", base+"/save", admin, data, 403)
		t.Setenv("CMDB_DEMO", "0")
		call("GET", base, tokens[0], nil, 403)
		for _, action := range []string{"save", "test", "sync", "remove"} {
			call("POST", base+"/"+action, tokens[0], data, 403)
		}
		if v := call("POST", base+"/save", admin, data, 200); v["ok"] != true {
			t.Fatal(v)
		}
		call("POST", base+"/save", admin, data, 409)
		row := gitLabCurrent()
		key, e := keyCipher()
		must(e)
		decoded, e := row.token(key)
		must(e)
		if decoded != token || row.Project != "ops/cmdb-ansible" || row.URL != "https://git.internal:8443" {
			t.Fatal("invalid configuration")
		}
		view := encoded(call("GET", base, admin, nil, 200))
		if strings.Contains(view, token) || strings.Contains(view, "sealed") || bytes.Contains(row.Sealed, []byte(token)) {
			t.Fatal("exposed token")
		}
		row.URL = "https://git.changed"
		if _, e = row.token(key); e == nil {
			t.Fatal("address substitution")
		}
		data["revision"], data["token"] = "", ""
		call("POST", base+"/sync", admin, data, 409)
		data["revision"] = row.Revision
		for k, v := range (M{"url": "https://other.example", "project": "other/project"}) {
			original := data[k]
			data[k] = v
			if call("POST", base+"/save", admin, data, 200)["ok"] != false {
				t.Fatal("reused token for changed target")
			}
			data[k] = original
		}
		data["branch"] = "release/new"
		if call("POST", base+"/save", admin, data, 200)["ok"] != true {
			t.Fatal("branch edit failed")
		}
		row = gitLabCurrent()
		decoded, e = row.token(key)
		if e != nil || decoded != token {
			t.Fatal("token not preserved")
		}
		data["revision"], data["token"] = row.Revision, "mock-rotated-token"
		if call("POST", base+"/save", admin, data, 200)["ok"] != true {
			t.Fatal("rotation failed")
		}
		row = gitLabCurrent()
		decoded, e = row.token(key)
		if e != nil || decoded != data["token"] {
			t.Fatal("rotation not persisted")
		}
		data["revision"], data["url"] = row.Revision, "http://10.0.0.5:8080/gitlab"
		for _, action := range []string{"test", "save"} {
			if v := call("POST", base+"/"+action, admin, data, 200); v["ok"] != false || !strings.Contains(txt(v["message"]), "HTTP") {
				t.Fatal("HTTP must require explicit consent", v)
			}
		}
		data["allow_http"], data["token"] = true, ""
		if v := call("POST", base+"/save", admin, data, 200); v["ok"] != false || !strings.Contains(txt(v["message"]), "重新输入") {
			t.Fatal("HTTPS credential reused for HTTP", v)
		}
		data["token"] = "dummy-private-test-token"
		if v := call("POST", base+"/save", admin, data, 200); v["ok"] != true {
			t.Fatal(v)
		}
		row = gitLabCurrent()
		decoded, e = row.token(key)
		if e != nil || decoded != data["token"] || row.URL != data["url"] {
			t.Fatal("HTTP config round trip")
		}
		if v := call("POST", base+"/sync", admin, M{"revision": row.Revision}, 200); v["ok"] != false || !strings.Contains(txt(v["message"]), "HTTP") {
			t.Fatal("HTTP sync missing consent", v)
		}
		call("POST", base+"/remove", admin, M{"revision": row.Revision}, 200)
		if call("GET", base, admin, nil, 200)["source"] != nil {
			t.Fatal("binding remains")
		}
	})
	t.Run("credentials", func(t *testing.T) {
		t.Setenv("CMDB_CREDENTIAL_KEY", strings.Repeat("ab", 32))
		data := M{"provider": "baidu", "account": "test-managed", "region": "bj", "name": "Synthetic", "access": "test-access-abc", "secret": "test-secret-xyz", "products": []string{"rds", "dns", "object", "cert", "cdn", "firewall", "kafka"}}
		const save = "iam/credentials/save"
		call("POST", save, admin, data, 403)
		t.Setenv("CMDB_DEMO", "0")
		call("GET", "iam/credentials", tokens[0], nil, 403)
		call("POST", save, tokens[0], data, 403)
		call("POST", save, admin, data, 204)
		call("POST", save, admin, data, 409)
		view := encoded(call("GET", "iam/credentials", admin, nil, 200))
		var v CloudCredential
		must(db.First(&v).Error)
		for _, secret := range []string{"test-access-abc", "test-secret-xyz"} {
			if strings.Contains(view, secret) || bytes.Contains(v.Sealed, []byte(secret)) {
				t.Fatal("plaintext exposed")
			}
		}
		key, e := keyCipher()
		must(e)
		k, e := v.unlock(key)
		must(e)
		if k.Secret != data["secret"] {
			t.Fatal("round trip")
		}
		v.Account = "other"
		if _, e = v.unlock(key); e == nil {
			t.Fatal("account substitution")
		}
		data["revision"] = v.Revision
		data["access"] = "rotated-test-access"
		call("POST", save, admin, data, 204)
		v = CloudCredential{}
		must(db.First(&v).Error)
		data["revision"] = v.Revision
		var scope Scope
		must(db.Where("account=?", v.Account).First(&scope).Error)
		var pol Policy
		must(db.First(&pol).Error)
		pol.Grants = append(pol.Grants, Grant{User: "ops", Role: "运维", Scope: scope.ID})
		must(db.Save(&pol).Error)
		must(db.Create(&Run{Scope: scope.ID, Actor: "ops", Status: "queued", Trigger: "manual", Started: time.Now()}).Error)
		call("POST", "iam/credentials/remove", admin, data, 409)
		r, e := claim(db, scope, time.Now())
		must(e)
		if r.ID != 0 {
			t.Fatal("legacy worker claimed managed scope")
		}
		invoked := false
		managedPass(key, func(w collector.Worker, _ collector.RetryLog) collector.Fetch {
			invoked = w.Access == data["access"] && w.Secret == data["secret"] && w.Region == "bj"
			return collector.Replay(w.Provider)
		})
		var run Run
		must(db.Where("scope=?", scope.ID).First(&run).Error)
		if !invoked || run.Status != "complete" || run.Counts["bwaf"] == nil || run.Counts["bredis"] == nil || run.Counts["bbuckets"] == nil || run.Counts["bcfw"] == nil || run.Counts["bcdninfo"] == nil {
			t.Fatal("managed run", run.Status, run.Error)
		}
		second := Scope{Provider: "baidu", Account: scope.Account, Region: "gz", Name: "test region"}
		must(db.Create(&second).Error)
		pol.Grants = append(pol.Grants, Grant{User: "ops", Role: "运维", Scope: second.ID})
		must(db.Save(&pol).Error)
		due := time.Now().Add(-time.Minute)
		must(db.Create(&Plan{Scope: second.ID, Minutes: 60, Next: &due, Owner: "ops"}).Error)
		managedPass(key, func(w collector.Worker, _ collector.RetryLog) collector.Fetch { return collector.Replay(w.Provider) })
		run = Run{}
		must(db.Where("scope=?", second.ID).First(&run).Error)
		if run.Status != "complete" || run.Trigger != "scheduled" || run.Counts["bzones"] != nil || run.Counts["bbuckets"] != nil || run.Counts["bcfw"] != nil || run.Counts["bcdn"] != nil || run.Counts["bcert"] != nil || run.Counts["bkafka"] == nil {
			t.Fatal("second region", run.Status, run.Error)
		}
		call("POST", "iam/credentials/remove", admin, data, 409)
		must(db.Delete(&Plan{}, "scope=?", second.ID).Error)
		call("POST", "iam/credentials/remove", admin, data, 204)
		call("POST", "iam/credentials/remove", admin, data, 409)
	})
}
