package collector

// Member identity is scoped to a group. A member is an observation of a VM,
// not another VM. Never resolve membership using an address or display name.
func (r *reader) scaling() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bas") {
			d := r.detail("basinfo", "groupId", x["groupId"], "groupId")
			g := item("compute.scaling", "Baidu AS", "").read("bas", x, "native_id=groupId", "vpc_ref=vpcId", "state=status", "name=groupName", "created_at=createTime", "lb_refs=blbId")
			check(d["vpcInfo"] == nil || field(d, "vpcInfo.vpcId") == nil || x["vpcId"] == nil || field(d, "vpcInfo.vpcId") == x["vpcId"])
			g.read("basinfo", d, "name=groupName", "vpc_ref=vpcInfo.vpcId", "subnet_ref=zoneInfo[].subnetId", "zones=zoneInfo[].zone", "lb_refs=blbId", "node_count=nodeNum", "state=status", "min_nodes=config.minNodeNum", "max_nodes=config.maxNodeNum", "desired_nodes=config.expectNum", "cooldown_seconds=config.cooldownInSec", "scale_out=expansionStrategy", "scale_in=shrinkageStrategy")
			r.add(g)
			for _, m := range r.rows("basnodes", M{"groupid": g.ID()}) {
				n := item("compute.scaling_member", g.Product, g.ID()).read("basnodes", m, "native_id=instanceId", "instance_ref=instanceId", "name=instanceName", "state=status", "private_ip=internalIp", "sku=instanceType", "scale_protected=isProtected", "type=nodeType", "created_at=createTime")
				r.scalingMember(g, n)
			}
		}
		return
	}
	for _, x := range r.rows("vas") {
		g := r.add(item("compute.scaling", "Volcengine AS", "").read("vas", x, "native_id=ScalingGroupId", "name=ScalingGroupName", "state=LifecycleState", "vpc_ref=VpcId", "subnet_ref=SubnetIds", "project=ProjectName", "created_at=CreatedAt", "node_count=TotalInstanceCount", "min_nodes=MinInstanceNumber", "max_nodes=MaxInstanceNumber", "desired_nodes=DesireInstanceNumber", "cooldown_seconds=DefaultCooldown", "scale_mode=ScalingMode", "lb_refs=ServerGroupAttributes[].LoadBalancerId", "server_groups=ServerGroupAttributes[].ServerGroupId", "health_check=HealthCheckType", "template_ref=LaunchTemplateId", "scale_config=ActiveScalingConfigurationId", "database_refs=DBInstanceIds"))
		for _, m := range r.rows("vasnodes", M{"ScalingGroupId": g.ID()}) {
			check(m["ScalingGroupId"] == g.ID())
			n := item("compute.scaling_member", g.Product, g.ID()).read("vasnodes", m, "native_id=InstanceId", "instance_ref=InstanceId", "zone=ZoneId", "state=Status", "scale_config=ScalingConfigurationId", "type=CreationType", "created_at=CreatedTime")
			r.scalingMember(g, n)
		}
	}
}
func (r *reader) scalingMember(g, n *Asset) {
	r.add(n)
	n.link("所属伸缩组", g.Kind, "", g.ID())
	n.link("伸缩主机", vm, "", n.ID())
}

// Only allowlisted metadata is retained. Provider connection strings can
// contain credentials, even in a read-only response.
func (r *reader) mongodb() {
	if r.provider == "baidu" {
		for _, x := range r.rows("bmongo") {
			d := r.detail("bmongoinfo", "instanceId", x["dbInstanceId"], "dbInstanceId")
			a := item("data.mongodb", "Baidu MongoDB", "").read("bmongo", x, "native_id=dbInstanceId", "name=dbInstanceName", "state=dbInstanceStatus", "engine_version=engineVersion", "vpc_ref=vpcId", "subnet_ref=subnets[].subnetId", "created_at=createTime")
			a.read("bmongoinfo", d, "name=dbInstanceName", "state=dbInstanceStatus", "engine_version=engineVersion", "storage_engine=storageEngine", "vpc_ref=vpcId", "subnet_ref=subnets[].subnetId", "zones=subnets[].zoneName", "type=dbInstanceType", "port=port", "created_at=createTime", "expires_at=expireTime", "billing=paymentTiming", "storage_type=dbInstanceStorageType", "storage_space=dbInstanceStorage", "readonly_nodes=readonlyNodeNum", "shard_count=shardCount", "router_count=mongosCount")
			r.add(a)
			r.mongoNodes(a, d, "members", "memberId", "", "")
			for _, part := range []string{"shardList", "mongosList"} {
				for _, v := range children(d, part) {
					group := obj(v)
					id, ok := group["nodeId"].(string)
					check(ok && id != "")
					r.mongoNodes(a, group, "members", "memberId", part+"[].", id)
				}
			}
		}
		return
	}
	for _, x := range r.rows("vmongo") {
		d := r.detail("vmongoinfo", "InstanceId", x["InstanceId"], "InstanceId")
		a := item("data.mongodb", "Volcengine MongoDB", "").read("vmongo", x, "native_id=InstanceId", "name=InstanceName", "state=InstanceStatus", "engine_version=DBEngineVersion", "project=ProjectName", "vpc_ref=VpcId", "subnet_ref=SubnetId", "zone=ZoneId")
		a.read("vmongoinfo", d, "name=InstanceName", "state=InstanceStatus", "engine_version=DBEngineVersion", "type=InstanceType", "created_at=CreateTime", "expires_at=ExpiredTime", "billing=ChargeType", "storage_type=StorageType", "readonly_nodes=ReadOnlyNodeNumber", "vpc_ref=VpcId", "subnet_ref=SubnetId", "zone=ZoneId", "project=ProjectName", "shard_ids=Shards[].ShardId")
		r.add(a)
		const root = "Result.DBInstance."
		r.mongoNodes(a, d, "Nodes", "NodeId", root, "")
		r.mongoNodes(a, d, "Mongos", "MongosNodeId", root, "")
		r.mongoNodes(a, d, "ConfigServers", "ConfigServerNodeId", root, "")
		for _, v := range children(d, "Shards") {
			group := obj(v)
			id, ok := group["ShardId"].(string)
			check(ok && id != "")
			r.mongoNodes(a, group, "Nodes", "NodeId", root+"Shards[].", id)
		}
	}
}
func (r *reader) mongoNodes(a *Asset, group M, list, idField, prefix, component string) {
	path := prefix + list + "[]."
	for _, v := range children(group, list) {
		row := obj(v)
		id, ok := row[idField].(string)
		check(ok)
		n := item("data.mongo_node", a.Product, key(list, a.ID(), component))
		op := "vmongoinfo"
		if r.provider == "baidu" {
			op = "bmongoinfo"
			readPart(n, op, row, path, "state=mongoStatus", "role=mongoType", "zone=zoneName", "private_ip=ip", "read_only=readonly")
			if component != "" {
				n.set(op, "component_ref", prefix+"nodeId", component)
			}
		} else {
			readPart(n, op, row, path, "state=NodeStatus", "role=NodeRole", "zone=ZoneId", "sku=NodeSpec", "storage_gb=TotalStorageGB", "memory_gb=TotalMemoryGB", "cpu_total=TotalvCPU")
			if component != "" {
				n.set(op, "component_ref", prefix+"ShardId", component)
			}
		}
		r.component(a, n, op, path+idField, id)
	}
}
