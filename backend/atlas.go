package main

import (
	"database/sql"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/1056604657/cmdb/backend/collector"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Keep human assignments independent of the replaceable cloud snapshot.
type Assignment struct {
	Resource string `gorm:"primaryKey" json:"resource"`
	Service  string `json:"service"`
	Team     string `json:"team"`
	Owner    string `json:"owner"`
	Version  uint   `json:"version"`
	Actor    string `json:"actor"`
}

func assignment(c *gin.Context) {
	user := who(c)
	action := "asset.read"
	edit := c.Request.Method == "PUT"
	if edit {
		action = "asset.owner.write"
	}
	var in struct {
		Service, Team, Owner string
		Version              *uint
	}
	if edit && (c.ShouldBindJSON(&in) != nil || in.Version == nil || len(in.Service) > 200 || len(in.Team) > 200 || len(in.Owner) > 200) {
		fail(c, 400)
		return
	}
	var result Assignment
	conflict := errors.New("assignment conflict")
	err := db.Transaction(func(tx *gorm.DB) error {
		var r Resource
		q := tx.Select("id,batch,scope,missing").Where("id=? AND scope IN ?", c.Param("id"), user.scopes(action))
		if edit {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := q.Take(&r).Error; err != nil {
			return err
		}
		if err := tx.Where("resource=?", r.ID).Find(&result).Error; err != nil {
			return err
		}
		if !edit {
			return nil
		}
		if result.Version != *in.Version || r.Missing > 0 {
			return conflict
		}
		old := result
		result = Assignment{r.ID, strings.TrimSpace(in.Service), strings.TrimSpace(in.Team), strings.TrimSpace(in.Owner), old.Version + 1, user.Name}
		if err := tx.Save(&result).Error; err != nil {
			return err
		}
		return tx.Create(&Change{Risk: "普通", Resource: r.ID, Batch: r.Batch, Time: time.Now(), Diff: M{"归属调整": []Assignment{old, result}}}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 404)
		return
	}
	if errors.Is(err, conflict) {
		fail(c, 409)
		return
	}
	must(err)
	c.JSON(200, result)
}

var required = map[string][]string{
	"storage.fs": {"name", "state"}, "storage.mount": {"subnet_ref", "private_ip|domain"}, "compute.function": {"runtime", "handler", "timeout_seconds"},
	"log.project": {"name"}, "log.topic": {"name", "retention_days"}, "mq.rabbit": {"name", "state", "engine_version", "vpc_ref", "subnet_ref"},
	"config.backup": {"retention_days|auto_backup|backup_days"}, "config.parameters": {"parameter_count"},
	"compute.scaling": {"name", "state", "vpc_ref", "min_nodes", "max_nodes"}, "compute.scaling_member": {"state", "instance_ref"},
	"data.mongodb": {"name", "engine_version", "vpc_ref", "state"}, "data.mongo_node": {"state", "zone"},
	"policy.boundary": {"state", "region", "boundary_type"},
	"storage.bucket":  {"region", "created_at"}, "tls.certificate": {"domain", "expires_at"},
	"edge.cdn": {"domain", "state", "cname"}, "edge.waf": {"domain", "protection"},
	"policy.firewall": {"name", "state|border"}, "policy.firewall_rule": {"protocol", "direction", "action"},
	"net.circuit": {"name", "state"}, "net.interface": {"state", "vlan"}, "net.dc_gateway": {"name", "state"},
	"net.peer": {"vpc_ref", "peer_vpc", "state"}, "net.cen": {"name", "state"}, "net.cen_attachment": {"region", "type", "cen_ref"},
	"mq.kafka": {"name", "state", "engine_version", "vpc_ref", "subnet_ref"},
	"net.vpc":  {"cidr"}, "net.eip": {"address"}, "net.vpn": {"state", "vpc_ref"},
	"net.route_table": {"vpc_ref"}, "net.snat": {"source", "pool"}, "net.dnat": {"public_ip", "private_ip", "protocol"},
	"storage.snapshot": {"state", "volume_ref"}, "image.machine": {"name", "state"}, "spec.instance": {"cpu_limit"},
	"k8s.cluster": {"name", "phase", "vpc_ref", "version"}, "k8s.pool": {"name", "cluster_ref"},
	"policy.group": {"name"}, "policy.enterprise": {"name"}, "policy.acl": {"name", "vpc_ref"},
	"lb.instance": {"name", "state"}, "lb.group": {"name"}, "lb.ip_group": {"name"},
	"lb.member": {"weight", "target_ref|address"}, "lb.ip_member": {"address", "port"}, "lb.rule": {"group_ref|target_type|ip_group_ref|forward_groups|action"},
	"data.database": {"name", "state", "engine_version", "vpc_ref"}, "data.cache": {"name", "state", "engine_version", "vpc_ref"},
	"data.endpoint": {"port", "domain|address|private_ip"}, "data.node": {"state", "zone"},
	"dns.zone": {"name"}, "dns.record": {"record_type", "ttl"},
	"compute.instance": {"name", "state", "vcpus", "memory", "sku", "private_ip", "vpc_ref", "subnet_ref", "image_ref"},
	"net.subnet":       {"cidr", "vpc_ref"}, "net.eni": {"private_ip", "vpc_ref", "subnet_ref"},
	"net.route": {"destination", "hop_type"}, "net.nat": {"vpc_ref"},
	"lb.listener": {"port", "protocol"}, "lb.health": {"state"},
	"policy.rule": {"direction", "protocol"}, "policy.acl_rule": {"direction", "action"},
	"k8s.node": {"cluster_ref"}, "storage.disk": {"size"},
}

func gaps(a Resource) []string {
	out := []string{}
	if a.Paused {
		return []string{"本次未更新，保留上次清单"}
	}
	if a.Missing > 0 {
		return []string{"清单未返回，待复核"}
	}
	if _, ok := required[a.Kind]; !ok {
		out = append(out, "未配置字段核查规则")
	}
	for _, k := range required[a.Kind] {
		if a.Product == "Classic BLB" && k == "target_ref|address" {
			continue
		}
		present := false
		for _, field := range strings.Split(k, "|") {
			v := strings.TrimSpace(txt(a.Fields[field]))
			if v != "" && v != "[]" && v != "<nil>" {
				present = true
				break
			}
		}
		if !present {
			out = append(out, "缺少 "+k)
		}
	}
	for k, source := range a.Sources {
		if source["retained"] == true {
			out = append(out, "沿用 "+k)
		}
	}
	if a.Kind == "compute.instance" {
		if a.Sources["tags"]["retained"] == true || a.Fields["tags"] == nil {
			out = append(out, "标签未知")
		} else if tags, ok := a.Fields["tags"].(M); ok && len(tags) == 0 {
			out = append(out, "未打标签")
		}
	}
	for _, link := range a.Unresolved {
		if link.Reason != "" {
			out = append(out, link.Reason+" · "+link.Relation)
		} else {
			out = append(out, "引用未解析 · "+link.Relation)
		}
	}
	sort.Strings(out)
	return out
}

// Return each flow from one anchor only. Keep the same per-title page limit
// as asset detail, even for gateways shared by hundreds of hosts.
var flowAnchors = map[string]string{
	"公网绑定": "net.eip", "负载转发": "lb.instance", "边界防护": "policy.firewall",
	"路由配置": "net.nat", "路由候选": "net.nat", "SNAT 候选": "net.nat", "DNAT 候选": "net.nat", "地址转换": "net.nat",
}

func atlas(c *gin.Context) {
	u := who(c)
	var scope Scope
	if db.Where("id=? AND id IN ?", c.Param("id"), u.scopes("relation.read")).Take(&scope).Error != nil {
		fail(c, 404)
		return
	}
	coverage := slices.Contains(u.Perm[scope.ID], "coverage.read")
	result := M{"scope": scope.ID}
	cursor := c.Query("after")
	err := db.Transaction(func(tx *gorm.DB) error {
		var rows []Resource
		if err := tx.Omit("Paths", "Summary").Where("scope=? AND id>?", scope.ID, cursor).Order("id").Limit(501).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) > 500 {
			rows = rows[:500]
			result["after"] = rows[499].ID
		}
		ids := []string{}
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		var owners []Assignment
		if err := tx.Where("resource IN ?", ids).Find(&owners).Error; err != nil {
			return err
		}
		assigned := map[string]Assignment{}
		for _, v := range owners {
			assigned[v.Resource] = v
		}
		var edges []Edge
		if err := tx.Where("scope=? AND src IN ?", scope.ID, ids).Order("relation,dst").Find(&edges).Error; err != nil {
			return err
		}
		refs := map[string]map[string][]string{}
		for _, e := range edges {
			if refs[e.Src] == nil {
				refs[e.Src] = map[string][]string{}
			}
			refs[e.Src][e.Relation] = append(refs[e.Src][e.Relation], e.Dst)
		}
		anchors := []string{}
		for _, r := range rows {
			if !r.Paused && r.Missing == 0 && r.PathCounts != nil && (r.Kind == "net.eip" || r.Kind == "lb.instance" || r.Kind == "net.nat" || r.Kind == "policy.firewall") {
				anchors = append(anchors, r.ID)
			}
		}
		var projection []Resource
		if len(anchors) > 0 {
			if err := tx.Select("id,kind,paths").Where("scope=? AND id IN ?", scope.ID, anchors).Find(&projection).Error; err != nil {
				return err
			}
		}
		flows := map[string][]Path{}
		for _, a := range projection {
			for _, path := range a.Paths {
				if flowAnchors[path.Title] == a.Kind {
					flows[a.ID] = append(flows[a.ID], path)
				}
			}
		}
		nodes := []M{}
		for _, r := range rows {
			n := M{"id": r.ID, "name": r.Name, "kind": r.Kind, "native_id": r.Native, "product": r.Product, "missing": r.Missing, "paused": r.Paused, "observed_batch": r.Batch, "refs": refs[r.ID], "tags": r.Fields["tags"], "address": r.Fields["private_ip"], "cidr": r.Fields["cidr"], "state": r.Fields["state"]}
			if r.Missing > 0 || r.Paused || r.Sources["tags"]["retained"] == true {
				delete(n, "tags")
			}
			if paths := flows[r.ID]; len(paths) > 0 {
				n["flows"] = paths
				for title, total := range r.PathCounts {
					if flowAnchors[title] == r.Kind && total > pathSize {
						n["flow_more"] = true
					}
				}
			}
			if v, ok := assigned[r.ID]; ok {
				n["assignment"] = v
			}
			if coverage {
				n["issues"] = gaps(r)
			}
			nodes = append(nodes, n)
		}
		result["nodes"] = nodes
		var success Run
		if err := tx.Where("scope=? AND status='complete'", scope.ID).Order("id desc").Limit(1).Find(&success).Error; err != nil {
			return err
		}
		if success.ID == 0 {
			if err := tx.Table("inventory_states").Where("scope=? AND slot='published'", scope.ID).Find(&success).Error; err != nil {
				return err
			}
		}
		result["batch"] = success.ID
		if coverage && cursor == "" {
			var last Run
			if err := tx.Where("scope=?", scope.ID).Order("id desc").Limit(1).Find(&last).Error; err != nil {
				return err
			}
			if last.ID == 0 {
				if err := tx.Table("inventory_states").Where("scope=? AND slot='freshness'", scope.ID).Find(&last).Error; err != nil {
					return err
				}
				if last.ID == success.ID {
					last = success
				}
			}
			ops := []M{}
			for k, op := range collector.Ops {
				if op.Provider != scope.Provider {
					continue
				}
				// Do not expose upstream URLs through counts without evidence permission.
				stats := func(run Run) M {
					raw := run.Counts[k]
					if raw == nil {
						return nil
					}
					return M{"pages": raw["pages"], "records": raw["records"], "status": raw["status"], "regions": raw["regions"]}
				}
				info := M{"id": k, "attempt": stats(last), "label": op.Label, "product": op.Service, "optional": op.Product, "operation": op.Operation, "stats": stats(success)}
				info["home"] = last.Results[op.Product].Status == "home"
				if slices.Contains(u.Perm[scope.ID], "asset.evidence.read") {
					info["url"] = op.URL
				}
				ops = append(ops, info)
			}
			sort.Slice(ops, func(i, j int) bool { return txt(ops[i]["id"]) < txt(ops[j]["id"]) })
			// A subsequent failed or pending job does not replace the published inventory.
			failures := []string{}
			for _, v := range success.Results {
				if v.Status == "failed" {
					failures = append(failures, v.Label)
				}
			}
			sort.Strings(failures)
			result["coverage"] = M{"published_failures": failures, "operations": ops, "status": last.displayStatus(), "error": last.Error, "last": last.ID, "published": success.Finished}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	must(err)
	c.JSON(200, result)
}
