package main

import (
	"net/netip"
	"sort"
	"strings"
)

// Steps are ordered in reading direction. Via describes the transition from the previous step.
type Step struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	Via  string `json:"via,omitempty"`
	Note string `json:"note,omitempty"`
}
type Path struct {
	Title string `json:"title"`
	Steps []Step `json:"steps"`
}

func note(r *Resource) string {
	f := r.Fields
	join := func(keys ...string) string {
		a := []string{}
		for _, k := range keys {
			if v := strings.Trim(txt(f[k]), "[]"); v != "" {
				switch k {
				case "priority":
					v = "优先级 " + v
				case "port", "port_expr":
					v = "端口 " + v
				case "action":
					if action := map[string]string{"drop": "拒绝", "accept": "允许", "forward": "转发", "redirect": "重定向"}[strings.ToLower(v)]; action != "" {
						v = action
					}
				case "start":
					if end := txt(f["end"]); end != "" && end != v {
						v += "-" + end
					}
					v = "端口 " + v
				case "end":
					if f["start"] != nil {
						continue
					}
				case "source_ip":
					v = "来源 " + v
				case "destination_ip":
					v = "目标 " + v
				}
				a = append(a, v)
			}
		}
		return strings.Join(a, " · ")
	}
	switch r.Kind {
	case "lb.rule":
		return join("action", "domain", "condition", "value", "priority")
	case "lb.listener":
		return join("protocol", "port")
	case "lb.member", "lb.ip_member":
		s := join("address", "port")
		if f["weight"] != nil {
			s += " · 权重 " + txt(f["weight"])
		}
		return s
	case "policy.rule":
		dir := map[string]string{"ingress": "入站", "egress": "出站"}[strings.ToLower(txt(f["direction"]))]
		if dir == "" {
			dir = "方向待核实"
		}
		return dir + " · " + join("protocol", "port_expr", "start", "end", "source_ip", "destination_ip", "cidr", "group_ref", "action", "priority")
	case "net.dnat":
		return join("protocol", "public_ip", "public_port") + " → " + join("private_ip", "private_port")
	case "net.snat":
		return join("source") + " → " + join("pool")
	default:
		return join("address", "private_ip", "cidr")
	}
}

