package main

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
)

// Run only in TestPlatform's isolated PostgreSQL schema, after scheduling tests.
func inventoryLoad(t *testing.T, call func(string, string, string, any, int) M, token string, hosts []Resource) {
	duration, e := time.ParseDuration(os.Getenv("CMDB_INVENTORY_LOAD"))
	if e != nil || duration <= 0 {
		return
	}
	// Snapshot IDs here cannot collide with normal auto-increment IDs.
	const base = 9000000
	list := make([]SecurityInventory, 500)
	for i, h := range hosts[:500] {
		list[i] = SecurityInventory{ResourceID: h.ID, Scope: h.Scope, Generation: h.Generation, SnapshotID: uint(base + i), TaskID: uint(base + i), Total: 1500, Manager: "rpm", OS: "rocky", Version: "9", ReceivedAt: time.Now(), ObservedAt: time.Now()}
	}
	must(db.Create(&list).Error)
	must(db.Exec("INSERT INTO installed_packages(snapshot_id,name,arch,version) SELECT ?, 'pkg-'||n,'x86_64','1.0-1' FROM generate_series(1,1500) n", base).Error)
	must(db.Exec("INSERT INTO installed_packages(snapshot_id,name,arch,version) SELECT ?+h, 'pkg-'||n,'x86_64','1.0-1' FROM generate_series(1,499) h CROSS JOIN generate_series(1,1500) n", base).Error)
	defer db.Where("snapshot_id>=?", base).Delete(&InstalledPackage{})
	defer db.Where("snapshot_id>=?", base).Delete(&SecurityInventory{})
	must(db.Exec("ANALYZE installed_packages").Error)
	must(db.Exec("ANALYZE resources").Error)
	sql, _ := db.DB()
	var mu sync.Mutex
	samples := map[string][]int64{}
	var peak int
	var wg sync.WaitGroup
	end := time.Now().Add(duration)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; time.Now().Before(end); i++ {
			e := db.Exec("UPDATE installed_packages SET version=? WHERE snapshot_id=?", fmt.Sprintf("1.0-%d", i), base+i%500).Error
			if e != nil {
				t.Error(e)
				return
			}
			time.Sleep(time.Second)
		}
	}()
	for client := 0; client < 50; client++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := client; time.Now().Before(end); j++ {
				kind, path := "hosts", "security/hosts?page=2"
				if j%3 == 1 {
					kind, path = "packages", "security/hosts/"+hosts[j%500].ID+"/packages?page=3"
				}
				if j%3 == 2 {
					kind, path = "runs", "security/plans"
				}
				start := time.Now()
				data := call("GET", path, token, nil, 200)
				if kind != "runs" && data["total"] == nil || kind == "runs" && data["runs"] == nil {
					t.Error("empty response", kind)
					return
				}
				elapsed := time.Since(start).Milliseconds()
				mu.Lock()
				samples[kind] = append(samples[kind], elapsed)
				peak = max(peak, sql.Stats().InUse)
				mu.Unlock()
				time.Sleep(250 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	for kind, s := range samples {
		slices.Sort(s)
		t.Logf("security-load %s n=%d ms p50=%d p95=%d p99=%d peak_connections=%d", kind, len(s), s[len(s)/2], s[len(s)*95/100], s[len(s)*99/100], peak)
	}
}
