package main

import (
	"fmt"
	"github.com/google/uuid"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

func testDynamic(t *testing.T, call func(string, string, string, any, int) M, token string, scope uint) {
	var runner AutoRunner
	must(db.First(&runner).Error)
	original := runner.HostKeys
	defer func() { runner.HostKeys = original; must(db.Save(&runner).Error) }()
	runner.HostKeys = map[string]string{}
	for k, v := range original {
		runner.HostKeys[k] = v
	}
	var rows []Resource
	for i := 0; i < 501; i++ {
		id := uuid.NewString()
		ip := fmt.Sprintf("10.99.%d.%d", i/250, i%250+1)
		if i == 1 {
			ip = "10.99.0.1"
		}
		r := Resource{ID: id, Native: id, Key: id, Kind: "compute.instance", Generation: 1, Scope: scope, Name: fmt.Sprintf("dynamic-%03d", i), Paused: i == 2, Fields: M{"private_ip": ip, "state": "running", "tags": M{"team": "qa"}}}
		if i != 3 {
			runner.HostKeys[targetFromResource(r, nil).Alias] = "test"
		}
		rows = append(rows, r)
	}
	must(db.CreateInBatches(rows, 100).Error)
	defer db.Where("name LIKE 'dynamic-%'").Delete(&Resource{})
	must(db.Save(&runner).Error)
	const path = "security/plans"
	req := M{"Scope": scope, "Daily": "02:00", "TagKey": "team", "TagValue": "qa", "Request": uuid.NewString()}
	preview := call("POST", path+"/preview", token, req, 200)
	if len(preview["hosts"].([]any)) != 501 {
		t.Fatal("preview count")
	}
	req["Preview"] = preview["preview"]
	call("POST", path, token, req, 400)
	req["IncludeFuture"] = true
	req["TagValue"] = "other"
	call("POST", path, token, req, 409)
	req["TagValue"] = "qa"
	call("POST", path, token, req, 202)
	call("POST", path, token, req, 409)
	var p SecurityPlan
	must(db.Where("request=?", req["Request"]).Take(&p).Error)
	defer db.Delete(&p)
	defer db.Where("plan_id=?", p.ID).Delete(&SecurityRun{})
	defer db.Where("security_run_id>0").Delete(&AutoTask{})
	must(db.Model(&rows[500]).UpdateColumn("fields", encoded(M{"tags": M{"team": "other"}})).Error)
	must(dispatchSecurity(p.Next))
	must(dispatchSecurity(p.Next))
	var run SecurityRun
	must(db.Where("plan_id=?", p.ID).Take(&run).Error)
	var tasks []AutoTask
	must(db.Where("security_run_id=?", run.ID).Find(&tasks).Error)
	counts := map[string]int{}
	for _, task := range tasks {
		if task.State == "queued" {
			counts[task.Batch]++
		}
	}
	if len(tasks) != 500 || len(counts) != 10 || run.Batches != 10 {
		t.Fatal(len(tasks), counts, run)
	}
	for _, n := range counts {
		if n > 50 {
			t.Fatal("oversize batch")
		}
	}
	res := call("GET", path, token, nil, 200)
	stats := res["runs"].([]any)[0].(M)
	if stats["Skipped"] != float64(4) || stats["Pending"] != float64(496) {
		t.Fatal(stats)
	}
	page := call("GET", fmt.Sprintf("security/runs/%d?page=20", run.ID), token, nil, 200)
	if page["total"] != float64(500) || len(page["items"].([]any)) != 25 {
		t.Fatal(page["total"])
	}
	head, e := claimAutoTask()
	must(e)
	if !allowedBatch(db, []AutoTask{head}) {
		t.Fatal("valid scheduled task blocked")
	}
	var pair []AutoTask
	must(db.Where("batch=?", head.Batch).Order("id").Limit(2).Find(&pair).Error)
	testChunkIsolation(t, pair)
	if _, e := claimAutoTask(); e == nil {
		t.Fatal("concurrent claim")
	}
	must(db.Model(&AutoTask{}).Where("batch=?", head.Batch).UpdateColumn("updated_at", time.Now().Add(-5*time.Minute)).Error)
	must(recoverAutoTasks(db))
	must(dispatchSecurity(p.Next.Add(25 * time.Hour)))
	var n int64
	must(db.Model(&SecurityRun{}).Where("plan_id=?", p.ID).Count(&n).Error)
	if n != 2 {
		t.Fatal("duplicate or missed slot", n)
	}
	call("POST", fmt.Sprintf("%s/%d/stop", path, p.ID), token, nil, 204)
	if allowedBatch(db, []AutoTask{head}) {
		t.Fatal("stopped schedule allowed")
	}
	must(db.Model(&AutoTask{}).Where("security_run_id=? AND state IN ('queued','running')", run.ID).Count(&n).Error)
	if n != 0 {
		t.Fatal(n)
	}
	req["Daily"] = ""
	req["IncludeFuture"] = false
	req["Request"] = uuid.NewString()
	req["Preview"] = call("POST", path+"/preview", token, req, 200)["preview"]
	call("POST", path, token, req, 202)
	head, e = claimAutoTask()
	must(e)
	if !allowedBatch(db, []AutoTask{head}) {
		t.Fatal("manual task blocked")
	}
	if os.Getenv("CMDB_INVENTORY_BROWSER") == "1" {
		server := httptest.NewServer(routes())
		defer server.Close()
		var native string
		must(db.Model(&Resource{}).Where("id IN (?)", db.Model(&SecurityInventory{}).Select("resource_id").Where("total=3500")).Pluck("native", &native).Error)
		cmd := exec.Command("python3", "tests/security_live.py")
		cmd.Dir = "../frontend"
		cmd.Env = append(os.Environ(), "TEST_SECURITY_ORIGIN="+server.URL, "TEST_SECURITY_NATIVE="+native)
		if output, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(output))
		}
	}
	inventoryLoad(t, call, token, rows)
}
