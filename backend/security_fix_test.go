package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func testReleaseSecurity(t *testing.T, call func(string, string, string, any, int) M, token string, h AutoTarget, src GitLabSource) {
	t.Setenv("CMDB_PATCH_SEED", strings.Repeat("cb", 32))
	var p Policy
	must(db.First(&p).Error)
	roles := p.Roles["automation"]
	defer func() { p.Roles["automation"] = roles; must(db.Save(&p).Error) }()
	call("GET", "security/summary", token, nil, 403)
	p.Roles["automation"] = append(roles, "security.read", "security.inspect.run", "security.packages.read", "security.fix.plan")
	must(db.Save(&p).Error)
	call("GET", "security/baselines", token, nil, 403)
	p.Roles["automation"] = append(p.Roles["automation"], "security.baseline.read")
	must(db.Save(&p).Error)
	var u User
	must(db.Where("name='ops'").Take(&u).Error)
	task := AutoTask{Target: h, Operation: securityInspect, Baseline: true, Request: uuid.NewString(), UID: u.ID, Batch: uuid.NewString(), State: "success", Commit: src.Commit, Revision: src.Revision}
	must(db.Create(&task).Error)
	defer db.Where("id=?", task.ID).Delete(&AutoTask{})
	var report inventoryReport
	report.Observed = time.Now()
	report.Summary.OS = "ubuntu"
	report.Summary.Version = "22.04"
	report.Summary.Codename = "jammy"
	report.Summary.Kernel = "test"
	report.Summary.Architecture = "x86_64"
	report.Summary.Manager = "dpkg"
	report.Summary.Count = 1
	report.Packages = []InstalledPackage{{Name: "example", Version: "1.0", Arch: "amd64", SourceName: "src", SourceVersion: "1.0"}}
	report.Baseline = map[string]string{"ACC-01": "pass", "TIME-01": "fail", "FILE-01": "private-detail"}
	must(db.Transaction(func(tx *gorm.DB) error { return publishInventory(tx, task, &report) }))
	defer db.Where("resource_id=?", h.ResourceID).Delete(&SecurityInventory{})
	defer db.Where("resource_id=?", h.ResourceID).Delete(&SecurityBaseline{})
	defer db.Where("resource_id=?", h.ResourceID).Delete(&SecurityFinding{})
	defer db.Where("snapshot_id=?", task.ID).Delete(&InstalledPackage{})
	b := bulletin{Rules: []patchRule{{Name: "example", Notice: "USN-111-1", CVEs: []string{"CVE-2099-1234"}, Channel: "Ubuntu", Severity: "High", Fixed: "1.1"}}}
	key := "ubuntu/jammy"
	must(storeBulletin(key, b))
	defer db.Where("key=?", key).Delete(&SecurityFeed{})
	noFetch := func(string) ([]byte, error) { t.Fatal("unexpected outbound request"); return nil, nil }
	must(processFeed(key, noFetch))
	stats := call("GET", "security/summary", token, nil, 200)
	if stats["Impacted"] != float64(1) {
		t.Fatal(stats)
	}
	hits := call("GET", "security/findings?q=2099-1234", token, nil, 200)
	if hits["total"] != float64(1) {
		t.Fatal(hits)
	}
	row := hits["items"].([]any)[0].(M)
	if row["Stale"] != false || row["Fixed"] != "1.1" || row["Host"] != h.Name {
		t.Fatal(row)
	}
	baseline := call("GET", "security/baselines", token, nil, 200)
	if baseline["total"] != float64(1) || strings.Contains(encoded(baseline), "private-detail") || !strings.Contains(encoded(baseline), "unknown") {
		t.Fatal(baseline)
	}
	call("GET", "security/sources", token, nil, 200)
	call("POST", "security/sources", token, M{"Key": key}, 403)
	path := "security/fixes"
	r := call("POST", path, token, M{"Findings": []any{row["ID"]}}, 202)
	id := txt(r["ID"])
	defer db.Where("id=?", id).Delete(&FixPlan{})
	read := func() FixPlan { var p FixPlan; must(db.Where("id=?", id).Take(&p).Error); return p }
	checked, changed := 0, 0
	mock := func(_ context.Context, h FixHost, input string) ([]FixChange, error) {
		if strings.Contains(input, "\"Check\"") {
			checked++
			h.Changes[0].Candidate = "1.2"
			h.Changes[0].Repo = "archive.ubuntu.com"
			h.Changes[0].SHA256 = strings.Repeat("a", 64)
		} else {
			var signed struct{ Data, Signature []byte }
			must(json.Unmarshal([]byte(input), &signed))
			if !ed25519.Verify(patchKey().Public().(ed25519.PublicKey), signed.Data, signed.Signature) {
				t.Fatal("unsigned")
			}
			changed++
		}
		return h.Changes, nil
	}
	step := func() { _, e := fixStep(mock); must(e) }
	step()
	step()
	plan := read()
	if plan.State != "ready" || checked != 1 || changed != 0 {
		t.Fatal(plan.State, plan.Message, checked, changed)
	}
	confirm := path + "/" + id + "/confirm"
	body := M{"Hash": plan.Hash, "Checked": true, "Password": os.Getenv("CMDB_BOOTSTRAP")}
	call("POST", confirm, token, body, 409)
	p.Roles["automation"] = append(p.Roles["automation"], "security.fix.confirm")
	must(db.Save(&p).Error)
	if os.Getenv("CMDB_INVENTORY_BROWSER") == "1" {
		server := httptest.NewServer(routes())
		defer server.Close()
		cmd := exec.Command("python3", "tests/security_live.py")
		cmd.Dir = "../frontend"
		cmd.Env = append(os.Environ(), "TEST_SECURITY_ORIGIN="+server.URL, "TEST_REVIEW=1")
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		if read().State != "ready" || changed != 0 {
			t.Fatal("review mutated plan")
		}
		var runner AutoRunner
		must(db.First(&runner).Error)
		must(db.Save(&runner).Error)
	}
	body["Hosts"] = []string{"extra"}
	call("POST", confirm, token, body, 400)
	delete(body, "Hosts")
	body["Hash"] = strings.Repeat("0", 64)
	call("POST", confirm, token, body, 409)
	body["Hash"] = plan.Hash
	body["Password"] = "wrong"
	call("POST", confirm, token, body, 403)
	body["Password"] = os.Getenv("CMDB_BOOTSTRAP")
	call("POST", confirm, token, body, 202)
	call("POST", confirm, token, body, 409)
	step()
	plan = read()
	if plan.State != "requested" || changed != 0 {
		t.Fatal("no execution before signature", plan.State)
	}
	p.Roles["automation"] = p.Roles["automation"][:len(p.Roles["automation"])-1]
	must(db.Save(&p).Error)
	if issueFix(db, &plan, patchKey()) == nil {
		t.Fatal("authorization revocation ignored")
	}
	p.Roles["automation"] = append(p.Roles["automation"], "security.fix.confirm")
	must(db.Save(&p).Error)
	must(issueFix(db, &plan, patchKey()))
	step()
	plan = read()
	if plan.State != "verifying" || changed != 1 {
		t.Fatal(plan.State, plan.Message, changed)
	}
	var verify AutoTask
	must(db.Take(&verify, plan.Verification).Error)
	if _, err := prepareBatch([]AutoTask{verify}); err != nil {
		t.Fatal("verification task cannot be dispatched", err)
	}
	defer db.Delete(&verify)
	defer db.Where("snapshot_id=?", verify.ID).Delete(&InstalledPackage{})
	must(db.Model(&verify).Update("state", "success").Error)
	report.Packages[0].Version = "1.2"
	report.Packages[0].SourceVersion = "1.2"
	must(db.Transaction(func(tx *gorm.DB) error { return publishInventory(tx, verify, &report) }))
	must(processFeed(key, noFetch))
	step()
	step()
	if read().State != "verified" || changed != 1 {
		t.Fatal(read().State)
	}
	if call("GET", "security/findings", token, nil, 200)["total"] != float64(0) {
		t.Fatal("old findings visible")
	}
}

func TestPinnedPatchHelper(t *testing.T) {
	data, err := os.ReadFile("../automation/patch/cmdb_patch.py")
	if err != nil || digest(string(data)) != patchHelperHash {
		t.Fatal("patch helper version mismatch", err)
	}
}
