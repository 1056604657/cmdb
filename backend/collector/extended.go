package collector

import (
	"slices"
	"strings"
)

const AllProducts = DemoProducts + ",postgres,functions,efs,rabbit"
const DemoProducts = "rds,redis,dns,vpn,object,cdn,cert,waf,firewall,dedicated,interconnect,kafka,scaling,mongo,files,logs"

var extraInventory = map[string]string{
	"CFS": "bcfs", "NAS": "vnas", "EFS": "vefs", "BLS": "bbls", "TLS": "vtls", "CFC": "bcfc", "RabbitMQ": "vrabbit",
	"Baidu AS": "bas", "Volcengine AS": "vas", "Baidu MongoDB": "bmongo", "Volcengine MongoDB": "vmongo",
	"BOS": "bbuckets", "TOS": "vbuckets", "Baidu CDN": "bcdn", "Volcengine CDN": "vcdn",
	"Baidu Cert": "bcert", "Volcengine Cert": "vcert", "Baidu WAF": "bwaf", "Volcengine WAF": "vwaf",
	"Baidu CFW": "bcfw", "NAT Firewall": "vnatfw", "VPC Firewall": "vvpcfw",
	"ET": "bet", "Direct Connect": "vdc", "DC Gateway": "vdcgw", "DC VIF": "vvif",
	"PeerConn": "bpeer", "CEN": "vcen", "Baidu Kafka": "bkafka", "Volcengine Kafka": "vkafka",
}

func extraProduct(p string) bool {
	return slices.Contains([]string{"object", "cdn", "cert", "waf", "firewall", "dedicated", "interconnect", "kafka", "scaling", "mongo", "files", "logs", "efs", "rabbit"}, p)
}
func Supported(provider, p string) bool {
	if p == "settings" {
		return true
	}
	if p == "functions" {
		return provider == "baidu"
	}
	if p == "efs" || p == "rabbit" {
		return provider == "volcengine"
	}
	return extraProduct(p) || slices.Contains([]string{"rds", "redis", "dns", "vpn"}, p) || p == "postgres" && provider == "volcengine"
}
func Global(provider, p string) bool {
	return slices.Contains([]string{"dns", "object", "cdn", "cert"}, p) || provider == "baidu" && p == "firewall" || provider == "volcengine" && p == "interconnect"
}
func ManagedProducts() []string {
	names := []string{"BCE VPN", "Volcengine VPN", "RDS", "SCS", "Baidu DNS", "RDS MySQL", "RDS PostgreSQL", "Redis", "Volcengine DNS"}
	for p := range extraInventory {
		names = append(names, p)
	}
	return names
}
func (r *reader) extended(on map[string]bool) {
	b := r.provider == "baidu"
	if on["files"] {
		if b {
			r.files("bcfs", "CFS")
		} else {
			r.files("vnas", "NAS")
		}
	}
	if on["efs"] {
		r.files("vefs", "EFS")
	}
	if on["functions"] {
		r.functions()
	}
	if on["logs"] {
		r.logs()
	}
	if on["rabbit"] {
		r.rabbit()
	}
	if on["object"] {
		if b {
			for _, x := range r.rows("bbuckets") {
				r.add(item("storage.bucket", "BOS", "").read("bbuckets", x, "native_id=name", "name=name", "region=location", "created_at=creationDate", "multi_az=enableMultiAz", "dedicated=enableDedicated"))
			}
		} else {
			for _, x := range r.rows("vbuckets") {
				r.add(item("storage.bucket", "TOS", "").read("vbuckets", x, "native_id=Name", "name=Name", "region=Location", "created_at=CreationDate", "type=BucketType", "project=ProjectName", "public_domain=ExtranetEndpoint", "domain=IntranetEndpoint"))
			}
		}
	}
	if on["cert"] {
		if b {
			for _, x := range r.rows("bcert") {
				r.add(item("tls.certificate", "Baidu Cert", "").read("bcert", x, "native_id=certId", "name=certName", "domain=certCommonName", "starts_at=certStartTime", "expires_at=certStopTime", "created_at=certCreateTime", "type=certType", "fingerprint=certFingerprint"))
			}
		} else {
			for _, x := range r.rows("vcert") {
				r.add(item("tls.certificate", "Volcengine Cert", "").read("vcert", x, "native_id=InstanceId", "name=CommonName", "domain=CommonName", "domains=San[]", "state=Status", "issuer=Issuer", "starts_at=NotBefore", "expires_at=NotAfter", "project=ProjectName", "created_at=CreatedTime", "type=InstanceType", "revoked=IsCertificateRevoked"))
			}
		}
	}
	if on["cdn"] {
		r.cdn()
	}
	if on["waf"] {
		r.waf()
	}
	if on["firewall"] {
		r.firewalls()
	}
	if on["dedicated"] {
		r.circuits()
	}
	if on["interconnect"] {
		r.interconnect()
	}
	if on["scaling"] {
		r.scaling()
	}
	if on["mongo"] {
		r.mongodb()
	}
	if on["kafka"] {
		r.kafka()
	}
}

