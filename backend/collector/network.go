package collector

import "strings"

// Additional fields use the same source-path and scalar validation as the core inventory.
func (r *reader) infrastructure() {
	b := r.provider == "baidu"
	if b {
		for _, x := range r.rows("bimg") {
			r.add(item("image.machine", "BCC", "").read("bimg", x, "native_id=id", "name=name", "state=status", "created_at=createTime", "arch=osArch", "os_name=osName", "os_version=osVersion", "type=type"))
		}
		for _, x := range r.rows("beg") {
			g := r.add(item("policy.enterprise", "ESG", "").read("beg", x, "native_id=id", "name=name", "created_at=createdTime"))
			for _, v := range children(x, "rules") {
				a := r.add(item("policy.rule", "ESG", "enterprise/"+g.ID()).read("beg", obj(v), "native_id=enterpriseSecurityGroupRuleId", "priority=priority", "protocol=protocol", "direction=direction", "action=action", "port_expr=portRange", "destination_ip=destIp", "local_ip=localIp"))
				a.link("所属企业安全组", g.Kind, "", g.ID())
			}
		}
	} else {
		for _, x := range r.rows("vimg") {
			r.add(item("image.machine", "ECS", "").read("vimg", x, "native_id=ImageId", "name=ImageName", "state=Status", "arch=Architecture", "os_name=OsName", "created_at=CreatedAt", "type=Visibility", "project=ProjectName", "boot=BootMode", "platform=Platform"))
		}
		for _, x := range r.rows("vtypes") {
			r.add(item("spec.instance", "ECS", "").read("vtypes", x, "native_id=InstanceTypeId", "family=InstanceTypeFamily", "cpu_model=Processor.Model", "cpu_limit=Processor.Cpus", "eni_limit=Network.MaximumNetworkInterfaces", "bandwidth_limit=Network.MaximumBandwidthMbps"))
		}
		for _, x := range r.rows("vrtable") {
			t := r.add(item("net.route_table", "VPC", "").read("vrtable", x, "native_id=RouteTableId", "name=RouteTableName", "vpc_ref=VpcId", "type=RouteTableType", "project=ProjectName", "subnet_ids=SubnetIds[]"))
			for _, v := range many(t.Fields["subnet_ids"]) {
				if sub := r.items[key("net.subnet", "", str(v))]; sub != nil {
					check(sub.Fields["vpc_ref"] == t.Fields["vpc_ref"])
					if cur := str(sub.Fields["table_ref"]); cur != "" {
						check(cur == t.ID())
					} else {
						sub.link("使用路由表", t.Kind, "", t.ID())
					}
				}
			}
			r.routes(t, "vroutes", "RouteTableId")
		}
	}
	// Iterate over a snapshot so adding subordinate resources cannot change the traversal.
	base := make([]*Asset, 0, len(r.items))
	for _, a := range r.items {
		base = append(base, a)
	}
	for _, a := range base {
		switch a.Kind {
		case vm:
			a.link("使用镜像", "image.machine", "", a.Fields["image_ref"])
			if !b {
				a.link("使用规格", "spec.instance", "", a.Fields["sku"])
				continue
			}
			ids := []any{}
			for _, n := range r.rows("beni", M{"instanceId": a.ID()}) {
				check(n["eniId"] != nil)
				ids = append(ids, n["eniId"])
			}
			a.set("beni", "attached_nics", "enis[].eniId", ids)
			a.link("挂载网卡", "net.eni", "", ids)
		case "net.vpc":
			if b {
				x := r.detail("brtable", "vpcId", a.ID(), "vpcId")
				t := r.add(item("net.route_table", "VPC", "").read("brtable", x, "native_id=routeTableId", "name=name", "vpc_ref=vpcId"))
				r.routes(t, "broute", "routeTableId")
			}
		case "net.subnet":
			if b {
				for _, x := range r.rows("bacl", M{"subnetId": a.ID()}) {
					check(x["subnetId"] == a.ID())
					rule := r.add(item("policy.acl_rule", "ACL", a.ID()).read("bacl", x, "native_id=id", "protocol=protocol", "source_ip=sourceIpAddress", "destination_ip=destinationIpAddress", "port_expr=destinationPort", "source_port=sourcePort", "action=action", "direction=direction", "priority=position", "family=ipVersion"))
					rule.link("适用子网", a.Kind, "", a.ID())
				}
			} else {
				a.link("使用路由表", "net.route_table", "", a.Fields["table_ref"])
				if id := str(a.Fields["acl_ref"]); id != "" {
					a.link("绑定网络 ACL", "policy.acl", "", id)
					if r.items[key("policy.acl", "", id)] == nil {
						r.acl(id)
					}
				}
			}
		case "net.eni":
			if !b {
				d := r.detail("veni", "NetworkInterfaceId", a.ID(), "NetworkInterfaceId")
				a.read("veni", d, "port_security=PortSecurityEnabled", "primary_ip=PrimaryIpAddress", "ipv6=IPv6Sets[]", "delete_on_release=Attachment.DeleteOnTermination", "eip_ref=AssociatedElasticIp.AllocationId", "created_at=CreatedAt")
				a.link("关联网卡公网地址", "net.eip", "", a.Fields["eip_ref"])
			}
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
}
func children(row M, k string) []any {
	if row[k] == nil {
		return nil
	}
	return array(row[k])
}
func (r *reader) routes(t *Asset, source, arg string) {
	for _, x := range r.rows(source, M{arg: t.ID()}) {
		check(x[arg] == t.ID())
		a := item("net.route", "VPC", t.ID())
		if source == "broute" {
			a.read(source, x, "native_id=routeRuleId", "source=sourceAddress", "destination=destinationAddress", "hop_type=nexthopType", "hop_id=nexthopId")
		} else {
			a.read(source, x, "native_id=RouteEntryId", "name=RouteEntryName", "state=Status", "destination=DestinationCidrBlock", "hop_type=NextHopType", "hop_id=NextHopId", "type=Type")
		}
		r.add(a)
		a.link("所属路由表", t.Kind, "", t.ID())
		k := map[string]string{"vpn": "net.vpn", "vpngateway": "net.vpn", "vpn_gateway": "net.vpn", "nat": "net.nat", "natgw": "net.nat", "natgateway": "net.nat", "eni": "net.eni", "networkinterface": "net.eni", "bcc": vm, "ecs": vm, "instance": vm}[strings.ToLower(str(a.Fields["hop_type"]))]
		if k != "" {
			a.link("下一跳", k, "", a.Fields["hop_id"])
		}
	}
}
func (r *reader) acl(id string) {
	x := r.detail("vacl", "NetworkAclId", id, "NetworkAclId")
	r.add(item("policy.acl", "ACL", "").read("vacl", x, "native_id=NetworkAclId", "name=NetworkAclName", "vpc_ref=VpcId", "state=Status", "project=ProjectName"))
	for _, dir := range []string{"Ingress", "Egress"} {
		prefix := "Result.NetworkAclAttribute." + dir + "AclEntries[]"
		for _, v := range children(x, dir+"AclEntries") {
			row := obj(v)
			a := item("policy.acl_rule", "ACL", id+"/"+dir)
			for key, k := range map[string]string{"native_id": "NetworkAclEntryId", "protocol": "Protocol", "priority": "Priority", "action": "Policy", "port_expr": "Port", "source_ip": "SourceCidrIp", "destination_ip": "DestinationCidrIp", "name": "NetworkAclEntryName"} {
				a.set("vacl", key, prefix+"."+k, row[k])
			}
			a.set("vacl", "direction", prefix, strings.ToLower(dir))
			r.add(a)
			a.link("所属网络 ACL", "policy.acl", "", id)
		}
	}
}
