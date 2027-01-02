package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SecurityFeed struct {
	Key                      string `gorm:"primaryKey"`
	Revision, State, Message string
	Attempt, Published       time.Time
	Rules, Skipped           int
	Data                     []byte `json:"-"`
}
type SecurityFinding struct {
	ID                                                      uint
	ResourceID                                              string `gorm:"index"`
	TaskID                                                  uint
	FeedRevision                                            string
	Name, Installed, Arch, Fixed, Channel, Severity, Notice string
	CVEs                                                    []string `gorm:"serializer:json;type:jsonb;column:cves"`
}

func (f SecurityFeed) current() bool {
	return f.Revision != "" && time.Since(f.Published) < 48*time.Hour && f.State == "ready"
}
func storeBulletin(key string, b bulletin) error {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if e := json.NewEncoder(z).Encode(b.Rules); e != nil {
		return e
	}
	if e := z.Close(); e != nil {
		return e
	}
	if buf.Len() == 0 || len(b.Rules) == 0 {
		return errors.New("empty feed")
	}
	now := time.Now()
	return db.Save(&SecurityFeed{Key: key, Revision: digest(buf.String()), Attempt: now, Published: now, State: "ready", Rules: len(b.Rules), Skipped: b.Skipped, Data: buf.Bytes()}).Error
}
func ruleIndex(data []byte) (map[string][]patchRule, error) {
	z, e := gzip.NewReader(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	defer z.Close()
	var rules []patchRule
	if e = json.NewDecoder(z).Decode(&rules); e != nil {
		return nil, e
	}
	index := map[string][]patchRule{}
	for _, rule := range rules {
		index[rule.Name] = append(index[rule.Name], rule)
	}
	return index, nil
}
func evaluate(inv SecurityInventory, pkgs []InstalledPackage, index map[string][]patchRule, revision string) []SecurityFinding {
	var hits []SecurityFinding
	for _, p := range pkgs {
		seen := map[string]bool{}
		for _, r := range index[p.Name] {
			if r.Arch != "" && p.Arch != r.Arch {
				continue
			}
			if r.Module == "" && p.Module != "" || r.Module != "" && !strings.HasPrefix(p.Module, r.Module+":") {
				continue
			}
			if inv.Manager == "rpm" {
				el := elRelease.FindStringSubmatch(p.Release)
				if len(el) < 2 || el[1] != strings.Split(inv.Version, ".")[0] {
					continue
				}
			}
			if n, e := versionOrder(inv.Manager, p.Version, r.Fixed); e != nil || n >= 0 {
				continue
			}
			k := r.Notice + "@" + r.Fixed
			if seen[k] {
				continue
			}
			seen[k] = true
			hits = append(hits, SecurityFinding{ResourceID: inv.ResourceID, TaskID: inv.TaskID, FeedRevision: revision, Name: p.Name, Arch: p.Arch, Installed: p.Version, Fixed: r.Fixed, Channel: r.Channel, Severity: strings.ToLower(r.Severity), Notice: r.Notice, CVEs: r.CVEs})
		}
	}
	return hits
}

func assessInventory(inv SecurityInventory, revision string, index map[string][]patchRule) error {
	var pkgs []InstalledPackage
	if e := db.Where("snapshot_id=?", inv.SnapshotID).Find(&pkgs).Error; e != nil {
		return e
	}
	if len(pkgs) != inv.Total || len(pkgs) == 0 {
		return nil
	}
	hits := evaluate(inv, pkgs, index, revision)
	return db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&SecurityInventory{}).Where("resource_id=? AND task_id=? AND EXISTS (SELECT 1 FROM security_feeds WHERE key=? AND revision=?)", inv.ResourceID, inv.TaskID, inv.Feed, revision).Updates(M{"assessed": revision, "evaluated_at": time.Now()})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		if e := tx.Where("resource_id=?", inv.ResourceID).Delete(&SecurityFinding{}).Error; e != nil {
			return e
		}
		if len(hits) > 0 {
			return tx.CreateInBatches(hits, 250).Error
		}
		return nil
	})
}
func processFeed(key string, get sourceGet) error {
	if key == "" {
		return nil
	}
	if e := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&SecurityFeed{Key: key, State: "queued"}).Error; e != nil {
		return e
	}
	now := time.Now()
	res := db.Model(&SecurityFeed{}).Where("key=? AND (state='queued' OR (state='ready' AND published<?) OR (state<>'ready' AND attempt<?))", key, now.Add(-24*time.Hour), now.Add(-15*time.Minute)).Updates(M{"attempt": now, "state": "syncing", "message": ""})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		b, e := downloadBulletin(key, get)
		if e == nil {
			e = storeBulletin(key, b)
		}
		if e != nil {
			log.Printf("security feed %s: %v", key, e)
			if err := db.Model(&SecurityFeed{}).Where("key=?", key).Updates(M{"state": "failed", "message": "同步失败，保留上次成功公告。请检查外网、证书及文件格式。"}).Error; err != nil {
				return err
			}
		}
	}
	var f SecurityFeed
	if e := db.Omit("Data").Where("key=?", key).Take(&f).Error; e != nil {
		return e
	}
	if f.Revision == "" {
		return nil
	}
	var inventories []SecurityInventory
	if e := db.Where("feed=? AND assessed IS DISTINCT FROM ?", key, f.Revision).Find(&inventories).Error; e != nil || len(inventories) == 0 {
		return e
	}
	if e := db.Where("key=?", key).Take(&f).Error; e != nil {
		return e
	}
	if digest(string(f.Data)) != f.Revision {
		return errors.New("cached bulletin damaged")
	}
	index, e := ruleIndex(f.Data)
	if e != nil {
		return e
	}
	for _, inv := range inventories {
		if e = assessInventory(inv, f.Revision, index); e != nil {
			return e
		}
	}
	return nil
}
func securityLoop() {
	for {
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Println("security evaluation interrupted")
				}
			}()
			var old []SecurityInventory
			if err := db.Select("resource_id", "os", "version", "codename", "manager", "arch").Where("feed IS NULL").Limit(500).Find(&old).Error; err != nil {
				log.Print(err)
				return
			}
			for _, inv := range old {
				if err := db.Model(&SecurityInventory{}).Where("resource_id=? AND feed IS NULL", inv.ResourceID).Updates(M{"feed": feedKey(inv), "assessed": ""}).Error; err != nil {
					log.Print(err)
					return
				}
			}
			var keys []string
			if err := db.Model(&SecurityInventory{}).Distinct("feed").Where("feed <> ''").Pluck("feed", &keys).Error; err != nil {
				log.Print(err)
				return
			}
			for _, key := range keys {
				if e := processFeed(key, publicData); e != nil {
					log.Print(e)
				}
			}
		}()
		time.Sleep(30 * time.Second)
	}
}
func securitySources(c *gin.Context) {
	q := securityQuery(c, false)
	if q == nil {
		return
	}
	u := who(c)
	if c.Request.Method == "POST" {
		q = q.Where("r.scope IN ?", allowedFeedScopes(u))
	}
	var keys []string
	must(q.Distinct("i.feed").Where("i.feed<>''").Pluck("i.feed", &keys).Error)
	if c.Request.Method == "POST" {
		if !u.Admin || len(allowedFeedScopes(u)) == 0 {
			fail(c, 403)
			return
		}
		var body struct{ Key string }
		if c.ShouldBindJSON(&body) != nil || !slices.Contains(keys, body.Key) {
			fail(c, 400)
			return
		}
		must(db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&SecurityFeed{Key: body.Key, State: "queued"}).Error; e != nil {
				return e
			}
			if e := tx.Model(&SecurityFeed{}).Where("key=? AND state<>'syncing'", body.Key).Update("state", "queued").Error; e != nil {
				return e
			}
			return tx.Create(&Audit{Actor: u.Name, Action: "security.sync " + body.Key}).Error
		}))
		c.JSON(202, M{"queued": true})
		return
	}
	var sources []SecurityFeed
	must(db.Omit("Data").Where("key IN ?", keys).Order("key").Find(&sources).Error)
	c.JSON(200, M{"items": sources})
}

