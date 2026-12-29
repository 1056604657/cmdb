package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"slices"
	"strconv"
	"time"
)

func timeline(c *gin.Context) {
	n, e := strconv.ParseUint(c.Param("id"), 10, 32)
	scope := uint(n)
	p := who(c).Perm[scope]
	has := func(a string) bool { return slices.Contains(p, a) }
	mode := c.DefaultQuery("mode", "events")
	quality := mode == "quality" || mode == "export"
	if e != nil || !has("asset.read") || quality && !has("coverage.read") || !quality && !has("asset.history.read") {
		fail(c, 404)
		return
	}
	var in struct {
		Batch  uint       `form:"batch"`
		Before uint       `form:"before"`
		Page   int        `form:"page"`
		From   *time.Time `form:"from"`
		To     *time.Time `form:"to"`
		At     *time.Time `form:"at"`
	}
	if c.ShouldBindQuery(&in) != nil || in.Page < 0 || in.Page > 1000000 {
		fail(c, 400)
		return
	}
	if in.From != nil && in.To != nil && in.From.After(*in.To) {
		fail(c, 400)
		return
	}
	if quality {
		var runs = []Run{}
		q := db.Where("scope=?", scope)
		if in.Batch != 0 {
			q = q.Where("id=?", in.Batch)
		}
		must(q.Order("id desc").Limit(30).Find(&runs).Error)
		var result = []M{}
		revisions := map[uint]Release{}
		if mode != "export" {
			var releaseRows []Release
			ids := []uint{}
			for _, r := range runs {
				ids = append(ids, r.ID)
			}
			must(db.Where("scope=? and batch in ?", scope, ids).Find(&releaseRows).Error)
			for _, r := range releaseRows {
				revisions[r.Batch] = r
			}
		}
		for _, r := range runs {
			counts := map[string]M{}
			for k, x := range r.Counts {
				if _, ok := collector.Ops[k]; !ok {
					continue
				}
				d := M{}
				for _, f := range []string{"pages", "calls", "records", "duration_ms"} {
					if v, ok := x[f].(float64); ok {
						d[f] = v
					}
				}
				if mode != "export" {
					d["status"] = x["status"]
					d["label"] = collector.Ops[k].Label
				}
				counts[k] = d
			}
			if mode == "export" {
				result = append(result, M{"counts": counts})
				continue
			}
			rel := revisions[r.ID]
			result = append(result, M{"batch": r.ID, "status": r.displayStatus(), "started": r.Started, "error": r.Error, "counts": counts, "release": rel})
		}
		c.JSON(200, M{"items": result})
		return
	}
	releases := db.Where("scope=?", scope)
	if in.At != nil {
		releases = releases.Where("published<=?", *in.At)
	}
	if mode == "batches" {
		var rows = []Release{}
		if in.Batch > 0 {
			releases = releases.Where("batch<=?", in.Batch)
		}
		if in.Before > 0 {
			releases = releases.Where("batch<?", in.Before)
		}
		must(releases.Omit("Products", "Protected", "Changed").Order("batch desc").Limit(200).Find(&rows).Error)
		c.JSON(200, M{"items": rows})
		return
	}
	if in.Batch != 0 || in.At != nil {
		var release Release
		if in.Batch != 0 {
			releases = releases.Where("batch=?", in.Batch)
		}
		if releases.Order("batch desc").Take(&release).Error != nil {
			fail(c, 404)
			return
		}
		in.Batch = release.Batch
	}
	active := func() *gorm.DB {
		return db.Model(&Edition{}).Where("scope=? and first<=? and (until=0 or until>?)", scope, in.Batch, in.Batch)
	}
	if mode == "snapshot" && in.Batch > 0 && c.Query("id") != "" {
		var v Edition
		must(active().Where("resource=?", c.Query("id")).Find(&v).Error)
		if v.ID == 0 {
			c.JSON(200, M{"absent": true, "batch": in.Batch})
			return
		}
		r := v.Data
		r.Batch = in.Batch
		markFields(&r)
		if !has("asset.evidence.read") {
			r.Sources = nil
		}
		out := M{"asset": r, "owner": v.Owner, "archived": v.Archived, "first": v.First, "batch": in.Batch}
		if r.Missing > 0 || v.Archived || r.Paused {
			out["last_seen"] = v.LastSeen
		}
		if !has("relation.read") {
			r.Paths = nil
			r.Unresolved = nil
			r.PathCounts = nil
			out["asset"] = r
		} else {
			ids := []string{}
			for _, d := range v.Links {
				ids = append(ids, d.ID)
			}
			type node struct {
				Resource string `json:"resource"`
				Name     string `json:"name"`
				Product  string `json:"product"`
				Kind     string `json:"kind"`
				Fields   M      `json:"fields" gorm:"serializer:json;type:jsonb"`
			}
			var nodes = []node{}
			if len(ids) > 0 {
				must(active().Select("resource,data->>'name' as name,data->>'kind' as kind,data->>'product' as product,data->'fields' as fields").Where("resource in ?", ids).Find(&nodes).Error)
			}
			if !has("asset.evidence.read") {
				for i := range v.Links {
					v.Links[i].redact()
				}
			}
			out["links"] = v.Links
			out["nodes"] = nodes
		}
		c.JSON(200, out)
		return
	}
	q := db.Table("editions e").Where("e.scope=?", scope)
	fields := "e.resource, e.data->>'name' as name,e.data->>'native_id' as native,e.data->>'product' as product,e.data->>'kind' as kind,e.last_seen,e.archived"
	switch mode {
	case "events":
		q = q.Joins("join changes c on c.resource=e.resource and e.first<=c.batch and (e.until=0 or c.batch<e.until)").Joins("join releases b on b.batch=c.batch and b.scope=e.scope")
		if !has("relation.read") {
			q = q.Where("not jsonb_exists(c.diff,'target')")
		}
		if in.Batch != 0 {
			q = q.Where("c.batch=?", in.Batch)
		}
		if in.From != nil {
			q = q.Where("c.time>=?", in.From)
		}
		if in.To != nil {
			q = q.Where("c.time<=?", in.To)
		}
		if k := c.Query("risk"); k != "" {
			q = q.Where("c.risk=?", k)
		}
		if k := c.Query("field"); k != "" {
			q = q.Where("jsonb_exists(c.diff->'fields',?) or jsonb_exists(c.diff->'metrics',?)", k, k)
		}

		q = q.Order("c.time desc,c.id desc")
	case "archive", "assets":
		if in.Batch == 0 {
			q = q.Where("e.until=0")
		} else {
			q = q.Where("e.first<=? and (e.until=0 or e.until>?)", in.Batch, in.Batch)
		}
		q = q.Where("e.archived=?", mode == "archive").Order("e.first desc,e.id desc")
		fields += ",e.first as batch,e.owner,coalesce(e.data->'sources'->'tags'->>'retained','false')='true' or e.archived or coalesce(e.data->>'paused','false')='true' or e.data->>'missing'<>'0' as retained,e.data->'fields'->'tags' as tags,e.data->>'hold' as hold"
	default:
		fail(c, 400)
		return
	}
	if k := c.Query("product"); k != "" {
		q = q.Where("e.data->>'product'=?", k)
	}
	if k := c.Query("id"); k != "" {
		q = q.Where("e.resource=?", k)
	}
	if k := c.Query("q"); k != "" {
		q = q.Where("strpos(lower(concat_ws(' ',e.resource,e.data->>'name',e.data->>'native_id',e.data->>'product',e.owner::text)),lower(?))>0", k)
	}
	type record struct {
		Resource  string     `json:"resource"`
		Name      string     `json:"name"`
		Native    string     `json:"native_id"`
		Product   string     `json:"product"`
		Kind      string     `json:"kind"`
		Risk      string     `json:"risk,omitempty"`
		Hold      string     `json:"hold,omitempty"`
		Batch     uint       `json:"batch"`
		LastSeen  uint       `json:"last_seen,omitempty"`
		Archived  bool       `json:"archived"`
		Retained  bool       `json:"retained,omitempty"`
		Time      *time.Time `json:"time,omitempty"`
		Published *time.Time `json:"published,omitempty"`
		Diff      M          `json:"diff,omitempty" gorm:"serializer:json;type:jsonb"`
		Tags      M          `json:"tags,omitempty" gorm:"serializer:json;type:jsonb"`
		Owner     Assignment `json:"owner" gorm:"serializer:json;type:jsonb"`
	}
	rows := []record{}
	// Decompress only the JSON documents on this page.
	if mode == "events" {
		window := q.Select("e.id as edition_id,c.id,c.batch,c.risk,c.time,c.diff,b.published").Offset(in.Page * 40).Limit(41)
		must(db.Table("(?) as page", window).Joins("join editions e on e.id=page.edition_id").Select(fields + ",page.batch,page.risk,page.time,page.diff,page.published").Order("page.time desc,page.id desc").Scan(&rows).Error)
	} else {
		must(q.Select(fields).Offset(in.Page * 40).Limit(41).Scan(&rows).Error)
	}
	c.JSON(200, M{"items": rows[:min(len(rows), 40)], "more": len(rows) > 40})
}
