package main

import (
	"sort"
	"strings"
)

// Precompute bounded paths from the same scope and release. Never infer membership from an IP.
func summarize(resources []Resource, edges map[Edge]bool) {
	type key struct{ id, rel string }
	index := map[string]*Resource{}
	for i := range resources {
		r := &resources[i]
		index[r.ID] = r
		r.Summary = nil
	}
	in, out := map[key][]*Resource{}, map[key][]*Resource{}
	for e := range edges {
		a, b := key{e.Src, e.Relation}, key{e.Dst, e.Relation}
		out[a] = append(out[a], index[e.Dst])
		in[b] = append(in[b], index[e.Src])
	}
	for _, adj := range []map[key][]*Resource{in, out} {
		for _, nodes := range adj {
			sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
		}
	}
	for i := range resources {
		r := &resources[i]
		emit := func(title string, path ...*Resource) {
			if len(r.Summary) >= 60 {
				return
			}
			nodes := []M{}
			for _, node := range path {
				label := node.Name
				f := node.Fields
				switch node.Kind {
				case "policy.rule":
					parts := []string{}
					for _, k := range []string{"protocol", "port_expr", "start", "end", "source_ip", "destination_ip", "cidr", "group_ref", "action"} {
						if s := txt(f[k]); s != "" {
							parts = append(parts, s)
						}
					}
					if len(parts) > 0 {
						label = strings.Join(parts, " · ")
					}
				case "lb.listener":
					label = txt(f["protocol"]) + " / " + txt(f["port"])
				case "lb.member", "lb.ip_member":
					if f["address"] != nil {
						label = txt(f["address"])
					}
					if f["port"] != nil {
						label += " · " + strings.Trim(txt(f["port"]), "[]")
					}
				}
				nodes = append(nodes, M{"id": node.ID, "product": node.Product, "name": label})
			}
			r.Summary = append(r.Summary, M{"title": title, "items": nodes})
		}
		chain := func(x *Resource, rels ...string) []*Resource {
			var nodes []*Resource
			for _, rel := range rels {
				nodes = append(nodes, out[key{x.ID, rel}]...)
			}
			return append(nodes, x)
		}
		switch r.Kind {
		case "compute.instance":
			for _, member := range in[key{r.ID, "伸缩主机"}] {
				emit("弹性伸缩", chain(member, "所属伸缩组")...)
			}
			for _, node := range in[key{r.ID, "运行于"}] {
				emit("容器归属", chain(node, "所属集群", "所属节点池")...)
			}
			targets := []*Resource{r}
			for _, x := range in[key{r.ID, "挂载主机"}] {
				if x.Kind == "storage.disk" {
					emit("挂载云盘", x)
					continue
				}
				targets = append(targets, x)
				emit("网卡归属", chain(x, "所属网络", "所属子网")...)
				for _, g := range out[key{x.ID, "绑定安全组"}] {
					emit("安全组", x, g)
				}
			}
			for _, x := range targets {
				for _, rel := range []string{"后端主机", "后端网卡"} {
					for _, m := range in[key{x.ID, rel}] {
						for _, g := range out[key{m.ID, "所属服务器组"}] {
							emit("后端成员", append(chain(g, "所属负载均衡"), m)...)
						}
					}
				}
			}
		case "policy.group":
			for _, rule := range in[key{r.ID, "所属安全组"}] {
				dir := map[string]string{"ingress": "入站", "egress": "出站"}[strings.ToLower(txt(rule.Fields["direction"]))]
				if dir == "" {
					dir = "方向待核实"
				}
				emit(dir, rule)
			}
		case "lb.instance":
			for _, l := range in[key{r.ID, "所属负载均衡"}] {
				if l.Kind != "lb.listener" {
					continue
				}
				emit("监听", l)
				for _, g := range out[key{l.ID, "默认服务器组"}] {
					emit("默认目标", l, g)
				}
				for _, rule := range in[key{l.ID, "所属监听"}] {
					for _, g := range out[key{rule.ID, "转发至"}] {
						emit("转发规则", l, rule, g)
					}
				}
			}
		case "lb.group", "lb.ip_group":
			for _, rel := range []string{"所属服务器组", "所属 IP 组"} {
				for _, m := range in[key{r.ID, rel}] {
					emit("后端成员", m)
				}
			}
		}
	}
}
