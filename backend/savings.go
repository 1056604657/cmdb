package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Append-only decisions retain the quoted price and the exact historical
// basis. Never infer a release or zero spend from an absent bill.
type SavingDecision struct {
	ID                                                           uint
	Scope                                                        uint   `gorm:"index"`
	Resource                                                     string `gorm:"index"`
	Native, Name, Product, Kind, Rule, Current, Target, Evidence string
	Status, Note, Actor, Period, Book                            string
	Baseline, Quote                                              *int64
	CreatedAt                                                    time.Time
}
type Suggestion struct {
	SavingDecision
	Live, Eligible, Writable, Renewal bool
	Reason                            string
	Tags                              map[string]string
	ZeroReview                        []string
	Savings                           map[string]int64
}
type MonthBudget struct {
	ID          uint
	Scope       uint   `gorm:"uniqueIndex:monthly_budget"`
	Period      string `gorm:"uniqueIndex:monthly_budget"`
	LimitMicros int64
	Threshold   int
	Actor       string
	UpdatedAt   time.Time
}

func costWriters(u principal) []uint {
	ids := costIDs(costAccounts(u, "cost.read", "cost.detail", "relation.read", "cost.optimize"))
	var all []uint
	if len(ids) > 0 {
		must(db.Model(&Scope{}).Where("(provider,account) in (select provider,account from scopes where id in ?)", ids).Pluck("id", &all).Error)
	}
	return all
}
func number(r Resource, key string) float64 {
	if r.Sources[key]["retained"] == true {
		return 0
	}
	n, _ := strconv.ParseFloat(txt(r.Fields[key]), 64)
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0
	}
	return n
}
func sizing(r Resource, m MonitorSample, plan MonitorPlan, now time.Time, fresh bool) (current, target, evidence, reason string) {
	if r.Kind == "net.eip" {
		current = fmt.Sprintf("%g Mbps", number(r, "bandwidth_mbps"))
	} else {
		cpu, ram := number(r, "vcpus"), number(r, "memory")
		if r.Product == "ECS" {
			ram /= 1024
		}
		if r.Kind == "data.database" {
			cpu = number(r, "cpu_count")
			ram = number(r, "ram_gb")
			if ram == 0 {
				ram = number(r, "ram_mb") / 1024
			}
		}
		current = txt(r.Fields["sku"])
		if cpu > 0 {
			current += fmt.Sprintf(" · %g 核", cpu)
		}
		if ram > 0 {
			current += fmt.Sprintf(" %g GB", ram)
		}
	}
	if !fresh {
		return current, "", "", "清单未更新"
	}
	if !plan.Enabled || r.Kind != "compute.instance" && !plan.Extended {
		return current, "", "", "该地域未启用相应监控"
	}
	if m.Checked == nil || now.Sub(*m.Checked) > 36*time.Hour || m.Message != "" || m.Running {
		return current, "", "", "监控未完成或数据不足"
	}
	for _, v := range metricProfile(r).items {
		s := m.Stats[v.key]
		if s.Count < 303 || s.Peak < s.P95 || s.P95 < 0 {
			return current, "", "", "有效样本不足 90%"
		}
	}
	if r.Kind == "net.eip" {
		bw := number(r, "bandwidth_mbps")
		method := strings.ToLower(txt(r.Fields["billing_method"]))
		if bw <= 0 || txt(r.Fields["shared_bandwidth"]) != "" || r.Sources["billing_method"]["retained"] == true || !slices.Contains([]string{"bybandwidth", "bandwidth", "by_bandwidth", "bandwidthpackage", "按带宽"}, method) {
			return current, "", "", "非独享固定带宽或计费方式未知"
		}
		s := m.Stats["egress"]
		peak := s.Peak / 1e6
		evidence = fmt.Sprintf("出口 P95 %.2f Mbps，小时峰值 %.2f Mbps", s.P95/1e6, peak)
		if peak <= 0 || peak > bw*.2 || bw < 5 {
			return current, "", evidence, "未满足带宽调整条件"
		}
		return current, fmt.Sprintf("核对 %.0f Mbps 档位", math.Max(math.Ceil(bw/2), math.Ceil(peak*2))), evidence, ""
	}
	cpu, ram := m.Stats["cpu"], m.Stats["memory"]
	evidence = fmt.Sprintf("CPU P95 %.1f%% / 峰值 %.1f%%，内存 P95 %.1f%% / 峰值 %.1f%%", cpu.P95, cpu.Peak, ram.P95, ram.Peak)
	if cpu.Peak == 0 || ram.Peak == 0 || cpu.P95 > 15 || ram.P95 > 30 || cpu.Peak > 35 || ram.Peak > 40 {
		return current, "", evidence, "峰值、P95 或有效负载不满足条件"
	}
	if r.Kind == "data.database" {
		c, i := m.Stats["connections"], m.Stats["iops"]
		evidence += fmt.Sprintf("，连接峰值 %.1f%%，IOPS 峰值 %.0f", c.Peak, i.Peak)
		if c.Peak > 30 || i.Peak > 100 || number(r, "cpu_count") < 4 {
			return current, "", evidence, "连接、IOPS 或配置不满足条件"
		}
		return current, "复核低一档实例，保留存储与高可用", evidence, ""
	}
	n := number(r, "vcpus")
	gb := number(r, "memory")
	if r.Product == "ECS" {
		gb /= 1024
	}
	if n < 4 || gb < 8 || txt(r.Fields["cluster_ref"]) != "" || strings.ToLower(txt(r.Fields["state"])) != "running" || r.Sources["state"]["retained"] == true {
		return current, "", evidence, "集群、状态或规格不满足条件"
	}
	return current, fmt.Sprintf("评估 %.0f 核 %.1f GB，核对磁盘和网络上限", math.Ceil(n/2), gb/2), evidence, ""
}