// Read allowlisted metadata only. Never persist PEM bodies, private keys,
// authentication settings, origin headers, or URL query strings.
func (r *reader) cdn() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bcdn") {
			d := r.detail("bcdninfo", "domain", x["name"], "domain")
			a := item("edge.cdn", "Baidu CDN", "").read("bcdn", x, "native_id=name", "name=name").read("bcdninfo", d, "domain=domain", "cname=cname", "state=status", "created_at=createTime", "updated_at=lastModifyTime", "origin_protocol=originProtocol", "tls=https.enabled", "cert_ref=https.certId")
			origins(a, "bcdninfo", "origin[].peer", d)
			r.add(a)
		}
	} else {
		for _, x := range r.rows("vcdn") {
			d := r.detail("vcdninfo", "Domain", x["Domain"], "Domain")
			a := item("edge.cdn", "Volcengine CDN", "").read("vcdn", x, "native_id=Domain", "name=Domain", "domain=Domain", "cname=Cname", "state=Status", "created_at=CreateTime", "updated_at=UpdateTime", "origin_protocol=OriginProtocol", "project=Project", "type=ServiceType", "service_region=ServiceRegion").read("vcdninfo", d, "tls=HTTPS.Switch", "cert_ref=HTTPS.CertInfo.CertId", "cert_refs=HTTPS.CertInfoList[].CertId")
			origins(a, "vcdn", "PrimaryOrigin[]", x)
			var refs []any
			for _, rule := range children(d, "Origin") {
				if action, ok := obj(rule)["OriginAction"].(M); ok {
					for _, line := range children(action, "OriginLines") {
						if id := str(obj(line)["BucketName"]); id != "" {
							refs = append(refs, id)
						}
					}
				}
			}
			if len(refs) > 0 {
				a.set("vcdninfo", "bucket_refs", "Result.DomainConfig.Origin[].OriginAction.OriginLines[].BucketName", refs)
			}
			a.readTags("vcdn", x, "Result.Data[].", "ResourceTags", "Key", "Value")
			r.add(a)
		}
	}
}
func origins(a *Asset, op, path string, row M) {
	var peers []any
	for _, v := range many(field(row, path)) {
		if s, ok := v.(string); ok && s != "" && !strings.ContainsAny(s, "@/?# \r\n") {
			peers = append(peers, s)
		}
	}
	if len(peers) > 0 {
		a.set(op, "origins", strings.TrimPrefix(Ops[op].Root+"[]."+path, "[]."), peers)
	}
}

