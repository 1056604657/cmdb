package collector

import "regexp"

// File system ids are local to their API. NAS and EFS can share ids in one region.
func (r *reader) files(list, product string) {
	for _, x := range r.rows(list) {
		a := item("storage.fs", product, product)
		if list == "bcfs" {
			a.read(list, x, "native_id=fsId", "name=fsName", "vpc_ref=vpcId", "type=type", "protocol=protocol", "state=status", "fs_used=fsUsage")
		} else {
			a.read(list, x, "native_id=FileSystemId", "name=FileSystemName", "state=Status", "zone=ZoneId", "project=ProjectName", "created_at=CreateTime", "updated_at=UpdateTime")
			if list == "vnas" {
				r.checkRegion(x["RegionId"])
				a.read(list, x, "type=FileSystemType", "protocol=ProtocolType", "storage_type=StorageType", "fs_used=Capacity.Used", "fs_total=Capacity.Total", "snapshot_count=SnapshotCount", "billing=ChargeType")
			} else {
				a.read(list, x, "type=InstanceType", "fs_used=Storage.CapacityUsed", "fs_total=Storage.CapacityLimit", "inode_used=Storage.InodeUsed", "billing=ChargeConfig.ChargeType", "bandwidth_mode=Performance.BandwidthMode")
			}
		}
		r.add(a)
		op, arg := list+"mount", "FileSystemId"
		if list == "bcfs" {
			arg = "fsId"
		}
		for _, m := range r.rows(op, M{arg: a.ID()}) {
			n := item("storage.mount", product, a.Key())
			if list == "bcfs" {
				n.read(op, m, "native_id=mountId", "private_ip=ovip", "subnet_ref=subnetId", "domain=domain", "permission_group=accessGroupName")
				// Subnet references must be consistent with the parent file system.
				if v := a.Fields["vpc_ref"]; v != nil {
					n.set(list, "vpc_ref", "fileSystemList[].vpcId", v)
				}
			} else {
				n.read(op, m, "native_id=MountPointId", "name=MountPointName", "state=Status", "domain=Domain", "private_ip=Ip", "vpc_ref=VpcId", "subnet_ref=SubnetId", "zone=ZoneId", "created_at=CreateTime", "permission_group=PermissionGroupName", "permission_ref=PermissionGroupId")
				if list == "vnas" {
					n.read(op, m, "permission_group=PermissionGroup.PermissionGroupName", "permission_ref=PermissionGroup.PermissionGroupId")
				}
			}
			n.link("所属文件系统", a.Kind, a.Parent, a.ID())
			r.add(n)
		}
	}
}

func (r *reader) logs() {
	if r.provider == "baidu" {
		projects := map[string][]*Asset{}
		for _, x := range r.rows("bbls") {
			a := r.add(item("log.project", "BLS", "").read("bbls", x, "native_id=uuid", "name=name", "created_at=createdTime", "updated_at=updatedTime"))
			name := str(a.Fields["name"])
			if name != "" {
				projects[name] = append(projects[name], a)
			}
		}
		// BLS references the project by name. Fetch unassigned stores as well.
		for _, x := range r.rows("bstore") {
			group := str(x["project"])
			n := item("log.topic", "BLS", group).read("bstore", x, "native_id=logStoreName", "name=logStoreName", "log_project=project", "retention_days=retention", "hot_enabled=enableHotRetention", "hot_days=hotRetention", "shard_count=shardCount", "created_at=creationDateTime", "updated_at=lastModifiedTime")
			if group != "" {
				candidates := projects[group]
				if len(candidates) == 1 {
					n.link("所属日志项目", "log.project", "", candidates[0].ID())
				} else {
					n.Links = append(n.Links, Link{Relation: "所属日志项目", Target: key("log.project", "", group), Reason: "日志项目名称缺失或不唯一"})
				}
			}
			r.add(n)
		}
		return
	}
	for _, x := range r.rows("vtls") {
		r.add(item("log.project", "TLS", "").read("vtls", x, "native_id=ProjectId", "name=ProjectName", "created_at=CreateTime", "topic_count=TopicCount", "project=IamProjectName"))
	}
	for _, x := range r.rows("vtopic") {
		r.checkRegion(x["Region"])
		n := item("log.topic", "TLS", "").read("vtopic", x, "native_id=TopicId", "name=TopicName", "log_project_ref=ProjectId", "log_project=ProjectName", "retention_days=Ttl", "hot_days=HotTtl", "hot_enabled=EnableHotTtl", "cold_days=ColdTtl", "shard_count=ShardCount", "auto_split=AutoSplit", "created_at=CreateTime", "region=Region")
		n.link("所属日志项目", "log.project", "", n.Fields["log_project_ref"])
		r.add(n)
	}
}

