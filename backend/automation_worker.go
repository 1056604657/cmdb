package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const trustFile = "/run/ssh/known_hosts"

type trustedHost struct{ fingerprint, line string }

// Allow only one exact, independently registered host key per resource generation.
// Never forward wildcards, certificate authorities or other aliases to SSH.
func parseHostKeys(data []byte) map[string]trustedHost {
	result := map[string]trustedHost{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.HasPrefix(fields[0], "host_") || !gitComponent.MatchString(fields[0]) {
			continue
		}
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(fields[1] + " " + fields[2]))
		if err != nil || key.Type() != fields[1] {
			continue
		}
		if _, exists := result[fields[0]]; exists {
			result[fields[0]] = trustedHost{}
			continue
		}
		result[fields[0]] = trustedHost{ssh.FingerprintSHA256(key), fields[0] + " " + string(ssh.MarshalAuthorizedKey(key))}
	}
	return result
}
func registeredKeys() (map[string]trustedHost, error) {
	data, err := os.ReadFile(trustFile)
	if err != nil {
		return nil, err
	}
	return parseHostKeys(data), nil
}

func runAutomation() {
	if os.Getenv("CMDB_DEMO") != "0" {
		log.Fatal("automation requires production mode")
	}
	for _, p := range []string{"/run/ssh/id", trustFile} {
		if f, e := os.Stat(p); e != nil || !f.Mode().IsRegular() || f.Size() == 0 {
			log.Fatal("missing SSH configuration ", p)
		}
	}
	for path, hash := range map[string]string{inspectionPath: inspectionHash, modulePath: moduleHash} {
		b, e := os.ReadFile("/opt/cmdb/" + path)
		if e != nil || digest(string(b)) != hash {
			log.Fatal("inspection source mismatch")
		}
	}
	for _, binary := range []string{"ssh", "ansible", "ansible-playbook"} {
		if _, e := exec.LookPath(binary); e != nil {
			log.Fatal(e)
		}
	}
	private, e := os.ReadFile("/run/ssh/id")
	if e != nil {
		log.Fatal("cannot read SSH identity")
	}
	if _, e := ssh.ParsePrivateKey(private); e != nil {
		log.Fatal("invalid or encrypted SSH identity")
	}
	first := true
	for {
		keys, e := registeredKeys()
		must(e)
		fingerprints := map[string]string{}
		for alias, key := range keys {
			if key.fingerprint != "" {
				fingerprints[alias] = key.fingerprint
			}
		}
		capability := ""
		if _, err := automationCipher(); err == nil {
			capability = runnerVersion
		}
		must(db.Save(&AutoRunner{ID: 1, HostKeys: fingerprints, Bundle: inspectionBundle, Capability: capability}).Error)
		must(recoverAutoTasks(db))
		if capability != "" {
			must(dispatchSchedule(time.Now()))
		}
		if first {
			for i := 0; i < 4; i++ {
				go autoLoop()
			}
			first = false
		}
		time.Sleep(8 * time.Second)
	}
}
func claimAutoTask() (AutoTask, error) {
	var task AutoTask
	err := db.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where(`state='queued' AND updated_at >= now()-interval '30 minutes'
 AND (operation IN ('ping','inspect') OR (operation IN ('shell','custom')
 AND NOT EXISTS (SELECT 1 FROM auto_tasks prior WHERE prior.batch=auto_tasks.batch AND prior.id<auto_tasks.id AND prior.state<>'success')))
 AND NOT EXISTS (SELECT 1 FROM auto_tasks older WHERE older.resource_id=auto_tasks.resource_id
 AND (older.state='running' OR (older.state='queued' AND older.id<auto_tasks.id)))`).Order("id").Take(&task).Error
		if err != nil {
			return err
		}
		return tx.Model(&task).Update("state", "running").Error
	})
	return task, err
}
func autoLoop() {
	for {
		task, e := claimAutoTask()
		if errors.Is(e, gorm.ErrRecordNotFound) {
			time.Sleep(2 * time.Second)
			continue
		}
		must(e)
		state, message, summary := executeAuto(task)
		must(finishAutoTask(task, state, message, summary))
		log.Printf("automation task=%d batch=%s status=%s", task.ID, task.Batch, state)
	}
}

