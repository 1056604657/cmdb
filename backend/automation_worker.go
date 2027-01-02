package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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
	if _, e := automationCipher(); e != nil {
		log.Fatal("missing automation key")
	}
	go serveRunner()
	for {
		keys, e := registeredKeys()
		must(e)
		fingerprints := map[string]string{}
		for alias, key := range keys {
			if key.fingerprint != "" {
				fingerprints[alias] = key.fingerprint
			}
		}
		version := ""
		if executorConnected.Load() {
			version = runnerVersion
		}
		must(db.Save(&AutoRunner{ID: 1, HostKeys: fingerprints, Bundle: inspectionBundle, Capability: version}).Error)
		must(recoverAutoTasks(db))
		if version != "" {
			must(dispatchSchedule(time.Now()))
			must(dispatchSecurity(time.Now()))
		}
		time.Sleep(5 * time.Second)
	}
}

const bridge = "/opt/cmdb/jobs"

var executorConnected atomic.Bool

func recoverAutoTasks(tx *gorm.DB) error {
	if err := tx.Model(&AutoTask{}).Where("state='running' AND updated_at < now()-interval '3 minutes'").Updates(M{"state": "unknown", "message": "执行中断，结果待核实，未自动重试"}).Error; err != nil {
		return err
	}
	return tx.Model(&AutoTask{}).Where("state='queued' AND updated_at < now()-interval '30 minutes' AND (coalesce(security_run_id,0)=0 OR NOT EXISTS (SELECT 1 FROM auto_tasks active WHERE active.security_run_id=auto_tasks.security_run_id AND active.state='running'))").Updates(M{"state": "failed", "message": "排队超时，请重新确认目标"}).Error
}

// One batch owns the SSH control sockets at a time. Ansible itself schedules
// its forks, plays and serial groups across the complete selected inventory.
func claimAutoTask() (AutoTask, error) {
	var head AutoTask
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('cmdb/ansible/claim'))").Error; e != nil {
			return e
		}
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("state='queued' AND updated_at>=now()-interval '30 minutes' AND NOT EXISTS (SELECT 1 FROM auto_tasks WHERE state='running')").Order("id").Take(&head).Error; e != nil {
			return e
		}
		return tx.Model(&AutoTask{}).Where("batch=? AND state='queued'", head.Batch).Updates(M{"state": "running", "message": "正在连接主机"}).Error
	})
	return head, err
}

func allowedBatch(tx *gorm.DB, tasks []AutoTask) bool {
	if len(tasks) == 0 {
		return false
	}
	t := tasks[0]
	user := reloadUser(tx, t.UID)
	scopes := operationScopes(user, t.Operation)
	if t.SecurityRunID != 0 {
		var p SecurityPlan
		if t.Operation != securityInspect || t.ScheduleID != 0 || securityPlanQuery(tx, user).Where("id IN (?) AND (daily='' OR NOT stopped)", tx.Model(&SecurityRun{}).Select("plan_id").Where("id=?", t.SecurityRunID)).Take(&p).Error != nil {
			return false
		}
		candidates, e := resolveSecurity(tx, p.SecurityFilter)
		if e != nil {
			return false
		}
		live := map[string]AutoTarget{}
		for _, h := range candidates {
			live[h.ResourceID] = h
		}
		for _, row := range tasks {
			if row.SecurityRunID != t.SecurityRunID || row.Target.Blocked != "" || live[row.Target.ResourceID] != row.Target {
				return false
			}
		}
	}
	if t.ScheduleID != 0 {
		var n int64
		if (t.Operation != "inspect" && t.Operation != securityInspect) || tx.Where("packages=?", t.Operation == securityInspect).Model(&AutoSchedule{}).Where("id=? AND uid=? AND NOT stopped", t.ScheduleID, t.UID).Count(&n).Error != nil || n != 1 {
			return false
		}
		scopes = allowedScopes(user, "automation.playbook.run", "automation.schedule")
		if t.Operation == securityInspect {
			scopes = securityScopes(user, true)
		}
	}
	for _, row := range tasks {
		if row.Baseline != t.Baseline || row.Baseline && (row.Operation != securityInspect || !slices.Contains(user.Perm[row.Target.Scope], "security.baseline.read")) {
			return false
		}
		if row.UID != t.UID || row.Batch != t.Batch || row.Operation != t.Operation || row.Commit != t.Commit || row.Revision != t.Revision {
			return false
		}
	}
	if !matchesSnapshot(tx, targetsOf(tasks), scopes) {
		return false
	}
	if t.Operation == "ping" || t.Operation == "shell" {
		return true
	}
	var src GitLabSource
	if tx.Where("id=1 AND revision=? AND commit=?", t.Revision, t.Commit).Take(&src).Error != nil {
		return false
	}
	return (t.Operation == "inspect" || t.Operation == securityInspect) && approvedInspection(src) || t.Operation == "playbook" && gitCommit.MatchString(t.Commit)
}

