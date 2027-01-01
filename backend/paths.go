package main

import (
	"net/netip"
	"slices"
	"sort"
	"strings"
)

// Steps are ordered in reading direction. Via describes the transition from the previous step.
type Step struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Via      string `json:"via,omitempty"`
	Note     string `json:"note,omitempty"`
	Inferred bool   `json:"inferred,omitempty"`
	Warning  string `json:"warning,omitempty"`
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
			if v := fresh(r, k); v != "" {
				switch k {
				case "priority":
					v = "优先级 " + v
				case "port", "port_expr", "backend_port":
					v = "端口 " + v
				case "action":
					if action := map[string]string{"drop": "拒绝", "deny": "拒绝", "reject": "拒绝", "accept": "允许", "allow": "允许", "forward": "转发", "redirect": "重定向"}[strings.ToLower(v)]; action != "" {
						v = action
					}
				case "start":
					if end := fresh(r, "end"); end != "" && end != v {
						v += "-" + end
					}
					v = "端口 " + v
				case "end":
					if f["start"] != nil {
						continue
					}
				case "source_ip":
					v = "来源 " + v
				case "destination_ip", "destination_group":
					v = "目标 " + v
				}
				a = append(a, v)
			}
		}
		return strings.Join(a, " · ")
	}
	switch r.Kind {
	case "storage.mount":
		return join("domain", "private_ip", "state")
	case "storage.fs":
		return join("protocol", "state")
	case "compute.function":
		return join("runtime", "handler")
	case "config.backup":
		return join("backup_days", "backup_time")
	case "mq.rabbit":
		return join("engine_version", "state")
	case "compute.scaling":
		return join("state", "scale_mode")
	case "compute.scaling_member":
		return join("zone", "state")
	case "data.mongodb", "data.database", "data.cache":
		return join("engine", "engine_version", "state")
	case "data.endpoint":
		return join("network_type", "domain", "address", "private_ip", "port")
	case "data.mongo_node", "data.node":
		return join("role", "zone", "state")
	case "dns.record":
		return join("record_type", "target", "line", "ttl")
	case "lb.rule":
		return join("action", "domain", "url", "conditions", "condition", "value", "priority", "backend_port")
	case "lb.listener":
		return join("protocol", "port")
	case "lb.member", "lb.ip_member":
		s := join("address", "port", "health")
		if fresh(r, "weight") != "" {
			s += " · 权重 " + txt(f["weight"])
		}
		return s
	case "policy.acl_rule", "policy.rule":
		dir := map[string]string{"ingress": "入站", "egress": "出站"}[strings.ToLower(fresh(r, "direction"))]
		if dir == "" {
			dir = "方向待核实"
		}
		return dir + " · " + join("protocol", "port_expr", "start", "end", "source_ip", "destination_ip", "cidr", "group_ref", "destination_group", "action", "priority")
	case "net.route":
		return join("source", "destination", "hop_type", "hop_id")
	case "lb.health":
		return join("state", "port")
	case "net.dnat":
		return join("protocol", "public_ip", "public_port") + " → " + join("private_ip", "private_port")
	case "net.snat":
		return join("source") + " → " + join("pool")
	default:
		return join("address", "private_ip", "cidr")
	}
}

