package main

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"slices"
	"time"
)

type SecurityBaseline struct {
	ResourceID                string `gorm:"primaryKey"`
	Scope, Generation, TaskID uint
	Results                   map[string]string `gorm:"serializer:json;type:jsonb"`
	CheckedAt                 time.Time
	Failed, Unknown, Passed   int
}

func saveBaseline(tx *gorm.DB, inv SecurityInventory, raw map[string]string) error {
	b := SecurityBaseline{ResourceID: inv.ResourceID, TaskID: inv.TaskID, Scope: inv.Scope, Generation: inv.Generation, CheckedAt: inv.ReceivedAt, Results: map[string]string{}}
	for _, id := range []string{"SSH-01", "SSH-02", "ACC-01", "ACC-02", "FILE-01", "FILE-02", "MAC-01", "MAC-02", "FW-01", "TIME-01", "AUDIT-01"} {
		v := raw[id]
		switch v {
		case "pass":
			b.Passed++
		case "fail":
			b.Failed++
		case "na":
			if !(id == "MAC-01" && inv.OS == "ubuntu" || id == "MAC-02" && inv.OS == "rocky") {
				v = "unknown"
				b.Unknown++
			}
		default:
			v = "unknown"
			b.Unknown++
		}
		b.Results[id] = v
	}
	return tx.Save(&b).Error
}
func baselineList(c *gin.Context) {
	q := securityQuery(c, false)
	if q == nil {
		return
	}
	u := who(c)
	ids := u.scopes("security.baseline.read")
	ids = slices.DeleteFunc(ids, func(id uint) bool { return !slices.Contains(u.Perm[id], "security.read") })
	if len(ids) == 0 {
		fail(c, 403)
		return
	}
	q = q.Where("r.scope IN ?", ids).Joins("JOIN security_baselines b ON r.id=b.resource_id AND r.scope=b.scope AND r.generation=b.generation")
	if v := c.Query("host"); v != "" {
		q = q.Where("r.id=?", v)
	}
	if v := c.Query("scope"); v != "" {
		q = q.Where("r.scope::text=?", v)
	}
	if v := c.Query("q"); v != "" {
		q = q.Where("concat_ws(' ',r.name,r.native,r.fields->>'private_ip') ILIKE ?", "%"+v+"%")
	}
	var rows []struct {
		SecurityBaseline `gorm:"embedded"`
		Host, Native, OS string
	}
	securityPage(c, q.Select("b.*,r.name AS host,r.native,i.os"), "b.failed DESC,b.unknown DESC,r.id", &rows)
}

func securitySummary(c *gin.Context) {
	q := securityQuery(c, false)
	if q == nil {
		return
	}
	if v := c.Query("scope"); v != "" {
		q = q.Where("r.scope::text=?", v)
	}
	var stat struct{ Hosts, Inventoried, Assessed, Impacted, Pending, Unsupported, Stale int }
	must(q.Joins("LEFT JOIN security_feeds s ON s.key=i.feed").Select(`
 count(*) hosts,count(i.task_id) inventoried,
 count(*) FILTER(WHERE i.assessed<>'' AND i.assessed=s.revision) assessed,
 count(*) FILTER(WHERE i.task_id IS NOT NULL AND coalesce(i.feed,'')='') unsupported,
 count(*) FILTER(WHERE i.feed<>'' AND (i.assessed='' OR i.assessed IS DISTINCT FROM s.revision)) pending,
 count(*) FILTER(WHERE i.received_at<now()-interval '36 hours' OR s.state='failed' OR s.published<now()-interval '48 hours') stale,
 count(*) FILTER(WHERE EXISTS(SELECT 1 FROM security_findings f WHERE f.resource_id=r.id AND f.task_id=i.task_id AND f.feed_revision=i.assessed)) impacted`).Scan(&stat).Error)
	c.JSON(200, stat)
}
