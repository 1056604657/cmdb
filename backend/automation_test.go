package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

func TestApprovedFiles(t *testing.T) {
	for file, hash := range map[string]string{inspectionPath: inspectionHash, modulePath: moduleHash} {
		b, e := os.ReadFile("../automation/ansible/" + file)
		if e != nil || digest(string(b)) != hash {
			t.Fatal("inspection needs review", file, e)
		}
	}
}
func testAutomation(t *testing.T, call func(string, string, string, any, int) M, admin string) {
	t.Setenv("CMDB_DEMO", "0")
	call("GET", "automation", admin, nil, 403)
	var orig Policy
	must(db.First(&orig).Error)
	defer func() { must(db.Save(&orig).Error) }()
	var p Policy
	must(db.First(&p).Error)
	var scope Scope
	must(db.First(&scope).Error)
	must(db.Model(&scope).Update("demo", false).Error)
	defer db.Model(&scope).Update("demo", true)
	p.Roles["automation"] = []string{"asset.read", "automation.read", "automation.playbook.run"}
	p.Grants = append(p.Grants, Grant{User: "ops", Role: "automation", Scope: scope.ID})
	must(db.Save(&p).Error)
	keys := map[string]string{}
	var instances []Resource
	must(db.Where("kind=?", "compute.instance").Find(&instances).Error)
	for _, r := range instances {
		keys[targetFromResource(r, nil).Alias] = "example-host-key"
	}
	hosts, e := autoTargets(db, []uint{scope.ID}, nil, keys)
	must(e)
	if len(hosts) == 0 || hosts[0].Blocked != "" {
		t.Fatal(hosts)
	}
	host := hosts[0]
	req := M{"Hosts": []AutoTarget{host}, "Request": uuid.NewString(), "Operation": "ping", "Disk": 85, "Memory": 90}
	const route = "automation/jobs"
	call("POST", route, admin, req, 409)
	runner := AutoRunner{ID: 1, HostKeys: keys, Bundle: inspectionBundle}
	must(db.Save(&runner).Error)
	defer db.Delete(&runner)
	if call("GET", "automation", admin, nil, 200)["online"] != true {
		t.Fatal("runner heartbeat")
	}
	fake := host
	fake.IP = "10.1.1.7"
	req["Hosts"] = []AutoTarget{fake}
	call("POST", route, admin, req, 409)
	req["Hosts"] = []AutoTarget{host, host}
	call("POST", route, admin, req, 409)
	req["Hosts"] = []AutoTarget{host}
	req["Operation"] = "shell"
	call("POST", route, admin, req, 400)
	req["Operation"] = "inspect"
	call("POST", route, admin, req, 409)
	src := GitLabSource{ID: 1, Revision: uuid.NewString(), GitLabCatalog: GitLabCatalog{Commit: strings.Repeat("a", 40), Playbooks: []GitLabTemplate{{ID: "system-inspection", Path: inspectionPath, Bundle: inspectionBundle}}}}
	must(db.Create(&src).Error)
	defer db.Delete(&src)
	t.Run("approval and daily jobs", func(t *testing.T) { testChanges(t, call, admin, hosts, runner, src) })
	req["Revision"] = src.Revision
	batch := call("POST", route, admin, req, 202)["batch"]
	if batch == nil {
		t.Fatal("missing batch")
	}
	defer db.Where("batch=?", batch).Delete(&AutoTask{})
	call("POST", route, admin, req, 409)
	task, e := claimAutoTask()
	must(e)
	if !autoAllowed(task) {
		t.Fatal("authorized host blocked", task)
	}
	if _, e = claimAutoTask(); e == nil {
		t.Fatal("task claimed twice")
	}
	req["Request"] = uuid.NewString()
	second := call("POST", route, admin, req, 202)["batch"]
	defer db.Where("batch=?", second).Delete(&AutoTask{})
	if _, err := claimAutoTask(); err == nil {
		t.Fatal("same host concurrently claimed")
	}
	runner.HostKeys[host.Alias] = "different-key"
	must(db.Save(&runner).Error)
	if autoAllowed(task) {
		t.Fatal("rotated host key accepted")
	}
	runner.HostKeys[host.Alias] = host.Fingerprint
	must(db.Save(&runner).Error)
	saved := task
	task.Target.Generation++
	if autoAllowed(task) {
		t.Fatal("stale generation")
	}
	task = saved
	task.Revision = "other"
	if autoAllowed(task) {
		t.Fatal("stale template")
	}
	task = saved
	must(db.Model(&task).Where("state='running'").Select("State", "Message", "Summary").Updates(AutoTask{State: "success", Message: "ok", Summary: M{"health": "ok"}}).Error)
	if next, err := claimAutoTask(); err != nil || next.Batch != second {
		t.Fatal("next task not released", err)
	}
	if data := call("GET", route, admin, nil, 200); !strings.Contains(encoded(data), "health") {
		t.Fatal(data)
	}
	must(db.Save(&orig).Error)
	if autoAllowed(task) {
		t.Fatal("revoked task")
	}
	call("GET", route, admin, nil, 403)
}

