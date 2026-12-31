package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const examplePlay = `- hosts: cmdb_targets
  gather_facts: false
  tasks:
    - name: 查看目录容量
      ansible.builtin.command:
        argv: ["/bin/df", "-h", "{{ directory }}"]
`

func exampleTemplate() GitLabTemplate {
	params := map[string][]string{"directory": {"/", "/tmp"}}
	return GitLabTemplate{ID: "disk", Title: "目录容量", Path: "playbooks/disk.yml", Group: "cmdb_targets", Program: parseCommandPlay([]byte(examplePlay), params), Parameters: params}
}
func TestRestrictedPlaybooks(t *testing.T) {
	v := exampleTemplate()
	if v.Program == nil {
		t.Fatal("valid template rejected")
	}
	for _, bad := range []string{
		"  become: true\n", "  connection: local\n", "  roles: [extra]\n", "  vars: {ansible_host: example.org}\n", "      delegate_to: localhost\n", "---\n- hosts: test\n",
	} {
		if parseCommandPlay([]byte(examplePlay+bad), v.Parameters) != nil {
			t.Fatal(bad)
		}
	}
	if parseCommandPlay([]byte(strings.ReplaceAll(examplePlay, "{{ directory }}", "{{ lookup('env','HOME') }}")), v.Parameters) != nil {
		t.Fatal("lookup accepted")
	}
	s := GitLabSource{Revision: "v1", GitLabCatalog: GitLabCatalog{Commit: strings.Repeat("c", 40), Playbooks: []GitLabTemplate{v}}}
	r := AutoInput{Operation: "custom", Revision: "v1", Template: "disk", Params: map[string]string{"directory": "/tmp"}}
	if c, msg := compileContent(r, s); msg != "" || c.Commands[0][2] != "/tmp" {
		t.Fatal(c, msg)
	}
	r.Params["directory"] = "/var"
	if _, msg := compileContent(r, s); msg == "" {
		t.Fatal("arbitrary param")
	}
}
func TestBashContent(t *testing.T) {
	for _, bad := range []string{"", "# empty", "if true; then", "echo x\x00", "echo \u202e", "echo a\r", "echo " + strings.Repeat("x", 65536)} {
		if _, msg := compileContent(AutoInput{Operation: "shell", Script: bad}, GitLabSource{}); msg == "" {
			t.Fatal("invalid bash accepted")
		}
	}
	code := "printf '%s' '{{ 2+3 }}'\r\n"
	c, msg := compileContent(AutoInput{Operation: "shell", Script: code}, GitLabSource{})
	if msg != "" || strings.Contains(c.Script, "\r") {
		t.Fatal(msg)
	}
	dir := t.TempDir()
	name, err := writeChangePlay(dir, c)
	must(err)
	data, err := os.ReadFile(name)
	must(err)
	if strings.Contains(string(data), "2+3") {
		t.Fatal("code appeared verbatim in play")
	}
	test := func(content ChangeContent, state, want string) {
		cmd := exec.Command("python3", "remote_run.py")
		cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString([]byte(encoded(content))))
		b, e := cmd.Output()
		must(e)
		must(os.WriteFile(filepath.Join(dir, "result.b64"), b, 0600))
		got, msg, summary := readChangeResult(dir)
		if got != state || summary["output"] != want {
			t.Fatal(got, msg, summary)
		}
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	test(c, "success", "{{ 2+3 }}")
	test(ChangeContent{Commands: [][]string{{"/bin/echo", "hello world"}}}, "success", "--- #1 ---\nhello world\n")
	test(ChangeContent{Script: "echo token=private;exit 3"}, "failed", "[敏感字段已隐藏]\n")
	test(ChangeContent{Script: "printf '%09000d' 0"}, "success", strings.Repeat("0", 8192))
}

