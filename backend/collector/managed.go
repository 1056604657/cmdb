package collector

import (
	"net/netip"
	"strings"
)

// Optional products have independent IAM requirements. Collection still publishes
// one atomic snapshot per scope. DNS is enabled on a designated region per account.
func (r *reader) managed(enabled map[string]bool) {
	if r.provider == "baidu" {
		if enabled["rds"] {
			r.baiduService("brds", "data.database", "RDS")
		}
		if enabled["redis"] {
			r.baiduService("bredis", "data.cache", "SCS")
		}
	} else {
		if enabled["rds"] {
			r.volcDatabase("vrds", "RDS MySQL")
		}
		if enabled["postgres"] {
			r.volcDatabase("vpg", "RDS PostgreSQL")
		}
		if enabled["redis"] {
			r.volcCache()
		}
	}
	if enabled["vpn"] {
		r.vpn()
	}
	if enabled["dns"] {
		r.dns()
	}
}

// Tie the optional children to their product's root inventory operation.
// A disabled product must not be mistaken for an authoritative empty inventory.
func InventoryOp(product string) string {
	if op := extraInventory[product]; op != "" {
		return op
	}
	return map[string]string{"BCE VPN": "bvpn", "Volcengine VPN": "vvpn", "RDS": "brds", "SCS": "bredis", "RDS MySQL": "vrds", "RDS PostgreSQL": "vpg", "Redis": "vredis", "Baidu DNS": "bzones", "Volcengine DNS": "vzones"}[product]
}

func readPart(a *Asset, source string, row M, prefix string, mapping ...string) *Asset {
	for _, v := range mapping {
		k, path, _ := strings.Cut(v, "=")
		a.set(source, k, prefix+path, field(row, path))
	}
	return a
}

func (r *reader) component(owner *Asset, a *Asset, source, path, id string) {
	check(id != "")
	a.set(source, "native_id", path, id)
	if str(a.Fields["name"]) == "" {
		a.set(source, "name", path, id)
	}
	a.link("所属实例", owner.Kind, owner.Parent, owner.ID())
	a.link("绑定公网 IP", "net.eip", "", a.Fields["eip_ref"])
	r.add(a)
}

func (r *reader) baiduService(list, kind, product string) {
	source := list + "detail"
	common := []string{"native_id=instanceId", "name=instanceName", "engine=engine", "engine_version=engineVersion", "state=instanceStatus", "vpc_ref=vpcId", "subnet_ref=subnets[].subnetId", "zones=zoneNames", "billing=paymentTiming", "created_at=instanceCreateTime", "expires_at=instanceExpireTime"}
	for _, x := range r.rows(list) {
		d := r.detail(source, "instanceId", x["instanceId"], "instanceId")
		a := item(kind, product, product).read(list, x, common...).read(source, d, common...)
		if kind == "data.database" {
			a.read(source, d, "sku=instanceClass", "cpu_count=cpuCount", "ram_gb=allocatedMemoryInGB", "ram_mb=allocatedMemoryInMB", "storage_gb=allocatedStorageInGB", "disk_type=diskType", "character_set=characterSetName", "minor_version=rdsMinorVersion", "sync_mode=syncMode", "category=category", "node_count=nodeAmount", "public_access=publicAccessStatus", "source_instance=sourceInstanceId", "source_region=sourceRegion", "db_role=instanceType", "replicas=readReplica", "masters=topology.master", "replica_nodes=topology.readReplica", "backup_days=backupPolicy.backupDays", "backup_time=backupPolicy.backupTime", "retention_days=backupPolicy.expireInDays", "region=region", "project=groupName")
			if src := str(a.Fields["source_instance"]); src != "" && src != a.ID() && (str(a.Fields["source_region"]) == "" || a.Fields["source_region"] == a.Fields["region"]) {
				a.link("源实例", kind, a.Parent, src)
			}
			a.read(source, d, "domain=endpoint.address", "private_ip=endpoint.vnetIp", "public_ip=endpoint.inetIp", "port=endpoint.port")
		} else {
			a.read(source, d, "sku=nodeType", "architecture=clusterType", "capacity=capacity", "capacity_used=usedCapacity", "shards=shardNum", "replica_count=replicationNum", "read_only=enableReadOnly", "domain=domain", "private_ip=vnetIp", "port=port", "public_ip=eip", "public_domain=publicDomain", "project=resourceGroupName", "auto_renew=autoRenew")
			for _, v := range children(d, "redisList") {
				n := obj(v)
				child := readPart(item("data.node", product, a.Key()), source, n, "redisList[].", "name=nodeShowId", "state=status", "zone=availabilityZone", "subnet_ref=subnetId", "shard_id=shardId", "weight=weight", "read_only=isReadOnly", "node_no=nodeId")
				id, path := str(n["uuid"]), "redisList[].uuid"
				if id == "" {
					id, path = str(n["nodeShowId"]), "redisList[].nodeShowId"
				}
				if id == "" && n["nodeId"] != nil {
					id, path = key(str(n["shardId"]), str(n["nodeId"]), ""), "redisList[].shardId + nodeId"
				}
				r.component(a, child, source, path, id)
			}
		}
		r.add(a)
		// RDS returns one endpoint object. Redis can additionally return a public name.
		for _, k := range []string{"domain", "public_domain"} {
			if k == "public_domain" && a.Fields[k] == nil {
				continue
			}
			if a.Fields[k] == nil && a.Fields["private_ip"] == nil && a.Fields["public_ip"] == nil {
				continue
			}
			e := item("data.endpoint", product, a.Key())
			fields := []string{"port", k}
			if k == "domain" {
				fields = append(fields, "private_ip")
			}
			if k == "public_domain" || a.Fields["public_domain"] == nil {
				fields = append(fields, "public_ip")
			}
			for _, f := range fields {
				if value := a.Fields[f]; value != nil {
					fieldName := f
					if f == k {
						fieldName = "domain"
					}
					e.set(source, fieldName, str(a.Sources[f]["path"]), value)
				}
			}
			for _, f := range []string{"domain", "private_ip", "public_ip"} {
				if v := str(e.Fields[f]); v != "" {
					e.set(source, "name", str(e.Sources[f]["path"]), v)
					break
				}
			}
			r.component(a, e, source, "instanceId + "+k, a.ID()+"/"+k)
		}
	}
}

