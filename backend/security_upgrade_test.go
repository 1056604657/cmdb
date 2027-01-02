package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Set CMDB_PRE_SECURITY_BIN to a trusted pre-security release built from this repository.
func TestSecurityUpgrade(t *testing.T) {
	url, old := os.Getenv("TEST_DATABASE_URL"), os.Getenv("CMDB_PRE_SECURITY_BIN")
	if old == "" || url == "" {
		t.Skip("requires pre-security binary and isolated PostgreSQL")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	root, e := gorm.Open(postgres.Open(url), cfg)
	must(e)
	pool, e := root.DB()
	must(e)
	defer pool.Close()
	schema := "upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	must(root.Exec("CREATE SCHEMA " + schema).Error)
	defer root.Exec("DROP SCHEMA " + schema + " CASCADE")
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	dsn := url + sep + "search_path=" + schema
	t.Setenv("CMDB_DEMO", "0")
	t.Setenv("CMDB_EXTERNAL_PG", "0")
	t.Setenv("CMDB_BOOTSTRAP", uuid.NewString())
	cmd := exec.Command(old, "init")
	cmd.Env = append(os.Environ(), "DATABASE_URL="+dsn)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	tx, e := gorm.Open(postgres.Open(dsn), cfg)
	must(e)
	sql, e := tx.DB()
	must(e)
	defer sql.Close()
	if tx.Migrator().HasTable(&SecurityRun{}) || tx.Migrator().HasColumn(&AutoTask{}, "security_run_id") {
		t.Fatal("expected pre-security schema")
	}
	var original Policy
	must(tx.First(&original).Error)
	task := AutoTask{Batch: uuid.NewString(), Operation: "inspect", Request: uuid.NewString(), UID: 1, State: "running", Target: AutoTarget{ResourceID: uuid.NewString()}}
	must(tx.Omit("SecurityRunID", "Baseline").Create(&task).Error)
	schedule := AutoSchedule{UID: 1, Request: uuid.NewString(), Daily: "03:00", Next: time.Now().Add(time.Hour)}
	must(tx.Omit("Packages", "Baseline").Create(&schedule).Error)
	for i := 0; i < 2; i++ {
		must(bootstrap(tx))
		var p Policy
		must(tx.First(&p).Error)
		if encoded(p) != encoded(original) {
			t.Fatal("unexpected policy changes")
		}
		var after AutoTask
		must(tx.First(&after, task.ID).Error)
		if after.State != "running" || after.SecurityRunID != 0 || after.Operation != "inspect" {
			t.Fatal("legacy task changed")
		}
		var current AutoSchedule
		must(tx.First(&current, schedule.ID).Error)
		if current.Daily != "03:00" || current.Packages {
			t.Fatal("legacy schedule changed")
		}
	}
}
