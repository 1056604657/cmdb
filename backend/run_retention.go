package main

import (
	"log"
	"time"

	"gorm.io/gorm"
)

// A busy region can evict another region's last publication. Keep only
// the current inventory coverage and freshness needed by Atlas and cost
// analysis. No actor, error text, URLs, progress log or provider responses.
type InventoryState struct {
	Scope           uint   `gorm:"primaryKey;autoIncrement:false"`
	Slot            string `gorm:"primaryKey"`
	ID              uint   `gorm:"autoIncrement:false"`
	Finished        *time.Time
	Status          string
	Counts, Results M `gorm:"type:jsonb;serializer:json"`
}

const rankedRuns = `SELECT r.id, row_number() OVER (
 PARTITION BY s.provider,s.account ORDER BY r.id DESC) AS pos
 FROM runs r JOIN scopes s ON s.id=r.scope
 WHERE r.status NOT IN ('queued','running')`

// The two slots are updated atomically with deletion. A concurrent retry
// cannot overwrite a newer snapshot. No job in progress is ever ranked.
func trimRuns(tx *gorm.DB) error {
	return tx.Exec(`WITH retired AS (
 DELETE FROM runs WHERE id IN (SELECT id FROM (` + rankedRuns + `) ranked WHERE pos>2)
 AND status NOT IN ('queued','running')
 RETURNING scope,id,status,finished,counts,results
 ), latest AS (
 SELECT DISTINCT ON (scope,slot) scope,slot,id,status,finished,counts,results
 FROM retired CROSS JOIN (VALUES ('published'),('freshness')) slots(slot)
 WHERE status='complete' OR (slot='freshness' AND status IN ('failed','expired'))
 ORDER BY scope,slot,id DESC
 )
 INSERT INTO inventory_states(scope,slot,id,status,finished,counts,results)
 SELECT scope,slot,id,status,finished,
 CASE WHEN slot='published' THEN
 (SELECT jsonb_object_agg(key,jsonb_build_object('pages',value->'pages','records',value->'records',
 'status',value->'status','regions',value->'regions')) FROM jsonb_each(NULLIF(counts,'null'::jsonb))) END,
 (SELECT jsonb_object_agg(key,jsonb_build_object('status',value->'status','label',value->'label'))
 FROM jsonb_each(NULLIF(results,'null'::jsonb)))
 FROM latest ORDER BY scope,slot
 ON CONFLICT (scope,slot) DO UPDATE SET id=excluded.id,status=excluded.status,
 finished=excluded.finished,counts=excluded.counts,results=excluded.results
 WHERE inventory_states.id < excluded.id`).Error
}

func cleanRuns(db *gorm.DB) {
	if err := trimRuns(db); err != nil {
		log.Print("collection history cleanup failed")
	}
}