func securityFindings(c *gin.Context) {
	q := securityQuery(c, false)
	if q == nil {
		return
	}
	q = q.Joins("JOIN security_findings f ON f.resource_id=i.resource_id AND f.task_id=i.task_id AND f.feed_revision=i.assessed").Joins("JOIN security_feeds s ON s.key=i.feed")
	if v := c.Query("scope"); v != "" {
		q = q.Where("r.scope::text=?", v)
	}
	if v := c.Query("host"); v != "" {
		q = q.Where("r.id=?", v)
	}
	if v := c.Query("severity"); v != "" {
		q = q.Where("f.severity=?", v)
	}
	if v := strings.TrimSpace(c.Query("q")); v != "" {
		q = q.Where("concat_ws(' ',r.name,r.native,r.fields->>'private_ip',f.name,f.notice,f.cves::text) ILIKE ?", "%"+v+"%")
	}
	var rows []struct {
		SecurityFinding           `gorm:"embedded"`
		Scope                     uint
		Host, Native, OS, Version string
		ReceivedAt                time.Time
		Stale                     bool
	}
	q = q.Select(`f.*,r.name AS host,r.native,r.scope,i.os,i.version,i.received_at,
 (s.state<>'ready' OR s.revision<>i.assessed OR s.published<now()-interval '48 hours' OR i.received_at<now()-interval '36 hours'
 OR (SELECT state FROM auto_tasks WHERE resource_id=r.id AND generation=r.generation AND operation='security_inspect' ORDER BY id DESC LIMIT 1) IS DISTINCT FROM 'success') AS stale`)
	securityPage(c, q, "CASE f.severity WHEN 'critical' THEN 1 WHEN 'important' THEN 2 WHEN 'high' THEN 2 WHEN 'medium' THEN 3 WHEN 'moderate' THEN 3 ELSE 4 END, f.id", &rows)
}
func allowedFeedScopes(u principal) []uint {
	ids := u.scopes("security.feed.manage")
	return slices.DeleteFunc(ids, func(id uint) bool { return !slices.Contains(u.Perm[id], "security.read") })
}