func (r *reader) waf() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bwaf") {
			r.add(item("edge.waf", "Baidu WAF", "").read("bwaf", x, "native_id=uuid", "name=subdomain", "domain=subdomain", "type=wafType", "waf_instance=instanceID", "waf_name=instanceName", "protection=defenseSwitch", "health=hcStatus", "cname=cname", "updated_at=updateTime"))
		}
	} else {
		for _, x := range r.rows("vwaf", M{"Region": r.region}) {
			r.checkRegion(x["Region"])
			a := item("edge.waf", "Volcengine WAF", "").read("vwaf", x, "native_id=Domain", "name=Domain", "domain=Domain", "region=Region", "type=AccessMode", "state=Status", "vpc_ref=VpcID", "cname=Cname", "protection=WafEnable", "cert_ref=VolcCertificateID", "protocol=Protocols", "lb_refs=CloudAccessConfig[].InstanceID", "listener_refs=CloudAccessConfig[].ListenerID", "port=Port")
			r.add(a)
		}
	}
}
func (r *reader) checkRegion(v any) { check(r.region == "" || str(v) == "" || v == r.region) }
func (r *reader) firewalls() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bcfw") {
			d := r.detail("bcfwinfo", "cfwId", x["cfwId"], "cfwId")
			a := r.add(item("policy.firewall", "Baidu CFW", "").read("bcfwinfo", d, "native_id=cfwId", "name=name", "type=type", "border=border", "created_at=createdTime", "bound_count=bindInstanceNum"))
			for _, v := range array(d["cfwRules"]) {
				rule := obj(v)
				check(rule["cfwId"] == nil || rule["cfwId"] == a.ID())
				n := readPart(item("policy.firewall_rule", a.Product, a.ID()), "bcfwinfo", rule, "cfwRules[].", "native_id=cfwRuleId", "priority=priority", "direction=direction", "protocol=protocol", "source_ip=sourceAddress", "destination_ip=destAddress", "source_port=sourcePort", "port_expr=destPort", "action=action", "family=ipVersion")
				r.add(n).link("所属防火墙", a.Kind, "", a.ID())
			}
		}
		// Border inventory contains protected, unprotected and unbound resources.
		// Do not join another region's IDs to local assets.
		for _, typ := range []string{"eip", "nat", "etGateway", "peerconn", "csn", "ipv6Gateway"} {
			for _, x := range r.rows("bboundary", M{"instanceType": typ}) {
				scope := str(x["region"])
				a := item("policy.boundary", "Baidu CFW", key(typ, scope, str(x["role"]))).read("bboundary", x, "native_id=instanceId", "name=instanceName", "region=region", "state=status", "firewall_ref=cfwId", "public_ip=publicIp", "role=role")
				a.set("bboundary", "boundary_type", "request.instanceType", typ)
				r.add(a)
				a.link("绑定防火墙", "policy.firewall", "", a.Fields["firewall_ref"])
				if scope != "" && r.region == scope {
					switch typ {
					case "nat":
						a.link("边界实例", "net.nat", "", a.ID())
					case "eip":
						a.link("边界实例", "net.eip", "", a.ID())
					case "peerconn":
						a.link("边界实例", "net.peer", str(x["role"]), a.ID())
					}
				}
			}
		}
		return
	}
	for _, op := range []string{"vnatfw", "vvpcfw"} {
		for _, x := range r.rows(op, M{"RegionCode": []string{r.region}}) {
			r.checkRegion(x["Region"])
			a := item("policy.firewall", "NAT Firewall", "nat")
			if op == "vnatfw" {
				a.read(op, x, "native_id=NatFirewallId", "name=NatFirewallName", "nat_ref=NatGatewayId", "vpc_ref=VpcId", "zone=ZoneId", "cidr=NatFirewallSubnetCidr")
				a.link("保护网关", "net.nat", "", a.Fields["nat_ref"])
			} else {
				a = item("policy.firewall", "VPC Firewall", "vpc").read(op, x, "native_id=VpcFirewallId", "name=VpcFirewallName", "router_ref=TransitRouterId", "route_type=RouteMode", "bypass=BypassStatus")
			}
			r.add(a.read(op, x, "region=Region", "state=FirewallStatus", "bandwidth=Bandwidth"))
		}
	}
}

