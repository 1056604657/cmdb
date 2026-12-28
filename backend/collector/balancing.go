package collector

import "strings"

func (r *reader) bindBLB(lb *Asset) {
	p := M{"blbId": lb.ID()}
	for _, d := range []struct{ source, id, kind, label string }{{"blbsg", "securityGroupId", "policy.group", "绑定安全组"}, {"bblbeg", "enterpriseSecurityGroupId", "policy.enterprise", "绑定企业安全组"}} {
		ids := []any{}
		for _, x := range r.rows(d.source, p) {
			check(str(x[d.id]) != "")
			ids = append(ids, x[d.id])
		}
		lb.set(d.source, d.id+"s", Ops[d.source].Root+"[]."+d.id, ids)
		lb.link(d.label, d.kind, "", ids)
	}
}

func (r *reader) classic() {
	for _, x := range r.rows("bclassic") {
		id := str(x["blbId"])
		detail := r.detail("bclassicdetail", "blbId", id, "blbId")
		lb := r.add(item("lb.instance", "Classic BLB", "").read("bclassic", x, "native_id=blbId", "name=name", "state=status", "address=address", "public_ip=publicIp").read("bclassicdetail", detail, "created_at=createTime", "billing=paymentTiming", "billing_method=billingMethod", "vpc_name=vpcName"))
		r.bindBLB(lb)
		p := M{"blbId": id}
		for _, m := range r.rows("bclassicrs", p) {
			a := r.add(item("lb.member", lb.Product, id).read("bclassicrs", m, "native_id=instanceId", "weight=weight"))
			a.link("所属负载均衡", lb.Kind, "", id)
			a.link("后端主机", vm, "", a.ID())
		}
		for _, y := range r.rows("bclassiclis", p) {
			l := item("lb.listener", lb.Product, id).read("bclassiclis", y, "protocol=listenerType", "port=listenerPort", "backend_port=backendPort", "certs=certIds[]", "check_port=healthCheckPort", "check_type=healthCheckType")
			check(y["listenerType"] != nil && y["listenerPort"] != nil)
			l.set("bclassiclis", "native_id", "listenerList[].listenerType + listenerPort", str(y["listenerType"])+"-"+str(y["listenerPort"]))
			r.add(l)
			l.link("所属负载均衡", lb.Kind, "", id)
			for _, entry := range r.rows("bchealth", M{"blbId": id, "listenerPort": y["listenerPort"]}) {
				a := r.add(item("lb.health", lb.Product, id+"/"+l.ID()).read("bchealth", entry, "native_id=instanceId", "port=backendPort", "state=status"))
				a.link("所属监听", l.Kind, id, l.ID())
				a.link("检查成员", "lb.member", id, a.ID())
			}
		}
	}
}

func (r *reader) health(prefix string, l *Asset) {
	src := prefix + "health"
	var rows []M
	base := Ops[src].Root + "[]"
	if prefix == "va" {
		for _, x := range r.rows(src, M{"ListenerIds.1": l.ID()}) {
			check(x["ListenerId"] == l.ID())
			for _, v := range children(x, "Results") {
				rows = append(rows, obj(v))
			}
		}
		base += ".Results[]"
	} else {
		rows = r.rows(src, M{"ListenerId": l.ID()})
	}
	for _, x := range rows {
		a := item("lb.health", l.Product, l.Parent+"/"+l.ID())
		for k, f := range map[string]string{"member_ref": "ServerId", "port": "Port", "address": "Ip", "group_ref": "ServerGroupId", "state": "Status", "zone": "ZoneId", "rule_number": "RuleNumber"} {
			a.set(src, k, base+"."+f, x[f])
		}
		check(str(x["ServerId"]) != "")
		a.set(src, "native_id", base+".ServerId + ServerGroupId + Port + RuleNumber", key(str(x["ServerGroupId"]), str(x["ServerId"]), str(x["Port"])+"/"+str(x["RuleNumber"])))
		a.set(src, "name", base+".ServerId", x["ServerId"])
		r.add(a)
		a.link("所属监听", l.Kind, l.Parent, l.ID())
		if group := str(x["ServerGroupId"]); group != "" {
			a.link("检查成员", "lb.member", l.Parent+group, x["ServerId"])
		}
	}
}

