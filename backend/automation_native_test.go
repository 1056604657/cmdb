package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func projectFixture(entries map[string]string) []byte {
	var buf bytes.Buffer
	gzipOut := gzip.NewWriter(&buf)
	w := tar.NewWriter(gzipOut)
	for name, text := range entries {
		must(w.WriteHeader(&tar.Header{Name: "repo-main-" + strings.Repeat("a", 40) + "/ansible/" + name, Mode: 0644, Size: int64(len(text))}))
		_, e := w.Write([]byte(text))
		must(e)
	}
	must(w.Close())
	must(gzipOut.Close())
	return buf.Bytes()
}
func TestNativeProject(t *testing.T) {
	files := map[string]string{"deploy.yml": "- hosts: all\n  roles: [web]\n", "roles/web/tasks/main.yml": "- debug: msg=abc\n", "site.yml": "- import_playbook: deploy.yml\n", "vars.yaml": "key: value"}
	raw := projectFixture(files)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/v4/projects/ops%2Fplatform/repository/archive.tar.gz" || r.URL.Query().Get("sha") != "test/main" || r.Header.Get("PRIVATE-TOKEN") != "dummy" {
			t.Error("wrong GitLab request")
		}
		w.Write(raw)
	}))
	defer srv.Close()
	source := GitLabSource{URL: srv.URL, Project: "ops/platform", Directory: "ansible", Branch: "test/main"}
	cat, data, msg := source.snapshot(context.Background(), srv.Client(), "dummy")
	if msg != "" || len(cat.Playbooks) != 2 || cat.Playbooks[0].ID != "deploy.yml" || cat.Commit != strings.Repeat("a", 40) {
		t.Fatal(cat, msg)
	}
	z, e := gzip.NewReader(bytes.NewReader(data))
	must(e)
	tr := tar.NewReader(z)
	for range files {
		h, e := tr.Next()
		must(e)
		if files[h.Name] == "" {
			t.Fatal(h.Name)
		}
	}
	files["../escape"] = "bad"
	if _, _, msg = parseProject(projectFixture(files), "ansible"); msg == "" {
		t.Fatal("unsafe archive accepted")
	}
	if validateScript("if true; then") == "" || validateScript("echo ok") != "" {
		t.Fatal("invalid script handling")
	}
}
func testChanges(t *testing.T, call func(string, string, string, any, int) M, admin string, hosts []AutoTarget, runner AutoRunner, s GitLabSource) {
	var orig Policy
	must(db.First(&orig).Error)
	defer db.Save(&orig)
	defer db.Save(&s)
	var p Policy
	must(db.First(&p).Error)
	var selected []AutoTarget
	for _, h := range hosts {
		if h.Blocked == "" {
			selected = append(selected, h)
		}
	}
	if len(selected) < 2 {
		t.Fatal("test requires two hosts")
	}
	selected = selected[:2]
	const jobs = "automation/jobs"
	r := M{"Request": uuid.NewString(), "Operation": "shell", "Script": "printf 'private script'", "Hosts": selected, "Forks": 2}
	call("POST", jobs, admin, r, 403)
	p.Roles["automation"] = append(p.Roles["automation"], "automation.schedule", "automation.output.read", "automation.shell.run", "automation.custom.run")
	must(db.Save(&p).Error)
	r["Forks"] = 21
	call("POST", jobs, admin, r, 400)
	r["Forks"] = 2
	batch := txt(call("POST", jobs, admin, r, 202)["batch"])
	defer db.Where("batch=?", batch).Delete(&AutoTask{})
	call("POST", jobs, admin, r, 409)
	first, e := claimAutoTask()
	must(e)
	var tasks []AutoTask
	must(db.Where("batch=?", batch).Order("id").Find(&tasks).Error)
	if len(tasks) != 2 || tasks[1].State != "running" || first.Forks != 2 {
		t.Fatal("not a single native batch")
	}
	req, e := prepareBatch(tasks)
	must(e)
	if req.Input.Script != r["Script"] {
		t.Fatal("wrong script")
	}
	must(db.Save(&orig).Error)
	if allowedBatch(db, tasks) {
		t.Fatal("revocation ignored")
	}
	must(db.Save(&p).Error)
	stream := newStream(batch)
	stream.append("test output", true)
	stream.append("token=secret", true)
	logs := txt(call("GET", jobs+"/"+batch+"/log", admin, nil, 200)["log"])
	if strings.Contains(logs, "secret") || !strings.Contains(logs, "test output") {
		t.Fatal("unsafe log")
	}
	finishTask(tasks[0], "failed", "failed", "host output", nil)
	finishTask(tasks[1], "success", "done", "", nil)
	if strings.Contains(encoded(call("GET", jobs, admin, nil, 200)), "private script") {
		t.Fatal("script in history")
	}
	if !strings.Contains(encoded(call("GET", "automation/alerts", admin, nil, 200)), batch) {
		t.Fatal("missing alert")
	}
	call("POST", "automation/alerts/read", admin, M{"IDs": []uint{first.ID}}, 204)
	if strings.Contains(encoded(call("GET", "automation/alerts", admin, nil, 200)), batch) {
		t.Fatal("read alert remains")
	}
	s.Playbooks = append(s.Playbooks, GitLabTemplate{ID: "demo.yml", Title: "Native", Path: "demo.yml"})
	must(db.Save(&s).Error)
	project := AutoProject{ID: 1, Revision: s.Revision, Commit: s.Commit}
	a, e := automationCipher()
	must(e)
	project.Data = a.Seal(nil, nil, []byte("repo"), project.aad())
	must(db.Create(&project).Error)
	defer db.Delete(&project)
	r = M{"Request": uuid.NewString(), "Operation": "playbook", "Hosts": selected, "Template": "../demo.yml", "Params": M{"a": []any{"b", 3}}, "Revision": s.Revision}
	call("POST", jobs, admin, r, 409)
	r["Template"] = "demo.yml"
	b2 := txt(call("POST", jobs, admin, r, 202)["batch"])
	defer db.Where("batch=?", b2).Delete(&AutoTask{})
	_, e = claimAutoTask()
	must(e)
	tasks = nil
	must(db.Where("batch=?", b2).Find(&tasks).Error)
	req, e = prepareBatch(tasks)
	must(e)
	if req.Input.Path != "demo.yml" || string(req.Archive) != "repo" || encoded(req.Input.Params) != encoded(r["Params"]) {
		t.Fatal("native payload lost")
	}
	must(db.Model(&GitLabSource{}).Where("id=1").Update("revision", "other").Error)
	if allowedBatch(db, tasks) {
		t.Fatal("stale revision accepted")
	}
	must(db.Save(&s).Error)
	for _, task := range tasks {
		finishTask(task, "success", "done", "", nil)
	}
	r = M{"Operation": "inspect", "Daily": "08:15", "Request": uuid.NewString(), "Revision": s.Revision, "Disk": 85, "Memory": 90, "Hosts": selected, "Forks": 3}
	call("POST", jobs, admin, r, 202)
	call("POST", jobs, admin, r, 409)
	var plan AutoSchedule
	must(db.First(&plan).Error)
	defer db.Delete(&plan)
	defer db.Where("schedule_id=?", plan.ID).Delete(&AutoTask{})
	must(dispatchSchedule(plan.Next))
	must(dispatchSchedule(plan.Next))
	tasks = nil
	must(db.Where("schedule_id=?", plan.ID).Find(&tasks).Error)
	if len(tasks) != 2 || tasks[0].Forks != 3 || !allowedBatch(db, tasks) {
		t.Fatal("schedule failed")
	}
	if nextDaily(time.Date(2026, 1, 1, 0, 15, 0, 0, time.UTC), "08:15").Day() != 2 {
		t.Fatal("time zone")
	}
	must(recoverAutoTasks(db))
}