func TestAutomationEligibility(t *testing.T) {
	r := Resource{ID: uuid.NewString(), Generation: 3, Fields: M{"private_ip": "10.12.0.4", "state": "Running", "os_name": "Ubuntu", "tags": M{"service": "api", "env": "test"}}}
	unregistered := targetFromResource(r, nil)
	if unregistered.Blocked == "" {
		t.Fatal("unregistered key")
	}
	keys := map[string]string{unregistered.Alias: "test-fingerprint"}
	host := targetFromResource(r, keys)
	if host.Blocked != "" || host.Tags != "env=test · service=api" {
		t.Fatal(host)
	}
	r.Fields["private_ip"] = []any{"10.12.0.4"}
	r.Fields["state"] = "RUNNING"
	if ecs := targetFromResource(r, keys); ecs != host {
		t.Fatal("ECS and BCC addresses should normalize identically", ecs)
	}
	for _, ip := range []any{nil, []any{}, []any{"10.0.0.4", "10.0.0.7"}, "127.0.0.1", "169.254.169.254", "203.0.113.1"} {
		r.Fields["private_ip"] = ip
		if targetFromResource(r, keys).Blocked == "" {
			t.Fatal("invalid address", ip)
		}
	}
	r.Fields["private_ip"] = host.IP
	r.Sources = map[string]M{"private_ip": {"retained": true}}
	if targetFromResource(r, keys).Blocked == "" {
		t.Fatal("stale address")
	}
	r.Sources = nil
	r.Fields["state"] = "Stopped"
	if targetFromResource(r, keys).Blocked == "" {
		t.Fatal("stopped host")
	}
	r.Fields["state"] = "RUNNING"
	r.Fields["os_name"] = "Windows Server 2022"
	if targetFromResource(r, keys).Blocked == "" {
		t.Fatal("Windows host")
	}
	r.Fields["os_name"] = "Ubuntu"
	r.Generation++
	if targetFromResource(r, keys).Blocked == "" {
		t.Fatal("old host key reused")
	}
}

func TestAutomationHostKeys(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	line := "host_example_g1 " + string(ssh.MarshalAuthorizedKey(key))
	keys := parseHostKeys([]byte("# example\n* " + string(ssh.MarshalAuthorizedKey(key)) + line))
	if len(keys) != 1 || keys["host_example_g1"].fingerprint != ssh.FingerprintSHA256(key) || keys["host_example_g1"].line != line {
		t.Fatal(keys)
	}
	if parseHostKeys([]byte(line + line))["host_example_g1"].fingerprint != "" {
		t.Fatal("duplicate key accepted")
	}
}

func TestInspectionCatalog(t *testing.T) {
	for _, variant := range []string{"approved", "modified playbook", "modified module", "revision mismatch"} {
		t.Run(variant, func(t *testing.T) {
			commit := strings.Repeat("b", 40)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/1/repository/files/")
				if path != "catalog.yml" && path != inspectionPath && path != modulePath {
					t.Errorf("unexpected path %s", path)
					http.NotFound(w, r)
					return
				}
				if path != "catalog.yml" && r.URL.Query().Get("ref") != commit {
					t.Error("unlocked dependency")
				}
				raw, err := os.ReadFile("../automation/ansible/" + path)
				if err != nil {
					t.Error(err)
					http.NotFound(w, r)
					return
				}
				if path == inspectionPath && variant == "modified playbook" || path == modulePath && variant == "modified module" {
					raw = append(raw, ' ')
				}
				id := commit
				if path == modulePath && variant == "revision mismatch" {
					id = strings.Repeat("c", 40)
				}
				json.NewEncoder(w).Encode(M{"file_path": path, "commit_id": id, "encoding": "base64", "content": base64.StdEncoding.EncodeToString(raw)})
			}))
			defer server.Close()
			s := GitLabSource{URL: server.URL, Project: "1", Branch: "main"}
			catalog, msg := s.catalog(context.Background(), server.Client(), "test")
			if (msg != "") != (variant == "revision mismatch") {
				t.Fatal(msg)
			}
			s.GitLabCatalog = catalog
			if approvedInspection(s) != (variant == "approved") {
				t.Fatalf("incorrect approval %s", variant)
			}
		})
	}
}