// Verified paths follow IDs. DNAT candidates are kept separate from the edge table.
func buildPaths(rows []Resource, edges map[Edge]bool) []PathPage {
	pages := pageBuilder{tail: map[[2]string]int{}}
	byID := map[string]*Resource{}
	type key struct{ id, rel string }
	adj := map[key][]*Resource{}
	for i := range rows {
		r := &rows[i]
		r.Paths = nil
		r.PathCounts = map[string]int{}
		if r.Kind == "compute.instance" && !r.Paused && r.Missing == 0 {
			// Zero means the new context pass ran and found no additional links.
			r.PathCounts["周边网络"] = 0
		}
		byID[r.ID] = r
	}
	for e := range edges {
		a, b := byID[e.Src], byID[e.Dst]
		if a == nil || b == nil || a.Scope != e.Scope || b.Scope != e.Scope || a.Paused || b.Paused || a.Missing != 0 || b.Missing != 0 || a.Batch != b.Batch {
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
	// A verified instance-side attachment may be the only reference.
	// Normalize it for traversal only, without adding a second persisted edge.
	for i := range rows {
		nic := &rows[i]
		if nic.Kind != "net.eni" {
			continue
		}
		link := key{nic.ID, "挂载主机"}
		claims := adj[key{nic.ID, "-挂载网卡"}]
		if len(adj[link]) == 0 && len(claims) == 1 && claims[0].Kind == "compute.instance" && fresh(nic, "instance_ref") == "" {
			adj[link] = claims
		}
	}
	// A subnet's verified parent is useful when the instance omits its VPC.
	// Keep this local to traversal. A contradictory/retained ID cannot qualify.
	for i := range rows {
		n := &rows[i]
		if n.Kind != "net.eni" && n.Kind != "compute.instance" {
			continue
		}
		subs := adj[key{n.ID, "所属子网"}]
		vk := key{n.ID, "所属网络"}
		if len(subs) == 1 && len(adj[vk]) == 0 && n.Fields["vpc_ref"] == nil {
			if parents := adj[key{subs[0].ID, "所属网络"}]; len(parents) == 1 {
				adj[vk] = parents
			}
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
	indexPath := func(title string, steps []Step) {
		if len(steps) < 2 {
			return
		}
		included := map[string]bool{}
		for _, s := range steps {
			if !included[s.ID] {
				pages.add(byID[s.ID], Path{title, steps})
				included[s.ID] = true
			}
		}
	}
	step := func(r *Resource, label string) Step {
		s := Step{ID: r.ID, Kind: r.Kind, Name: r.Name, Via: label, Note: note(r)}
		s.Inferred = label == "解析值匹配" || label == "网段匹配" || label == "地址匹配" || label == "源段匹配"
		if len(r.Unresolved) > 0 {
			s.Warning = "部分关联仅有标识或待核对"
		}
		if r.Kind == "lb.health" && isBad(fresh(r, "state")) || isBad(fresh(r, "health")) {
			s.Warning = "健康异常"
		}
		if r.Kind == "net.route" && len(adj[key{r.ID, "下一跳"}]) == 0 && fresh(r, "hop_id") != "" {
			s.Warning = "下一跳未解析"
		}
		return s
	}
	// Materialize the host's surroundings across ALL paths, including overflow
	// pages. These are configuration associations, never extra traffic hops.
	type anchor struct{ host, parent string }
	seenContext := map[anchor]bool{}
	// Avoid rescanning every resource in a VPC for each of its instances.
	peersByVPC := map[string][]*Resource{}
	for _, peer := range ordered {
		if peer.Kind == "net.peer" {
			for _, vpc := range adj[key{peer.ID, "所属网络"}] {
				peersByVPC[vpc.ID] = append(peersByVPC[vpc.ID], peer)
			}
		}
	}
	contextFor := func(host, parent *Resource) {
		k := anchor{host.ID, parent.ID}
		if seenContext[k] {
			return
		}
		seenContext[k] = true
		add := func(steps ...Step) {
			path := []Step{step(host, ""), step(parent, "关联资源")}
			pages.add(host, Path{"周边网络", append(path, steps...)})
		}
		switch parent.Kind {
		case "net.vpc":
			for _, peer := range peersByVPC[parent.ID] {
				add(step(peer, "对等连接"))
			}
			for _, attachment := range adj[key{parent.ID, "-接入私有网络"}] {
				for _, cen := range adj[key{attachment.ID, "所属云企业网"}] {
					add(step(attachment, "网络接入点"), step(cen, "接入云企业网"))
				}
			}
		case "lb.instance":
			for _, rel := range []string{"-防护负载均衡", "绑定安全组", "绑定企业安全组"} {
				for _, n := range adj[key{parent.ID, rel}] {
					label := "入口安全组"
					if n.Kind == "edge.waf" {
						label = "网站防护"
					}
					add(step(n, label))
				}
			}
		case "net.eip":
			for _, b := range adj[key{parent.ID, "-边界实例"}] {
				for _, fw := range adj[key{b.ID, "绑定防火墙"}] {
					add(step(b, "公网边界"), step(fw, "关联防火墙"))
				}
			}
		}
	}

	// Gateway protection is a configuration relationship, never a traffic hop.
	// Extend only paths that already reached a NAT in this publication.
	emit := func(title string, steps []Step) {
		indexPath(title, steps)
		if title == "网络归属" || title == "公网绑定" || title == "负载转发" {
			for _, n := range steps {
				if n.Kind != "compute.instance" {
					continue
				}
				for _, p := range steps {
					if p.Kind == "net.vpc" || p.Kind == "lb.instance" || p.Kind == "net.eip" {
						contextFor(byID[n.ID], byID[p.ID])
					}
				}
			}
		}
		if title != "路由配置" && title != "路由候选" && title != "SNAT 候选" && title != "DNAT 候选" {
			return
		}
		for _, n := range steps {
			if n.Kind != "net.nat" {
				continue
			}
			label := "网关防护"
			if strings.HasSuffix(title, "候选") {
				label += "候选"
			}
			bind := func(boundary, fw *Resource) {
				if fw.Kind != "policy.firewall" {
					return
				}
				path := slices.Clone(steps)
				if title == "DNAT 候选" {
					head := []Step{step(fw, "")}
					if boundary != nil {
						head = append(head, step(boundary, "关联边界"))
					}
					path[0].Via = "防护对象"
					path = append(head, path...)
				} else {
					if boundary != nil {
						path = append(path, step(boundary, "对应边界"))
					}
					path = append(path, step(fw, "受其防护"))
				}
				indexPath(label, path)
			}
			for _, fw := range adj[key{n.ID, "-保护网关"}] {
				bind(nil, fw)
			}
			for _, boundary := range adj[key{n.ID, "-边界实例"}] {
				if boundary.Kind != "policy.boundary" {
					continue
				}
				for _, fw := range adj[key{boundary.ID, "绑定防火墙"}] {
					bind(boundary, fw)
				}
			}
		}
	}
	// DNS values identify candidates only within one release and scope.
	type dnsKey struct {
		scope, batch uint
		value        string
	}
	candidates := map[dnsKey]*Resource{}
	canonical := func(v string) string { return strings.TrimSuffix(strings.ToLower(v), ".") }
	for _, asset := range ordered {
		if asset.Paused || asset.Missing != 0 {
			continue
		}
		if asset.Kind == "storage.bucket" && asset.Product == "BOS" && fresh(asset, "region") != "" {
			name := canonical(asset.Native + "." + fresh(asset, "region") + ".bcebos.com")
			k := dnsKey{asset.Scope, asset.Batch, name}
			if _, found := candidates[k]; found {
				candidates[k] = nil
			} else {
				candidates[k] = asset
			}
		}
		field := map[string]string{"edge.cdn": "cname", "edge.waf": "cname", "storage.bucket": "public_domain", "data.endpoint": "domain", "lb.instance": "dns", "net.eip": "address"}[asset.Kind]
		if field == "" {
			continue
		}
		value := canonical(fresh(asset, field))
		if value == "" {
			continue
		}
		k := dnsKey{asset.Scope, asset.Batch, value}
		if _, dup := candidates[k]; dup {
			candidates[k] = nil
		} else {
			candidates[k] = asset
		}
	}
	// The DNAT APIs expose a target IP, not a server ID. Resolve only a unique
	// current endpoint in the same VPC. Never persist this as a binding.
	// Missing VPC inventory must not prevent a candidate when BOTH sides
	// supply the same current VPC ID. Never manufacture a VPC resource.
	type domain struct {
		scope, batch uint
		id, ref      string
	}
	domainOf := func(r *Resource) domain {
		if r.Paused || r.Missing != 0 || r.Sources["vpc_ref"]["retained"] == true {
			return domain{}
		}
		parents := adj[key{r.ID, "所属网络"}]
		if len(parents) == 1 {
			return domain{scope: r.Scope, batch: r.Batch, id: parents[0].ID}
		}
		if ref := fresh(r, "vpc_ref"); len(parents) == 0 && ref != "" {
			return domain{scope: r.Scope, batch: r.Batch, ref: ref}
		}
		return domain{}
	}
	type endpoint struct {
		vpc domain
		ip  netip.Addr
	}
	owners := map[endpoint]*Resource{}
	current := func(r *Resource, field string) bool { return r.Sources[field]["retained"] != true }
	addresses := func(r *Resource) []any {
		if !current(r, "private_ip") {
			return nil
		}
		// Volcengine may provide only PrimaryIpAddress in ENI details.
		if ips, ok := r.Fields["private_ip"].([]any); ok {
			if len(ips) > 0 {
				return ips
			}
		} else if ip := fresh(r, "private_ip"); ip != "" {
			return []any{ip}
		}
		if r.Kind == "net.eni" && fresh(r, "primary_ip") != "" {
			return []any{r.Fields["primary_ip"]}
		}
		return nil
	}
	// Prefer the real ENI when it confirms the same address on the same host.
	// An address claimed by different hosts is never an unambiguous endpoint.
	for _, kind := range []string{"net.eni", "compute.instance"} {
		for _, n := range ordered {
			if n.Kind != kind || !current(n, "vpc_ref") {
				continue
			}
			if zone := domainOf(n); zone != (domain{}) {
				for _, raw := range addresses(n) {
					ip, err := netip.ParseAddr(txt(raw))
					if err != nil {
						continue
					}
					k := endpoint{zone, ip}
					old, exists := owners[k]
					if !exists {
						owners[k] = n
						continue
					}
					if old == n || old != nil && old.Kind == "net.eni" && kind == "compute.instance" && slices.Contains(adj[key{old.ID, "挂载主机"}], n) {
						continue
					}
					owners[k] = nil
				}
			}
		}
	}
	// SNAT matches only suggest possible source translations. No routing or
	// firewall decision is inferred from address containment.
	type snatMatch struct {
		prefix    netip.Prefix
		rule, nat *Resource
	}
	snats := map[domain][]snatMatch{}
	for _, rule := range ordered {
		if rule.Kind != "net.snat" || !current(rule, "source") || !current(rule, "pool") {
			continue
		}
		source := fresh(rule, "source")
		prefix, err := netip.ParsePrefix(source)
		if ip, e := netip.ParseAddr(source); e == nil {
			prefix, err = netip.PrefixFrom(ip, ip.BitLen()), nil
		}
		if err != nil {
			continue
		}
		for _, gateway := range adj[key{rule.ID, "所属网关"}] {
			if zone := domainOf(gateway); zone != (domain{}) {
				snats[zone] = append(snats[zone], snatMatch{prefix, rule, gateway})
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
		backend := func(title string, path []Step, member *Resource) {
			// IP groups lack a server ID. Keep the original forwarding path
			// and a distinct candidate only for a unique address in the LB VPC.
			if title == "负载转发" && member.Kind == "lb.ip_member" {
				emit(title, path)
				ip, err := netip.ParseAddr(fresh(member, "address"))
				if err != nil {
					return
				}
				for _, s := range path {
					if s.Kind != "lb.instance" {
						continue
					}
					target := owners[endpoint{domainOf(byID[s.ID]), ip}]
					if target == nil || !current(target, "instance_ref") {
						return
					}
					tail := append(slices.Clone(path), step(target, "地址匹配"))
					if target.Kind == "compute.instance" {
						emit("负载转发候选", tail)
					} else {
						for _, host := range adj[key{target.ID, "挂载主机"}] {
							emit("负载转发候选", append(tail, step(host, "挂载于")))
						}
					}
				}
				return
			}
			if len(adj[key{member.ID, "后端网卡"}]) > 0 {
				walk(title, path, hop{"后端网卡", "net.eni", "后端网卡"}, hop{"挂载主机", "compute.instance", "挂载于"})
			} else {
				walk(title, path, hop{"后端主机", "compute.instance", "后端主机"})
			}
		}
		start := []Step{step(r, "")}
		switch r.Kind {
		case "policy.boundary":
			for _, fw := range next("绑定防火墙") {
				p := []Step{step(fw, ""), step(r, "关联边界")}
				if len(next("边界实例")) == 0 {
					emit("边界防护", p)
				}
				for _, dest := range next("边界实例") {
					emit("边界防护", append(p, step(dest, "对应资源")))
				}
			}
		case "policy.firewall":
			walk("边界防护", start, hop{"保护网关", "net.nat", "保护"})
			walk("边界防护", start, hop{"-所属防火墙", "policy.firewall_rule", "配置规则"})
		case "edge.waf", "edge.cdn":
			if r.Kind == "edge.cdn" && current(r, "origins") && len(next("回源存储桶")) == 0 {
				peers, _ := r.Fields["origins"].([]any)
				for _, raw := range peers {
					dst := candidates[dnsKey{r.Scope, r.Batch, canonical(txt(raw))}]
					if dst != nil && dst != r {
						emit("回源候选", []Step{step(r, ""), step(dst, "源站地址匹配")})
					}
				}
			}
			walk("边缘服务", start, hop{"使用证书", "tls.certificate", "使用证书"})
			walk("边缘服务", start, hop{"回源存储桶", "storage.bucket", "回源"})
			walk("边缘服务", start, hop{"防护负载均衡", "lb.instance", "防护"})
		case "net.circuit":
			walk("专线互联", start, hop{"-所属专线", "net.interface", "包含通道"}, hop{"接入专线网关", "net.dc_gateway", "接入"})
		case "net.cen_attachment":
			for _, cen := range next("所属云企业网") {
				p := []Step{step(cen, ""), step(r, "挂载实例")}
				if len(next("接入专线网关")) > 0 {
					walk("专线互联", p, hop{"接入专线网关", "net.dc_gateway", "接入"})
				} else {
					walk("专线互联", p, hop{"接入私有网络", "net.vpc", "接入"})
				}
			}
		case "net.peer":
			walk("专线互联", start, hop{"所属网络", "net.vpc", "本端网络"})
		case "net.vpn":
			if len(next("所属子网")) > 0 {
				walk("网络归属", start, hop{"所属子网", "net.subnet", "位于"}, hop{"所属网络", "net.vpc", "属于"})
			} else {
				walk("网络归属", start, hop{"所属网络", "net.vpc", "属于"})
			}
		case "storage.mount":
			for _, fs := range next("所属文件系统") {
				walk("文件挂载", []Step{step(fs, ""), step(r, "提供挂载点")}, hop{"所属子网", "net.subnet", "接入子网"}, hop{"所属网络", "net.vpc", "位于"})
			}
		case "log.topic":
			walk("日志归属", start, hop{"所属日志项目", "log.project", "所属日志项目"})
		case "config.backup", "config.parameters":
			for _, owner := range next("配置所属实例") {
				emit("实例配置", []Step{step(owner, ""), step(r, "配置")})
			}
		case "compute.function":
			walk("函数依赖", start, hop{"挂载文件系统", "storage.fs", "挂载文件系统"})
			walk("函数依赖", start, hop{"配置日志集", "log.topic", "写入日志集"}, hop{"所属日志项目", "log.project", "所属日志项目"})
			walk("网络归属", start, hop{"所属子网", "net.subnet", "位于"}, hop{"所属网络", "net.vpc", "属于"})
		case "compute.scaling":
			walk("伸缩成员", start, hop{"-所属伸缩组", "compute.scaling_member", "管理成员"}, hop{"伸缩主机", "compute.instance", "对应主机"})
			walk("伸缩接入", start, hop{"关联负载均衡", "lb.instance", "关联负载均衡"})
			fallthrough
		case "mq.rabbit":
			walk("公网绑定", start, hop{"绑定公网 IP", "net.eip", "绑定公网 IP"})
			fallthrough
		case "data.mongodb", "data.database", "data.cache", "mq.kafka":
			for _, sub := range next("所属子网") {
				walk("网络归属", []Step{step(r, ""), step(sub, "位于")}, hop{"所属网络", "net.vpc", "属于"})
			}
			for _, master := range next("源实例") {
				emit("实例与节点", []Step{step(master, ""), step(r, "源实例派生")})
			}
		case "data.mongo_node", "data.endpoint", "data.node":
			for _, inst := range next("所属实例") {
				if r.Kind == "data.node" || r.Kind == "data.mongo_node" {
					emit("实例与节点", []Step{step(inst, ""), step(r, "包含节点")})
				} else {
					walk("连接端点", []Step{step(inst, ""), step(r, "提供端点")}, hop{"绑定公网 IP", "net.eip", "绑定公网 IP"})
				}
			}
		case "dns.record":
			for _, zone := range next("所属域名") {
				p := []Step{step(zone, ""), step(r, "配置记录")}
				emit("域名记录", p)
				state := strings.ToLower(fresh(r, "state"))
				if r.Paused || r.Missing != 0 || state == "false" || state == "disabled" || state == "disable" || state == "paused" || state == "stopped" {
					continue
				}
				dst := candidates[dnsKey{r.Scope, r.Batch, canonical(fresh(r, "target"))}]
				if dst == nil || (strings.ToUpper(fresh(r, "record_type")) == "CNAME") == (dst.Kind == "net.eip") {
					continue
				}
				chain := append(p, step(dst, "解析值匹配"))
				if dst.Kind == "data.endpoint" {
					for _, inst := range adj[key{dst.ID, "所属实例"}] {
						emit("解析候选", append(chain[:len(chain):len(chain)], step(inst, "所属实例")))
					}
				} else if dst.Kind == "net.eip" && len(adj[key{dst.ID, "绑定对象"}]) > 0 {
					for _, lb := range adj[key{dst.ID, "绑定对象"}] {
						emit("解析候选", append(chain[:len(chain):len(chain)], step(lb, "绑定")))
					}
				} else {
					emit("解析候选", chain)
				}
			}
		case "net.eip":
			targets := next("绑定对象")
			if len(targets) == 0 && fresh(r, "attached_id") == "" && len(r.Unresolved) == 0 {
				// Accept a single reverse reference, or a matching VM + NIC.
				refs := next("-关联网卡公网地址")
				hosts := next("-绑定公网 IP")
				if len(refs) == 1 && (len(hosts) == 0 || len(hosts) == 1 && slices.Contains(adj[key{refs[0].ID, "挂载主机"}], hosts[0])) {
					targets = refs
				} else if len(refs) == 0 && len(hosts) == 1 && hosts[0].Kind == "compute.instance" {
					targets = hosts
				}
			}
			for _, target := range targets {
				path := []Step{step(r, ""), step(target, "绑定")}
				if target.Kind == "net.eni" {
					walk("公网绑定", path, hop{"挂载主机", "compute.instance", "挂载于"})
				} else {
					emit("公网绑定", path)
				}
			}
		case "lb.listener":
			walk("边缘服务", start, hop{"使用证书", "tls.certificate", "使用证书"})
			for _, lb := range next("所属负载均衡") {
				heads := [][]Step{{step(lb, ""), step(r, "监听")}}
				if ips := adj[key{lb.ID, "-绑定对象"}]; len(ips) > 0 {
					heads = nil
					for _, ip := range ips {
						heads = append(heads, []Step{step(ip, ""), step(lb, "绑定"), step(r, "监听")})
					}
				}
				for _, head := range heads {
					if lb.Product == "Classic BLB" {
						for _, member := range adj[key{lb.ID, "-所属负载均衡"}] {
							if member.Kind == "lb.member" {
								backend("负载转发", append(head[:len(head):len(head)], step(member, "后端成员")), member)
							}
						}
					}
					for _, health := range next("-所属监听") {
						if health.Kind != "lb.health" {
							continue
						}
						h := append(head[:len(head):len(head)], step(health, "健康检查"))
						checked := adj[key{health.ID, "检查成员"}]
						if len(checked) == 0 {
							emit("后端健康", h)
						}
						for _, m := range checked {
							backend("后端健康", append(h[:len(h):len(h)], step(m, "检查成员")), m)
						}
					}
					forward := func(path []Step, g *Resource, label string, rule *Resource) {
						path = append(path[:len(path):len(path)], step(g, label))
						rel := "-所属服务器组"
						if g.Kind == "lb.ip_group" {
							rel = "-所属 IP 组"
						}
						members := []*Resource{}
						for _, member := range adj[key{g.ID, rel}] {
							if policyMember(r, rule, member) {
								members = append(members, member)
							}
						}
						if len(members) == 0 {
							if rule != nil && rule.Product == "BLB" {
								path[len(path)-1].Warning = "成员端口待核实"
							}
							emit("负载转发", path)
						}
						for _, m := range members {
							p := append(path[:len(path):len(path)], step(m, "选择成员"))
							backend("负载转发", p, m)
						}
					}
					for _, rule := range next("-所属监听") {
						if rule.Kind != "lb.rule" {
							continue
						}
						p := append(head[:len(head):len(head)], step(rule, "匹配规则"))
						groups := adj[key{rule.ID, "转发至"}]
						if len(groups) == 0 {
							emit("监听规则", p)
						}
						for _, g := range groups {
							forward(p, g, targetLabel(rule, g), rule)
						}
					}
					for _, g := range next("默认服务器组") {
						forward(head, g, "默认转发", nil)
					}
				}
			}
		case "net.route":
			for _, table := range next("所属路由表") {
				heads := [][]Step{{step(table, "")}}
				if subs := adj[key{table.ID, "-使用路由表"}]; len(subs) > 0 {
					heads = nil
					for _, sub := range subs {
						heads = append(heads, []Step{step(sub, ""), step(table, "使用")})
					}
				}
				for _, h := range heads {
					p := append(h, step(r, "路由条目"))
					if len(next("下一跳")) == 0 {
						emit("路由配置", p)
					}
					for _, dest := range next("下一跳") {
						emit("路由配置", append(p[:len(p):len(p)], step(dest, "下一跳")))
					}
				}
			}
		case "lb.member":
			if r.Fields["health"] != nil && current(r, "health") {
				for _, group := range next("所属服务器组") {
					for _, lb := range adj[key{group.ID, "所属负载均衡"}] {
						backend("后端健康", []Step{step(lb, ""), step(group, "服务器组"), step(r, "端口状态")}, r)
					}
				}
			}
		case "lb.instance":
			for _, g := range next("绑定安全组") {
				walk("安全策略", []Step{step(r, ""), step(g, "绑定")}, hop{"-所属安全组", "policy.rule", "配置规则"})
			}
			for _, g := range next("绑定企业安全组") {
				walk("安全策略", []Step{step(r, ""), step(g, "企业策略")}, hop{"-所属企业安全组", "policy.rule", "配置规则"})
			}
		case "policy.group", "policy.enterprise":
			if len(next("-绑定安全组"))+len(next("-绑定企业安全组")) == 0 {
				walk("安全策略", start, hop{"-所属安全组", "policy.rule", "配置规则"})
				walk("安全策略", start, hop{"-所属企业安全组", "policy.rule", "配置规则"})
			}
		case "net.subnet":
			walk("子网策略", start, hop{"-适用子网", "policy.acl_rule", "配置规则"})
			walk("子网策略", start, hop{"绑定网络 ACL", "policy.acl", "绑定"}, hop{"-所属网络 ACL", "policy.acl_rule", "配置规则"})
		case "compute.instance":
			for _, vpc := range next("所属网络") {
				contextFor(r, vpc)
			}
			// Membership is useful even when a listener is absent or does not
			// route to this port. Never describe membership as forwarding.
			endpoints := append(slices.Clone(next("-挂载主机")), next("挂载网卡")...)
			for _, target := range append(endpoints, r) {
				rel := "-后端主机"
				if target != r {
					if target.Kind != "net.eni" || !slices.Contains(adj[key{target.ID, "挂载主机"}], r) {
						continue
					}
					rel = "-后端网卡"
				}
				for _, member := range adj[key{target.ID, rel}] {
					for _, group := range adj[key{member.ID, "所属服务器组"}] {
						k := anchor{r.ID, group.ID}
						if seenContext[k] {
							continue
						}
						seenContext[k] = true
						chain := []Step{step(r, ""), step(group, "加入服务器组")}
						lbs := adj[key{group.ID, "所属负载均衡"}]
						if len(lbs) == 1 {
							chain = append(chain, step(lbs[0], "所属负载均衡"))
							contextFor(r, lbs[0])
						}
						pages.add(r, Path{"周边网络", chain})
					}
				}
			}
			walk("安全策略", start, hop{"绑定企业安全组", "policy.enterprise", "企业策略"}, hop{"-所属企业安全组", "policy.rule", "配置规则"})
			walk("主机配置", start, hop{"使用镜像", "image.machine", "使用镜像"})
			walk("主机配置", start, hop{"使用规格", "spec.instance", "使用规格"})
			if len(next("所属子网")) == 0 {
				walk("网络归属", start, hop{"所属网络", "net.vpc", "属于"})
			} else {
				walk("网络归属", start, hop{"所属子网", "net.subnet", "位于"}, hop{"所属网络", "net.vpc", "属于"})
			}
			walk("安全策略", start, hop{"绑定安全组", "policy.group", "绑定"}, hop{"-所属安全组", "policy.rule", "配置规则"})
			fallthrough
		case "net.eni":
			hosts := next("挂载主机")
			if r.Kind == "compute.instance" {
				// Follow the embedded primary interface only when no independently
				// collected interface already describes this host address.
				represented := false
				if zone := domainOf(r); zone != (domain{}) {
					for _, raw := range addresses(r) {
						ip, err := netip.ParseAddr(txt(raw))
						if err != nil {
							continue
						}
						n := owners[endpoint{zone, ip}]
						if n != nil && n.Kind == "net.eni" && slices.Contains(adj[key{n.ID, "挂载主机"}], r) && fresh(n, "subnet_ref") == fresh(r, "subnet_ref") {
							represented = true
						}
					}
				}
				if represented {
					continue
				}
				hosts = []*Resource{r}
			} else if len(hosts) == 0 {
				walk("安全策略", start, hop{"绑定企业安全组", "policy.enterprise", "企业策略"}, hop{"-所属企业安全组", "policy.rule", "配置规则"})
				walk("安全策略", start, hop{"绑定安全组", "policy.group", "绑定"}, hop{"-所属安全组", "policy.rule", "配置规则"})
				walk("网络归属", start, hop{"所属子网", "net.subnet", "接入"}, hop{"所属网络", "net.vpc", "属于"})
			}
			for _, vm := range hosts {
				p := []Step{step(vm, "")}
				if vm != r {
					p = append(p, step(r, "挂载网卡"))
				}
				for _, sub := range next("所属子网") {
					prefix := append(slices.Clone(p), step(sub, "接入"))
					for _, acl := range adj[key{sub.ID, "-适用子网"}] {
						emit("子网策略", append(prefix, step(acl, "配置规则")))
					}
					for _, acl := range adj[key{sub.ID, "绑定网络 ACL"}] {
						walk("子网策略", append(prefix, step(acl, "绑定")), hop{"-所属网络 ACL", "policy.acl_rule", "配置规则"})
					}
					tables := adj[key{sub.ID, "使用路由表"}]
					for _, vpc := range next("所属网络") {
						if len(adj[key{sub.ID, "所属网络"}]) != 1 || adj[key{sub.ID, "所属网络"}][0] != vpc {
							continue
						}
						// Baidu returns a VPC-scoped table. Do not synthesize a
						// subnet binding or treat a source match as a route decision.
						inferred := len(tables) == 0
						options := tables
						if inferred {
							options = adj[key{vpc.ID, "-所属网络"}]
						}
						for _, table := range options {
							if table.Kind != "net.route_table" || len(adj[key{table.ID, "所属网络"}]) != 1 || adj[key{table.ID, "所属网络"}][0] != vpc {
								continue
							}
							for _, route := range adj[key{table.ID, "-所属路由表"}] {
								title, via := "路由配置", "使用"
								if inferred {
									if route.Sources["source"]["api"] != "broute" {
										continue
									}
									cidr, err := netip.ParsePrefix(fresh(route, "source"))
									if err != nil {
										continue
									}
									ips := addresses(r)
									matched := false
									for _, raw := range ips {
										ip, e := netip.ParseAddr(txt(raw))
										if e == nil && owners[endpoint{domainOf(r), ip}] == r && cidr.Contains(ip) {
											matched = true
											break
										}
									}
									if !matched {
										continue
									}
									title, via = "路由候选", "源段匹配"
								}
								path := append(prefix, step(table, via), step(route, "路由条目"))
								dests := adj[key{route.ID, "下一跳"}]
								if len(dests) == 0 {
									emit(title, path)
								}
								for _, dest := range dests {
									if dest == vm || dest == r {
										continue
									}
									if dest.Kind == "net.nat" && (len(adj[key{dest.ID, "所属网络"}]) != 1 || adj[key{dest.ID, "所属网络"}][0] != vpc) {
										continue
									}
									emit(title, append(path[:len(path):len(path)], step(dest, "下一跳")))
								}
							}
						}
					}
				}
				if current(r, "private_ip") && current(r, "instance_ref") {
					ips := addresses(r)
					if zone := domainOf(r); zone != (domain{}) {
						for _, candidate := range snats[zone] {
							for _, raw := range ips {
								ip, err := netip.ParseAddr(txt(raw))
								if err != nil || owners[endpoint{zone, ip}] != r || !candidate.prefix.Contains(ip) {
									continue
								}
								emit("SNAT 候选", append(slices.Clone(p), step(candidate.rule, "网段匹配"), step(candidate.nat, "所属网关")))
								break
							}
						}
					}
				}
				if vm == r {
					continue
				}
				walk("网络归属", p, hop{"所属子网", "net.subnet", "接入"}, hop{"所属网络", "net.vpc", "属于"})
				if len(next("绑定企业安全组")) > 0 {
					walk("安全策略", p, hop{"绑定企业安全组", "policy.enterprise", "企业策略"}, hop{"-所属企业安全组", "policy.rule", "配置规则"})
				}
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
			if len(next("挂载主机")) == 0 {
				for _, host := range next("-挂载云盘") {
					walk("存储依赖", []Step{step(host, ""), step(r, "挂载云盘")}, hop{"-源云盘", "storage.snapshot", "生成快照"})
				}
			}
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
				if zone := domainOf(nat); zone != (domain{}) {
					nic := owners[endpoint{zone, ip}]
					if nic == nil || !current(nic, "instance_ref") {
						continue
					}
					if nic.Kind == "compute.instance" {
						emit("DNAT 候选", []Step{step(nat, ""), step(r, "目标转换"), step(nic, "地址匹配")})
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
	return pages.pages
}

func isBad(s string) bool {
	switch strings.ToLower(s) {
	case "dead", "unhealthy", "down", "abnormal", "failed", "error":
		return true
	}
	return false
}
