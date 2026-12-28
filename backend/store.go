package main

import (
	"errors"
	"fmt"
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
	"reflect"
	"time"
)

type M = map[string]any
type Scope struct {
	ID       uint   `json:"id"`
	Provider string `json:"provider" gorm:"uniqueIndex:namespace"`
	Account  string `json:"account" gorm:"uniqueIndex:namespace"`
	Region   string `json:"region" gorm:"uniqueIndex:namespace"`
	Name     string `json:"name"`
	Demo     bool   `json:"demo"`
}

// One logical account spans regions. The secret and raw access ID stay outside PostgreSQL.
type AccountBinding struct {
	Provider     string `gorm:"primaryKey;uniqueIndex:provider_access"`
	Account      string `gorm:"primaryKey"`
	AccessDigest string `gorm:"uniqueIndex:provider_access;not null"`
}

func bindAccount(db *gorm.DB, s Scope, access string, rotate bool) error {
	if access == "" || s.Account == "" || s.Provider == "" || s.Demo {
		return errors.New("invalid live account")
	}
	binding := AccountBinding{Provider: s.Provider, Account: s.Account, AccessDigest: digest(access)}
	onConflict := clause.OnConflict{DoNothing: true}
	if rotate {
		onConflict = clause.OnConflict{Columns: []clause.Column{{Name: "provider"}, {Name: "account"}}, DoUpdates: clause.AssignmentColumns([]string{"access_digest"})}
	}
	if err := db.Clauses(onConflict).Create(&binding).Error; err != nil {
		return errors.New("cannot bind cloud account")
	}
	return checkAccount(db, s, binding.AccessDigest)
}

func checkAccount(db *gorm.DB, s Scope, fingerprint string) error {
	var n int64
	if err := db.Model(&AccountBinding{}).Where("provider=? AND account=? AND access_digest=?", s.Provider, s.Account, fingerprint).Count(&n).Error; err != nil || n != 1 {
		return errors.New("credential and account binding mismatch")
	}
	return nil
}

type Resource struct {
	Paused       bool               `json:"paused,omitempty"`
	GraphPending bool               `json:"graph_pending,omitempty" gorm:"-"`
	PathCounts   map[string]int     `json:"path_counts,omitempty" gorm:"serializer:json;type:jsonb"`
	Profiles     map[string]Profile `json:"profiles,omitempty" gorm:"-"`
	ID           string             `json:"id" gorm:"primaryKey"`
	Scope        uint               `json:"scope" gorm:"uniqueIndex:identity;index"`
	Key          string             `json:"-" gorm:"uniqueIndex:identity"`
	Kind         string             `json:"kind" gorm:"index"`
	Native       string             `json:"native_id"`
	Name         string             `json:"name"`
	Product      string             `json:"product"`
	Missing      int                `json:"missing"`
	Batch        uint               `json:"batch"`
	Fields       M                  `json:"fields" gorm:"serializer:json;type:jsonb"`
	Meta         map[string]M       `json:"field_meta,omitempty" gorm:"-"`
	Sources      map[string]M       `json:"sources,omitempty" gorm:"serializer:json;type:jsonb"`
	Unresolved   []collector.Link   `json:"unresolved,omitempty" gorm:"serializer:json;type:jsonb"`
	Paths        []Path             `json:"paths,omitempty" gorm:"serializer:json;type:jsonb"`
	Summary      []M                `json:"summary,omitempty" gorm:"serializer:json;type:jsonb"`
}
type Edge struct {
	Scope    uint   `gorm:"index"`
	Src      string `gorm:"index"`
	Dst      string `gorm:"index"`
	Relation string
}
type Run struct {
	Trigger  string       `json:"trigger"`
	Finished *time.Time   `json:"finished,omitempty"`
	ID       uint         `json:"batch"`
	Scope    uint         `json:"scope"`
	Started  time.Time    `json:"started"`
	Status   string       `json:"status"`
	Counts   map[string]M `json:"counts" gorm:"serializer:json;type:jsonb"`
	Actor    string       `json:"actor"`
	Error    string       `json:"error"`
}
type Change struct {
	ID       uint
	Resource string `gorm:"index"`
	Batch    uint
	Time     time.Time
	Diff     M `gorm:"serializer:json;type:jsonb"`
}

