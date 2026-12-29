package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"slices"
)

// Only identity-defining references participate. A server attached to a
// database, load balancer or cluster has its own lifecycle.
func ownedBy(kind, rel string) bool {
	switch kind {
	case "storage.mount":
		return rel == "所属文件系统"
	case "config.backup", "config.parameters":
		return rel == "配置所属实例"
	case "policy.firewall_rule":
		return rel == "所属防火墙"
	case "net.cen_attachment":
		return rel == "所属云企业网"
	case "compute.scaling_member":
		return rel == "所属伸缩组"
	case "data.mongo_node", "data.node", "data.endpoint":
		return rel == "所属实例"
	case "policy.rule":
		return rel == "所属安全组" || rel == "所属企业安全组"
	case "policy.acl_rule":
		return rel == "所属网络 ACL" || rel == "适用子网"
	case "k8s.node", "k8s.pool":
		return rel == "所属集群"
	case "lb.rule", "lb.health":
		return rel == "所属监听"
	case "lb.listener", "lb.group", "lb.ip_group":
		return rel == "所属负载均衡"
	case "lb.member":
		return rel == "所属服务器组"
	case "lb.ip_member":
		return rel == "所属 IP 组"
	case "net.route":
		return rel == "所属路由表"
	case "net.snat", "net.dnat":
		return rel == "所属网关"
	case "dns.record":
		return rel == "所属域名"
	}
	return false
}

// Resolve after all parent UUIDs are known. Prior edges cover children absent
// from this run. Compare restored identities too, including archived parents.
func splitChildren(tx *gorm.DB, items map[string]*collector.Asset, prev map[string]Edition, old map[string]Resource, ids map[string]string, generations map[string]uint, archived *[]Resource) error {
	replaced := map[string]bool{}
	for _, r := range *archived {
		replaced[r.ID] = true
	}
	for {
		changed := false
		for k, r := range old {
			v := prev[r.ID]
			split := false
			for _, l := range v.Links {
				if !l.Out || !ownedBy(r.Kind, l.Relation) {
					continue
				}
				if replaced[l.ID] {
					split = true
					break
				}
				if a := items[k]; a != nil && a.Parent != "" {
					for _, ref := range a.Links {
						if ref.Relation == l.Relation && ids[ref.Target] != "" && ids[ref.Target] != l.ID && prev[l.ID].Identity == ref.Target {
							split = true
						}
					}
				}
			}
			if !split {
				continue
			}
			changed = true
			replaced[r.ID] = true
			delete(old, k)
			if !v.Archived {
				if e := tx.Delete(&r).Error; e != nil {
					return e
				}
				*archived = append(*archived, r)
			}
			if items[k] != nil {
				ids[k] = uuid.NewString()
				generations[k] = max(1, r.Generation) + 1
			}
		}
		if !changed {
			return nil
		}
	}
}

func classify(r Resource, d M) string {
	if d["metrics"] != nil {
		return "运行状态"
	}
	if d["event"] == "待复核" || d["event"] == "暂停采集" || d["event"] == "恢复" {
		return "采集"
	}
	if d["归属调整"] != nil {
		return "普通"
	}
	network := slices.Contains([]string{"policy.rule", "policy.acl_rule", "net.eip", "net.route", "net.dnat", "net.snat", "lb.listener", "lb.rule"}, r.Kind)
	if d["event"] != nil && network {
		return "高风险"
	}
	for _, k := range []string{"added", "removed"} {
		if rel := txt(d[k]); rel != "" && (network || slices.Contains([]string{"绑定安全组", "绑定公网 IP", "使用路由表", "下一跳", "绑定网络 ACL", "关联网卡公网地址", "转发至", "默认服务器组"}, rel)) {
			return "高风险"
		}
	}
	fields, _ := d["fields"].(M)
	for key, pair := range fields {
		values, ok := pair.([]any)
		if !ok || len(values) != 2 || norm(key, values[0]) == norm(key, values[1]) {
			continue
		}
		switch key {
		case "name", "tags", "description", "project", "updated_at", "expires_at", "billing":
			continue
		case "public_ip", "public_access", "public_domain", "eip_ref", "port", "public_port", "private_port", "backend_port", "frontend_port", "port_expr", "groups", "acl_ref", "acl_ids", "table_ref", "hop_id", "source_ip", "destination_ip", "deletion_protection":
			return "高风险"
		}
		if network {
			return "高风险"
		}
	}
	return "普通"
}

func markFields(r *Resource) {
	r.Meta = map[string]M{}
	for k, v := range r.Sources {
		if v["unit"] != nil || v["retained"] == true {
			r.Meta[k] = M{"unit": v["unit"], "retained": v["retained"] == true}
		}
	}
	if r.Missing > 0 || r.Paused {
		for k := range r.Fields {
			if r.Meta[k] == nil {
				r.Meta[k] = M{}
			}
			r.Meta[k]["retained"] = true
		}
	}
}

const freshTags = "coalesce(missing,0)=0 and not coalesce(paused,false) and coalesce(sources->'tags'->>'retained','false')<>'true'"
