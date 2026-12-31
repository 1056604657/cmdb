package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

//go:embed remote_run.py
var remoteRun string

// Only fixed, application-owned tasks reach Ansible. No script, argument or
// repository text is ever part of an expression, executable name or local argv.
func writeChangePlay(dir string, body ChangeContent) (string, error) {
	file := filepath.Join(dir, "approved.json")
	data := base64.StdEncoding.EncodeToString([]byte(encoded(body)))
	play := []M{{"hosts": "cmdb_targets", "gather_facts": false, "become": false, "tasks": []M{
		{"name": "Apply approved remote content", "ansible.builtin.command": M{"argv": []string{"/usr/bin/env", "python3", "-c", remoteRun}, "stdin": data, "stdin_add_newline": false}, "no_log": true, "register": "cmdb_run"},
		{"name": "Collect bounded response", "ansible.builtin.copy": M{"content": "{{ cmdb_run.stdout }}", "dest": filepath.Join(dir, "result.b64"), "mode": "0600"}, "delegate_to": "localhost", "become": false, "no_log": true},
	}}}
	return file, os.WriteFile(file, []byte(encoded(play)), 0600)
}

var redactLine = regexp.MustCompile(`(?i)(pass(word|wd)?|authorization|token|secret|access[_-]?key|api[_-]?key|cookie)\s*[:=]`)

func redactOutput(raw string) string {
	lines := strings.Split(raw, "\n")
	if strings.Contains(raw, "PRIVATE KEY-----") {
		return "检测到私钥标记，输出已隐藏"
	}
	for i, line := range lines {
		if redactLine.MatchString(line) {
			lines[i] = "[敏感字段已隐藏]"
		}
	}
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf)) {
			return -1
		}
		return r
	}, strings.Join(lines, "\n"))
}
func readChangeResult(dir string) (string, string, M) {
	b, err := os.ReadFile(filepath.Join(dir, "result.b64"))
	var result struct {
		RC                 *int
		Step               int
		Timeout, Truncated bool
		Output             string
	}
	if err != nil || len(b) > 131072 {
		return "unknown", "未收到命令结果，请核实主机状态", nil
	}
	decoded, e := base64.StdEncoding.DecodeString(string(b))
	if e != nil || json.Unmarshal(decoded, &result) != nil || result.RC == nil || result.Step < 1 || result.Step > 8 || len(result.Output) > 24576 {
		return "unknown", "命令报告无效，请核实主机状态", nil
	}
	report := M{"output": redactOutput(result.Output)}
	msg := fmt.Sprintf("第 %d 步 · 退出码 %d", result.Step, *result.RC)
	if result.Truncated {
		msg += " · 输出已截断"
	}
	if result.Timeout {
		return "unknown", "远端命令超时，请核实运行状态", report
	}
	if *result.RC != 0 {
		return "failed", msg, report
	}
	return "success", msg, report
}
func finishAutoTask(t AutoTask, state, msg string, summary M) error {
	if !isChange(t.Operation) {
		return db.Model(&t).Where("state='running'").Select("State", "Message", "Summary").Updates(AutoTask{State: state, Message: msg, Summary: summary}).Error
	}
	return db.Transaction(func(tx *gorm.DB) error {
		changes := M{"state": state, "message": msg}
		if output, ok := summary["output"].(string); ok {
			key, e := automationCipher()
			if e != nil {
				return e
			}
			changes["output"] = key.Seal(nil, nil, []byte(output), []byte(outputAAD(t)))
			changes["has_output"] = true
		}
		res := tx.Model(&t).Where("state='running'").Updates(changes)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		if state != "success" {
			if e := transition(tx, t.Batch, "held,queued", "cancelled", "前序主机未成功，后续已停止"); e != nil {
				return e
			}
		}
		return tx.Create(&Audit{Actor: "automation-worker", Action: fmt.Sprintf("automation.result batch=%s task=%d status=%s", t.Batch, t.ID, state)}).Error
	})
}
func recoverAutoTasks(tx *gorm.DB) error {
	return tx.Transaction(func(q *gorm.DB) error {
		for _, item := range []struct{ where, state, msg string }{
			{"state='running' AND updated_at < now()-interval '3 minutes'", "unknown", "执行中断，结果待核实，未自动重试"},
			{"state='queued' AND updated_at < now()-interval '30 minutes'", "failed", "排队超时，请重新确认目标"},
			{"state IN ('pending','held','queued') AND operation IN ('shell','custom') AND created_at < now()-interval '24 hours'", "cancelled", "审批或执行窗口已过期"},
			{"state IN ('held','queued') AND operation IN ('shell','custom') AND EXISTS (SELECT 1 FROM auto_tasks older WHERE older.batch=auto_tasks.batch AND older.state IN ('failed','unknown'))", "cancelled", "前序主机未成功，后续已停止"},
		} {
			if err := q.Model(&AutoTask{}).Where(item.where).Updates(M{"state": item.state, "message": item.msg}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
