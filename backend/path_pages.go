package main

import (
	"database/sql"
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const pathSize = 12

// Keep only the first page of each relationship type inline. Further pages
// belong to the same published batch, and are replaced atomically with it.
type PathPage struct {
	Resource string `gorm:"primaryKey"`
	Title    string `gorm:"primaryKey"`
	Offset   int    `gorm:"primaryKey;autoIncrement:false"`
	Scope    uint   `gorm:"index"`
	Batch    uint
	Items    []Path `gorm:"serializer:json;type:jsonb"`
}
type pageBuilder struct {
	pages []PathPage
	tail  map[[2]string]int
}

func (b *pageBuilder) add(r *Resource, p Path) {
	n := r.PathCounts[p.Title]
	r.PathCounts[p.Title]++
	if n < pathSize {
		r.Paths = append(r.Paths, p)
		return
	}
	k := [2]string{r.ID, p.Title}
	if n%pathSize == 0 {
		b.tail[k] = len(b.pages)
		b.pages = append(b.pages, PathPage{Resource: r.ID, Title: p.Title, Offset: n, Scope: r.Scope, Batch: r.Batch})
	}
	page := &b.pages[b.tail[k]]
	page.Items = append(page.Items, p)
}

func pathPage(c *gin.Context) {
	offset, e := strconv.Atoi(c.Query("offset"))
	batch, err := strconv.ParseUint(c.Query("batch"), 10, 64)
	title := c.Query("title")
	if err != nil || e != nil || offset < pathSize || offset%pathSize != 0 || title == "" {
		fail(c, 400)
		return
	}
	var out M
	stale := errors.New("stale graph")
	err = db.Transaction(func(tx *gorm.DB) error {
		var root Resource
		if e := tx.Select("scope,id,batch,path_counts").Where("scope IN ? AND id=?", who(c).scopes("relation.read"), c.Param("id")).Take(&root).Error; e != nil {
			return e
		}
		if uint64(root.Batch) != batch {
			return stale
		}
		var p PathPage
		if e := tx.Where("scope=? AND resource=? AND batch=? AND title=? AND \"offset\"=?", root.Scope, root.ID, root.Batch, title, offset).Take(&p).Error; e != nil {
			return e
		}
		out = M{"items": p.Items, "total": root.PathCounts[title], "batch": root.Batch, "profiles": profiles(tx, root, p.Items, nil)}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if errors.Is(err, stale) {
		fail(c, 409)
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 404)
		return
	}
	must(err)
	c.JSON(200, out)
}
