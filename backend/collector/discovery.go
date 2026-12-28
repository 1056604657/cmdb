package collector

import "sort"

// The compute region catalog is a coverage hint, never authority to add a scope.
// A denied catalog query must not prevent inventory of the configured region.
func (r *reader) discoverRegions() {
	op, field := "vregions", "RegionId"
	if r.provider == "baidu" {
		op, field = "bregions", "regionId"
	}
	defer func() {
		if x := recover(); x != nil {
			reason, ok := x.(invalid)
			if !ok {
				panic(x)
			}
			status := "failed"
			if reason == "认证或授权失败" {
				status = "denied"
			}
			r.counts[op]["status"] = status
		}
	}()
	seen := map[string]bool{}
	ids := []string{}
	for _, row := range r.rows(op) {
		id, ok := row[field].(string)
		check(ok && region.MatchString(id) && !seen[id])
		seen[id] = true
		ids = append(ids, id)
	}
	check(len(ids) > 0)
	sort.Strings(ids)
	r.counts[op]["regions"] = ids
}

func (r *reader) vpn() {
	if r.provider == "baidu" {
		// Query per VPC. Only select gateway fields; nested connection settings can contain secrets.
		var vpcs []*Asset
		for _, a := range r.items {
			if a.Kind == "net.vpc" {
				vpcs = append(vpcs, a)
			}
		}
		for _, a := range vpcs {
			for _, row := range r.rows("bvpn", M{"vpcId": a.ID()}) {
				check(row["vpcId"] == a.ID())
				r.add(item("net.vpn", "BCE VPN", "").read("bvpn", row, "native_id=vpnId", "name=vpnName", "vpc_ref=vpcId", "state=status", "address=eip", "bandwidth=bandwidthInMbps", "created_at=createTime", "expires_at=expiredTime", "billing=paymentTiming", "deletion_protection=deleteProtect", "connection_count=vpnConnNum"))
			}
		}
		return
	}
	for _, row := range r.rows("vvpn") {
		r.add(item("net.vpn", "Volcengine VPN", "").read("vvpn", row, "native_id=VpnGatewayId", "name=VpnGatewayName", "vpc_ref=VpcId", "subnet_ref=SubnetId", "state=Status", "address=IpAddress", "bandwidth=Bandwidth", "created_at=CreationTime", "expires_at=ExpiredTime", "billing=BillingType", "project=ProjectName", "connection_count=ConnectionCount"))
	}
}
