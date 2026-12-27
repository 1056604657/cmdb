package main

import (
	"database/sql"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Return one shortest reverse-reference chain per resource. Render in reference
// direction, from the dependent to the selected object. Never walk inferred links.
type dependency struct {
	Depth int    `json:"depth"`
	Steps []Step `json:"steps"`
}

const impactLimit = 200

func impact(c *gin.Context) {
	var root Resource
	items := []dependency{}
	truncated := false
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("id,scope,batch,kind,name,missing").Where("scope IN ? AND id=?", who(c).scopes("relation.read"), c.Param("id")).Take(&root).Error; err != nil {
			return err
		}
		if root.Missing != 0 {
			return nil
		}
		frontier := []string{root.ID}
		seen := []string{root.ID}
		paths := map[string][]Step{root.ID: {{ID: root.ID, Name: root.Name, Kind: root.Kind}}}
		for level := 1; level <= 3 && len(frontier) > 0; level++ {
			var rows []struct{ ID, Name, Kind, Dst, Relation string }
			err := tx.Raw(`SELECT DISTINCT ON (r.id) r.id,r.name,r.kind,e.dst,e.relation
 FROM edges e JOIN resources r ON r.id=e.src AND r.scope=e.scope
 WHERE e.scope=? AND r.batch=? AND r.missing=0 AND e.dst IN ? AND r.id NOT IN ?
 ORDER BY r.id,e.dst,e.relation LIMIT ?`, root.Scope, root.Batch, frontier, seen, impactLimit-len(items)+1).Scan(&rows).Error
			if err != nil {
				return err
			}
			frontier = nil
			for _, row := range rows {
				if len(items) == impactLimit {
					truncated = true
					return nil
				}
				path := append([]Step{{ID: row.ID, Name: row.Name, Kind: row.Kind}}, paths[row.Dst]...)
				path[1].Via = row.Relation
				paths[row.ID] = path
				items = append(items, dependency{level, path})
				seen = append(seen, row.ID)
				frontier = append(frontier, row.ID)
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err == gorm.ErrRecordNotFound {
		fail(c, 404)
		return
	}
	must(err)
	c.JSON(200, M{"batch": root.Batch, "items": items, "truncated": truncated})
}