func testChanges(t *testing.T, call func(string, string, string, any, int) M, admin string, hosts []AutoTarget, r AutoRunner, s GitLabSource) {
	t.Setenv("CMDB_AUTOMATION_KEY", strings.Repeat("b", 64))
	var before Policy
	must(db.First(&before).Error)
	defer db.Save(&before)
	defer db.Save(&r)
	defer db.Save(&s)
	defer db.Where("operation IN ?", []string{"shell", "custom"}).Delete(&AutoTask{})
	defer db.Where("1=1").Delete(&AutoChange{})
	defer db.Where("schedule_id>0").Delete(&AutoTask{})
	defer db.Where("1=1").Delete(&AutoSchedule{})
	pw := uuid.NewString()
	user, e := newUser("reviewer", pw)
	must(e)
	must(db.Create(&user).Error)
	defer db.Delete(&user)
	token := txt(call("POST", "auth/login", "", M{"name": user.Name, "password": pw}, 200)["token"])
	defer db.Where("uid=?", user.ID).Delete(&Session{})
	var p Policy
	must(db.First(&p).Error)
	p.Roles["automation"] = append(p.Roles["automation"], "automation.schedule", "automation.output.read", "automation.shell.run", "automation.custom.run", "automation.approve")
	p.Roles["review"] = []string{"asset.read", "automation.read", "automation.approve"}
	p.Grants = append(p.Grants, Grant{User: user.Name, Role: "review", Scope: hosts[0].Scope})
	must(db.Save(&p).Error)
	r.Capability = runnerVersion
	must(db.Save(&r).Error)
	s.Playbooks = append(s.Playbooks, exampleTemplate())
	must(db.Save(&s).Error)
	var selected []AutoTarget
	for _, h := range hosts {
		if h.Blocked == "" {
			selected = append(selected, h)
		}
	}
	if len(selected) < 2 {
		t.Fatal("expected 2 eligible fixtures")
	}
	selected = []AutoTarget{selected[1], selected[0]}
	const jobs = "automation/jobs"
	const prompt = "automation/preview"
	req := M{"Hosts": selected, "Operation": "shell", "Script": "printf 'private test'", "Request": uuid.NewString()}
	call("POST", prompt, token, req, 403)
	resp := call("POST", prompt, admin, req, 200)
	req["Hash"] = resp["hash"]
	req["Script"] = "echo changed"
	call("POST", jobs, admin, req, 409)
	req["Script"] = "printf 'private test'"
	batch := txt(call("POST", jobs, admin, req, 202)["batch"])
	path := "automation/changes/" + batch
	decide := M{"Hash": req["Hash"]}
	call("POST", jobs, admin, req, 409)
	if _, e := claimAutoTask(); e == nil {
		t.Fatal("pending executed")
	}
	if !strings.Contains(encoded(call("GET", "automation/reviews", token, nil, 200)), batch) {
		t.Fatal("missing approval")
	}
	if strings.Contains(encoded(call("GET", jobs, admin, nil, 200)), "private test") {
		t.Fatal("script in history")
	}
	call("POST", path+"/approve", admin, decide, 403)
	call("POST", path+"/approve", token, M{"Hash": strings.Repeat("0", 64)}, 409)
	call("POST", path+"/approve", token, decide, 204)
	call("POST", path+"/approve", token, decide, 409)
	call("POST", path+"/continue", admin, decide, 409)
	t1, e := claimAutoTask()
	must(e)
	if t1.Target != selected[0] {
		t.Fatal("canary order")
	}
	body, e := verifiedRun(db, t1)
	must(e)
	if body.Script != req["Script"] {
		t.Fatal("invalid decrypted body")
	}
	must(db.Model(&user).Update("disabled", true).Error)
	if _, err := verifiedRun(db, t1); err == nil {
		t.Fatal("disabled reviewer")
	}
	must(db.Model(&user).Update("disabled", false).Error)
	must(finishAutoTask(t1, "success", "ok", M{"output": "secret report"}))
	output := fmt.Sprintf("automation/output/%d", t1.ID)
	call("GET", output, token, nil, 404)
	if call("GET", output, admin, nil, 200)["output"] != "secret report" {
		t.Fatal("missing output")
	}
	if _, err := claimAutoTask(); err == nil {
		t.Fatal("continued without confirmation")
	}
	call("POST", path+"/continue", admin, decide, 204)
	t2, e := claimAutoTask()
	must(e)
	if t1.ID == t2.ID || t2.Target != selected[1] {
		t.Fatal("canary repeated")
	}
	_, e = verifiedRun(db, t2)
	must(e)
	must(finishAutoTask(t2, "failed", "test", nil))
	if !strings.Contains(encoded(call("GET", "automation/alerts", admin, nil, 200)), batch) {
		t.Fatal("alert missing")
	}
	call("POST", "automation/alerts/read", admin, M{"IDs": []uint{t2.ID}}, 204)
	if strings.Contains(encoded(call("GET", "automation/alerts", admin, nil, 200)), batch) {
		t.Fatal("alert remains")
	}

	req = M{"Hosts": selected, "Operation": "custom", "Template": "disk", "Params": M{"directory": "/tmp"}, "Revision": s.Revision}
	for _, action := range []string{"cancel", "reject", "approve"} {
		req["Request"] = uuid.NewString()
		req["Hash"] = call("POST", prompt, admin, req, 200)["hash"]
		batch = txt(call("POST", jobs, admin, req, 202)["batch"])
		actor := token
		if action == "cancel" {
			actor = admin
		}
		call("POST", "automation/changes/"+batch+"/"+action, actor, M{"Hash": req["Hash"]}, 204)
	}
	first, e := claimAutoTask()
	must(e)
	body, e = verifiedRun(db, first)
	must(e)
	if len(body.Commands) != 1 {
		t.Fatal("custom command absent")
	}
	must(finishAutoTask(first, "unknown", "interrupted", nil))
	var rows []AutoTask
	must(db.Where("batch=?", batch).Order("id").Find(&rows).Error)
	if rows[1].State != "cancelled" {
		t.Fatal("canary failure did not stop batch")
	}
	req = M{"Hosts": selected, "Operation": "inspect", "Daily": "08:15", "Request": uuid.NewString(), "Disk": 85, "Memory": 90, "Revision": s.Revision}
	call("POST", jobs, admin, req, 202)
	call("POST", jobs, admin, req, 409)
	var plan AutoSchedule
	must(db.First(&plan).Error)
	call("GET", "automation/schedules", admin, nil, 200)
	must(dispatchSchedule(plan.Next))
	must(dispatchSchedule(plan.Next))
	var count int64
	must(db.Model(&AutoTask{}).Where("schedule_id=?", plan.ID).Count(&count).Error)
	if count != 2 {
		t.Fatal("wrong schedule count", count)
	}
	a, e := claimAutoTask()
	must(e)
	if !autoAllowed(a) {
		t.Fatal("scheduled inspection blocked")
	}
	call("POST", fmt.Sprintf("automation/schedules/%d/stop", plan.ID), admin, nil, 204)
	if autoAllowed(a) {
		t.Fatal("stopped schedule")
	}
	must(recoverAutoTasks(db))
	if nextDaily(time.Date(2026, 1, 1, 0, 15, 0, 0, time.UTC), "08:15").Day() != 2 {
		t.Fatal("wrong timezone")
	}
}