// The play process is disposable. Verify its protocol and installed playbooks
// before publishing a heartbeat or claiming a database batch.
func compatiblePlay(conn net.Conn) bool {
	if conn.SetDeadline(time.Now().Add(5*time.Second)) != nil {
		return false
	}
	defer conn.SetDeadline(time.Time{})
	if _, e := io.WriteString(conn, "CMDB-HELLO\n"); e != nil {
		return false
	}
	expected := runnerVersion + " " + inspectionBundle + "\n"
	response := make([]byte, len(expected))
	_, err := io.ReadFull(conn, response)
	return err == nil && string(response) == expected
}
func serveRunner() {
	sock := filepath.Join(bridge, "dispatch")
	for {
		_ = os.Remove(sock)
		server, e := net.Listen("unix", sock)
		must(e)
		conn, e := server.Accept()
		must(e)
		server.Close()
		if !compatiblePlay(conn) {
			conn.Close()
			log.Print("automation play protocol or inspection bundle mismatch; update worker and play together")
			continue
		}
		executorConnected.Store(true)
		serveBatch(conn)
		executorConnected.Store(false)
		conn.Close()
	}
}

func serveBatch(conn net.Conn) {
	var head AutoTask
	for {
		var e error
		runner, err := autoRunner(db)
		must(err)
		if runner.Capability == runnerVersion {
			worked, err := fixStep(remotePatch)
			if err != nil {
				log.Print("security fix queue unavailable")
				time.Sleep(time.Second)
				continue
			}
			if worked {
				continue
			}
			head, e = claimAutoTask()
		} else {
			e = gorm.ErrRecordNotFound
		}
		if errors.Is(e, gorm.ErrRecordNotFound) {
			if _, err := conn.Write([]byte("\n")); err != nil {
				return
			}
			time.Sleep(time.Second)
			continue
		}
		must(e)
		break
	}
	var rows []AutoTask
	must(db.Where("batch=? AND state='running'", head.Batch).Order("id").Find(&rows).Error)
	if len(rows) == 0 {
		return
	}
	log.Printf("automation batch=%s start hosts=%d forks=%d", head.Batch, len(rows), head.Forks)
	state, message := runBatch(conn, rows)
	// A large run can take longer than the queue timeout. Keep sibling batches
	// eligible while the worker makes progress, without replaying running jobs.
	if head.SecurityRunID != 0 {
		must(db.Model(&AutoTask{}).Where("security_run_id=? AND state='queued'", head.SecurityRunID).UpdateColumn("updated_at", time.Now()).Error)
	}
	must(db.Model(&AutoTask{}).Where("batch=? AND state='running'", head.Batch).Updates(M{"state": state, "message": message}).Error)
	must(db.Model(&AutoBatch{}).Where("batch=?", head.Batch).UpdateColumn("payload", nil).Error)
	log.Printf("automation batch=%s ended", head.Batch)
}

type playRequest struct {
	Baseline     bool
	Operation    string
	Forks        int
	Hosts        []string
	Archive      []byte
	Input        batchInput
	Disk, Memory int
}

func prepareBatch(rows []AutoTask) (playRequest, error) {
	t := rows[0]
	r := playRequest{Baseline: t.Baseline, Operation: t.Operation, Forks: t.Forks, Disk: t.Disk, Memory: t.Memory}
	if r.Forks < 1 || r.Forks > 20 || !allowedBatch(db, rows) {
		return r, errors.New("stale batch")
	}
	if t.Operation == "ping" || t.Operation == "inspect" || t.Operation == securityInspect {
		return r, nil
	}
	var b AutoBatch
	if e := db.Where("batch=? AND uid=?", t.Batch, t.UID).Take(&b).Error; e != nil {
		return r, e
	}
	data, e := openAuto(b.Payload, "input/"+t.Batch)
	if e != nil || json.Unmarshal(data, &r.Input) != nil {
		return r, errors.New("invalid input")
	}
	if t.Operation == "playbook" {
		var p AutoProject
		if e := db.Where("revision=? AND commit=?", t.Revision, t.Commit).Take(&p).Error; e != nil {
			return r, e
		}
		r.Archive, e = openAuto(p.Data, string(p.aad()))
	}
	return r, e
}

