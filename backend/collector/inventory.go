package collector

import "strings"

const vm = "compute.instance"

func (r *reader) detail(s, arg string, id any, idField string) M {
	rows := r.rows(s, M{arg: id})
	check(len(rows) == 1 && field(rows[0], idField) == id)
	return rows[0]
}
func (r *reader) inventory() {
	b := r.provider == "baidu"
	pick := func(x, y string) string {
		if b {
			return x
		}
		return y
	}
	if b {
		for _, x := range r.rows("blist") {
			d := r.detail("bdetail", "instanceId", x["id"], "id")
			r.add(item(vm, "BCC", "").read("blist", x).read("bdetail", d, "private_ip=internalIp", "subnet_ref=subnetId", "public_ip=publicIp", "os_version=osVersion"))
		}
		for _, x := range r.rows("bvpcs") {
			v := r.add(item("net.vpc", "VPC", "").read("bvpcs", x))
			p := M{"vpcId": v.ID()}
			for _, sub := range r.rows("bsubnet", p) {
				check(sub["vpcId"] == v.ID())
				r.add(item("net.subnet", "VPC", "").read("bsubnet", sub))
			}
			for _, nic := range r.rows("benil", p) {
				d := r.detail("benid", "eniId", nic["eniId"], "eniId")
				check(d["vpcId"] == v.ID())
				r.attach(item("net.eni", "ENI", "").read("benid", d))
			}
		}
	} else {
		for _, x := range r.rows("vlist") {
			r.add(item(vm, "ECS", "").read("vlist", x, "private_ip=NetworkInterfaces[].PrimaryIpAddress", "subnet_ref=NetworkInterfaces[].SubnetId", "public_ip=EipAddress.IpAddress"))
		}
		for _, x := range r.rows("vvpcs") {
			r.add(item("net.vpc", "VPC", "").read("vvpcs", x))
		}
		for _, x := range r.rows("vsubnet") {
			r.add(item("net.subnet", "VPC", "").read("vsubnet", x, "acl_ref=NetworkAclId", "table_ref=RouteTable.RouteTableId", "ipv6=Ipv6CidrBlock", "project=ProjectName", "state=Status"))
		}
		for _, x := range r.rows("venil") {
			r.attach(item("net.eni", "ENI", "").read("venil", x, "name=NetworkInterfaceName", "state=Status"))
		}
	}
	for _, x := range r.rows(pick("bdisk", "vdisk")) {
		if b {
			x = r.detail("bvolume", "volumeId", x["id"], "id")
		}
		r.attach(item("storage.disk", pick("CDS", "EBS"), "").read(pick("bvolume", "vdisk"), x))
	}
	snap := pick("bsnapshot", "vsnapshot")
	for _, x := range r.rows(snap) {
		r.add(item("storage.snapshot", pick("CDS", "EBS"), "").read(snap, x))
	}
	eip := pick("beip", "veip")
	for _, x := range r.rows(eip) {
		a := r.add(item("net.eip", "EIP", "").read(eip, x))
		linkEIP(a)

	}
	for _, x := range r.rows(pick("bnat", "vnat")) {
		a := item("net.nat", "NAT", "")
		if b {
			a.read("bnat", x, "native_id=id", "name=name", "state=status", "vpc_ref=vpcId", "pool=bindEips[]")
		} else {
			a.read("vnat", x, "native_id=NatGatewayId", "name=NatGatewayName", "state=Status", "vpc_ref=VpcId", "subnet_ref=SubnetId", "pool=EipAddresses[].EipAddress")
		}
		r.add(a)
		for _, t := range []string{"snat", "dnat"} {
			s := pick("b", "v") + t
			for _, y := range r.rows(s, M{pick("natId", "NatGatewayId"): a.ID()}) {
				r.add(item("net."+t, "NAT", a.ID()).read(s, y)).link("所属网关", a.Kind, "", a.ID())
			}
		}
	}
	for _, x := range r.rows(pick("bsg", "vsgl")) {
		s := pick("bsgd", "vsg")
		id := pick("id", "SecurityGroupId")
		d := r.detail(s, pick("securityGroupId", id), x[id], id)
		g := r.add(item("policy.group", "SG", "").read(s, d))
		for _, v := range array(d[pick("rules", "Permissions")]) {
			a := item("policy.rule", "SG", g.ID())
			if b {
				a.read(s, obj(v), "source_ip=sourceIp", "destination_ip=destIp", "destination_group=destGroupId", "family=ethertype", "action=action", "priority=priority", "remark=remark")
			} else {
				a.read(s, obj(v), "cidr=CidrIp", "prefix_list=PrefixListId", "remark=Description")
			}
			r.add(a)
			a.link("所属安全组", g.Kind, "", g.ID())
			if !b && strings.EqualFold(str(a.Fields["direction"]), "egress") {
				a.set(s, "destination_group", "Result.Permissions[].SourceGroupId", a.Fields["group_ref"])
			} else {
				a.link("引用安全组", g.Kind, "", a.Fields["group_ref"])
			}
			a.link("目的安全组", g.Kind, "", a.Fields["destination_group"])
		}
	}
	cluster := pick("bccecluster", "vcluster")
	prod := pick("CCE", "VKE")
	for _, x := range r.rows(cluster) {
		c := r.add(item("k8s.cluster", prod, "").read(cluster, x))
		p := M{"clusterID": c.ID()}
		if !b {
			p = M{"Filter": M{"ClusterIds": []string{c.ID()}}}
		}
		for _, s := range []string{pick("bccepool", "vpool"), pick("bccenodes", "vnode")} {
			for _, y := range r.rows(s, p) {
				k := "k8s.pool"
				if s == "vnode" || s == "bccenodes" {
					k = "k8s.node"
				}
				a := item(k, prod, c.ID()).read(s, y, pick("machine_type=spec.machineType", "virtual=IsVirtual"))
				check(a.Fields["cluster_ref"] == c.ID())
				r.add(a)
				if k == "k8s.node" {
					a.link("所属节点池", "k8s.pool", c.ID(), a.Fields["pool_ref"])
					if a.Fields["machine_type"] == "BCC" || a.Fields["virtual"] == false {
						a.link("运行于", vm, "", a.Fields["instance_ref"])
					}
				}
			}
		}
	}
	r.infrastructure()
	if b {
		r.blb()
		r.classic()
	} else {
		r.clb()
		r.regionalLB("va", "ALB")
		r.regionalLB("vn", "NLB")
	}
}
func (r *reader) attach(a *Asset) { r.add(a); a.link("挂载主机", vm, "", a.Fields["instance_ref"]) }
func httpListener(v any) bool     { p := strings.ToUpper(str(v)); return p == "HTTPS" || p == "HTTP" }