func (r *reader) functions() {
	for _, x := range r.rows("bcfc") {
		name, ok := x["FunctionName"].(string)
		check(ok && name != "")
		d := r.detail("bcfcinfo", "functionName", name, "FunctionName")
		if x["FunctionBrn"] != nil && d["FunctionBrn"] != nil {
			check(x["FunctionBrn"] == d["FunctionBrn"])
		}
		// Never read Environment, Code, credentials or invocation payloads into the CMDB.
		a := item("compute.function", "CFC", "").read("bcfc", x, "native_id=FunctionName", "name=FunctionName", "brn=FunctionBrn")
		a.read("bcfcinfo", d, "brn=FunctionBrn", "runtime=Runtime", "handler=Handler", "timeout_seconds=Timeout", "memory_mb=MemorySize", "code_bytes=CodeSize", "version=Version", "updated_at=LastModified", "concurrency=PodConcurrentQuota", "vpc_ref=VpcConfig.VpcId", "subnet_ref=VpcConfig.SubnetIds", "groups=VpcConfig.SecurityGroupIds", "fs_ref=CFSConfig.FsId", "log_store=BlsLogSet", "log_type=LogType")
		a.link("挂载文件系统", "storage.fs", "CFS", a.Fields["fs_ref"])
		r.add(a)
	}
}

func (r *reader) resolveFunctionLogs() {
	stores := map[string][]*Asset{}
	for _, n := range r.ofKind("log.topic") {
		stores[n.ID()] = append(stores[n.ID()], n)
	}
	for _, a := range r.ofKind("compute.function") {
		name := str(a.Fields["log_store"])
		if name == "" {
			continue
		}
		matches := stores[name]
		if len(matches) == 1 {
			a.link("配置日志集", "log.topic", matches[0].Parent, name)
		} else {
			a.Links = append(a.Links, Link{Relation: "配置日志集", Target: key("log.topic", "", name), Reason: "日志集名称缺失或不唯一"})
		}
	}
}

// Retain host[:port] only. Never store a broker URI containing user info or tokens.
var brokerAddress = regexp.MustCompile(`^[a-zA-Z0-9_.-]+(:[0-9]{1,5})?$|^\[[0-9A-Fa-f:]+\](:[0-9]{1,5})?$`)

func (r *reader) rabbit() {
	for _, x := range r.rows("vrabbit") {
		d := r.detail("vrabbitinfo", "InstanceId", x["InstanceId"], "BasicInstanceInfo.InstanceId")
		info := obj(d["BasicInstanceInfo"])
		r.checkRegion(info["RegionId"])
		fields := []string{"native_id=InstanceId", "name=InstanceName", "state=InstanceStatus", "project=ProjectName", "vpc_ref=VpcId", "subnet_ref=SubnetId", "eip_ref=EipId", "zone=ZoneId", "sku=ComputeSpec", "engine_version=Version", "storage_space=StorageSpace", "storage_used=UsedStorageSpace", "architecture=ArchType", "encrypted=IsEncrypted", "created_at=CreateTime", "billing=ChargeDetail.ChargeType", "expires_at=ChargeDetail.ChargeExpireTime"}
		a := item("mq.rabbit", "RabbitMQ", "").read("vrabbit", x, fields...)
		readPart(a, "vrabbitinfo", info, "Result.BasicInstanceInfo.", fields...)
		a.read("vrabbitinfo", d, "endpoint_types=Endpoints[].EndpointType", "endpoint_networks=Endpoints[].NetworkType", "internal_endpoints=Endpoints[].InternalEndpoint", "public_endpoints=Endpoints[].PublicEndpoint")
		for _, k := range []string{"internal_endpoints", "public_endpoints"} {
			for _, v := range many(a.Fields[k]) {
				if v != nil && !brokerAddress.MatchString(str(v)) {
					delete(a.Fields, k)
					delete(a.Sources, k)
					break
				}
			}
		}
		a.link("绑定公网 IP", "net.eip", "", a.Fields["eip_ref"])
		r.add(a)
	}
}
