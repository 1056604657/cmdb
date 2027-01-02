package main

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Keep whole runs when any host in the run is still needed. Never remove
// ordinary automation, the latest attempt, published inventories or audit rows.
func maintainSecurity(tx *gorm.DB, days int, apply bool) (M, error) {
	if days < 1 || days > 36500 {
		return nil, fmt.Errorf("security retention days must be 1..36500")
	}
	result := M{"days": days, "apply": apply}
	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	err := tx.Transaction(func(q *gorm.DB) error {
		if e := q.Exec("SELECT pg_advisory_xact_lock(hashtext('cmdb/security/maintenance'))").Error; e != nil {
			return e
		}
		if e := q.Exec(`CREATE TEMPORARY TABLE expired_security ON COMMIT DROP AS
 WITH candidates AS (
   SELECT t.id,t.batch,t.security_run_id,
     CASE WHEN t.security_run_id>0 THEN 'run:'||t.security_run_id ELSE 'batch:'||t.batch END AS unit,
     (t.updated_at < ?
      AND t.state IN ('success','skipped','cancelled','failed','unknown','rejected')
      AND NOT EXISTS (SELECT 1 FROM security_inventories i WHERE i.resource_id=t.resource_id AND (i.task_id=t.id OR i.snapshot_id=t.id))
      AND EXISTS (SELECT 1 FROM auto_tasks n WHERE n.operation='security_inspect'
        AND n.resource_id=t.resource_id AND n.scope=t.scope AND n.generation=t.generation AND n.id>t.id)
     ) IS TRUE AS expired
   FROM auto_tasks t WHERE t.operation='security_inspect'
 )
 SELECT id,batch,security_run_id FROM candidates
 WHERE unit IN (SELECT unit FROM candidates GROUP BY unit HAVING bool_and(expired))`, cutoff).Error; e != nil {
			return e
		}
		var stats struct{ Tasks, Batches, Runs int64 }
		if e := q.Raw(`SELECT count(*) tasks,count(distinct batch) batches,count(distinct security_run_id) FILTER(WHERE security_run_id>0) runs FROM expired_security`).Scan(&stats).Error; e != nil {
			return e
		}
		result["tasks"] = stats.Tasks
		result["batches"] = stats.Batches
		result["runs"] = stats.Runs
		if !apply || stats.Tasks == 0 {
			return nil
		}
		if e := q.Exec("CREATE INDEX ON expired_security(id)").Error; e != nil {
			return e
		}
		if e := q.Exec("CREATE TEMPORARY TABLE expired_groups ON COMMIT DROP AS SELECT DISTINCT batch,security_run_id FROM expired_security").Error; e != nil {
			return e
		}
		var done int64
		for {
			deleted := q.Exec(`WITH chunk AS (SELECT id FROM expired_security ORDER BY id LIMIT 1000),
 removed AS (DELETE FROM auto_tasks WHERE operation='security_inspect' AND id IN (SELECT id FROM chunk) RETURNING id)
 DELETE FROM expired_security WHERE id IN (SELECT id FROM removed)`)
			if deleted.Error != nil {
				return deleted.Error
			}
			done += deleted.RowsAffected
			if deleted.RowsAffected == 0 {
				break
			}
		}
		if done != stats.Tasks {
			return fmt.Errorf("security retention set changed")
		}
		if e := q.Exec(`DELETE FROM auto_batches b WHERE b.batch IN (SELECT batch FROM expired_groups)
 AND NOT EXISTS (SELECT 1 FROM auto_tasks t WHERE t.batch=b.batch)`).Error; e != nil {
			return e
		}
		if e := q.Exec(`DELETE FROM security_runs r WHERE r.id IN (SELECT security_run_id FROM expired_groups WHERE security_run_id>0)
 AND NOT EXISTS (SELECT 1 FROM auto_tasks t WHERE t.security_run_id=r.id)`).Error; e != nil {
			return e
		}
		return q.Create(&Audit{Actor: "maintenance", Action: "security.retention " + encoded(result)}).Error
	})
	return result, err
}