func (r *reader) circuits() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bet") {
			a := item("net.circuit", "ET", "").read("bet", x, "native_id=Id", "name=name", "state=status", "expires_at=expireTime", "carrier=isp", "type=intfType", "access_point=apType")
			if a.ID() == "" {
				a.read("bet", x, "native_id=id")
			}
			r.add(a)
			for _, y := range r.rows("bchannel", M{"etId": a.ID()}) {
				n := r.add(item("net.interface", "ET", a.ID()).read("bchannel", y, "native_id=id", "name=name", "state=status", "vlan=vlanId", "route_type=routeType", "local_ip=baiduAddress", "peer_ip=customerAddress", "prefixes=networks[]", "bgp_state=bgpStatus"))
				n.link("所属专线", a.Kind, "", a.ID())
			}
		}
		return
	}
	for _, x := range r.rows("vdc") {
		r.add(item("net.circuit", "Direct Connect", "").read("vdc", x, "native_id=DirectConnectConnectionId", "name=DirectConnectConnectionName", "state=Status", "bandwidth=Bandwidth", "type=ConnectionType", "carrier=LineOperator", "access_point=DirectConnectAccessPointId", "project=ProjectName", "created_at=CreationTime", "expires_at=ExpiredTime"))
	}
	for _, x := range r.rows("vdcgw") {
		r.add(item("net.dc_gateway", "DC Gateway", "").read("vdcgw", x, "native_id=DirectConnectGatewayId", "name=DirectConnectGatewayName", "state=Status", "asn=BgpAsn", "created_at=CreationTime"))
	}
	for _, x := range r.rows("vvif") {
		a := r.add(item("net.interface", "DC VIF", "").read("vvif", x, "native_id=VirtualInterfaceId", "name=VirtualInterfaceName", "state=Status", "circuit_ref=DirectConnectConnectionId", "gateway_ref=DirectConnectGatewayId", "vlan=VlanId", "local_ip=LocalIp", "peer_ip=PeerIp", "route_type=RouteType", "bandwidth=Bandwidth", "created_at=CreationTime"))
		a.link("所属专线", "net.circuit", "", a.Fields["circuit_ref"])
		a.link("接入专线网关", "net.dc_gateway", "", a.Fields["gateway_ref"])
	}
}
func (r *reader) interconnect() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bpeer") {
			a := r.add(item("net.peer", "PeerConn", str(x["role"])).read("bpeer", x, "native_id=peerConnId", "name=localIfName", "state=status", "vpc_ref=localVpcId", "region=localRegion", "peer_region=peerRegion", "peer_vpc=peerVpcId", "bandwidth=bandwidthInMbps", "role=role", "created_at=createdTime", "expires_at=expiredTime"))
			r.checkRegion(a.Fields["region"])
		}
		return
	}
	for _, x := range r.rows("vcen") {
		a := r.add(item("net.cen", "CEN", "").read("vcen", x, "native_id=CenId", "name=CenName", "state=Status", "project=ProjectName", "created_at=CreationTime"))
		for _, y := range r.rows("vcenattach", M{"CenId": a.ID()}) {
			check(y["CenId"] == a.ID() && str(y["InstanceRegionId"]) != "")
			n := r.add(item("net.cen_attachment", "CEN", key(a.ID(), str(y["InstanceRegionId"]), str(y["InstanceType"]))).read("vcenattach", y, "native_id=InstanceId", "name=InstanceName", "region=InstanceRegionId", "state=Status", "type=InstanceType", "cen_ref=CenId"))
			n.link("所属云企业网", a.Kind, "", a.ID())
		}
	}
}
func (r *reader) kafka() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bkafka") {
			d := r.detail("bkafkainfo", "clusterId", x["clusterId"], "clusterId")
			a := item("mq.kafka", "Baidu Kafka", "").read("bkafka", x, "native_id=clusterId", "name=name", "state=state", "engine_version=kafkaVersion", "region=region", "zones=logicalZones[]", "billing=payment", "created_at=createTime", "expires_at=expireTime").read("bkafkainfo", d, "name=name", "state=state", "vpc_ref=provisioned.vpcId", "subnet_ref=provisioned.subnetIds[]", "groups=provisioned.securityGroupIds[]", "public_access=provisioned.publicIpEnabled", "node_count=provisioned.numberOfBrokerNodes", "sku=provisioned.nodeType")
			for k, path := range map[string]string{"vpc_ref": "provisioned.vpc.vpcId", "subnet_ref": "provisioned.subnets[].subnetId", "groups": "provisioned.securityGroups[].securityGroupId"} {
				if a.Fields[k] == nil {
					a.read("bkafkainfo", d, k+"="+path)
				}
			}
			r.add(a)
		}
	} else {
		for _, x := range r.rows("vkafka") {
			d := r.detail("vkafkainfo", "InstanceId", x["InstanceId"], "InstanceId")
			a := r.add(item("mq.kafka", "Volcengine Kafka", "").read("vkafka", x, "native_id=InstanceId", "name=InstanceName", "state=InstanceStatus", "region=RegionId", "zone=ZoneId", "project=ProjectName", "created_at=CreateTime", "eip_ref=EipId").read("vkafkainfo", d, "name=InstanceName", "state=InstanceStatus", "engine_version=Version", "vpc_ref=VpcId", "subnet_ref=SubnetId", "sku=ComputeSpec", "storage_space=StorageSpace", "storage_type=StorageType"))
			r.checkRegion(a.Fields["region"])
			if tags, ok := d["Tags"].(M); ok {
				clean := M{}
				for k, v := range tags {
					if text, ok := v.(string); ok {
						clean[k] = text
					} else {
						clean = nil
						break
					}
				}
				if clean != nil {
					a.Fields["tags"] = clean
					a.Sources["tags"] = M{"api": "vkafkainfo", "path": "Result.BasicInstanceInfo.Tags", "url": Ops["vkafkainfo"].URL, "label": Ops["vkafkainfo"].Label}
				}
			}
			a.link("绑定公网 IP", "net.eip", "", a.Fields["eip_ref"])
		}
	}
}