func savingProduct(product string) string {
	switch product {
	case "Classic BLB":
		return "BLB"
	case "RDS MySQL":
		return "RDS_MYSQL"
	case "RDS PostgreSQL":
		return "RDS_POSTGRESQL"
	}
	return strings.ToUpper(product)
}
func isRenewal(mode string) bool {
	m := strings.ToLower(mode)
	return strings.Contains(m, "prepaid") || strings.Contains(m, "prepay") || strings.Contains(m, "包年") || strings.Contains(m, "包月")
}
func suggestion(r Resource, m MonitorSample, plan MonitorPlan, w IdleWatch, now time.Time, fresh bool) Suggestion {
	d := Suggestion{Live: true, Tags: map[string]string{}, Savings: map[string]int64{}}
	d.Resource = r.ID
	d.Native = r.Native
	d.Scope = r.Scope
	d.Name = r.Name
	d.Product = r.Product
	d.Kind = r.Kind
	d.Status = "open"
	d.Period = costMonth(now, -1)
	d.Book = "bill"
	if isRenewal(txt(r.Fields["billing"])) {
		d.Book = "share"
	}
	if tags, ok := r.Fields["tags"].(M); ok && r.Sources["tags"]["retained"] != true {
		for k, v := range tags {
			d.Tags[k] = txt(v)
		}
	}
	if fresh && w.Resource == r.ID && w.Last.Sub(w.First) >= time.Duration(w.Days)*24*time.Hour {
		d.Rule = "idle"
		d.Current = r.Product
		d.Target = "确认业务和保留要求后评估释放"
		d.Evidence = w.Evidence
	} else if r.Kind == "compute.instance" || r.Kind == "data.database" || r.Kind == "net.eip" {
		d.Rule = "resize"
		d.Current, d.Target, d.Evidence, d.Reason = sizing(r, m, plan, now, fresh)
	} else {
		return Suggestion{}
	}
	if d.Tags["cmdb:optimize"] == "exclude" || d.Tags["env"] == "dr" || d.Tags["role"] == "standby" {
		d.Reason = "保护标签排除"
	}
	if r.Sources["tags"]["retained"] == true {
		d.Reason = "标签沿用历史值，暂缓建议"
	}
	d.Eligible = d.Target != "" && d.Reason == ""
	return d
}

type billIdentity struct {
	Scope                     uint
	Native, SKU, Period, Book string
}

