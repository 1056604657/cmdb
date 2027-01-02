package main

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net"
	"os"
	"slices"
	"testing"
	"time"
)

func testInventory(t *testing.T, call func(string, string, string, any, int) M, token string, h AutoTarget, src GitLabSource) {
	var p Policy
	must(db.First(&p).Error)
	roles := p.Roles["automation"]
	defer func() { p.Roles["automation"] = roles; must(db.Save(&p).Error) }()
	req := M{"Hosts": []AutoTarget{h}, "Request": uuid.NewString(), "Operation": "inspect", "Disk": 85, "Memory": 90, "Revision": src.Revision}
	const scans = "security/scans"
	const hosts = "security/hosts"
	path := hosts + "/" + h.ResourceID + "/packages"
	call("GET", hosts, token, nil, 403)
	call("POST", scans, token, req, 403)
	p.Roles["automation"] = append(roles, "security.read", "security.inspect.run")
	must(db.Save(&p).Error)
	call("GET", path, token, nil, 403)
	call("POST", "security/schedules", token, req, 400)
	const n = 3500
	packages := make([]InstalledPackage, n)
	for i := range packages {
		packages[i] = InstalledPackage{Name: fmt.Sprintf("libtest-%04d", i), Arch: "amd64", Version: "1:1.2~a-1", SourceName: "libtest", SourceVersion: "1:1.2~a-1"}
	}
	data, e := json.Marshal(M{"schema": "cmdb.linux-inspection.v2", "observed_at": "2026-01-01T00:00:00Z", "summary": M{"os_id": "ubuntu", "os_version": "24.04", "architecture": "x86_64", "kernel": "test", "package_status": "ok", "package_manager": "dpkg", "package_count": n}, "packages": packages, "kernel_owner": packages[1234]})
	must(e)
	if len(data) < 256<<10 {
		t.Fatal("fixture too small")
	}
	var snapshot uint
	for index, corrupt := range []bool{false, false, true} {
		if index == 1 {
			var shuffled inventoryReport
			must(json.Unmarshal(data, &shuffled))
			slices.Reverse(shuffled.Packages)
			data, e = json.Marshal(shuffled)
			must(e)
		}
		req["Request"] = uuid.NewString()
		batch := call("POST", scans, token, req, 202)["batch"]
		defer db.Where("batch=?", batch).Delete(&AutoTask{})
		task, e := claimAutoTask()
		must(e)
		if task.Operation != securityInspect || !allowedBatch(db, []AutoTask{task}) {
			t.Fatal("invalid task", task)
		}
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			enc := json.NewEncoder(b)
			hash := digest(string(data))
			if corrupt {
				hash = digest("wrong")
			}
			for i := 0; i < len(data); i += 96 << 10 {
				if enc.Encode(M{"Host": h.Alias, "Inventory": inventoryChunk{i, len(data), hash, data[i:min(len(data), i+(96<<10))]}}) != nil {
					return
				}
			}
			enc.Encode(M{"Host": h.Alias, "Result": taskReport{State: "success"}})
			enc.Encode(M{"Done": true})
		}()
		ready := map[string]AutoTask{h.Alias: task}
		collectEvents(a, ready, newStream(task.Batch))
		a.Close()
		must(db.First(&task, task.ID).Error)
		if len(ready) != 0 || corrupt && task.State != "failed" || !corrupt && task.State != "success" {
			t.Fatal(task.State, task.Message)
		}
		var inv SecurityInventory
		must(db.Where("resource_id=?", h.ResourceID).Take(&inv).Error)
		if snapshot == 0 {
			snapshot = inv.SnapshotID
		}
		if inv.SnapshotID != snapshot || inv.Total != n || corrupt == (task.ID == inv.TaskID) {
			t.Fatal(inv)
		}
	}
	t.Run("late report and reused address", func(t *testing.T) {
		tx := db.Begin()
		must(tx.Error)
		defer tx.Rollback()
		var report inventoryReport
		must(json.Unmarshal(data, &report))
		stale := AutoTask{ID: snapshot, Target: h}
		if publishInventory(tx, stale, &report) == nil {
			t.Fatal("accepted late report")
		}
		must(tx.Model(&Resource{}).Where("id=?", h.ResourceID).UpdateColumn("generation", h.Generation+1).Error)
		stale.ID += 1000
		if publishInventory(tx, stale, &report) == nil {
			t.Fatal("accepted previous generation")
		}
	})
	p.Roles["automation"] = append(p.Roles["automation"], "security.packages.read")
	must(db.Save(&p).Error)
	res := call("GET", hosts+"?q="+h.Native, token, nil, 200)
	if res["total"] != float64(1) {
		t.Fatal(res)
	}
	row := res["items"].([]any)[0].(map[string]any)
	if row["State"] != "failed" || row["Total"] != float64(n) {
		t.Fatal(row)
	}
	call("GET", fmt.Sprintf("%s?generation=%d", path, h.Generation+1), token, nil, 404)
	res = call("GET", fmt.Sprintf("%s?page=2&generation=%d", path, h.Generation), token, nil, 200)
	if res["total"] != float64(n) || len(res["items"].([]any)) != 25 {
		t.Fatal("pagination", res["total"])
	}
	matched := call("GET", path+"?q=libtest-1234", token, nil, 200)
	if matched["total"] != float64(1) || matched["items"].([]any)[0].(M)["kernel_image"] != true {
		t.Fatal("search")
	}

	req["Daily"] = "02:00"
	req["Request"] = uuid.NewString()
	call("POST", "security/schedules", token, req, 403)
	p.Roles["automation"] = append(p.Roles["automation"], "automation.schedule")
	must(db.Save(&p).Error)
	t.Run("retention", func(t *testing.T) { testSecurityRetention(t, h.Scope) })
	t.Run("dynamic", func(t *testing.T) { testDynamic(t, call, token, h.Scope) })
	call("POST", "security/schedules", token, req, 202)
	var plan AutoSchedule
	must(db.Where("request=?", req["Request"]).Take(&plan).Error)
	if list := call("GET", "automation/schedules", token, nil, 200)["items"]; list == nil || len(list.([]any)) == 0 {
		t.Fatal("authorized schedule missing")
	}
	defer db.Delete(&plan)
	defer db.Where("schedule_id=?", plan.ID).Delete(&AutoTask{})
	must(dispatchSchedule(plan.Next))
	var task AutoTask
	must(db.Where("schedule_id=?", plan.ID).Take(&task).Error)
	if task.Operation != securityInspect || task.State != "queued" || !allowedBatch(db, []AutoTask{task}) {
		t.Fatal("scheduled inspection", task)
	}
	p.Roles["automation"] = append(roles, "automation.schedule")
	must(db.Save(&p).Error)
	if list := call("GET", "automation/schedules", token, nil, 200)["items"]; list != nil && len(list.([]any)) != 0 {
		t.Fatal("schedule visible after revocation")
	}
	call("POST", fmt.Sprintf("automation/schedules/%d/stop", plan.ID), token, nil, 404)
	if list := call("GET", "automation/jobs?batch="+task.Batch, token, nil, 200)["items"]; list != nil && len(list.([]any)) != 0 {
		t.Fatal("history visible after revocation")
	}
	if allowedBatch(db, []AutoTask{task}) {
		t.Fatal("revoked access accepted")
	}
	must(dispatchSchedule(plan.Next.Add(24 * time.Hour)))
	must(db.First(&plan, plan.ID).Error)
	if !plan.Stopped {
		t.Fatal("schedule did not stop")
	}
}

