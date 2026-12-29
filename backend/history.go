package main

import (
	"encoding/json"
	"github.com/1056604657/cmdb/backend/collector"
	"gorm.io/gorm"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Validity is [First, Until), within a single scope's successful releases.
type Edition struct {
	ID        uint
	Scope     uint   `gorm:"index:window_idx"`
	Resource  string `gorm:"index:resource_version,unique"`
	First     uint   `gorm:"index:resource_version,unique"`
	Until     uint   `gorm:"index:window_idx"`
	Identity  string
	Archived  bool
	Signature string
	Data      Resource     `gorm:"serializer:json;type:jsonb"`
	Owner     Assignment   `gorm:"serializer:json;type:jsonb"`
	Links     []Dependency `gorm:"serializer:json;type:jsonb"`
	LastSeen  uint
}
type Dependency struct {
	Evidence
	ID       string `json:"id"`
	Relation string `json:"relation"`
	Out      bool   `json:"out"`
	Retained bool   `json:"retained,omitempty"`
}
type Release struct {
	Batch     uint                      `gorm:"primaryKey;autoIncrement:false" json:"batch"`
	Scope     uint                      `gorm:"index" json:"scope"`
	Published time.Time                 `json:"published"`
	Baseline  bool                      `json:"baseline"`
	Changed   int                       `json:"versions"`
	Protected int                       `json:"protected"`
	Products  map[string]map[string]int `gorm:"serializer:json;type:jsonb" json:"products,omitempty"`
}

func encoded(v any) string { b, e := json.Marshal(v); must(e); return string(b) }
func setting(key string, def, min int) int {
	n, e := strconv.Atoi(os.Getenv("CMDB_" + key))
	if e != nil || n < min || n > 1000000 {
		return def
	}
	return n
}
func norm(k string, v any) string {
	switch k {
	case "groups", "zones", "attached_nics", "security_groups", "private_ips", "ipv6_addresses", "subnet_ids", "vpc_ids", "tags", "security_group_ids":
		var list []any
		if json.Unmarshal([]byte(encoded(v)), &list) == nil && list != nil {
			canonicalOrder(list)
			return encoded(list)
		}
	}
	return encoded(v)
}
func runtimeField(k string) bool {
	switch k {
	case "state", "phase", "health", "sync_delay", "storage_used", "capacity_used", "used_memory", "used_storage", "free_memory", "cpu_usage", "updated_at", "last_modified", "connections":
		return true
	}
	return false
}
func slot(key string, f M) string {
	var parts []string
	if json.Unmarshal([]byte(key), &parts) != nil || len(parts) != 3 || parts[0] != "data.endpoint" {
		return key
	}
	if txt(f["endpoint_id"]) == "" {
		if f["domain"] != nil && strings.Contains(parts[1], `"Redis"`) {
			return encoded([]any{parts[0], parts[1], f["domain"], f["network_type"]})
		}
		return key
	}
	return encoded([]any{parts[0], parts[1], f["endpoint_id"], f["network_type"], f["ip_protocol"]})
}

// Encode each comparison key once, even for large shared groups.
func canonicalOrder[T any](items []T) {
	if len(items) < 2 {
		return
	}
	type entry struct {
		key   string
		value T
	}
	entries := make([]entry, len(items))
	for i, x := range items {
		entries[i] = entry{encoded(x), x}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	for i, x := range entries {
		items[i] = x.value
	}
}
func previous(tx *gorm.DB, scope uint) (map[string]Edition, error) {
	var rows []Edition
	if e := tx.Select("id,resource,identity,archived,signature,links,last_seen,case when archived then data else jsonb_build_object('kind',data->'kind','missing',data->'missing') end as data").Where("scope=? AND until=0", scope).Find(&rows).Error; e != nil {
		return nil, e
	}
	m := map[string]Edition{}
	for _, v := range rows {
		m[v.Resource] = v
	}
	return m, nil
}
func baseline(tx *gorm.DB) error {
	var runs []Run
	if e := tx.Raw("select distinct on(scope) * from runs where status='complete' and scope not in(select scope from releases) order by scope,id desc").Scan(&runs).Error; e != nil {
		return e
	}
	for _, run := range runs {
		var rows []Resource
		var edges []Edge
		var pages []PathPage
		for _, v := range []any{&rows, &edges, &pages} {
			if e := tx.Where("scope=?", run.Scope).Find(v).Error; e != nil {
				return e
			}
		}
		for _, r := range rows {
			if strings.HasPrefix(r.Kind, "dns.") {
				if e := home(tx, run.Scope); e != nil {
					return e
				}
				break
			}
		}
		if e := saveHistory(tx, run, rows, nil, edges, pages, nil, nil, true); e != nil {
			return e
		}
	}
	return nil
}
func saveHistory(tx *gorm.DB, run Run, rows, archived []Resource, edges []Edge, pages []PathPage, prev map[string]Edition, events []Change, base bool) error {
	rel := Release{Batch: run.ID, Scope: run.Scope, Baseline: base, Products: map[string]map[string]int{}}
	if !base {
		for _, name := range collector.ManagedProducts() {
			op := collector.InventoryOp(name)
			if (op[0] == 'b' && run.Counts["blist"] != nil) || (op[0] == 'v' && run.Counts["blist"] == nil) {
				if result := run.Results[collector.Group(name, "")]; result.Status == "failed" || result.Status == "home" {
					rel.Products[name] = map[string]int{result.Status: 1}
				} else if run.Counts[op] == nil && run.Results[op].Status != "ok" {
					rel.Products[name] = map[string]int{"disabled": 1}
				} else {
					rel.Products[name] = map[string]int{"observed": 0}
				}
			}
		}
	}
	var owners []Assignment
	if e := tx.Where("resource in (select id from resources where scope=? union select resource from editions where scope=? and until=0 and not archived)", run.Scope, run.Scope).Find(&owners).Error; e != nil {
		return e
	}
	own := map[string]Assignment{}
	for _, x := range owners {
		own[x.Resource] = x
	}
	links := map[string][]Dependency{}
	live := map[string]Resource{}
	uncertain := map[string]bool{}
	extra := map[string][]Path{}
	for _, p := range pages {
		extra[p.Resource] = append(extra[p.Resource], p.Items...)
	}
	for _, r := range rows {
		live[r.ID] = r
		uncertain[r.ID] = r.Missing > 0 || r.Paused
		if rel.Products[r.Product] == nil {
			rel.Products[r.Product] = map[string]int{}
		}
		stats := rel.Products[r.Product]
		switch {
		case r.Paused:
			stats["paused"]++
		case r.Missing > 0:
			stats["review"]++
		default:
			stats["observed"]++
			stats["unresolved"] += len(r.Unresolved)
		}
		if r.Hold != "" {
			rel.Protected++
		}
	}
	for _, r := range archived {
		uncertain[r.ID] = true
	}
	current := map[Edge]bool{}
	connect := func(e Edge, hold bool) {
		proof := Evidence{Basis: "待复核"}
		if !hold {
			proof = evidenceFor(live[e.Src], live[e.Dst], e.Relation)
		}
		links[e.Src] = append(links[e.Src], Dependency{proof, e.Dst, e.Relation, true, hold})
		links[e.Dst] = append(links[e.Dst], Dependency{proof, e.Src, e.Relation, false, hold})
	}
	for _, e := range edges {
		current[e] = true
		connect(e, false)
	}
	add := func(e Edge, k string) {
		events = append(events, Change{Resource: e.Src, Batch: run.ID, Time: *run.Finished, Diff: M{k: e.Relation, "target": e.Dst}})
	}
	for id, v := range prev {
		if v.Archived {
			continue
		}
		for _, l := range v.Links {
			if !l.Out {
				continue
			}
			e := Edge{run.Scope, id, l.ID, l.Relation}
			if current[e] {
				delete(current, e)
				continue
			}
			pending := false
			for _, u := range live[id].Unresolved {
				if u.Relation == l.Relation {
					pending = true
				}
			}
			for field, source := range live[id].Sources {
				if source["retained"] == true && (strings.HasSuffix(field, "_ref") || field == "groups" || field == "attached_nics") {
					pending = true
				}
			}
			if live[id].ID != "" && live[l.ID].ID == "" && ownedBy(live[id].Kind, l.Relation) {
				// Keep the parent UUID as unconfirmed lineage until the child reappears.
				links[id] = append(links[id], Dependency{Evidence{Basis: "待复核"}, l.ID, l.Relation, true, true})
				continue
			}
			if pending || uncertain[id] || uncertain[l.ID] {
				if live[id].ID != "" && live[l.ID].ID != "" {
					connect(e, true)
				}
			} else if !base {
				add(e, "removed")
			}
		}
	}
	if !base {
		for e := range current {
			if !prev[e.Src].Archived && !prev[e.Dst].Archived {
				add(e, "added")
			}
		}
	}
	var versions []Edition
	var closeIDs []uint
	for i, r := range append(rows, archived...) {
		old := prev[r.ID]
		gone := i >= len(rows)
		last := r.Batch
		if gone && old.ID != 0 && old.Data.Missing > 0 {
			last = old.LastSeen
		}
		r.Batch = 0
		r.Summary = nil
		r.Paths = append(r.Paths, extra[r.ID]...)
		canonicalOrder(r.Paths)
		canonicalOrder(r.Unresolved)
		refs := links[r.ID]
		canonicalOrder(refs)
		if gone {
			refs = old.Links
		}
		v := Edition{Scope: r.Scope, Resource: r.ID, Identity: r.Key, First: run.ID, Data: r, Owner: own[r.ID], Links: refs, Archived: gone, LastSeen: last}
		// Ignore batch identifiers, and canonicalize unordered field values.
		fields := map[string]string{}
		for k, x := range r.Fields {
			fields[k] = norm(k, x)
		}
		r.Fields = nil
		v.Signature = digest(encoded([]any{r, fields, v.Owner, refs, gone}))
		if old.Signature == v.Signature {
			continue
		}
		if old.ID != 0 {
			closeIDs = append(closeIDs, old.ID)
		}
		versions = append(versions, v)
	}
	for len(closeIDs) > 0 {
		size := min(len(closeIDs), 10000)
		if e := tx.Model(&Edition{}).Where("scope=? AND until=0 AND id IN ?", run.Scope, closeIDs[:size]).Update("until", run.ID).Error; e != nil {
			return e
		}
		closeIDs = closeIDs[size:]
	}
	if len(versions) > 0 {
		if e := tx.CreateInBatches(versions, 100).Error; e != nil {
			return e
		}
	}
	for i := range events {
		ev := &events[i]
		r := live[ev.Resource]
		if r.ID == "" {
			r = prev[ev.Resource].Data
		}
		ev.Risk = classify(r, ev.Diff)
	}
	if len(events) > 0 {
		if e := tx.CreateInBatches(events, 300).Error; e != nil {
			return e
		}
	}
	rel.Changed = len(versions)
	rel.Published = time.Now()
	return tx.Create(&rel).Error
}