func TestEntryDirectory(t *testing.T) {
	files := map[string]string{
		"catalog.yml":              "entry_dir: playbooks\nplaybooks:\n  - path: playbooks/check.yml\n    title: 巡检\n",
		"playbooks/check.yml":      "- hosts: cmdb_targets\n",
		"playbooks/new.yaml":       "- hosts: all\n",
		"playbooks/tasks/test.yml": "- hosts: all\n",
		"roles/web/tests/test.yml": "- hosts: localhost\n",
		"collections/ansible_collections/org/demo/tests/run.yml": "- hosts: localhost\n",
	}
	cat, _, msg := parseProject(projectFixture(files), "ansible")
	if msg != "" || len(cat.Playbooks) != 2 || cat.Playbooks[0].Title != "巡检" || cat.Playbooks[1].Path != "playbooks/new.yaml" {
		t.Fatal(cat, msg)
	}
	files["catalog.yml"] = "entry_dir: playbooks\nplaybooks: ["
	if _, _, msg := parseProject(projectFixture(files), "ansible"); msg == "" {
		t.Fatal("malformed scoped catalog widened discovery")
	}
	files["catalog.yml"] = "entry_dir: ../other"
	if _, _, msg = parseProject(projectFixture(files), "ansible"); msg == "" {
		t.Fatal("invalid entry directory accepted")
	}
}