func applySavings(rows map[string]*Suggestion, allowed, writers []uint, now time.Time) {
	var last []SavingDecision
	must(db.Raw("select distinct on (resource) * from saving_decisions where scope in ? order by resource,id desc", allowed).Scan(&last).Error)
	for _, v := range last {
		d := rows[v.Resource]
		if d == nil {
			if v.Status == "open" {
				continue
			}
			d = &Suggestion{Savings: map[string]int64{}}
			rows[v.Resource] = d
		}
		if v.Status == "open" || v.Status == "snooze" && !now.Before(v.CreatedAt.AddDate(0, 0, 30)) {
			if !d.Live {
				delete(rows, v.Resource)
				continue
			}
			d.ID = v.ID
			continue
		}
		d.SavingDecision = v
	}
	// An absent charge is reviewable only after archival and a successful account sync.
	var released []struct {
		ID     uint
		Period string
	}
	must(db.Raw(`select distinct d.id,j.period from saving_decisions d
 join scopes s on s.id=d.scope join scopes a on a.provider=s.provider and a.account=s.account
 join cost_jobs j on j.scope=a.id and j.book=d.book and j.state='ready'
 where d.scope in ? and d.status='done' and d.rule='idle' and j.period>=? and j.period<?
 and exists(select 1 from editions e where e.scope=d.scope and e.resource=d.resource and e.archived)
 and not exists(select 1 from resources r where r.scope=d.scope and r.native=d.native)
 and not exists(select 1 from cost_lines l where l.scope=j.scope and l.period=j.period and l.book=j.book and l.native=d.native)`, allowed, costMonth(now, -12), costMonth(now, 0)).Scan(&released).Error)
	review := map[uint][]string{}
	for _, v := range released {
		review[v.ID] = append(review[v.ID], v.Period)
	}
	var sums []struct {
		Scope                     uint
		Native, SKU, Period, Book string
		Amount                    int64
		Prepaid                   bool
	}
	must(db.Raw(`select s.id as scope,l.native,upper(l.sku) as sku,l.period,l.book,sum(l.due) as amount,
 bool_or(lower(l.mode) ~ 'prepaid|prepay|包年|包月') as prepaid
 from cost_lines l join scopes a on a.id=l.scope join scopes s on a.provider=s.provider and a.account=s.account and s.region=l.region
 join cost_jobs j on j.scope=l.scope and j.period=l.period and j.book=l.book and j.state='ready'
 where s.id in ? and l.period>=? and l.period<? and l.native<>'' and
 (l.period=? or exists(select 1 from saving_decisions v where v.scope=s.id and v.native=l.native and v.status='done'))
 group by s.id,l.native,upper(l.sku),l.period,l.book`, allowed, costMonth(now, -12), costMonth(now, 0), costMonth(now, -1)).Scan(&sums).Error)
	amounts := map[billIdentity]int64{}
	pre := map[billIdentity]bool{}
	for _, v := range sums {
		k := billIdentity{v.Scope, v.Native, v.SKU, v.Period, v.Book}
		amounts[k] = v.Amount
		pre[k] = v.Prepaid
	}
	for _, d := range rows {
		d.Writable = slices.Contains(writers, d.Scope)
		k := billIdentity{d.Scope, d.Native, savingProduct(d.Product), d.Period, d.Book}
		if d.Status == "open" {
			if pre[k] {
				d.Book = "share"
				k.Book = "share"
			}
			if v, ok := amounts[k]; ok && v > 0 {
				d.Baseline = &v
			}
		}
		d.Renewal = d.Book == "share"
		if d.Status == "done" && d.Baseline != nil {
			for i := 1; i <= 12; i++ {
				k.Period = costMonth(now, -i)
				if k.Period <= costMonth(d.CreatedAt, 0) {
					continue
				}
				if v, ok := amounts[k]; ok && v >= 0 {
					d.Savings[k.Period] = *d.Baseline - v
				} else if slices.Contains(review[d.ID], k.Period) {
					d.ZeroReview = append(d.ZeroReview, k.Period)
				}
			}
		}
	}
}
func decision(c *gin.Context) {
	var in struct {
		Resource, Status, Note, Quote string
		Version                       uint
	}
	if c.ShouldBindJSON(&in) != nil || in.Resource == "" || len(in.Note) > 500 || !slices.Contains([]string{"working", "done", "snooze", "ignore", "open"}, in.Status) {
		fail(c, 400)
		return
	}
	u := who(c)
	scopes := optimizationScopes(u, false)
	writers := costWriters(u)
	if len(scopes) == 0 || len(writers) == 0 {
		fail(c, 403)
		return
	}
	rows := optimizationData(scopes, writers, true)["suggestions"].(map[string]*Suggestion)
	d := rows[in.Resource]
	if d == nil || !d.Writable {
		fail(c, 403)
		return
	}
	if d.ID != in.Version || in.Status == "working" && (!d.Eligible || d.Status != "open") || in.Status == "done" && d.Status != "working" || in.Status == "open" && d.Status == "open" || in.Status != "open" && d.Status == "done" {
		fail(c, 409)
		return
	}
	if in.Status != "open" && strings.TrimSpace(in.Note) == "" {
		fail(c, 400)
		return
	}
	if in.Status == "working" && in.Quote != "" {
		v, e := amount(in.Quote)
		if e != nil || v < 0 || v == 0 && d.Rule != "idle" || d.Baseline == nil || v >= *d.Baseline {
			fail(c, 400)
			return
		}
		d.Quote = &v
	}
	v := d.SavingDecision
	v.Actor = u.Name
	v.Note = strings.TrimSpace(in.Note)
	v.Status = in.Status
	v.CreatedAt = time.Now()
	v.ID = 0
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("select pg_advisory_xact_lock(hashtext(?))", v.Resource).Error; e != nil {
			return e
		}
		var latest uint
		if e := tx.Model(&SavingDecision{}).Select("coalesce(max(id),0)").Where("resource=?", v.Resource).Scan(&latest).Error; e != nil {
			return e
		}
		if latest != in.Version {
			return errors.New("stale decision")
		}
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("cost.optimize %s %s", v.Resource, v.Status)}).Error
	})
	if err != nil {
		fail(c, 409)
		return
	}
	c.Status(204)
}
func decisionLog(c *gin.Context) {
	var history []SavingDecision
	must(db.Where("scope in ? and resource=?", costIDs(optimizationScopes(who(c), false)), c.Param("id")).Order("id desc").Limit(100).Find(&history).Error)
	c.JSON(200, history)
}

