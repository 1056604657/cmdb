package collector

import "strings"

// Additional fields use the same source-path and scalar validation as the core inventory.
func (r *reader) infrastructure() {
	b := r.provider == "baidu"
	r.group("image.machine", "云镜像", func() {
		if b {
			for _, x := range r.rows("bimg") {
				r.add(item("image.machine", "BCC", "").read("bimg", x, "native_id=id", "name=name", "state=status", "created_at=createTime", "arch=osArch", "os_name=osName", "os_version=osVersion", "type=type"))
			}
		} else {
			for _, x := range r.rows("vimg") {
				r.add(item("image.machine", "ECS", "").read("vimg", x, "native_id=ImageId", "name=ImageName", "state=Status", "arch=Architecture", "os_name=OsName", "created_at=CreatedAt", "type=Visibility", "project=ProjectName", "boot=BootMode", "platform=Platform"))
			}
		}
	})
	if b {
		r.group("ESG", "企业安全组", func() {
			for _, x := range r.rows("beg") {
				g := r.add(item("policy.enterprise", "ESG", "").read("beg", x, "native_id=id", "name=name", "created_at=createdTime"))
				for _, v := range children(x, "rules") {
					a := r.add(item("policy.rule", "ESG", "enterprise/"+g.ID()).read("beg", obj(v), "native_id=enterpriseSecurityGroupRuleId", "priority=priority", "protocol=protocol", "direction=direction", "action=action", "port_expr=portRange", "destination_ip=destIp", "local_ip=localIp"))
					a.link("所属企业安全组", g.Kind, "", g.ID())
				}
			}
		})
	} else {
		r.group("spec.instance", "实例规格", func() {
			for _, x := range r.rows("vtypes") {
				r.add(item("spec.instance", "ECS", "").read("vtypes", x, "native_id=InstanceTypeId", "family=InstanceTypeFamily", "cpu_model=Processor.Model", "cpu_limit=Processor.Cpus", "eni_limit=Network.MaximumNetworkInterfaces", "bandwidth_limit=Network.MaximumBandwidthMbps"))
			}
		})
	}
	r.group("net.route_table", "路由表及路由", func() {
		if b {
			r.require("VPC")
			for _, a := range r.ofKind("net.vpc") {
				x := r.detail("brtable", "vpcId", a.ID(), "vpcId")
				t := r.add(item("net.route_table", "VPC", "").read("brtable", x, "native_id=routeTableId", "name=name", "vpc_ref=vpcId"))
				r.routes(t, "broute", "routeTableId")
			}
		} else {
			// A failed route page must not add any links to previously collected subnets.
			type binding struct {
				sub   *Asset
				table string
			}
			var bindings []binding
			for _, x := range r.rows("vrtable") {
				t := r.add(item("net.route_table", "VPC", "").read("vrtable", x, "native_id=RouteTableId", "name=RouteTableName", "vpc_ref=VpcId", "type=RouteTableType", "project=ProjectName", "subnet_ids=SubnetIds[]"))
				for _, v := range many(t.Fields["subnet_ids"]) {
					if sub := r.items[key("net.subnet", "", str(v))]; sub != nil {
						check(sub.Fields["vpc_ref"] == t.Fields["vpc_ref"])
						if cur := str(sub.Fields["table_ref"]); cur != "" {
							check(cur == t.ID())
						} else {
							bindings = append(bindings, binding{sub, t.ID()})
						}
					}
				}
				r.routes(t, "vroutes", "RouteTableId")
			}
			for _, v := range bindings {
				v.sub.link("使用路由表", "net.route_table", "", v.table)
			}
		}
	})
	r.group("ACL", "网络访问控制", func() {
		r.require("net.subnet")
		for _, a := range r.ofKind("net.subnet") {
			if b {
				for _, x := range r.rows("bacl", M{"subnetId": a.ID()}) {
					check(x["subnetId"] == a.ID())
					rule := r.add(item("policy.acl_rule", "ACL", a.ID()).read("bacl", x, "native_id=id", "protocol=protocol", "source_ip=sourceIpAddress", "destination_ip=destinationIpAddress", "port_expr=destinationPort", "source_port=sourcePort", "action=action", "direction=direction", "priority=position", "family=ipVersion"))
					rule.link("适用子网", a.Kind, "", a.ID())
				}
			} else {
				if id := str(a.Fields["acl_ref"]); id != "" {
					if r.items[key("policy.acl", "", id)] == nil {
						r.acl(id)
					}
				}
			}
		}
	})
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
