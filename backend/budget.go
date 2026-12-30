package main

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"time"
)

func budgets(c *gin.Context) {
	u := who(c)
	accounts := costAccounts(u, "cost.read")
	if len(accounts) == 0 {
		fail(c, 403)
		return
	}
	ids := costIDs(accounts)
	now := time.Now().In(cn)
	first, last := costMonth(now, -11), costMonth(now, 0)
	var rows []struct {
		Scope         uint
		Period, State string
		Completed     *time.Time
		Spend         *int64
		Forecast      *int64
	}
	must(db.Raw(`select j.scope,j.period,j.state,j.completed,case when j.state='ready' then coalesce(sum(t.due),0) end spend
 from cost_jobs j left join cost_totals t on t.scope=j.scope and t.period=j.period and t.book=j.book
 where j.scope in ? and j.period between ? and ? and j.book='bill' group by j.scope,j.period,j.state,j.completed order by j.period`, ids, first, last).Scan(&rows).Error)
	for i, r := range rows {
		if r.Period == last && r.Completed != nil && r.Spend != nil && now.Sub(*r.Completed) <= 36*time.Hour {
			rows[i].Forecast = forecast(*r.Spend, *r.Completed, now)
		}
	}
	var limits []MonthBudget
	must(db.Where("scope in ? and period between ? and ?", ids, first, costMonth(now, 1)).Find(&limits).Error)
	c.JSON(200, M{"accounts": accounts, "write": costIDs(costAccounts(u, "cost.read", "cost.budget")), "limits": limits, "rows": rows, "current": last})
}
func forecast(spend int64, stamp, now time.Time) *int64 {
	stamp = stamp.In(cn)
	if spend < 0 || stamp.After(now) || costMonth(stamp, 0) != costMonth(now, 0) {
		return nil
	}
	start := time.Date(stamp.Year(), stamp.Month(), 1, 0, 0, 0, 0, cn)
	elapsed := stamp.Sub(start)
	if elapsed < 72*time.Hour {
		return nil
	}
	v := int64(float64(spend) * float64(start.AddDate(0, 1, 0).Sub(start)) / float64(elapsed))
	if v < 0 {
		return nil
	}
	return &v
}
func setBudget(c *gin.Context) {
	var in struct {
		Scope         uint
		Period, Limit string
		Threshold     int
	}
	if c.ShouldBindJSON(&in) != nil || !slices.Contains([]string{costMonth(time.Now(), 0), costMonth(time.Now(), 1)}, in.Period) || in.Threshold < 1 || in.Threshold > 100 {
		fail(c, 400)
		return
	}
	n, e := amount(in.Limit)
	if e != nil || n < 0 {
		fail(c, 400)
		return
	}
	u := who(c)
	if !slices.Contains(costIDs(costAccounts(u, "cost.read", "cost.budget")), in.Scope) {
		fail(c, 403)
		return
	}
	b := MonthBudget{Scope: in.Scope, Period: in.Period, Threshold: in.Threshold, LimitMicros: n, Actor: u.Name}
	must(db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}, {Name: "period"}}, DoUpdates: clause.AssignmentColumns([]string{"threshold", "limit_micros", "actor", "updated_at"})}).Create(&b).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("cost.budget %d %s %d %d", b.Scope, b.Period, n, b.Threshold)}).Error
	}))
	c.Status(204)
}