func (r *reader) volcDatabase(list, product string) {
	source := list + "detail"
	common := []string{"native_id=InstanceId", "name=InstanceName", "engine=EngineType", "engine_version=DBEngineVersion", "state=InstanceStatus", "sku=NodeSpec", "subnet_ref=SubnetId", "zone=ZoneId", "db_role=InstanceType", "project=ProjectName", "storage_space=StorageSpace", "disk_type=StorageType", "node_count=NodeNumber", "created_at=CreateTime", "region=RegionId", "deletion_protection=DeletionProtection"}
	for _, x := range r.rows(list) {
		d := r.detail(source, "InstanceId", x["InstanceId"], "BasicInfo.InstanceId")
		a := item("data.database", product, product).read(list, x, common...).read(list, x, "vpc_ref=VpcId", "zones=ZoneIds")
		basic := obj(d["BasicInfo"])
		readPart(a, source, basic, "Result.BasicInfo.", common...)
		readPart(a, source, basic, "Result.BasicInfo.", "cpu_count=VCPU", "db_memory=Memory", "sync_mode=DataSyncMode", "source_instance=MasterInstanceId", "source_region=MasterRegion", "minor_version=CurrentKernelVersion", "storage_used=StorageUse", "encrypted=TDEEnable")
		if list == "vpg" {
			readPart(a, source, basic, "Result.BasicInfo.", "vpc_ref=VpcID")
		} else {
			readPart(a, source, basic, "Result.BasicInfo.", "vpc_ref=VpcId")
		}
		if src := str(a.Fields["source_instance"]); src != "" && src != a.ID() && (str(a.Fields["source_region"]) == "" || a.Fields["region"] == a.Fields["source_region"]) {
			a.link("源实例", a.Kind, a.Parent, src)
		}
		a.read(source, d, "billing=ChargeDetail.ChargeType", "expires_at=ChargeDetail.ChargeEndTime", "auto_renew=ChargeDetail.AutoRenew")
		r.add(a)
		for _, v := range children(d, "Nodes") {
			n := obj(v)
			if id := str(n["InstanceId"]); id != "" {
				check(id == a.ID())
			}
			node := readPart(item("data.node", product, a.Key()), source, n, "Result.Nodes[].", "name=NodeId", "role=NodeType", "sku=NodeSpec", "state=NodeStatus", "zone=ZoneId", "cpu_count=VCPU", "db_memory=Memory", "sync_delay=SyncDelay", "created_at=CreateTime")
			r.component(a, node, source, "Result.Nodes[].NodeId", str(n["NodeId"]))
		}
		addressKey := "Addresses"
		if list == "vpg" {
			addressKey = "Address"
		}
		for _, v := range children(d, "Endpoints") {
			e := obj(v)
			id := str(e["EndpointId"])
			check(id != "")
			addresses := children(e, addressKey)
			if len(addresses) == 0 {
				addresses = []any{M{}}
			}
			for _, addr := range addresses {
				child := readPart(item("data.endpoint", product, a.Key()), source, e, "Result.Endpoints[].", "endpoint_id=EndpointId", "name=EndpointName", "endpoint_type=EndpointType", "rw_mode=ReadWriteMode", "rw_split=EnableReadWriteSplitting", "read_only=EnableReadOnly")
				prefix := "Result.Endpoints[]." + addressKey + "[]."
				readPart(child, source, obj(addr), prefix, "domain=Domain", "network_type=NetworkType", "address=IPAddress", "port=Port", "subnet_ref=SubnetId", "eip_ref=EipId", "ip_protocol=InternetProtocol")
				native := key(id, str(child.Fields["network_type"]), str(child.Fields["domain"])+"|"+str(child.Fields["address"]))
				if child.Fields["name"] == nil {
					child.set(source, "name", "Result.Endpoints[].EndpointId", id)
				}
				r.component(a, child, source, "Result.Endpoints[].EndpointId + "+prefix+"NetworkType/Domain/IPAddress", native)
			}
		}
	}
}

