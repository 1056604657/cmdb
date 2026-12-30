package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"slices"
	"strings"
	"time"
)

type IdleWatch struct {
	Resource    string `gorm:"primaryKey"`
	Scope       uint   `gorm:"index"`
	First, Last time.Time
	Evidence    string
	Days        int
}

const inventoryGap = 36 * time.Hour

func idleEvidence(run Run, resources []Resource, links []Edge) []IdleWatch {
	by := map[string]Resource{}
	disks, addresses, blocked := map[string]bool{}, map[string]bool{}, map[string]bool{}
	neighbors := map[string][]string{}
	// Unavailable load balancer or host inventory can hide an EIP reference.
	eipDependencies := true
	for _, group := range []string{"BCC", "ECS", "BLB", "Classic BLB", "CLB", "ALB", "NLB"} {
		if v, exists := run.Results[group]; exists && v.Status != "ok" {
			eipDependencies = false
		}
	}
	healthy := func(keys ...string) bool {
		for _, k := range keys {
			if run.Results[k].Status != "ok" {
				return false
			}
		}
		return true
	}
	for _, r := range resources {
		by[r.ID] = r
		if r.Kind == "storage.disk" {
			disks[r.Native] = true
		}
		if r.Kind != "net.eip" {
			for _, key := range []string{"public_ip", "pool", "address", "eip_ref"} {
				switch v := r.Fields[key].(type) {
				case []any:
					for _, x := range v {
						addresses[txt(x)] = true
					}
				case []string:
					for _, x := range v {
						addresses[x] = true
					}
				case string:
					addresses[v] = true
				}
			}
		}
		for _, l := range r.Unresolved {
			blocked[l.Target] = true
		}
	}
	for _, l := range links {
		neighbors[l.Src] = append(neighbors[l.Src], l.Dst)
		neighbors[l.Dst] = append(neighbors[l.Dst], l.Src)
	}
	// Traverse only LB components; a shared VPC is not a backend association.
	backend := func(root Resource) bool {
		seen := map[string]bool{root.ID: true}
		queue := []string{root.ID}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			for _, v := range neighbors[id] {
				if seen[v] {
					continue
				}
				seen[v] = true
				x := by[v]
				if !strings.HasPrefix(x.Kind, "lb.") {
					continue
				}
				if x.Kind == "lb.instance" || x.Kind == "lb.member" || x.Kind == "lb.health" || len(x.Unresolved) > 0 || x.Paused || x.Missing > 0 {
					return true
				}
				queue = append(queue, v)
			}
		}
		return false
	}
	var result []IdleWatch
	for _, r := range resources {
		if r.Batch != run.ID || r.Paused || r.Missing > 0 || r.Hold != "" || blocked[r.Key] || !healthy(collector.Group(r.Product, r.Kind)) {
			continue
		}
		state := strings.ToLower(txt(r.Fields["state"]))
		if r.Sources["state"]["retained"] == true {
			continue
		}
		evidence := ""
		days := 7
		switch r.Kind {
		case "storage.disk":
			vm := "BCC"
			if r.Product == "EBS" {
				vm = "ECS"
			}
			if !healthy(vm) || state != "available" || strings.Contains(strings.ToLower(txt(r.Fields["system_role"])), "system") || len(r.Unresolved) > 0 {
				continue
			}
			ref := txt(r.Fields["instance_ref"])
			if r.Sources["instance_ref"]["retained"] != true && ref != "" && ref != "[]" {
				continue
			}
			used := false
			for _, v := range neighbors[r.ID] {
				if by[v].Kind != "storage.snapshot" {
					used = true
				}
			}
			if !used {
				evidence = "云盘可用，未发现主机挂载"
			}
		case "net.eip":
			if !eipDependencies || !healthy("NAT", "ENI") || len(neighbors[r.ID]) != 0 || len(r.Unresolved) > 0 || !slices.Contains([]string{"available", "unbound", "unassociated"}, state) {
				continue
			}
			addr := txt(r.Fields["address"])
			if addr == "" || addresses[addr] || addresses[r.Native] || r.Sources["address"]["retained"] == true {
				continue
			}
			if r.Sources["attached_id"]["retained"] != true && txt(r.Fields["attached_id"]) != "" {
				continue
			}
			evidence = "公网 IP 未绑定，未发现网关或网卡引用"
		case "lb.instance":
			if len(r.Unresolved) > 0 || !slices.Contains([]string{"available", "active", "running"}, state) || backend(r) {
				continue
			}
			evidence = "负载均衡未发现后端成员"
		case "storage.snapshot":
			source := txt(r.Fields["volume_ref"])
			if !healthy(r.Product) || source == "" || disks[source] || r.Sources["volume_ref"]["retained"] == true || len(neighbors[r.ID]) != 0 || state != "available" {
				continue
			}
			uncertain := false
			for _, l := range r.Unresolved {
				if l.Relation != "源云盘" || l.Reason != "" {
					uncertain = true
				}
			}
			if uncertain {
				continue
			}
			days = 30
			evidence = "源盘 " + source + " 未见于同地域清单，需核对备份保留要求"
		}
		if evidence != "" {
			result = append(result, IdleWatch{Resource: r.ID, Scope: run.Scope, First: *run.Finished, Last: *run.Finished, Days: days, Evidence: evidence})
		}
	}
	return result
}
func observeIdle(tx *gorm.DB, run Run, resources []Resource, links []Edge) error {
	if run.Finished == nil {
		return nil
	}
	next := idleEvidence(run, resources, links)
	var prior []IdleWatch
	if e := tx.Where("scope=?", run.Scope).Find(&prior).Error; e != nil {
		return e
	}
	if len(prior) > 0 {
		var failed int64
		if e := tx.Raw(`select count(*) from (
        select scope from runs where scope=? and status in ('failed','expired') and started>?
        union all select scope from inventory_states where scope=? and slot='freshness' and status in ('failed','expired') and (finished is null or finished>?)
        ) failures`, run.Scope, prior[0].Last, run.Scope, prior[0].Last).Scan(&failed).Error; e != nil {
			return e
		}
		old := map[string]IdleWatch{}
		for _, w := range prior {
			old[w.Resource] = w
		}
		for i, w := range next {
			o := old[w.Resource]
			if failed == 0 && o.Evidence == w.Evidence && w.Last.Sub(o.Last) <= inventoryGap && !w.Last.Before(o.Last) {
				next[i].First = o.First
			}
		}
		if e := tx.Where("scope=?", run.Scope).Delete(&IdleWatch{}).Error; e != nil {
			return e
		}
	}
	if len(next) > 0 {
		return tx.CreateInBatches(next, 500).Error
	}
	return nil
}