// Verified paths follow IDs. DNAT candidates are kept separate from the edge table.
func buildPaths(rows []Resource, edges map[Edge]bool) {
	byID := map[string]*Resource{}
	type key struct{ id, rel string }
	adj := map[key][]*Resource{}
	for i := range rows {
		r := &rows[i]
		r.Paths = nil
		byID[r.ID] = r
	}
	for e := range edges {
		a, b := byID[e.Src], byID[e.Dst]
		if a == nil || b == nil || a.Scope != e.Scope || b.Scope != e.Scope || a.Missing != 0 || b.Missing != 0 || a.Batch != b.Batch {
			continue
		}
		for _, pair := range []struct {
			src, dst *Resource
			rel      string
		}{{a, b, e.Relation}, {b, a, "-" + e.Relation}} {
			k := key{pair.src.ID, pair.rel}
			adj[k] = append(adj[k], pair.dst)
		}
	}
	less := func(a, b *Resource) bool {
		if a.Name == b.Name {
			return a.ID < b.ID
		}
		return a.Name < b.Name
	}
	for _, v := range adj {
		sort.Slice(v, func(i, j int) bool { return less(v[i], v[j]) })
	}
	ordered := make([]*Resource, len(rows))
	for i := range rows {
		ordered[i] = &rows[i]
	}
	sort.Slice(ordered, func(i, j int) bool { return less(ordered[i], ordered[j]) })
	type hop struct{ rel, kind, label string }
	// Build paths once and index them on every participant. Keep direct relations separately paginated.
	emit := func(title string, steps []Step) {
		if len(steps) < 2 {
			return
		}
		for _, s := range steps {
			r := byID[s.ID]
			if len(r.Paths) < 60 {
				r.Paths = append(r.Paths, Path{title, steps})
			}
		}
	}
	step := func(r *Resource, label string) Step { return Step{r.ID, r.Kind, r.Name, label, note(r)} }
	// The DNAT APIs expose a target IP, not a server ID. Resolve only a unique
	// current NIC in the exact same VPC. Never persist this as a binding.
	type endpoint struct {
		vpc string
		ip  netip.Addr
	}
	owners := map[endpoint]*Resource{}
	current := func(r *Resource, field string) bool { return r.Sources[field]["retained"] != true }
	for _, nic := range ordered {
		if nic.Kind != "net.eni" || !current(nic, "private_ip") || !current(nic, "vpc_ref") {
			continue
		}
		ips, _ := nic.Fields["private_ip"].([]any)
		for _, vpc := range adj[key{nic.ID, "所属网络"}] {
			for _, raw := range ips {
				ip, err := netip.ParseAddr(txt(raw))
				if err != nil {
					continue
				}
				k := endpoint{vpc.ID, ip}
				if old, ok := owners[k]; ok && old != nic {
					owners[k] = nil
				} else {
					owners[k] = nic
				}
			}
		}
	}
	for _, r := range ordered {
		next := func(rel string) []*Resource { return adj[key{r.ID, rel}] }
		var walk func(string, []Step, ...hop)
		walk = func(title string, path []Step, hops ...hop) {
			if len(hops) > 0 {
				h := hops[0]
				found := false
				for _, dst := range adj[key{path[len(path)-1].ID, h.rel}] {
					if dst.Kind != h.kind {
						continue
					}
					found = true
					walk(title, append(path[:len(path):len(path)], step(dst, h.label)), hops[1:]...)
				}
				if found {
					return
				}
			}
			emit(title, path)
		}
		start := []Step{step(r, "")}
		switch r.Kind {
		case "lb.listener":
			for _, lb := range next("所属负载均衡") {
				heads := [][]Step{{step(lb, ""), step(r, "监听")}}
				if ips := adj[key{lb.ID, "-绑定对象"}]; len(ips) > 0 {
					heads = nil
					for _, ip := range ips {
						heads = append(heads, []Step{step(ip, ""), step(lb, "绑定"), step(r, "监听")})
					}
				}
				for _, head := range heads {
					forward := func(path []Step, g *Resource, label string) {
						path = append(path[:len(path):len(path)], step(g, label))
						rel := "-所属服务器组"
						if g.Kind == "lb.ip_group" {
							rel = "-所属 IP 组"
						}
						members := adj[key{g.ID, rel}]
						if len(members) == 0 {
							emit("负载转发", path)
						}
						for _, m := range members {
							p := append(path[:len(path):len(path)], step(m, "选择成员"))
							if len(adj[key{m.ID, "后端网卡"}]) > 0 {
								walk("负载转发", p, hop{"后端网卡", "net.eni", "后端网卡"}, hop{"挂载主机", "compute.instance", "挂载于"})
							} else {
								walk("负载转发", p, hop{"后端主机", "compute.instance", "后端主机"})
							}
						}
					}
					for _, rule := range next("-所属监听") {
						p := append(head[:len(head):len(head)], step(rule, "匹配规则"))
						groups := adj[key{rule.ID, "转发至"}]
						if len(groups) == 0 {
							emit("监听规则", p)
						}
						for _, g := range groups {
							forward(p, g, "转发至")
						}
					}
					for _, g := range next("默认服务器组") {
						forward(head, g, "默认转发")
					}
				}
			}
		case "compute.instance":
			walk("网络归属", start, hop{"所属子网", "net.subnet", "位于"}, hop{"所属网络", "net.vpc", "属于"})
		case "net.eni":
			for _, vm := range next("挂载主机") {
				p := []Step{step(vm, ""), step(r, "挂载网卡")}
				walk("网络归属", p, hop{"所属子网", "net.subnet", "接入"}, hop{"所属网络", "net.vpc", "属于"})
				if len(next("绑定安全组")) > 0 {
					walk("安全策略", p, hop{"绑定安全组", "policy.group", "绑定"}, hop{"-所属安全组", "policy.rule", "配置规则"})
				}
			}
		case "k8s.node":
			for _, cluster := range next("所属集群") {
				p := []Step{step(cluster, "")}
				for _, pool := range next("所属节点池") {
					if len(adj[key{pool.ID, "所属集群"}]) == 1 && adj[key{pool.ID, "所属集群"}][0] == cluster {
						p = append(p, step(pool, "包含节点池"))
						break
					}
				}
				walk("容器归属", append(p, step(r, "管理节点")), hop{"运行于", "compute.instance", "运行于"})
			}
		case "storage.disk":
			for _, vm := range next("挂载主机") {
				walk("存储依赖", []Step{step(vm, ""), step(r, "挂载云盘")}, hop{"-源云盘", "storage.snapshot", "生成快照"})
			}
		case "net.dnat":
			ip, err := netip.ParseAddr(txt(r.Fields["private_ip"]))
			if err != nil || !current(r, "private_ip") {
				continue
			}
			for _, nat := range next("所属网关") {
				if !current(nat, "vpc_ref") {
					continue
				}
				for _, vpc := range adj[key{nat.ID, "所属网络"}] {
					nic := owners[endpoint{vpc.ID, ip}]
					if nic == nil || !current(nic, "instance_ref") {
						continue
					}
					for _, vm := range adj[key{nic.ID, "挂载主机"}] {
						emit("DNAT 候选", []Step{step(nat, ""), step(r, "目标转换"), step(nic, "地址匹配"), step(vm, "挂载于")})
					}
				}
			}
		case "net.nat":
			walk("地址转换", start, hop{"-所属网关", "net.snat", "源转换"})
			walk("地址转换", start, hop{"-所属网关", "net.dnat", "目标转换"})
		}
	}
}