func runBatch(conn net.Conn, rows []AutoTask) (string, string) {
	r, e := prepareBatch(rows)
	if e != nil {
		return "failed", "权限、主机或项目版本已变化，请刷新后重试"
	}
	keys, e := registeredKeys()
	if e != nil {
		return "failed", "请检查主机公钥登记"
	}
	tmp, e := os.MkdirTemp("", "ssh-")
	if e != nil {
		return "failed", "无法创建 SSH 临时目录"
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var sessions []<-chan struct{}
	defer func() {
		cancel()
		for _, done := range sessions {
			<-done
		}
		for _, t := range rows {
			_ = os.Remove(filepath.Join(bridge, t.Target.Alias))
		}
	}()
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				res := db.Model(&AutoTask{}).Where("batch=? AND state='running'", rows[0].Batch).Update("updated_at", time.Now())
				if res.Error != nil || res.RowsAffected == 0 {
					cancel()
					return
				}
			}
		}
	}()
	type connection struct {
		task   AutoTask
		cmd    <-chan struct{}
		reason string
	}
	online := make(chan connection, len(rows))
	slots := make(chan struct{}, r.Forks)
	for _, t := range rows {
		go func() {
			slots <- struct{}{}
			cmd, msg := connectMaster(ctx, tmp, t.Target, keys[t.Target.Alias])
			<-slots
			online <- connection{t, cmd, msg}
		}()
	}
	ready := map[string]AutoTask{}
	stream := newStream(rows[0].Batch)
	stream.append(fmt.Sprintf("正在连接 %d 台主机 · SSH 用户 ansible", len(rows)), true)
	for range rows {
		result := <-online
		t := result.task
		if result.cmd == nil {
			stream.append(t.Target.Name+" · "+result.reason, true)
			finishTask(t, "failed", result.reason, "", nil)
		} else {
			sessions = append(sessions, result.cmd)
			ready[t.Target.Alias] = t
		}
	}
	for _, t := range rows {
		if _, ok := ready[t.Target.Alias]; ok {
			r.Hosts = append(r.Hosts, t.Target.Alias)
		}
	}
	if len(ready) == 0 {
		return "failed", "未连接到主机"
	}
	if !allowedBatch(db, rows) {
		return "failed", "运行前权限或资产发生变化，已停止"
	}
	must(db.Model(&AutoTask{}).Where("batch=? AND state='running'", rows[0].Batch).Update("message", "Ansible 执行中").Error)
	stream.append(fmt.Sprintf("已连接 %d / %d 台 · 并发 %d", len(ready), len(rows), r.Forks), true)
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if json.NewEncoder(conn).Encode(r) != nil {
		return "unknown", "执行器连接中断，请核实结果"
	}
	return collectEvents(conn, ready, stream)
}

// Use existing OpenSSH sessions only. The playbook container gets neither
// network interfaces, private key material nor the worker's environment.
func connectMaster(ctx context.Context, dir string, h AutoTarget, key trustedHost) (<-chan struct{}, string) {
	if key.fingerprint == "" || key.fingerprint != h.Fingerprint {
		return nil, "主机公钥已变化"
	}
	known := filepath.Join(dir, h.Alias)
	if os.WriteFile(known, []byte(key.line), 0600) != nil {
		return nil, "无法准备公钥"
	}
	sock := filepath.Join(bridge, h.Alias)
	_ = os.Remove(sock)
	cmd := exec.CommandContext(ctx, "ssh", "-F", "/dev/null", "-MN", "-S", sock, "-o", "ConnectTimeout=8", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UserKnownHostsFile="+known, "-o", "HostKeyAlias="+h.Alias, "-i", "/run/ssh/id", "ansible@"+h.IP)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	var reason bytes.Buffer
	cmd.Stderr = &reason
	if e := cmd.Start(); e != nil {
		return nil, "无法启动 SSH"
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			switch {
			case strings.Contains(reason.String(), "Host key verification failed"):
				return nil, "主机公钥校验失败，请核实主机身份"
			case strings.Contains(reason.String(), "Permission denied"):
				return nil, "ansible 登录失败，请核实密钥和授权"
			default:
				return nil, "SSH 连接失败，请核对网络、端口和主机状态"
			}
		case <-tick.C:
			if f, e := os.Stat(sock); e == nil && f.Mode()&os.ModeSocket != 0 {
				return done, ""
			}
		case <-timeout.C:
			_ = cmd.Process.Kill()
			<-done
			return nil, "SSH 连接超时"
		}
	}
}