// Volcengine product-specific namespaces prevent CLB, ALB and NLB ID collisions.
func (r *reader) regionalLB(prefix, product string) {
	parent := prefix + "/"
	for _, x := range r.rows(prefix + "lb") {
		a := item("lb.instance", product, parent).read(prefix+"lb", x, "native_id=LoadBalancerId", "name=LoadBalancerName", "state=Status", "vpc_ref=VpcId", "dns=DNSName", "groups=SecurityGroupIds[]", "zones=ZoneMappings[].ZoneId", "subnet_ref=ZoneMappings[].SubnetId", "project=ProjectName", "cross_zone=CrossZoneEnabled", "created_at=CreateTime")
		if prefix == "va" {
			d := r.detail("valbattr", "LoadBalancerId", a.ID(), "LoadBalancerId")
			a.read("valbattr", d, "subnet_ref=SubnetId", "address=EipAddress", "private_ip=EniAddress", "access_log=AccessLog.Enabled")
		}
		r.add(a)
	}
	for _, x := range r.rows(prefix + "lis") {
		l := item("lb.listener", product, parent).read(prefix+"lis", x, "native_id=ListenerId", "protocol=Protocol", "port=Port", "group_ref=ServerGroupId", "lb_ref=LoadBalancerId")
		src := prefix + "listener"
		d := r.detail(src, "ListenerId", l.ID(), "ListenerId")
		l.read(src, d, "name=ListenerName", "state=Status", "cert_ref=CertificateId", "enabled=Enabled", "group_ref=ServerGroupId", "lb_ref=LoadBalancerId", "port=Port", "protocol=Protocol", "acl_ids=AclIds[]")
		r.add(l)
		l.link("所属负载均衡", "lb.instance", parent, l.Fields["lb_ref"])
		l.link("默认服务器组", "lb.group", parent, l.Fields["group_ref"])
		if prefix == "va" && httpListener(l.Fields["protocol"]) {
			for _, z := range r.rows("varules", M{"ListenerId": l.ID()}) {
				a := r.add(item("lb.rule", product, parent+l.ID()).read("varules", z, "native_id=RuleId", "domain=Domain", "url=Url", "priority=Priority", "redirect_protocol=RedirectConfig.RedirectProtocol", "redirect_code=RedirectConfig.RedirectHttpCode"))
				a.link("所属监听", l.Kind, parent, l.ID())
				readALBRule(a, z, parent)
			}
		}
		r.health(prefix, l)
	}
	for _, x := range r.rows(prefix + "groups") {
		g := item("lb.group", product, parent).read(prefix+"groups", x, "native_id=ServerGroupId", "name=ServerGroupName", "state=Status", "vpc_ref=VpcId", "project=ProjectName", "type=Type")
		src := prefix + "sgp"
		d := r.detail(src, "ServerGroupId", g.ID(), "ServerGroupId")
		g.read(src, d, "check_enabled=HealthCheck.Enabled", "check_port=HealthCheck.Port", "interval=HealthCheck.Interval", "cross_zone=CrossZoneEnabled", "lb_refs=RelatedLoadBalancerIds[]")
		r.add(g)
		g.link("所属负载均衡", "lb.instance", parent, g.Fields["lb_refs"])
		var members []M
		if prefix == "va" {
			src = "vamembers"
			members = r.rows(src, M{"ServerGroupId": g.ID()})
		} else {
			for _, z := range children(d, "Servers") {
				members = append(members, obj(z))
			}
		}
		for _, z := range members {
			m := r.add(item("lb.member", product, parent+g.ID()).read(src, z, "native_id=ServerId", "target_type=Type", "target_ref=InstanceId", "address=Ip", "weight=Weight", "port=Port"))
			m.link("所属服务器组", g.Kind, parent, g.ID())
			switch strings.ToLower(str(z["Type"])) {
			case "ecs":
				m.link("后端主机", vm, "", z["InstanceId"])
			case "eni":
				m.link("后端网卡", "net.eni", "", z["InstanceId"])
			}
		}
	}
}
