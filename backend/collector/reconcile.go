package collector

import "slices"

// Compare current API observations only, before retained fields enter the snapshot.
// Keep contradictions as reviewable references, never as traversable edges.
func reconcile(items map[string]*Asset) {
	primary := map[string]*Asset{}
	claims := map[string]map[string]bool{}
	for _, a := range items {
		if a.Kind != vm {
			continue
		}
		id := str(a.Fields["primary_eni"])
		if a.Product == "BCC" {
			id = str(a.Fields["eni_refs"])
		}
		if id != "" {
			primary[key("net.eni", "", id)] = a
		}
		for _, spec := range [][3]string{{"attached_nics", "net.eni", "挂载网卡"}, {"eni_refs", "net.eni", "挂载网卡"}, {"volume_refs", "storage.disk", "挂载云盘"}} {
			for _, v := range many(a.Fields[spec[0]]) {
				if str(v) == "" {
					continue
				}
				k := key(spec[1], "", str(v))
				if claims[k] == nil {
					claims[k] = map[string]bool{}
				}
				if !claims[k][a.ID()] {
					claims[k][a.ID()] = true
					// Do not turn a corroborating observation into another graph edge.
					peer := items[k]
					if spec[0] != "attached_nics" && (peer == nil || !slices.Contains(many(peer.Fields["instance_ref"]), any(a.ID()))) {
						a.link(spec[2], spec[1], "", v)
					}
				}
			}
		}
	}
	// Some providers expose a primary NIC only on the VM. Resolve exact,
	// unique IDs in this inventory, never an address or a secondary NIC.
	for _, a := range items {
		for i, l := range a.Links {
			host := primary[l.Target]
			if host == nil || items[l.Target] != nil || len(claims[l.Target]) != 1 || !claims[l.Target][host.ID()] || l.Reason != "" {
				continue
			}
			switch l.Relation {
			case "绑定对象":
				a.Links[i].Target = host.Key()
			case "后端网卡":
				a.Links[i] = Link{Relation: "后端主机", Target: host.Key()}
			}
		}
	}
	for identity, a := range items {
		// A provider image ID or built-in NIC ID may exist only on the instance.
		// Preserve the observed fields, without manufacturing missing asset edges.
		a.Links = slices.DeleteFunc(a.Links, func(l Link) bool {
			if items[l.Target] != nil {
				return false
			}
			if l.Relation == "使用镜像" {
				return true
			}
			if l.Relation != "挂载网卡" {
				return false
			}
			id := str(a.Fields["primary_eni"])
			if a.Product == "BCC" {
				id = str(a.Fields["eni_refs"])
			}
			return id != "" && l.Target == key("net.eni", "", id)
		})
		for i, l := range a.Links {
			b := items[l.Target]
			if b == nil {
				continue
			}
			different := func(field string) bool {
				x, y := str(a.Fields[field]), str(b.Fields[field])
				return x != "" && y != "" && x != y
			}
			reason := ""
			switch l.Relation {
			case "绑定公网 IP", "关联网卡公网地址":
				if a.Kind != vm && a.Kind != "net.eni" {
					break
				}
				for _, binding := range b.Links {
					if binding.Relation != "绑定对象" || binding.Target == identity {
						continue
					}
					// EIP may point at the VM while its reverse reference is
					// reported by the NIC, or vice versa. Both are consistent.
					target := items[binding.Target]
					if target != nil && ((target.Kind == "net.eni" && a.Kind == vm && str(target.Fields["instance_ref"]) == a.ID()) ||
						(target.Kind == vm && a.Kind == "net.eni" && str(a.Fields["instance_ref"]) == target.ID())) {
						continue
					}
					reason = "公网地址的绑定对象与本端记录不一致"
				}
			case "挂载文件系统", "关联负载均衡", "所属子网", "使用路由表", "绑定网络 ACL", "防护负载均衡", "保护网关":
				if different("vpc_ref") {
					reason = "两端 VPC 不一致"
				}
			case "下一跳":
				if b.Kind == "net.vpn" || b.Kind == "net.nat" {
					if table := items[key("net.route_table", "", a.Parent)]; table != nil {
						left, right := str(table.Fields["vpc_ref"]), str(b.Fields["vpc_ref"])
						if left != "" && right != "" && left != right {
							reason = "路由表与网关 VPC 不一致"
						}
					}
				}
			case "伸缩主机":
				if group := items[key("compute.scaling", "", a.Parent)]; group != nil {
					vpc := str(group.Fields["vpc_ref"])
					if vpc != "" && str(b.Fields["vpc_ref"]) != "" && vpc != str(b.Fields["vpc_ref"]) {
						reason = "伸缩组与主机 VPC 不一致"
					}
				}
			case "节点池成员":
				if ref := str(b.Fields["pool_ref"]); ref != "" && ref != a.ID() {
					reason = "节点与节点池归属冲突"
				}
			case "挂载网卡", "挂载云盘":
				owners := many(b.Fields["instance_ref"])
				if str(b.Fields["instance_ref"]) != "" && str(b.Fields["instance_ref"]) != "[]" && !slices.Contains(owners, any(a.ID())) {
					reason = "挂载目标与主机清单冲突"
				}
				if b.Kind == "net.eni" && (len(claims[l.Target]) > 1 || different("vpc_ref")) {
					reason = "网卡归属冲突"
				}
			case "挂载主机":
				if a.Kind == "net.eni" && (len(claims[identity]) > 1 || len(claims[identity]) == 1 && !claims[identity][b.ID()] || different("vpc_ref")) {
					reason = "网卡归属冲突"
				}
				if a.Kind == "storage.disk" && len(claims[identity]) > 0 && !claims[identity][b.ID()] && len(many(a.Fields["instance_ref"])) == 1 {
					reason = "云盘挂载归属冲突"
				}
			case "运行于":
				if cluster := items[key("k8s.cluster", "", str(a.Fields["cluster_ref"]))]; cluster != nil {
					vpc := str(cluster.Fields["vpc_ref"])
					if vpc != "" && str(b.Fields["vpc_ref"]) != "" && vpc != str(b.Fields["vpc_ref"]) {
						reason = "集群与主机 VPC 不一致"
					}
				}
			}
			a.Links[i].Reason = reason
		}
	}
}