func optimizationScopes(u principal, manage bool) []Scope {
	actions := []string{"cost.read", "cost.detail", "relation.read"}
	if manage {
		actions = append(actions, "cost.sync")
	}
	ids := costIDs(costAccounts(u, actions...))
	if len(ids) == 0 {
		return nil
	}
	var scopes []Scope
	must(db.Where("(provider,account) in (select provider,account from scopes where id in ?)", ids).Order("id").Find(&scopes).Error)
	return scopes
}
func optimization(c *gin.Context) {
	u := who(c)
	scopes := optimizationScopes(u, false)
	if len(scopes) == 0 {
		fail(c, 403)
		return
	}
	out := optimizationData(scopes, costWriters(u), false)
	var verified []VerifiedSaving
	must(db.Where("scope in ? and month>=?", costIDs(scopes), costMonth(time.Now(), -12)).Order("month desc").Find(&verified).Error)
	out["verified"] = verified
	out["months"] = []string{}
	for i := 12; i > 0; i-- {
		out["months"] = append(out["months"].([]string), costMonth(time.Now(), -i))
	}
	manage := costIDs(optimizationScopes(u, true))
	out["manage"] = manage
	plans := out["plans"].([]MonitorPlan)
	for i := range plans {
		if !slices.Contains(manage, plans[i].Scope) {
			plans[i].UserID = ""
		}
	}
	c.JSON(200, out)
}
func optimizationData(scopes []Scope, writers []uint, onlyDecision bool) M {
	allowed := costIDs(scopes)
	now := time.Now()
	period := costMonth(now, -1)

	var plans []MonitorPlan
	must(db.Where("scope in ?", allowed).Find(&plans).Error)
	planByID := map[uint]MonitorPlan{}
	for _, p := range plans {
		planByID[p.Scope] = p
	}
	suggestions := map[string]*Suggestion{}
	var watches []IdleWatch
	must(db.Where("scope in ?", allowed).Order("first").Find(&watches).Error)
	var assets []Resource
	must(db.Select("scope,id,name,native,kind,product,fields,missing,paused,sources,batch").Order("scope,native,id").Where("scope in ? and (kind in ('compute.instance','data.database','net.eip') or id in (?))", allowed, db.Model(&IdleWatch{}).Select("resource").Where("scope in ?", allowed)).Find(&assets).Error)
	var runs []Run
	must(db.Raw(`select distinct on (scope) * from (
    select scope,id,status,finished,results from runs where scope in ? and status in ('complete','failed','expired')
    union all select scope,id,status,finished,results from inventory_states where scope in ? and slot='freshness'
    ) current_inventory order by scope,id desc`, allowed, allowed).Scan(&runs).Error)
	latest := map[uint]Run{}
	for _, v := range runs {
		latest[v.Scope] = v
	}
	type costRef struct {
		Scope               uint
		Region, Native, SKU string
		Due                 int64
	}
	var charges []costRef
	if !onlyDecision {
		must(db.Raw(`select s.id as scope,l.region,l.native,upper(l.sku) as sku,sum(l.due) as due
 from cost_lines l join scopes a on a.id=l.scope join scopes s on s.provider=a.provider and s.account=a.account and s.region=l.region
 join cost_jobs j on j.scope=l.scope and j.period=l.period and j.book=l.book and j.state='ready'
 where s.id in ? and l.period=? and l.book='bill' and l.native<>'' group by s.id,l.region,l.native,upper(l.sku)`, allowed, period).Scan(&charges).Error)
	}
	prices := map[costRef]int64{}
	for _, v := range charges {
		n := v.Due
		v.Due = 0
		prices[v] = n
	}
	var samples []MonitorSample
	must(db.Omit("Data").Where("scope in ?", allowed).Find(&samples).Error)
	metrics := map[string]MonitorSample{}
	for _, m := range samples {
		m.Running = m.Lease != ""
		metrics[m.Resource] = m
	}
	watched := map[string]IdleWatch{}
	for _, w := range watches {
		watched[w.Resource] = w
	}
	idle, hosts := []M{}, []M{}
	for _, r := range assets {
		tags := r.Fields["tags"]
		if r.Sources["tags"]["retained"] == true {
			tags = nil
		}
		row := M{"id": r.ID, "scope": r.Scope, "name": r.Name, "native": r.Native, "product": r.Product, "kind": r.Kind, "tags": tags}
		for _, s := range scopes {
			if s.ID == r.Scope {
				if v, ok := prices[costRef{Scope: s.ID, Region: s.Region, SKU: strings.ToUpper(r.Product), Native: r.Native}]; ok {
					row["amount"] = v
				}
			}
		}
		run := latest[r.Scope]
		fresh := run.Status == "complete" && run.ID == r.Batch && run.Finished != nil && now.Sub(*run.Finished) <= inventoryGap && r.Missing == 0 && !r.Paused
		w := watched[r.ID]
		if run.Finished == nil || !w.Last.Equal(*run.Finished) {
			w = IdleWatch{}
		}
		d := suggestion(r, metrics[r.ID], planByID[r.Scope], w, now, fresh)
		if d.Resource != "" {
			suggestions[r.ID] = &d
		}
		if r.Kind == "compute.instance" {
			m := metrics[r.ID]
			row["monitor"] = m
			row["fresh"] = fresh
			hosts = append(hosts, row)
			continue
		}
		w, ok := watched[r.ID]
		if !ok || !fresh || !w.Last.Equal(*run.Finished) {
			continue
		}
		row["watch"] = w
		row["candidate"] = w.Last.Sub(w.First) >= time.Duration(w.Days)*24*time.Hour
		idle = append(idle, row)
	}
	warnings := []string{}
	for _, s := range scopes {
		run := latest[s.ID]
		label := s.Account + " / " + s.Region
		if run.Status != "complete" || run.Finished == nil || now.Sub(*run.Finished) > inventoryGap {
			warnings = append(warnings, label+" 清单失败或超过 36 小时，请更新资产")
			continue
		}
		for _, v := range run.Results {
			if v.Status == "failed" {
				warnings = append(warnings, label+" 部分产品未更新，相关检测可能缺失")
				break
			}
		}
	}
	applySavings(suggestions, allowed, writers, now)
	return M{"suggestions": suggestions, "scopes": scopes, "plans": plans, "idle": idle, "hosts": hosts, "period": period, "warnings": warnings}
}