func txt(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func bootstrap(db *gorm.DB) error {
	if err := db.AutoMigrate(&PathPage{}, &AccountBinding{}, &Assignment{}, &User{}, &Session{}, &Policy{}, &Scope{}, &Resource{}, &Edge{}, &Run{}, &Plan{}, &Change{}, &Audit{}); err != nil {
		return err
	}
	if err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS active_run ON runs(scope) WHERE status IN ('running','queued')").Error; err != nil {
		return err
	}
	if err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS scoped_id ON resources(scope,id)").Error; err != nil {
		return err
	}
	for _, side := range []string{"src", "dst"} {
		ddl := fmt.Sprintf(`DO $$ BEGIN ALTER TABLE edges ADD CONSTRAINT scope_%s FOREIGN KEY (scope,%s) REFERENCES resources(scope,id) DEFERRABLE INITIALLY DEFERRED; EXCEPTION WHEN duplicate_object THEN NULL; END $$`, side, side)
		if err := db.Exec(ddl).Error; err != nil {
			return err
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&User{}).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		admin, e := newUser("ops", os.Getenv("CMDB_BOOTSTRAP"))
		if e != nil {
			return e
		}
		admin.Admin = true
		if err := tx.Create(&admin).Error; err != nil {
			return err
		}
		if err := tx.Create(&Policy{ID: 1, Version: 1, Roles: map[string][]string{"运维": actions, "观察者": {"asset.read", "relation.read"}}}).Error; err != nil {
			return err
		}
		if os.Getenv("CMDB_DEMO") != "1" {
			return nil
		}
		var policy Policy
		if err := tx.First(&policy).Error; err != nil {
			return err
		}
		for _, s := range []Scope{{0, "baidu", "demo-bce", "bj", "业务中台", true}, {0, "volcengine", "demo-volc", "cn-beijing", "数据平台", true}} {
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
			policy.Grants = append(policy.Grants, Grant{User: "ops", Role: "运维", Scope: s.ID})
			if _, e := syncScope(tx, s, collector.Replay(s.Provider), "bootstrap"); e != nil {
				return e
			}
		}
		return tx.Save(&policy).Error
	})
}
func syncScope(db *gorm.DB, s Scope, fetch collector.Fetch, actor string) (Run, error) {
	run := Run{Scope: s.ID, Actor: actor, Status: "running", Started: time.Now()}
	db.Model(&Run{}).Where("scope=? and status='running' and started<?", s.ID, time.Now().Add(-4*time.Hour)).Update("status", "expired")
	if e := db.Create(&run).Error; e != nil {
		return run, e
	}
	return execute(db, s, fetch, run)
}
func execute(db *gorm.DB, s Scope, fetch collector.Fetch, run Run) (Run, error) {
	var a map[string]*collector.Asset
	var c map[string]M
	var e error
	if s.Demo {
		a, c, e = collector.Collect(s.Provider, fetch)
	} else {
		a, c, e = collector.CollectSelected(s.Provider, fetch, os.Getenv("WORKER_PRODUCTS"))
	}
	now := time.Now()
	run.Finished = &now
	run.Counts = c
	if e == nil {
		e = db.Transaction(func(tx *gorm.DB) error {
			var hold Run
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("status='running'").First(&hold, run.ID).Error; err != nil {
				return err
			}
			if err := publish(tx, run, a); err != nil {
				return err
			}
			run.Status = "complete"
			return tx.Save(&run).Error
		})
	}
	if e != nil {
		run.Status = "failed"
		run.Error = "采集或发布失败"
		if a == nil {
			run.Error = e.Error()
		}
		db.Model(&Run{}).Where("id=? AND status='running'", run.ID).Updates(&run)
	}
	return run, e
}
func publish(tx *gorm.DB, run Run, items map[string]*collector.Asset) error {
	var prev []Resource
	var oldEdges []Edge
	if e := tx.Omit("Paths", "PathCounts", "Summary").Where("scope=?", run.Scope).Find(&prev).Error; e != nil {
		return e
	}
	if e := tx.Where("scope=?", run.Scope).Find(&oldEdges).Error; e != nil {
		return e
	}
	old := map[string]Resource{}
	for _, v := range prev {
		old[v.Key] = v
	}
	ids := map[string]string{}
	for k := range items {
		ids[k] = old[k].ID
		if ids[k] == "" {
			ids[k] = uuid.NewString()
		}
	}
	var resources []Resource
	var events []Change
	record := func(id string, d M) {
		events = append(events, Change{Resource: id, Batch: run.ID, Time: run.Started, Diff: d})
	}
	edges := map[Edge]bool{}
	for k, a := range items {
		before := old[k]
		delete(old, k)
		r := Resource{ID: ids[k], Key: k, Scope: run.Scope, Kind: a.Kind, Product: a.Product, Native: a.ID(), Fields: a.Fields, Sources: a.Sources, Batch: run.ID}
		if before.ID == "" {
			record(r.ID, M{"event": "新增"})
		} else {
			for f, v := range before.Fields {
				if _, ok := a.Fields[f]; !ok && f != "tags" && a.Kind != "dns.record" {
					r.Fields[f] = v
					r.Sources[f] = before.Sources[f]
					r.Sources[f]["retained"] = true
				}
			}
			diff := M{}
			if before.Fields["tags"] != nil && r.Fields["tags"] == nil {
				diff["tag_observation"] = "本批次未获取标签，不能据此认定已删除"
			}
			for f, v := range r.Fields {
				if !reflect.DeepEqual(before.Fields[f], v) {
					diff[f] = []any{before.Fields[f], v}
				}
			}
			if len(diff) > 0 {
				record(r.ID, M{"fields": diff})
			}
		}
		r.Name = txt(r.Fields["name"])
		if r.Name == "" {
			r.Name = r.Native
		}
		for _, l := range a.Links {
			if dst := ids[l.Target]; dst != "" {
				edges[Edge{r.Scope, r.ID, dst, l.Relation}] = true
			} else {
				r.Unresolved = append(r.Unresolved, l)
			}
		}
		resources = append(resources, r)
	}
	for _, r := range old {
		if op := collector.InventoryOp(r.Product); op != "" && run.Counts[op] == nil {
			r.Paused = true
			r.Unresolved = nil
			resources = append(resources, r)
			continue
		}
		r.Missing++
		if r.Missing >= 2 {
			record(r.ID, M{"event": "归档"})
			if err := tx.Delete(&r).Error; err != nil {
				return err
			}
		} else {
			record(r.ID, M{"event": "待复核"})
			resources = append(resources, r)
		}
	}
	summarize(resources, edges)
	pages := buildPaths(resources, edges)
	if err := tx.Where("scope=?", run.Scope).Delete(&PathPage{}).Error; err != nil {
		return err
	}
	if len(pages) > 0 {
		if err := tx.CreateInBatches(pages, 100).Error; err != nil {
			return err
		}
	}
	if len(resources) > 0 {
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, UpdateAll: true}).CreateInBatches(resources, 200).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("scope=?", run.Scope).Delete(&Edge{}).Error; err != nil {
		return err
	}
	for _, l := range oldEdges {
		if !edges[l] {
			record(l.Src, M{"removed": l.Relation, "target": l.Dst})
		} else {
			edges[l] = false
		}
	}
	var links []Edge
	for l, added := range edges {
		links = append(links, l)
		if added {
			record(l.Src, M{"added": l.Relation, "target": l.Dst})
		}
	}
	if len(links) > 0 {
		if err := tx.CreateInBatches(links, 500).Error; err != nil {
			return err
		}
	}
	if len(events) > 0 {
		return tx.CreateInBatches(events, 300).Error
	}
	return nil
}
func liveWorker(db *gorm.DB, id string, rotate bool) (Scope, func(Scope) collector.Fetch, error) {
	var s Scope
	if e := db.Where("demo=false AND id=?", id).First(&s).Error; e != nil {
		return s, nil, e
	}
	w := collector.Worker{Provider: s.Provider, Region: s.Region, Access: os.Getenv("WORKER_ACCESS"), Secret: os.Getenv("WORKER_SECRET"), Token: os.Getenv("WORKER_TOKEN")}
	if os.Getenv("WORKER_SCOPE") != s.Provider+"/"+s.Account+"/"+s.Region || w.Access == "" || w.Secret == "" {
		return s, nil, errors.New("worker scope or credentials unavailable")
	}
	if err := bindAccount(db, s, w.Access, rotate); err != nil {
		return s, nil, err
	}
	// Recheck once per batch so a worker left running after rotation fails closed.
	return s, func(Scope) collector.Fetch {
		if err := checkAccount(db, s, digest(w.Access)); err != nil {
			return func(string, collector.M) (collector.M, error) { return nil, err }
		}
		return w.Fetch
	}, nil
}