func autoAllowed(t AutoTask) bool {
	var user User
	var p Policy
	if db.Where("id=? AND NOT disabled", t.UID).Take(&user).Error != nil || db.First(&p).Error != nil {
		return false
	}
	scopes := autoScopes(principal{User: user, Perm: effective(user.Name, p)}, true)
	if t.ScheduleID != 0 {
		var active int64
		if !slices.Contains(allowedScopes(principal{User: user, Perm: effective(user.Name, p)}, "automation.schedule"), t.Target.Scope) || db.Model(&AutoSchedule{}).Where("id=? AND uid=? AND NOT stopped", t.ScheduleID, t.UID).Count(&active).Error != nil || active != 1 {
			return false
		}
	}
	runner, e := autoRunner(db)
	if e != nil || runner.ID == 0 {
		return false
	}
	rows, e := autoTargets(db, scopes, []string{t.Target.ResourceID}, runner.HostKeys)
	if e != nil || len(rows) != 1 || rows[0] != t.Target || rows[0].Blocked != "" {
		return false
	}
	if t.Operation == "ping" {
		return true
	}
	s := gitLabCurrent()
	return t.Operation == "inspect" && approvedInspection(s) && t.Revision == s.Revision && t.Commit == s.Commit
}
func executeAuto(t AutoTask) (string, string, M) {
	var body ChangeContent
	if isChange(t.Operation) {
		var err error
		body, err = verifiedRun(db, t)
		if err != nil {
			return "failed", "授权、审批、资产或版本已变化，请重新提交", nil
		}
	} else if !autoAllowed(t) {
		return "failed", "授权、资产或模板发生变化，请重新选机", nil
	}
	dir, e := os.MkdirTemp("", "cmdb-task-")
	if e != nil {
		return "failed", "无法创建任务目录", nil
	}
	defer os.RemoveAll(dir)
	alias := t.Target.Alias
	keys, e := registeredKeys()
	key := keys[alias]
	if e != nil || key.fingerprint == "" || key.fingerprint != t.Target.Fingerprint {
		return "failed", "主机公钥登记已变化，请重新核实", nil
	}
	if os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(key.line), 0600) != nil {
		return "failed", "无法创建主机公钥文件", nil
	}
	inv := map[string]any{"cmdb_targets": M{"hosts": M{alias: M{"ansible_host": t.Target.IP, "ansible_user": "ansible", "ansible_port": 22}}}}
	file := filepath.Join(dir, "inventory.yml")
	if os.WriteFile(file, []byte(encoded(inv)), 0600) != nil {
		return "failed", "无法创建主机清单", nil
	}
	args := []string{"-i", file, "--private-key", "/run/ssh/id", "-T", "8"}
	binary := "ansible"
	if t.Operation == "ping" {
		args = append(args, "cmdb_targets", "-m", "ansible.builtin.ping")
	} else if isChange(t.Operation) {
		binary = "ansible-playbook"
		play, e := writeChangePlay(dir, body)
		if e != nil {
			return "failed", "无法创建执行文件", nil
		}
		args = append(args, play)
	} else {
		binary = "ansible-playbook"
		args = append(args, "/opt/cmdb/"+inspectionPath, "-e", encoded(M{"memory_warn_pct": t.Memory, "disk_warn_pct": t.Disk}))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	// Never pass the worker's database credentials into the execution process.
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + dir, "LANG=C.UTF-8", "ANSIBLE_HOME=" + dir + "/ansible", "ANSIBLE_HOST_KEY_CHECKING=True", "CMDB_REPORT_DIR=" + dir,
		"ANSIBLE_SSH_ARGS=-F /dev/null -o ControlMaster=no -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o GlobalKnownHostsFile=/dev/null -o UserKnownHostsFile=" + filepath.Join(dir, "known_hosts") + " -o HostKeyAlias=" + alias}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "unknown", "执行超时，结果待核实", nil
	}
	if err != nil {
		msg := "Ansible 执行失败，请检查执行环境和远端 Python"
		switch {
		case strings.Contains(string(out), "Host key verification failed"):
			msg = "主机公钥校验失败，请核实主机身份"
		case strings.Contains(string(out), "Permission denied"):
			msg = "ansible 登录失败，请检查密钥和权限"
		case strings.Contains(string(out), "UNREACHABLE"):
			msg = "SSH 不可达，请检查路由、端口及登录配置"
		default:
			if isChange(t.Operation) {
				return "unknown", "未收到执行报告，请核实远程命令状态", nil
			}
		}
		return "failed", msg, nil
	}
	if t.Operation == "ping" {
		if !strings.Contains(string(out), alias+" | SUCCESS") {
			return "failed", "未收到主机响应", nil
		}
		return "success", "SSH 登录及 Python 检查通过", nil
	}
	if isChange(t.Operation) {
		return readChangeResult(dir)
	}
	b, e := os.ReadFile(filepath.Join(dir, alias+".json"))
	var report struct {
		Schema  string
		Summary M
	}
	if e != nil || len(b) > 32768 || json.Unmarshal(b, &report) != nil || report.Schema != "cmdb.linux-inspection.v1" || report.Summary == nil {
		return "failed", "未获取有效巡检报告", nil
	}
	m := report.Summary
	return "success", fmt.Sprintf("根分区 %v%% · 内存 %v%%", m["root_used_pct"], m["memory_used_pct"]), m
}