func (r *reader) blb() {
	for _, x := range r.rows("bblb") {
		lb := r.add(item("lb.instance", "BLB", "").read("bblb", x, "address=address"))
		id := lb.ID()
		lb.read("bapp", r.detail("bapp", "blbId", id, "blbId"), "public_ip=publicIp", "billing_method=billingMethod", "created_at=createTime", "vpc_name=vpcName", "subnet_name=subnetName")
		r.bindBLB(lb)
		p := M{"blbId": id}
		for _, y := range r.rows("balllis", p) {
			l := item("lb.listener", "BLB", id).read("balllis", y)
			port, proto := l.Fields["port"], l.Fields["protocol"]
			check(proto != nil && port != nil)
			l.set("balllis", "native_id", "listenerList[].listenerType + listenerPort", str(proto)+"-"+str(port))
			if strings.EqualFold(str(proto), "HTTPS") {
				for _, d := range r.rows("blisten", M{"blbId": id, "listenerPort": port}) {
					if str(d["listenerPort"]) == str(port) {
						l.read("blisten", d, "certs=certIds[]", "scheduler=scheduler", "timeout=serverTimeout", "keep_session=keepSession")
					}
				}
			}
			r.add(l)
			l.link("所属负载均衡", lb.Kind, "", id)

			for _, z := range r.rows("bpolicy", M{"blbId": id, "type": proto, "port": port}) {
				if v := str(z["frontendPort"]); v != "" && v != str(port) {
					continue
				}
				if v := str(z["type"]); v != "" && !strings.EqualFold(v, str(proto)) {
					continue
				}
				a := r.add(item("lb.rule", "BLB", id+"/"+l.ID()).read("bpolicy", z, "target_type=groupType", "frontend_port=frontendPort", "port_type=portType", "ip_group_ref=appIpGroupId", "backend_port=backendPort", "condition=ruleList[].key", "value=ruleList[].value"))
				a.link("所属监听", l.Kind, id, l.ID())
				switch strings.ToLower(str(z["groupType"])) {
				case "server":
					a.link("转发至", "lb.group", id, z["appServerGroupId"])
				case "ip", "ipgroup":
					a.link("转发至", "lb.ip_group", id, z["appIpGroupId"])
				}
			}
		}
		for _, y := range r.rows("bgroup", p) {
			g := r.add(item("lb.group", "BLB", id).read("bgroup", y))
			g.link("所属负载均衡", lb.Kind, "", id)
			health := map[string]any{}
			for _, mounted := range r.rows("bmember", M{"blbId": id, "sgId": g.ID()}) {
				for _, pv := range children(mounted, "portList") {
					port := obj(pv)
					k := portKey(mounted, port)
					if _, duplicate := health[k]; duplicate {
						health[k] = nil
					} else {
						health[k] = port["status"]
					}
				}
			}
			for _, z := range r.rows("bmembers", M{"blbId": id, "sgId": g.ID()}) {
				ports := children(z, "portList")
				if len(ports) == 0 {
					ports = []any{M{}}
				}
				frequency := map[string]int{}
				for _, v := range ports {
					frequency[portSuffix(obj(v))]++
				}
				for _, v := range ports {
					z = clone(z)
					z["portList"] = []any{v}
					port := obj(v)
					suffix := portSuffix(port)
					if frequency[suffix] > 1 {
						suffix += "-" + str(port["listenerPort"]) + "-" + str(port["policyId"])
					}
					a := item("lb.member", "BLB", id+"/"+g.ID()).read("bmembers", z)
					for k, f := range map[string]string{"policy_id": "policyId", "listener_port": "listenerPort", "port_type": "portType", "port_id": "portId"} {
						a.set("bmembers", k, "backendServerList[].portList[]."+f, port[f])
					}
					a.set("bmember", "health", "backendServerList[].portList[].status", health[portKey(z, port)])
					check(str(z["instanceId"]) != "")
					a.set("bmembers", "native_id", "backendServerList[].instanceId + portList[].portId", str(z["instanceId"])+"-"+suffix)
					r.add(a)
					a.link("所属服务器组", g.Kind, id, g.ID())
					a.link("后端主机", vm, "", z["instanceId"])
				}
			}
		}
		for _, y := range r.rows("bipg", p) {
			g := r.add(item("lb.ip_group", "BLB", id).read("bipg", y, "native_id=id", "name=name"))
			g.link("所属负载均衡", lb.Kind, "", id)
			for _, z := range r.rows("bip", M{"blbId": id, "ipGroupId": g.ID()}) {
				r.add(item("lb.ip_member", "BLB", id+"/"+g.ID()).read("bip", z)).link("所属 IP 组", g.Kind, id, g.ID())
			}
		}
	}
}
func (r *reader) clb() {
	for _, x := range r.rows("vclb") {
		lb := r.add(item("lb.instance", "CLB", "").read("vclb", x, "address=EipAddress", "private_ip=EniAddress", "subnet_ref=SubnetId"))
		lb.read("vclbattr", r.detail("vclbattr", "LoadBalancerId", lb.ID(), "LoadBalancerId"), "zone=MasterZoneId", "slave_zone=SlaveZoneId", "access_log=AccessLog.Enabled", "bypass_sg=BypassSecurityGroupEnabled", "project=ProjectName", "bandwidth=Eip.Bandwidth")
	}
	for _, x := range r.rows("vclis") {
		l := r.add(item("lb.listener", "CLB", "").read("vclis", x, "name=ListenerName", "state=Status", "group_ref=ServerGroupId", "lb_ref=LoadBalancerId"))
		l.read("vclistener", r.detail("vclistener", "ListenerId", l.ID(), "ListenerId"), "cert_ref=CertificateId", "check_enabled=HealthCheck.Enabled", "check_port=HealthCheck.Port", "acl_ids=AclIds[]", "waf=WafProtectionEnabled", "group_ref=ServerGroupId")
		r.health("vc", l)
		l.link("所属负载均衡", "lb.instance", "", x["LoadBalancerId"])
		l.link("默认服务器组", "lb.group", "", l.Fields["group_ref"])
		if !httpListener(x["Protocol"]) {
			continue
		}
		for _, z := range r.rows("vcrules", M{"ListenerId": l.ID()}) {
			a := r.add(item("lb.rule", "CLB", l.ID()).read("vcrules", z, "action=ActionType", "domain=Domain", "url=Url"))
			a.link("所属监听", l.Kind, "", l.ID())
			if strings.EqualFold(str(z["ActionType"]), "Forward") {
				a.link("转发至", "lb.group", "", z["ServerGroupId"])
			}
		}
	}
	for _, x := range r.rows("vcgroups") {
		g := r.add(item("lb.group", "CLB", "").read("vcgroups", x, "target_type=Type"))
		d := r.detail("vcsgp", "ServerGroupId", g.ID(), "ServerGroupId")
		g.set("vcsgp", "lb_ref", "Result.LoadBalancerId", d["LoadBalancerId"])
		g.link("所属负载均衡", "lb.instance", "", d["LoadBalancerId"])
		for _, v := range array(d["Servers"]) {
			z := obj(v)
			a := r.add(item("lb.member", "CLB", g.ID()).read("vcsgp", z, "target_type=Type", "address=Ip"))
			a.link("所属服务器组", g.Kind, "", g.ID())
			switch strings.ToLower(str(z["Type"])) {
			case "ecs":
				a.link("后端主机", vm, "", z["InstanceId"])
			case "eni":
				a.link("后端网卡", "net.eni", "", z["InstanceId"])
			}
		}
	}
}
