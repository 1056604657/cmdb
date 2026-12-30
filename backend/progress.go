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
	At  time.Time `json:"at"`
	Key string    `json:"key"`
}
type CollectionProgress struct {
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

// The collector never waits on the database for individual cloud requests.
type runReporter struct {
	mu         sync.Mutex
	progress   CollectionProgress
	results    collector.Report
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
	p.Updated = time.Now().UTC()
}
func (r *runReporter) Page(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.progress.Pages++
	r.progress.Records += n
	r.progress.Updated = time.Now().UTC()
}
func (r *runReporter) Product(key string, v collector.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results[key] = v
	if v.Status != "home" {
		r.progress.Recent = append(r.progress.Recent, productEvent{time.Now().UTC(), key})
		if len(r.progress.Recent) > 10 {
			r.progress.Recent = r.progress.Recent[1:]
		}
	}
	r.progress.Updated = time.Now().UTC()
	log.Printf("%s product=%q status=%s count=%d api=%q reason=%q", r.prefix, v.Label, v.Status, v.Count, v.API, v.Reason)
}
func (r *runReporter) stage(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &r.progress
	p.Stage, p.Product, p.API, p.PageNumber, p.Updated = name, "", "", 0, time.Now().UTC()
	log.Printf("%s stage=%q requests=%d pages=%d records=%d", r.prefix, name, p.Requests, p.Pages, p.Records)
}
func (r *runReporter) snapshot() (CollectionProgress, collector.Report) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.progress
	p.Recent = slices.Clone(p.Recent)
	return p, maps.Clone(r.results)
}
func (r *runReporter) write(db *gorm.DB, id uint, p CollectionProgress, results collector.Report) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	now := time.Now().UTC()
	err := db.WithContext(ctx).Model(&Run{}).Where("id=? AND status='running'", id).
		Select("Progress", "Heartbeat", "Results").Updates(&Run{Progress: &p, Heartbeat: &now, Results: results}).Error
	if err != nil {
		log.Printf("%s progress_write_failed", r.prefix)
	}
}
func startReport(db *gorm.DB, s Scope, run Run) *runReporter {
	r := &runReporter{results: collector.Report{}, prefix: fmt.Sprintf("collection batch=%d scope=%d provider=%s region=%s", run.ID, s.ID, s.Provider, s.Region), stop: make(chan struct{}), done: make(chan struct{})}
	r.stage("准备采集")
	initial, _ := r.snapshot()
	r.write(db, run.ID, initial, nil)
	go func() {
		defer close(r.done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		last, logged := initial.Updated, initial.Updated
		for {
			select {
			case <-r.stop:
				return
			case now := <-ticker.C:
				p, results := r.snapshot()
				heartbeat := now.Sub(logged) >= 14*time.Second
				if heartbeat || last.Equal(initial.Updated) {
					log.Printf("%s stage=%q product=%q api=%q page=%d requests=%d pages=%d records=%d idle=%s", r.prefix, p.Stage, p.Product, p.API, p.PageNumber, p.Requests, p.Pages, p.Records, now.Sub(p.Updated).Round(time.Second))
					logged = now
				}
				if heartbeat || !p.Updated.Equal(last) {
					r.write(db, run.ID, p, results)
					last = p.Updated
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
		time.Sleep(time.Minute)
	}
}
