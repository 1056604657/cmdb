package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os/exec"
	"testing"
	"time"
)

func TestPlayHandshake(t *testing.T) {
	cmd := exec.Command("python3", "-B", "-c", "from play import greeting,Path; print(greeting(Path('ansible/playbooks')).decode(),end='')")
	cmd.Dir = "../automation"
	hello, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(hello))
	}
	for _, tt := range []struct {
		answer string
		ok     bool
	}{{string(hello), true}, {"native-v1 " + inspectionBundle + "\n", false}, {"", false}, {runnerVersion + " old\n", false}} {
		worker, play := net.Pipe()
		go func() {
			defer play.Close()
			play.SetDeadline(time.Now().Add(time.Second))
			line, _ := bufio.NewReader(play).ReadString('\n')
			if line == "CMDB-HELLO\n" {
				io.WriteString(play, tt.answer)
			}
		}()
		result := compatiblePlay(worker)
		worker.Close()
		if result != tt.ok {
			t.Fatal("incorrect protocol handling", tt.answer)
		}
	}
}

// The second host must publish even after the first sends duplicate chunks.
func testChunkIsolation(t *testing.T, tasks []AutoTask) {
	data := []byte(encoded(M{"schema": "cmdb.linux-inspection.v2", "observed_at": "2026-01-01T00:00:00Z", "summary": M{"os_id": "rocky", "os_version": "9", "kernel": "test", "architecture": "x86_64", "package_manager": "rpm", "package_count": 1, "package_status": "ok"}, "packages": []InstalledPackage{{Name: "example", Arch: "x86_64", Version: "1-1", Epoch: "(none)", Release: "1"}}}))
	worker, play := net.Pipe()
	ready := map[string]AutoTask{}
	for _, task := range tasks {
		ready[task.Target.Alias] = task
	}
	go func() {
		defer play.Close()
		out := json.NewEncoder(play)
		chunk := inventoryChunk{0, len(data), digest(string(data)), data}
		out.Encode(M{"Host": "not-a-target", "Inventory": chunk})
		for idx, task := range tasks {
			event := M{"Host": task.Target.Alias, "Inventory": chunk}
			out.Encode(event)
			if idx == 0 {
				out.Encode(event)
			}
			out.Encode(M{"Host": task.Target.Alias, "Result": taskReport{State: "success"}})
		}
		out.Encode(M{"Done": true})
	}()
	collectEvents(worker, ready, newStream(tasks[0].Batch))
	worker.Close()
	if len(ready) != 0 {
		t.Fatal("incomplete batch")
	}
	for i, task := range tasks {
		var fresh AutoTask
		must(db.First(&fresh, task.ID).Error)
		if i == 0 && fresh.State != "failed" || i == 1 && fresh.State != "success" {
			t.Fatal("cross-host failure", fresh.State)
		}
	}
	var inventory SecurityInventory
	must(db.Where("task_id=?", tasks[1].ID).Take(&inventory).Error)
	must(db.Where("snapshot_id=?", inventory.SnapshotID).Delete(&InstalledPackage{}).Error)
	must(db.Delete(&inventory).Error)
}