func TestInventoryProtocol(t *testing.T) {
	var s inventoryStream
	data := []byte("inventory")
	c := inventoryChunk{0, len(data), digest(string(data)), data}
	if !s.add("host_a", c) || s.add("host_a", c) || s.add("host_b", c) || s.report("host_a") != nil {
		t.Fatal("invalid chunk accepted")
	}
	var oversize inventoryStream
	c.Size = (16 << 20) + 1
	if oversize.add("host_a", c) {
		t.Fatal("oversize accepted")
	}
	pkg := InstalledPackage{Name: "example", Arch: "x86_64", Version: "0:2.1-5.el9", Epoch: "0", Release: "5.el9", SourceRPM: "example-2.1-5.el9.src.rpm"}
	check := func(items []InstalledPackage) *inventoryReport {
		raw, e := json.Marshal(M{"schema": "cmdb.linux-inspection.v2", "observed_at": "2026-01-01T00:00:00Z", "summary": M{"os_id": "rocky", "os_version": "9.4", "architecture": "x86_64", "kernel": "test", "package_status": "ok", "package_manager": "rpm", "package_count": len(items)}, "packages": items})
		must(e)
		stream := inventoryStream{"host", digest(string(raw)), len(raw), raw}
		return stream.report("host")
	}
	if check([]InstalledPackage{pkg}) == nil || check([]InstalledPackage{pkg, pkg}) != nil {
		t.Fatal("rpm fixture")
	}
}

// Set CMDB_TEST_EVENTS to a local play.py event stream to exercise the real producer.
func TestLocalInspectionEvents(t *testing.T) {
	path := os.Getenv("CMDB_TEST_EVENTS")
	if path == "" {
		t.Skip("requires local Ansible event fixture")
	}
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	dec := json.NewDecoder(f)
	var stream inventoryStream
	for {
		var event struct {
			Host      string
			Inventory inventoryChunk
		}
		if err := dec.Decode(&event); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if !stream.add(event.Host, event.Inventory) {
			t.Fatal("invalid chunk")
		}
	}
	r := stream.report("host_test_a")
	if r == nil {
		t.Fatal("invalid report")
	}
	if len(r.Baseline) != 11 {
		t.Fatalf("baseline missing: %d", len(r.Baseline))
	}
	t.Log("verified installed packages", len(r.Packages))
}
