package main

import (
	"errors"
	"fmt"
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log"
	"os"
	"sync"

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

// One logical account spans regions. Only an AK digest is used for identity binding.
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
	Hold       string     `json:"hold,omitempty"`
	Since      *time.Time `json:"missing_since,omitempty"`
	Generation uint       `json:"generation,omitempty"`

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
	Progress  *CollectionProgress `json:"progress,omitempty" gorm:"serializer:json;type:jsonb"`
	Heartbeat *time.Time          `json:"heartbeat,omitempty"`
	Results   collector.Report    `json:"results,omitempty" gorm:"serializer:json;type:jsonb"`
	Trigger   string              `json:"trigger"`
	Finished  *time.Time          `json:"finished,omitempty"`
	ID        uint                `json:"batch"`
	Scope     uint                `json:"scope"`
	Started   time.Time           `json:"started"`
	Status    string              `json:"status"`
	Counts    map[string]M        `json:"counts" gorm:"serializer:json;type:jsonb"`
	Actor     string              `json:"actor"`
	Error     string              `json:"error"`
}
type Change struct {
	Risk     string    `json:"risk"`
	ID       uint      `json:"id"`
	Resource string    `json:"resource" gorm:"index"`
	Batch    uint      `json:"batch"`
	Time     time.Time `json:"time"`
	Diff     M         `json:"diff" gorm:"serializer:json;type:jsonb"`
}