type VerifiedSaving struct {
	ID                uint
	Scope             uint   `gorm:"index"`
	Resource          string `gorm:"uniqueIndex:resource_month"`
	Month             string `gorm:"uniqueIndex:resource_month"`
	Decision          uint
	ConfirmedZero     bool
	Value, Difference int64
	Actor, Note       string
	CreatedAt         time.Time
}

func verifySaving(c *gin.Context) {
	var in struct {
		ConfirmedZero                bool
		Resource, Month, Value, Note string
		Decision                     uint
	}
	if c.ShouldBindJSON(&in) != nil || len(in.Note) > 500 || strings.TrimSpace(in.Note) == "" {
		fail(c, 400)
		return
	}
	n, e := amount(in.Value)
	if e != nil || n < 0 {
		fail(c, 400)
		return
	}
	u := who(c)
	writers := costWriters(u)
	if len(writers) == 0 {
		fail(c, 403)
		return
	}
	rows := optimizationData(optimizationScopes(u, false), writers, true)["suggestions"].(map[string]*Suggestion)
	d := rows[in.Resource]
	if d == nil || !d.Writable {
		fail(c, 403)
		return
	}
	diff, ok := d.Savings[in.Month]
	if in.ConfirmedZero {
		ok = slices.Contains(d.ZeroReview, in.Month) && d.Baseline != nil
		if ok {
			diff = *d.Baseline
		}
	}
	if d.Status != "done" || d.ID != in.Decision || !ok || diff <= 0 || n > diff {
		fail(c, 409)
		return
	}
	v := VerifiedSaving{ConfirmedZero: in.ConfirmedZero, Scope: d.Scope, Resource: d.Resource, Month: in.Month, Decision: d.ID, Value: n, Difference: diff, Note: in.Note, Actor: u.Name}
	e = db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("select pg_advisory_xact_lock(hashtext(?))", d.Resource).Error; e != nil {
			return e
		}
		var latest uint
		if e := tx.Model(&SavingDecision{}).Select("max(id)").Where("resource=?", d.Resource).Scan(&latest).Error; e != nil {
			return e
		}
		if latest != d.ID {
			return errors.New("stale decision")
		}
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("cost.verify %s %s %d", v.Resource, v.Month, n)}).Error
	})
	if e != nil {
		fail(c, 409)
		return
	}
	c.Status(204)
}
