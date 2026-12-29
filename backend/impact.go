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
	hosts := []exposure{}
	err := db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("id,scope,batch,kind,name,missing").Where("scope IN ? AND id=?", who(c).scopes("relation.read"), c.Param("id")).Take(&root).Error; err != nil {
			return err
		}
		if root.Missing != 0 {
			return nil
		}
		var e error
		hosts, e = services(tx, root)
		if e != nil {
			return e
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
	c.JSON(200, M{"batch": root.Batch, "items": items, "truncated": truncated, "hosts": hosts[:min(len(hosts), impactLimit)], "hosts_truncated": len(hosts) > impactLimit})
}

// Path participants are not reverse references. In particular, a server behind
// a rule, and a possible source of an SNAT rule, have different evidence.
type exposure struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Service string `json:"service"`
	Team    string `json:"team"`
	Owner   string `json:"owner"`
	Basis   string `json:"basis"`
}

func services(tx *gorm.DB, r Resource) ([]exposure, error) {
	rows := []exposure{}
	err := tx.Raw(`WITH pages AS (
  SELECT paths AS entries FROM resources WHERE id=? AND scope=? AND batch=? AND path_counts IS NOT NULL
  UNION ALL
  SELECT items AS entries FROM path_pages WHERE resource=? AND scope=? AND batch=?
 ), matched AS (
  SELECT DISTINCT step->>'id' AS id,p->>'title' AS basis
  FROM pages, jsonb_array_elements(entries) p,jsonb_array_elements(p->'steps') step
  WHERE step->>'kind'='compute.instance' AND p->>'title'<>'后端健康'
  UNION SELECT ?, '当前主机' WHERE ? = 'compute.instance'
 )
 SELECT r.id,r.name,
 COALESCE(NULLIF(a.service,''),r.fields->'tags'->>'service','') AS service,
 COALESCE(NULLIF(a.team,''),r.fields->'tags'->>'team','') AS team,
 COALESCE(NULLIF(a.owner,''),r.fields->'tags'->>'owner','') AS owner,
 string_agg(DISTINCT m.basis,'、' ORDER BY m.basis) AS basis
 FROM matched m JOIN resources r ON r.id=m.id LEFT JOIN assignments a ON a.resource=r.id
 WHERE r.scope=? AND r.batch=? AND r.missing=0 AND r.kind='compute.instance'
 GROUP BY r.id,a.service,a.team,a.owner ORDER BY service,r.name,r.id LIMIT ?`,
		r.ID, r.Scope, r.Batch, r.ID, r.Scope, r.Batch, r.ID, r.Kind, r.Scope, r.Batch, impactLimit+1).Scan(&rows).Error
	return rows, err
}