func txt(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func bootstrap(db *gorm.DB) error {
	if err := db.AutoMigrate(&FixPlan{}, &SecurityBaseline{}, &SecurityFeed{}, &SecurityFinding{}, &SecurityPlan{}, &SecurityRun{}, &SecurityInventory{}, &InstalledPackage{}, &AutoBatch{}, &AutoProject{}, &AutoSchedule{}, &AutoTask{}, &AutoRunner{}, &GitLabSource{}, &InventoryState{}, &VerifiedSaving{}, &SavingDecision{}, &MonthBudget{}, &IdleWatch{}, &MonitorPlan{}, &MonitorSample{}, &CostJob{}, &CostLine{}, &CostTotal{}, &CloudCredential{}, &DNSHome{}, &Edition{}, &Release{}, &PathPage{}, &AccountBinding{}, &Assignment{}, &User{}, &Session{}, &Policy{}, &Scope{}, &Resource{}, &observedEdge{}, &Run{}, &Plan{}, &Change{}, &Audit{}); err != nil {
		return err
	}
	if err := db.Exec("CREATE INDEX IF NOT EXISTS security_attempt ON auto_tasks(resource_id,scope,generation,id DESC) WHERE operation='security_inspect'").Error; err != nil {
		return err
	}
	for _, table := range []string{"cost_lines", "cost_totals"} {
		if err := db.Exec("CREATE INDEX IF NOT EXISTS " + table + "_lookup ON " + table + " (scope,book,period)").Error; err != nil {
			return err
		}
	}
	for _, ddl := range []string{
		"CREATE INDEX IF NOT EXISTS history_range ON editions(scope,resource,first,until)",
		"CREATE INDEX IF NOT EXISTS release_order ON releases(scope,batch DESC)",
		"CREATE INDEX IF NOT EXISTS release_time ON releases(scope,published DESC)",
		"CREATE INDEX IF NOT EXISTS ledger_order ON resources(kind,name,id)",
		"CREATE INDEX IF NOT EXISTS ledger_scope_order ON resources(scope,kind,name,id)",
		"CREATE INDEX IF NOT EXISTS resource_recent_changes ON changes(resource,id DESC)",
		"CREATE INDEX IF NOT EXISTS event_lookup ON changes(resource,batch)",
		"CREATE INDEX IF NOT EXISTS event_order ON changes(time DESC,id DESC)",
		"CREATE INDEX IF NOT EXISTS scheduled_day ON runs(started,scope) WHERE trigger='scheduled'",
		"CREATE INDEX IF NOT EXISTS run_order ON runs(scope,id DESC)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			return err
		}
	}
	if err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS edition_current ON editions(resource) WHERE until=0").Error; err != nil {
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
		// Old approvals never release commands after an upgrade.
		if e := tx.Model(&AutoTask{}).Where("state IN ('pending','held','queued') AND NOT EXISTS (SELECT 1 FROM auto_batches b WHERE b.batch=auto_tasks.batch)").Updates(M{"state": "cancelled", "message": "执行器已升级，请重新提交"}).Error; e != nil {
			return e
		}
		var policies []Policy
		if e := tx.Find(&policies).Error; e != nil {
			return e
		}
		for _, p := range policies {
			changed := false
			for name, acts := range p.Roles {
				keep := make([]string, 0, len(acts))
				for _, v := range acts {
					if v == "automation.approve" {
						changed = true
						continue
					}
					keep = append(keep, v)
				}
				p.Roles[name] = keep
			}
			if changed {
				p.Version++
				if e := tx.Save(&p).Error; e != nil {
					return e
				}
			}
		}
		if err := baseline(tx); err != nil {
			return err
		}
		if err := trimRuns(tx); err != nil {
			return err
		}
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
		if err := tx.Create(&Policy{ID: 1, Version: 1, Roles: map[string][]string{"运维": baseActions, "观察者": {"asset.read", "relation.read"}}}).Error; err != nil {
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
	db.Model(&Run{}).Where("scope=? and status='running' and heartbeat IS NULL and started<?", s.ID, time.Now().Add(-4*time.Hour)).Update("status", "expired")
	if e := db.Create(&run).Error; e != nil {
		return run, e
	}
	return execute(db, s, fetch, run)
}
func execute(db *gorm.DB, s Scope, fetch collector.Fetch, run Run) (Run, error) {
	return executeReported(db, s, fetch, run, startReport(db, s, run))
}
func executeReported(db *gorm.DB, s Scope, fetch collector.Fetch, run Run, reporter *runReporter) (Run, error) {
	stop := sync.OnceFunc(reporter.finish)
	defer stop()
	isHome, e := accountHome(db, s)
	var a map[string]*collector.Asset
	var c map[string]M
	if e == nil {
		a, c, run.Results, e = collector.CollectObserved(s.Provider, s.Region, fetch, isHome, reporter)
	} else {
		e = errors.New("账号级产品归属不可用")
	}
	var held map[string]bool
	if e == nil && !s.Demo {
		reporter.stage("复核缺失资源")
		probe := func(op string, args M) (M, error) {
			reporter.Request(collector.Ops[op].Service, op, 1)
			return fetch(op, args)
		}
		held, e = verifyMissing(db, s, probe, a, c, run.Results)
	}
	if e == nil {
		reporter.stage("计算关系并写入数据库")
	}
	stop()
	progress, _ := reporter.snapshot()
	run.Progress = &progress
	if e == nil {
		reporter.write(db, run.ID, progress, run.Results)
	}
	now := time.Now().UTC()
	run.Heartbeat = &now
	run.Finished = &now
	run.Counts = c
	if e == nil {
		e = db.Transaction(func(tx *gorm.DB) error {
			var hold Run
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("status='running'").First(&hold, run.ID).Error; err != nil {
				return err
			}
			if err := publish(tx, run, a, held); err != nil {
				return err
			}
			progress.stage("发布完成")
			run.Finished = &progress.Updated
			run.Status = "complete"
			return tx.Save(&run).Error
		})
	}
	if e != nil {
		if progress.VerifiedBy != "" {
			progress.stage("已读取云端数据，未发布")
		} else {
			progress.stage("未取得可用清单")
		}
		run.Finished = &progress.Updated
		run.Status = "failed"
		run.Error = "未能写入资产清单，保留原有数据。请检查数据库与 Worker 日志。"
		if a == nil {
			run.Error = e.Error()
			if progress.VerifiedBy != "" {
				run.Error = "已通过云端读取验证，但没有完整的产品清单可发布。"
			}
		}
		db.Model(&Run{}).Where("id=? AND status='running'", run.ID).Updates(&run)
	}
	cleanRuns(db)
	log.Printf("%s status=%s elapsed=%s", reporter.prefix, run.displayStatus(), time.Since(run.Started).Round(time.Millisecond))
	return run, e
}
func recreated(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	x, xe := time.Parse(time.RFC3339Nano, a)
	y, ye := time.Parse(time.RFC3339Nano, b)
	return xe == nil && ye == nil && !x.Equal(y)
}
func publish(tx *gorm.DB, run Run, items map[string]*collector.Asset, held map[string]bool) error {
	for op := range run.Counts {
		spec := collector.Ops[op]
		if collector.Global(spec.Provider, spec.Product) {
			if err := home(tx, run.Scope); err != nil {
				return err
			}
			break
		}
	}

	var prev []Resource
	previousRows, err := previous(tx, run.Scope)
	if err != nil {
		return err
	}
	if e := tx.Omit("Paths", "PathCounts", "Summary").Where("scope=?", run.Scope).Find(&prev).Error; e != nil {
		return e
	}
	old := map[string]Resource{}
	bySlot := map[string][]Resource{}
	incoming := map[string]int{}
	total, seen := map[string]int{}, map[string]int{}
	group := func(p, k string) string { return p + "/" + k }
	for _, r := range prev {
		old[r.Key] = r
		key := slot(r.Key, r.Fields)
		bySlot[key] = append(bySlot[key], r)
		total[group(r.Product, r.Kind)]++
	}
	for k, x := range items {
		incoming[slot(k, x.Fields)]++
		seen[group(x.Product, x.Kind)]++
	}
	tombs := map[string][]Resource{}
	for _, v := range previousRows {
		if v.Archived {
			r := v.Data
			r.Key = v.Identity
			k := slot(r.Key, r.Fields)
			tombs[k] = append(tombs[k], r)
		}
	}
	var archived []Resource
	restored := map[string]bool{}
	generation := map[string]uint{}
	ids := map[string]string{}
	for k, x := range items {
		key := slot(k, x.Fields)
		r := old[k]
		if r.ID == "" && incoming[key] == 1 && len(bySlot[key]) == 1 {
			r = bySlot[key][0]
			delete(old, r.Key)
		}
		created := txt(x.Fields["created_at"])
		if r.ID == "" && len(bySlot[key]) == 0 && incoming[key] == 1 {
			for _, z := range tombs[key] {
				if created != "" && txt(z.Fields["created_at"]) == created || len(tombs[key]) == 1 && (created == "" || txt(z.Fields["created_at"]) == "") {
					r = z
					restored[r.ID] = true
				}
				generation[k] = max(generation[k], max(z.Generation, 1)+1)
			}
		}
		if r.ID != "" && recreated(created, txt(r.Fields["created_at"])) {
			archived = append(archived, r)
			delete(old, k)
			if err := tx.Delete(&r).Error; err != nil {
				return err
			}
			generation[k] = max(r.Generation, 1) + 1
			r = Resource{}
		}
		if r.ID == "" {
			ids[k] = uuid.NewString()
		} else {
			ids[k] = r.ID
			old[k] = r
			generation[k] = max(1, r.Generation)
		}
	}
	if e := splitChildren(tx, items, previousRows, old, ids, generation, &archived); e != nil {
		return e
	}
	var resources []Resource
	var events []Change
	record := func(id string, d M) {
		events = append(events, Change{Resource: id, Batch: run.ID, Time: *run.Finished, Diff: d})
	}
	for _, r := range archived {
		record(r.ID, M{"event": "归档", "reason": "资源或所属父资源已重建"})
	}
	edges := map[Edge]bool{}
	for k, a := range items {
		before := old[k]
		delete(old, k)
		r := Resource{Generation: max(1, generation[k]), ID: ids[k], Key: k, Scope: run.Scope, Kind: a.Kind, Product: a.Product, Native: a.ID(), Fields: a.Fields, Sources: a.Sources, Batch: run.ID}
		if before.ID == "" {
			record(r.ID, M{"event": "新增"})
		} else {
			if restored[r.ID] || before.Missing > 0 || before.Paused {
				record(r.ID, M{"event": "恢复"})
			}
			for f, v := range before.Fields {
				if _, ok := a.Fields[f]; !ok && a.Kind != "dns.record" {
					if r.Sources == nil {
						r.Sources = map[string]M{}
					}
					r.Fields[f] = v
					r.Sources[f] = before.Sources[f]
					if r.Sources[f] == nil {
						r.Sources[f] = M{}
					}
					r.Sources[f]["retained"] = true
				}
			}
			diff, metrics := M{}, M{}
			for f, v := range r.Fields {
				if norm(f, before.Fields[f]) != norm(f, v) {
					target := diff
					if runtimeField(f) {
						target = metrics
					}
					target[f] = []any{before.Fields[f], v}
				}
			}
			if a.Kind == "dns.record" {
				for f, v := range before.Fields {
					if _, ok := r.Fields[f]; !ok {
						diff[f] = []any{v, nil}
					}
				}
			}
			if len(metrics) > 0 {
				record(r.ID, M{"metrics": metrics})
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
			if dst := ids[l.Target]; dst != "" && l.Reason == "" {
				edges[Edge{r.Scope, r.ID, dst, l.Relation}] = true
			} else {
				r.Unresolved = append(r.Unresolved, l)
			}
		}
		resources = append(resources, r)
	}
	for _, r := range old {
		// An empty parent inventory completes its settings group without issuing per-instance calls.
		if op := collector.InventoryOp(r.Product); run.Results.Held(r.Product, r.Kind) || op != "" && run.Counts[op] == nil && run.Results[op].Status != "ok" {
			if !r.Paused {
				record(r.ID, M{"event": "暂停采集"})
			}
			r.Paused = true
			r.Since = nil
			resources = append(resources, r)
			continue
		}
		r.Paused = false
		g := group(r.Product, r.Kind)
		if r.Missing == 0 {
			record(r.ID, M{"event": "待复核"})
		}
		n := total[g]
		lost := n - seen[g]
		if seen[g] == 0 || lost >= setting("DROP_MIN", 5, 1) && lost*100 >= n*setting("DROP_PERCENT", 20, 1) {
			r.Hold = "清单为空或数量骤降"
			r.Since = nil
			r.Missing = 1
			resources = append(resources, r)
			continue
		}
		if r.Since == nil {
			r.Since = run.Finished
			r.Missing = 0
		}
		r.Hold = ""
		r.Missing++
		if held[r.ID] {
			r.Hold = "详情接口未确认删除"
			resources = append(resources, r)
			continue
		}
		if r.Missing >= setting("MISSING_RUNS", 3, 2) && run.Finished.Sub(*r.Since) >= time.Duration(setting("MISSING_MINUTES", 60, 0))*time.Minute {
			record(r.ID, M{"event": "归档"})
			archived = append(archived, r)
			if err := tx.Delete(&r).Error; err != nil {
				return err
			}
		} else {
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
	var links []Edge
	var observed []observedEdge
	byID := map[string]*Resource{}
	for i := range resources {
		byID[resources[i].ID] = &resources[i]
	}
	for l := range edges {
		observed = append(observed, observedEdge{l, evidenceFor(*byID[l.Src], *byID[l.Dst], l.Relation)})
		links = append(links, l)
	}
	if len(links) > 0 {
		if err := tx.CreateInBatches(observed, 500).Error; err != nil {
			return err
		}
	}
	if err := observeIdle(tx, run, resources, links); err != nil {
		return err
	}
	return saveHistory(tx, run, resources, archived, links, pages, previousRows, events, false)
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
	var managed int64
	if db.Model(&CloudCredential{}).Where("provider=? AND account=?", s.Provider, s.Account).Count(&managed).Error != nil || managed != 0 {
		return s, nil, errors.New("account uses managed credentials")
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

func (r Run) displayStatus() string {
	if r.Status == "failed" && r.Progress != nil && r.Progress.VerifiedBy != "" {
		return "unpublished"
	}
	if r.Status == "complete" {
		if r.Error != "" {
			return "partial"
		} // Historical rows.
		for _, result := range r.Results {
			if result.Status == "failed" {
				return "partial"
			}
		}
	}
	return r.Status
}
