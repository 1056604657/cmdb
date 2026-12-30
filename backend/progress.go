package main

import (
	"context"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/1056604657/cmdb/backend/collector"
	"gorm.io/gorm"
)

type productEvent struct {
	At      time.Time `json:"at"`
	Key     string    `json:"key,omitempty"`
	Message string    `json:"message,omitempty"`
}
type CollectionProgress struct {
	VerifiedBy string         `json:"verified_by,omitempty"`
	Awaiting   bool           `json:"awaiting,omitempty"`
	Recent     []productEvent `json:"recent,omitempty"`
	Stage      string         `json:"stage"`
	Product    string         `json:"product,omitempty"`
	API        string         `json:"api,omitempty"`
	PageNumber int            `json:"page,omitempty"`
	Requests   int            `json:"requests"`
	Pages      int            `json:"pages"`
	Records    int            `json:"records"`
	Updated    time.Time      `json:"updated"`
}

// Only catalog labels, counters and sanitized results may enter this bounded log.
// Raw request arguments, provider replies and upstream errors are never recorded.
func (p *CollectionProgress) event(key, message string) {
	p.Updated = time.Now().UTC()
	p.Recent = append(p.Recent, productEvent{At: p.Updated, Key: key, Message: message})
	if len(p.Recent) > 40 {
		p.Recent = p.Recent[len(p.Recent)-40:]
	}
}

func (p *CollectionProgress) stage(name string) {
	p.Stage, p.Product, p.API, p.PageNumber, p.Awaiting = name, "", "", 0, false
	p.event("", name)
}

func queuedProgress() *CollectionProgress {
	p := &CollectionProgress{}
	p.stage("已提交，等待 Worker 领取")
	return p
}

// The collector never waits on the database for individual cloud requests.
type runReporter struct {
	mu         sync.Mutex
	progress   CollectionProgress
	results    collector.Report
	source     string
	prefix     string
	stop, done chan struct{}
}

func (r *runReporter) Request(product, source string, page int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &r.progress
	if p.Stage != "复核缺失资源" {
		p.Stage = "采集云资源"
	}
	p.Product = product
	p.API = collector.Ops[source].Label
	if p.API == "" {
		p.API = source
	}
	p.PageNumber = page
	p.Requests++
	p.Awaiting = true
	p.event("", fmt.Sprintf("请求 #%d · %s · %s · 第 %d 页", p.Requests, product, p.API, page))
	if r.source != source {
		log.Printf("%s request=%d product=%q api=%q page=%d", r.prefix, p.Requests, product, p.API, page)
	}
	r.source = source
}
func (r *runReporter) retry(message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &r.progress
	p.event("", fmt.Sprintf("请求 #%d · %s · %s", p.Requests, p.API, message))
	log.Printf("%s request=%d api=%q retry=%q", r.prefix, p.Requests, p.API, message)
}

func (r *runReporter) Page(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &r.progress
	p.Pages++
	p.Records += n
	p.Awaiting = false
	p.event("", fmt.Sprintf("响应 #%d · %s · %d 条", p.Requests, p.API, n))
	// A validated product response, even an empty list, proves read access.
	// Region catalogs and deletion probes are not inventory evidence.
	if p.VerifiedBy == "" && r.source != "" && r.source != "bregions" && r.source != "vregions" {
		p.VerifiedBy = p.Product
		p.event("", "凭据已验证 · "+p.Product)
	}
}
func (r *runReporter) Product(key string, v collector.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results[key] = v
	r.progress.Awaiting = false
	if v.Status != "home" {
		r.progress.event(key, "")
	}
	log.Printf("%s product=%q status=%s count=%d api=%q reason=%q", r.prefix, v.Label, v.Status, v.Count, v.API, v.Reason)
}
func (r *runReporter) stage(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &r.progress
	p.stage(name)
	log.Printf("%s stage=%q requests=%d pages=%d records=%d", r.prefix, name, p.Requests, p.Pages, p.Records)
}
func (r *runReporter) snapshot() (CollectionProgress, collector.Report) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.progress
	p.Recent = slices.Clone(p.Recent)
	return p, maps.Clone(r.results)
}
func (r *runReporter) write(db *gorm.DB, id uint, p CollectionProgress, results collector.Report) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	now := time.Now().UTC()
	err := db.WithContext(ctx).Model(&Run{}).Where("id=? AND status='running'", id).
		Select("Progress", "Heartbeat", "Results").Updates(&Run{Progress: &p, Heartbeat: &now, Results: results}).Error
	if err != nil {
		log.Printf("%s progress_write_failed", r.prefix)
	}
	return err == nil
}
func startReport(db *gorm.DB, s Scope, run Run) *runReporter {
	r := &runReporter{results: collector.Report{}, prefix: fmt.Sprintf("collection batch=%d scope=%d provider=%s region=%s", run.ID, s.ID, s.Provider, s.Region), stop: make(chan struct{}), done: make(chan struct{})}
	if run.Progress != nil {
		r.progress.Recent = slices.Clone(run.Progress.Recent)
	}
	r.stage("Worker 已领取，准备采集")
	initial, _ := r.snapshot()
	r.write(db, run.ID, initial, nil)
	go func() {
		defer close(r.done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		last, logged := time.Time{}, initial.Updated
		for {
			select {
			case <-r.stop:
				return
			case now := <-ticker.C:
				p, results := r.snapshot()
				heartbeat := now.Sub(logged) >= 10*time.Second
				if heartbeat {
					log.Printf("%s stage=%q product=%q api=%q page=%d requests=%d pages=%d records=%d idle=%s", r.prefix, p.Stage, p.Product, p.API, p.PageNumber, p.Requests, p.Pages, p.Records, now.Sub(p.Updated).Round(time.Second))
					logged = now
				}
				if heartbeat || !p.Updated.Equal(last) {
					if r.write(db, run.ID, p, results) {
						last = p.Updated
					} else {
						last = time.Time{}
					}
				}
			}
		}
	}()
	return r
}
func (r *runReporter) finish() {
	close(r.stop)
	<-r.done
}

// Skip rows already locked by an atomic publication. Legacy workers did not
// emit heartbeats, so keep the previous four-hour timeout for those runs.
func expireInterrupted(db *gorm.DB) {
	res := db.Exec(`UPDATE runs SET status='expired', finished=now(), error='Worker 心跳中断或旧批次超时，未发布，请检查 Worker 后重新采集'
 WHERE id IN (SELECT id FROM runs WHERE status='running' AND
 ((heartbeat IS NOT NULL AND heartbeat < now()-interval '5 minutes') OR
 (heartbeat IS NULL AND started < now()-interval '4 hours')) FOR UPDATE SKIP LOCKED)`)
	if res.Error != nil {
		log.Print("collection recovery check failed")
	} else if res.RowsAffected > 0 {
		log.Printf("collection expired=%d", res.RowsAffected)
	}
}

func recoverRuns() {
	for {
		expireInterrupted(db)
		cleanRuns(db)
		time.Sleep(time.Minute)
	}
}
