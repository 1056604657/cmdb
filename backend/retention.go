package main

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

// Keep a complete scope-wide graph for each retained release. Never trim the
// current generation, the archive, its last observed graph, or audit logs.
func maintainHistory(db *gorm.DB, days int, apply bool) (M, error) {
	out := M{"days": days, "apply": apply}
	if days < 1 || days > 36500 {
		return nil, fmt.Errorf("history days must be 1..36500")
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("LOCK TABLE releases, editions, resources IN SHARE ROW EXCLUSIVE MODE NOWAIT").Error; e != nil {
			return e
		}
		var size int64
		if e := tx.Raw("select pg_total_relation_size('editions')+pg_total_relation_size('releases')+pg_total_relation_size('changes')").Scan(&size).Error; e != nil {
			return e
		}
		out["history_bytes"] = size
		// Preserve the last release before the retention window as its baseline.
		cutoff := time.Now().UTC().AddDate(0, 0, -days)
		if e := tx.Exec(`create temporary table expired_batches on commit drop as
 select batch from releases where published < ? and not baseline
 except select max(batch) from releases where published < ? group by scope
 except select last_seen from editions where archived or until=0 and (data->>'missing'<>'0' or data->>'paused'='true')
 except select first from editions where archived or until=0`, cutoff, cutoff).Error; e != nil {
			return e
		}
		if e := tx.Exec(`create temporary table expired_versions on commit drop as
 select id from editions e where until>0 and not archived and not exists(
 select 1 from releases r where r.scope=e.scope and r.batch>=e.first and r.batch<e.until and r.batch not in(select batch from expired_batches))`).Error; e != nil {
			return e
		}
		for _, name := range []string{"expired_batches", "expired_versions"} {
			var n int64
			if e := tx.Table(name).Count(&n).Error; e != nil {
				return e
			}
			out[name] = n
		}
		if !apply {
			return nil
		}
		if e := tx.Exec("delete from editions where id in (select id from expired_versions)").Error; e != nil {
			return e
		}
		return tx.Exec("delete from releases where batch in (select batch from expired_batches)").Error
	})
	return out, err
}