// Join only explicit identifiers inside this account, scope and publication.
// Product namespaces matter: CLB, NLB and ALB identifiers can overlap.
func (r *reader) resolveExtended() {
	r.resolveFunctionLogs()
	lbs := map[string][]*Asset{}
	for _, a := range r.items {
		if a.Kind == "lb.instance" {
			lbs[a.ID()] = append(lbs[a.ID()], a)
		}
	}
	for _, a := range r.items {
		switch a.Kind {
		case "edge.waf", "edge.cdn", "lb.listener", "compute.scaling":
			for _, k := range []string{"cert_ref", "cert_refs", "certs"} {
				for _, id := range many(a.Fields[k]) {
					if cert := r.items[key("tls.certificate", "", str(id))]; cert != nil {
						a.link("使用证书", cert.Kind, "", cert.ID())
					}
				}
			}
			if a.Kind == "edge.waf" || a.Kind == "compute.scaling" {
				relation := "防护负载均衡"
				if a.Kind == "compute.scaling" {
					relation = "关联负载均衡"
				}
				for _, id := range many(a.Fields["lb_refs"]) {
					if str(id) == "" {
						continue
					}
					candidates := lbs[str(id)]
					if len(candidates) == 1 {
						lb := candidates[0]
						a.link(relation, lb.Kind, lb.Parent, lb.ID())
					} else {
						a.Links = append(a.Links, Link{Relation: relation, Target: key("lb.instance", "", str(id)), Reason: "目标缺失或跨产品标识冲突"})
					}
				}
			}
			if a.Kind == "edge.cdn" {
				for _, id := range many(a.Fields["bucket_refs"]) {
					if bucket := r.items[key("storage.bucket", "", str(id))]; bucket != nil {
						a.link("回源存储桶", bucket.Kind, "", bucket.ID())
					}
				}
			}
		case "net.cen_attachment":
			if r.region == "" || str(a.Fields["region"]) != r.region {
				continue
			}
			switch strings.ToLower(str(a.Fields["type"])) {
			case "vpc":
				a.link("接入私有网络", "net.vpc", "", a.ID())
			case "dcgw", "directconnectgateway":
				a.link("接入专线网关", "net.dc_gateway", "", a.ID())
			}
		}
	}
}
