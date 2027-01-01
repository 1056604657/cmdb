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
	r.group(pick("BCC", "ECS"), "云服务器", func() {
		if b {
			for _, x := range r.rows("blist") {
				d := r.detail("bdetail", "instanceId", x["id"], "id")
				a := item(vm, "BCC", "").read("blist", x).read("bdetail", d, "private_ip=internalIp", "subnet_ref=subnetId", "public_ip=publicIp", "os_version=osVersion", "primary_mac=nicInfo.macAddress", "groups=nicInfo.securityGroups[]", "enterpriseSecurityGroupIds=nicInfo.enterpriseSecurityGroups[]", "eip_ref=nicInfo.ips[].eipId", "nic_public_ips=nicInfo.ips[].eip")
				// nicInfo describes the built-in interface, even when no ENI is listed.
				for k, path := range map[string]string{"subnet_ref": "nicInfo.subnetId", "vpc_ref": "nicInfo.vpcId"} {
					if str(a.Fields[k]) == "" {
						a.set("bdetail", k, "instance."+path, field(d, path))
					}
				}
				if str(a.Fields["private_ip"]) == "" {
					if info, ok := d["nicInfo"].(M); ok {
						for _, v := range children(info, "ips") {
							ip := obj(v)
							if strings.EqualFold(str(ip["primary"]), "true") || str(ip["primary"]) == "1" {
								a.set("bdetail", "private_ip", "instance.nicInfo.ips[].privateIp", ip["privateIp"])
								break
							}
						}
					}
				}
				r.add(a)
			}
		} else {
			for _, x := range r.rows("vlist") {
				a := item(vm, "ECS", "").read("vlist", x, "public_ip=EipAddress.IpAddress", "eip_ref=EipAddress.AllocationId")
				// PrimaryIpAddress is per interface. Never use a secondary ENI's subnet as the host's.
				nics := children(x, "NetworkInterfaces")
				for _, v := range nics {
					n := obj(v)
					role := str(n["Type"])
					if role == "" {
						role = str(n["NetworkInterfaceType"])
					}
					if !strings.EqualFold(role, "Primary") && !(len(nics) == 1 && role == "") {
						continue
					}
					for k, path := range map[string]string{"private_ip": "PrimaryIpAddress", "subnet_ref": "SubnetId"} {
						if n[path] != nil {
							a.set("vlist", k, "Result.Instances[].NetworkInterfaces[]."+path, []any{n[path]})
						}
					}
					a.set("vlist", "groups", "Result.Instances[].NetworkInterfaces[].SecurityGroupIds[]", field(n, "SecurityGroupIds[]"))
					a.set("vlist", "primary_eni", "Result.Instances[].NetworkInterfaces[].NetworkInterfaceId", n["NetworkInterfaceId"])
					break
				}
				r.add(a)
			}
		}
		for _, a := range r.ofKind("compute.instance") {
			a.link("使用镜像", "image.machine", "", a.Fields["image_ref"])
			a.link("绑定企业安全组", "policy.enterprise", "", a.Fields["enterpriseSecurityGroupIds"])
			a.link("绑定公网 IP", "net.eip", "", a.Fields["eip_ref"])
			if !b {
				a.link("使用规格", "spec.instance", "", a.Fields["sku"])
			}
		}
	})
	if b {
		r.group("bcc_interfaces", "实例网卡清单", func() {
			r.require("BCC")
			observed := map[*Asset][]any{}
			for _, a := range r.ofKind(vm) {
				ids := []any{}
				for _, n := range r.rows("beni", M{"instanceId": a.ID()}) {
					if str(n["eniId"]) == "" {
						continue
					}
					ids = append(ids, n["eniId"])
				}
				observed[a] = ids
			}
			for a, ids := range observed {
				a.set("beni", "attached_nics", "enis[].eniId", ids)
				a.link("挂载网卡", "net.eni", "", ids)
			}
		})
	}
	r.group("VPC", "私有网络", func() {
		if b {
			for _, x := range r.rows("bvpcs") {
				r.add(item("net.vpc", "VPC", "").read("bvpcs", x))
			}
		} else {
			for _, x := range r.rows("vvpcs") {
				r.add(item("net.vpc", "VPC", "").read("vvpcs", x))
			}
		}
	})
	r.group("net.subnet", "子网", func() {
		if b {
			r.require("VPC")
			for _, v := range r.ofKind("net.vpc") {
				p := M{"vpcId": v.ID()}
				for _, sub := range r.rows("bsubnet", p) {
					check(sub["vpcId"] == v.ID())
					r.add(item("net.subnet", "VPC", "").read("bsubnet", sub))
				}
			}
		} else {
			for _, x := range r.rows("vsubnet") {
				a := r.add(item("net.subnet", "VPC", "").read("vsubnet", x, "acl_ref=NetworkAclId", "table_ref=RouteTable.RouteTableId", "ipv6=Ipv6CidrBlock", "project=ProjectName", "state=Status"))
				a.link("使用路由表", "net.route_table", "", a.Fields["table_ref"])
				a.link("绑定网络 ACL", "policy.acl", "", a.Fields["acl_ref"])
			}
		}
	})
	r.group("ENI", "弹性网卡", func() {
		if b {
			r.require("VPC")
			for _, v := range r.ofKind("net.vpc") {
				p := M{"vpcId": v.ID()}
				for _, nic := range r.rows("benil", p) {
					d := r.detail("benid", "eniId", nic["eniId"], "eniId")
					check(d["vpcId"] == v.ID())
					r.attach(item("net.eni", "ENI", "").read("benid", d, "enterpriseSecurityGroupIds=enterpriseSecurityGroupIds[]", "nic_public_ips=privateIpSet[].publicIpAddress"))
				}
			}
		} else {
			for _, x := range r.rows("venil") {
				r.attach(item("net.eni", "ENI", "").read("venil", x, "name=NetworkInterfaceName", "state=Status"))
			}
		}
		for _, a := range r.ofKind("net.eni") {
			if b {
				a.link("绑定企业安全组", "policy.enterprise", "", a.Fields["enterpriseSecurityGroupIds"])
			} else {
				d := r.detail("veni", "NetworkInterfaceId", a.ID(), "NetworkInterfaceId")
				a.read("veni", d, "port_security=PortSecurityEnabled", "primary_ip=PrimaryIpAddress", "ipv6=IPv6Sets[]", "delete_on_release=Attachment.DeleteOnTermination", "eip_ref=AssociatedElasticIp.AllocationId", "created_at=CreatedAt")
				a.link("关联网卡公网地址", "net.eip", "", a.Fields["eip_ref"])
			}
		}
	})
	r.group(pick("CDS", "EBS"), "云盘", func() {
		for _, x := range r.rows(pick("bdisk", "vdisk")) {
			if b {
				x = r.detail("bvolume", "volumeId", x["id"], "id")
			}
			r.attach(item("storage.disk", pick("CDS", "EBS"), "").read(pick("bvolume", "vdisk"), x))
		}
	})
	r.group("storage.snapshot", "快照", func() {
		snap := pick("bsnapshot", "vsnapshot")
		for _, x := range r.rows(snap) {
			r.add(item("storage.snapshot", pick("CDS", "EBS"), "").read(snap, x))
		}
	})
	r.group("EIP", "弹性公网 IP", func() {
		eip := pick("beip", "veip")
		for _, x := range r.rows(eip) {
			a := r.add(item("net.eip", "EIP", "").read(eip, x, "state="+pick("status", "Status"), "bandwidth_mbps="+pick("bandwidthInMbps", "Bandwidth"), "billing="+pick("paymentTiming", "BillingType"), "billing_method="+pick("billingMethod", "BillingType"), "shared_bandwidth="+pick("shareGroupId", "BandwidthPackageId")))
			linkEIP(a)
		}
	})
	r.group("NAT", "NAT 网关及转换规则", func() {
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
	})
	r.group("SG", "安全组及规则", func() {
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
	})
	r.group(pick("CCE", "VKE"), "容器集群及节点", func() {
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
		for _, a := range r.ofKind("k8s.cluster", "k8s.node", "k8s.pool") {
			switch a.Kind {
			case "k8s.cluster":
				if b {
					d := r.detail("bcceinfo", "clusterID", a.ID(), "spec.clusterID")
					a.read("bcceinfo", d, "created_at=createdAt", "type=spec.clusterType", "pod_cidr=spec.containerNetworkConfig.clusterPodCIDR", "service_cidr=spec.containerNetworkConfig.clusterIPServiceCIDR", "network_mode=spec.containerNetworkConfig.mode", "proxy_mode=spec.containerNetworkConfig.kubeProxyMode")
				}
			case "k8s.node":
				if b {
					d := r.rows("bccenode", M{"clusterID": a.Parent, "instanceID": a.ID()})
					check(len(d) == 1 && field(d[0], "spec.cceInstanceID") == a.ID() && field(d[0], "spec.clusterID") == a.Parent)
					a.read("bccenode", d[0], "created_at=createdAt", "image_ref=spec.imageID", "node_ip=status.machine.vpcIP", "runtime=spec.runtimeType", "os_name=spec.instanceOS.osName")
					a.link("使用镜像", "image.machine", "", a.Fields["image_ref"])
				}
			case "k8s.pool":
				if b {
					ids := []any{}
					for _, x := range r.rows("bccegroup", M{"clusterID": a.Parent, "instanceGroupID": a.ID()}) {
						check(field(x, "spec.clusterID") == a.Parent && field(x, "spec.instanceGroupID") == a.ID())
						ids = append(ids, field(x, "spec.cceInstanceID"))
					}
					a.set("bccegroup", "node_ids", "page.list[].spec.cceInstanceID", ids)
					a.link("节点池成员", "k8s.node", a.Parent, ids)
				}
			}
		}
	})
	r.infrastructure()
	if b {
		r.group("BLB", "应用型负载均衡", r.blb)
		r.group("Classic BLB", "经典型负载均衡", r.classic)
	} else {
		r.group("CLB", "负载均衡", r.clb)
		r.group("ALB", "应用型负载均衡", func() {
			r.regionalLB("va", "ALB")
		})
		r.group("NLB", "网络型负载均衡", func() {
			r.regionalLB("vn", "NLB")
		})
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
