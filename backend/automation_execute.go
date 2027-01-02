package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var redactLine = regexp.MustCompile(`(?i)(pass(word|wd)?|authorization|token|secret|access[_-]?key|api[_-]?key|cookie)["']?\s*[:=]`)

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

type liveStream struct {
	batch string
	text  string
	dirty bool
	sent  time.Time
	mu    sync.Mutex
}

func newStream(batch string) *liveStream { return &liveStream{batch: batch} }
func (s *liveStream) append(line string, flush bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if line != "" {
		s.text += redactOutput(line) + "\n"
		if len(s.text) > 128<<10 {
			s.text = "… 只保留最后 128 KiB …\n" + strings.ToValidUTF8(s.text[len(s.text)-(126<<10):], "")
		}
		s.dirty = true
	}
	if !s.dirty || !flush && time.Since(s.sent) < time.Second {
		return
	}
	key, e := automationCipher()
	must(e)
	data := key.Seal(nil, nil, []byte(s.text), []byte("log/"+s.batch))
	must(db.Model(&AutoBatch{}).Where("batch=?", s.batch).UpdateColumn("log", data).Error)
	s.dirty = false
	s.sent = time.Now()
}

type taskReport struct {
	State, Message, Output string
	Summary                M
}

func collectEvents(conn net.Conn, ready map[string]AutoTask, s *liveStream) (string, string) {
	defer s.append("", true)
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	var stream inventoryStream
	invalid := map[string]bool{}
	for scanner.Scan() {
		var ev struct {
			Line, Host string
			Inventory  *inventoryChunk
			Result     *taskReport
			Done       bool
			Error      string
		}
		if json.Unmarshal(scanner.Bytes(), &ev) != nil {
			break
		}
		if ev.Inventory != nil {
			if ready[ev.Host].Operation != securityInspect || invalid[ev.Host] {
				continue
			}
			if stream.host != "" && stream.host != ev.Host {
				invalid[stream.host] = true
				stream = inventoryStream{}
			}
			if !stream.add(ev.Host, *ev.Inventory) {
				invalid[ev.Host] = true
				stream = inventoryStream{}
			}
			continue
		}
		if ev.Line != "" {
			for alias, t := range ready {
				ev.Line = strings.ReplaceAll(ev.Line, alias, t.Target.Name+" ("+t.Target.IP+")")
			}
			s.append(ev.Line, false)
		}
		if ev.Error != "" {
			s.append(ev.Error, true)
			return "failed", "Playbook 执行失败，请查看日志"
		}
		if t, ok := ready[ev.Host]; ok && ev.Result != nil {
			r := ev.Result
			switch r.State {
			case "failed", "success", "unknown", "skipped":
			default:
				continue
			}
			if t.Operation != "inspect" {
				r.Summary = nil
			}
			if t.Operation == "inspect" && r.State == "success" && r.Summary == nil {
				r.State = "failed"
				r.Message = "未生成巡检报告"
			}
			s.append("", true)
			var report *inventoryReport
			if t.Operation == securityInspect {
				if r.State == "success" {
					if !invalid[ev.Host] {
						report = stream.report(ev.Host)
					}
					if report == nil {
						r.State = "failed"
						r.Message = "软件包报告无效或不完整"
					} else {
						r.Message = fmt.Sprintf("已采集 %d 个软件包", len(report.Packages))
					}
				}
				if stream.host == ev.Host {
					stream = inventoryStream{}
				}
			}
			finishTask(t, r.State, redactOutput(r.Message), r.Output, r.Summary, report)
			delete(ready, ev.Host)
		}
		if ev.Done {
			break
		}
	}
	return "unknown", "未收到完整结果，请核实远程执行状态"
}
func finishTask(t AutoTask, state, msg, output string, summary M, reports ...*inventoryReport) {
	t.State = state
	t.Message = msg
	t.Summary = summary
	if output != "" {
		key, e := automationCipher()
		must(e)
		output = strings.ReplaceAll(output, "Shared connection to "+t.Target.Alias+" closed.", "")
		output = strings.ReplaceAll(output, t.Target.Alias, t.Target.Name)
		t.Output = key.Seal(nil, nil, []byte(redactOutput(output)), []byte(outputAAD(t)))
		t.HasOutput = true
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&t).Where("state='running'").Select("State", "Message", "Summary", "Output", "HasOutput").Updates(t)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		if len(reports) > 0 && reports[0] != nil {
			if err := publishInventory(tx, t, reports[0]); err != nil {
				return err
			}
		}
		return tx.Create(&Audit{Actor: "automation-worker", Action: fmt.Sprintf("automation.result batch=%s task=%d status=%s", t.Batch, t.ID, state)}).Error
	})
	if err != nil && len(reports) > 0 && reports[0] != nil {
		finishTask(t, "failed", "资产已变化、报告过期或入库失败", "", nil)
		return
	}
	must(err)
}