func (r *reader) volcCache() {
	const src = "vredisdetail"
	common := []string{"native_id=InstanceId", "name=InstanceName", "engine_version=EngineVersion", "state=Status", "sku=InstanceClass", "vpc_ref=VpcId", "subnet_ref=SubnetId", "zones=ZoneIds", "billing=ChargeType", "project=ProjectName", "created_at=CreateTime", "expires_at=ExpiredTime", "capacity=Capacity.Total", "capacity_used=Capacity.Used", "node_count=NodeNumber", "shards=ShardNumber", "shard_capacity=ShardCapacity", "multi_az=MultiAZ", "architecture=DataLayout", "deletion_protection=DeletionProtection"}
	for _, x := range r.rows("vredis") {
		d := r.detail(src, "InstanceId", x["InstanceId"], "InstanceId")
		a := item("data.cache", "Redis", "Redis").read("vredis", x, common...).read(src, d, common...).read(src, d, "max_connections=MaxConnections", "auto_renew=AutoRenew", "auth_mode=VpcAuthMode")
		r.add(a)
		for _, v := range children(d, "VisitAddrs") {
			e := readPart(item("data.endpoint", a.Product, a.Key()), src, obj(v), "Result.VisitAddrs[].", "name=Address", "domain=Address", "network_type=AddrType", "port=Port", "address=VIP", "ipv6=VIPv6", "eip_ref=EipId")
			if e.Fields["name"] == nil {
				e.set(src, "name", "Result.VisitAddrs[].VIP", e.Fields["address"])
			}
			id := key(str(e.Fields["network_type"]), str(e.Fields["domain"])+"/"+str(e.Fields["address"])+"/"+str(e.Fields["ipv6"]), str(e.Fields["port"]))
			r.component(a, e, src, "Result.VisitAddrs[].AddrType + Address + VIP + VIPv6 + Port", id)
		}
	}
}

func validZone(s string) bool {
	if len(s) > 253 || s == "" {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(s, "."), ".") {
		if !safe.MatchString(label) || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

func (r *reader) dns() {
	list, source, product := "bzones", "brecords", "Baidu DNS"
	if r.provider == "volcengine" {
		list, source, product = "vzones", "vrecords", "Volcengine DNS"
	}
	for _, z := range r.rows(list) {
		a := item("dns.zone", product, "")
		args := M{}
		if r.provider == "baidu" {
			a.read(list, z, "native_id=id", "name=name", "state=status", "edition=productVersion", "created_at=createTime", "expires_at=expireTime")
			args["zoneName"] = a.Fields["name"]
		} else {
			a.read(list, z, "name=ZoneName", "project=ProjectName", "created_at=CreatedAt", "expires_at=ExpiredTime", "record_count=RecordCount", "edition=TradeCode")
			id, ok := z["ZID"].(float64)
			check(ok && id > 0 && id == float64(int32(id)))
			a.set(list, "native_id", "Result.Zones[].ZID", str(int64(id)))
			args["ZID"] = int64(id)
		}
		domain := strings.TrimSuffix(str(a.Fields["name"]), ".")
		check(validZone(domain))
		r.add(a)
		for _, x := range r.rows(source, args) {
			rec := item("dns.record", product, a.ID())
			val, path := str(x["value"]), "records[].value"
			if r.provider == "baidu" {
				rec.read(source, x, "native_id=id", "host=rr", "state=status", "record_type=type", "ttl=ttl", "line=line", "priority=priority")
			} else {
				rec.read(source, x, "native_id=RecordID", "host=Host", "state=Enable", "record_type=Type", "ttl=TTL", "line=Line", "weight=Weight", "name=FQDN", "record_set=RecordSetID")
				val, path = str(x["Value"]), "Result.Records[].Value"
			}
			typ := strings.ToUpper(str(rec.Fields["record_type"]))
			check(typ != "")
			// Do not store arbitrary TXT or verification values, even in history.
			if typ == "A" || typ == "AAAA" {
				if ip, err := netip.ParseAddr(val); err == nil && ((typ == "A" && ip.Is4()) || (typ == "AAAA" && ip.Is6())) {
					rec.set(source, "target", path, ip.String())
				}
			}
			if typ == "CNAME" && validZone(val) {
				rec.set(source, "target", path, val)
			}
			if str(rec.Fields["name"]) == "" {
				host := strings.TrimSuffix(str(rec.Fields["host"]), ".")
				if host == "" || host == "@" {
					host = domain
				} else if !strings.EqualFold(host, domain) && !strings.HasSuffix(strings.ToLower(host), "."+strings.ToLower(domain)) {
					host += "." + domain
				}
				path := "records[].rr + zone"
				if source == "vrecords" {
					path = "Result.Records[].Host + zone"
				}
				rec.set(source, "name", path, host)
			}
			rec.link("所属域名", "dns.zone", "", a.ID())
			r.add(rec)
		}
	}
}
