"""Synthetic vendor-shaped responses. Reserved public IP ranges and example domains."""

from .catalog import SOURCES, require, root

ACCOUNTS = [
    ("baidu", "demo-bce", "bj", "业务中台"),
    ("volcengine", "demo-volc", "cn-beijing", "数据平台"),
]


def machines(b):
    data = []
    for i, label in enumerate(
        [
            "api-gateway",
            "order-service",
            "worker-node",
            "analytics",
            "job-runner",
            "cache-node",
        ],
        1,
    ):
        uid = f"i-demo-{i:02}"
        title = f"{'bj' if b else 'cn'}-{label}-0{i}"
        state = "Stopped" if i == 5 else "Running"
        cpu = [8, 4, 8, 16, 4, 2][i - 1]
        ip = f"10.20.1.{10 + i}"
        if b:
            data.append(
                dict(
                    id=uid,
                    name=title,
                    status=state,
                    zoneName="cn-bj-a",
                    spec="bcc.g5.c" + str(cpu) + "m" + str(cpu * 4),
                    vpcId="vpc-core",
                    subnetId="subnet-app",
                    hostname=title,
                    internalIp=ip,
                    osName="Ubuntu 22.04 LTS",
                    cpuCount=cpu,
                    memoryCapacityInGB=cpu * 4,
                    osArch="x86_64",
                    paymentTiming="Prepaid",
                    deletionProtection=False,
                    createTime="2026-03-01T08:00:00Z",
                    expireTime="2027-03-01T08:00:00Z",
                    nicInfo={"eniId": "eni-" + str(i)},
                    volumes=[{"volumeId": "disk-" + str(i)}],
                )
            )
        else:
            data.append(
                dict(
                    InstanceId=uid,
                    InstanceName=title,
                    Status=state.upper(),
                    ZoneId="cn-beijing-a",
                    InstanceTypeId="ecs.g3i." + str(cpu // 2) + "xlarge",
                    VpcId="vpc-core",
                    Hostname=title,
                    OsName="Debian 12",
                    Cpus=cpu,
                    MemorySize=cpu * 4096,
                    InstanceChargeType="PostPaid",
                    DeletionProtection=False,
                    ProjectName="数据平台",
                    CreatedAt="2026-05-01T08:00:00Z",
                    NetworkInterfaces=[
                        dict(
                            NetworkInterfaceId="eni-" + str(i),
                            SubnetId="subnet-app",
                            PrimaryIpAddress=ip,
                        )
                    ],
                    Volumes=[{"VolumeId": "disk-" + str(i)}],
                )
            )
    return data


def examples(b):
    hosts = machines(b)
    ids = [x["id" if b else "InstanceId"] for x in hosts]
    if b:
        return {
            "blist": [{"id": h["id"], "expireTime": h["expireTime"]} for h in hosts],
            "bdetail": {
                h["id"]: {k: v for k, v in h.items() if k != "expireTime"}
                for h in hosts
            },
            "bdisk": [{"id": f"disk-{i}"} for i in range(1, 8)],
            "bvolume": {
                f"disk-{i}": dict(
                    id=f"disk-{i}",
                    name=f"cds-data-0{i}",
                    diskSizeInGB=100,
                    storageType="cloud_hp1",
                    status="Available" if i == 7 else "InUse",
                    attachments=[] if i == 7 else [{"instanceId": ids[i - 1]}],
                )
                for i in range(1, 8)
            },
            "bsnapshot": [
                dict(
                    id="snap-1",
                    volumeId="disk-1",
                    name="daily-backup",
                    status="Available",
                )
            ],
            "bvpcs": [
                dict(
                    vpcId="vpc-core",
                    name="core-network",
                    cidr="10.20.0.0/16",
                    isDefault=False,
                )
            ],
            "bsubnet": [
                dict(
                    subnetId="subnet-app",
                    vpcId="vpc-core",
                    name="app-zone-a",
                    cidr="10.20.1.0/24",
                    zoneName="cn-bj-a",
                    availableIp=230,
                )
            ],
            "benil": [{"eniId": f"eni-{i}"} for i in range(1, 7)],
            "benid": {
                f"eni-{i}": dict(
                    eniId=f"eni-{i}",
                    instanceId=uid,
                    subnetId="subnet-app",
                    vpcId="vpc-core",
                    securityGroupIds=["sg-web"],
                    privateIpSet=[
                        dict(privateIpAddress=f"10.20.1.{10 + i}", primary=True)
                    ],
                )
                for i, uid in enumerate(ids, 1)
            },
            "beip": [
                dict(
                    eipId="eip-1",
                    eip="192.0.2.20",
                    instanceType="BLB",
                    instanceId="lb-web",
                )
            ],
            "bnat": [
                dict(
                    id="nat-1", name="egress", vpcId="vpc-core", bindEips=["192.0.2.40"]
                )
            ],
            "bsnat": [
                dict(
                    ruleId="snat-1",
                    sourceCIDR="10.20.1.0/24",
                    publicIpsAddress=["192.0.2.40"],
                )
            ],
            "bdnat": [
                dict(
                    ruleId="dnat-1",
                    publicIpAddress="192.0.2.40",
                    privateIpAddress="10.20.1.11",
                    publicPort=443,
                    privatePort=8443,
                    protocol="TCP",
                )
            ],
            "bsg": [{"id": "sg-web"}],
            "bsgd": {
                "sg-web": dict(
                    id="sg-web",
                    name="web-access",
                    vpcId="vpc-core",
                    rules=[
                        dict(
                            securityGroupRuleId="rule-in",
                            direction="ingress",
                            protocol="tcp",
                            portRange="443",
                            sourceIp="10.20.0.0/16",
                        ),
                        dict(
                            securityGroupRuleId="rule-out",
                            direction="egress",
                            protocol="tcp",
                            portRange="80,443",
                            destIp="0.0.0.0/0",
                        ),
                    ],
                )
            },
            "bccecluster": [
                dict(
                    spec=dict(
                        clusterID="cluster-1",
                        clusterName="prod-web",
                        k8sVersion="1.30",
                        vpcID="vpc-core",
                    ),
                    status=dict(clusterPhase="Running"),
                )
            ],
            "bccepool": [
                {
                    "spec": dict(
                        cceInstanceGroupID="pool-1",
                        clusterID="cluster-1",
                        instanceGroupName="web-workers",
                        replicas=3,
                    )
                }
            ],
            "bccenodes": [
                dict(
                    spec=dict(
                        cceInstanceID=f"node-{i}",
                        clusterID="cluster-1",
                        instanceGroupID="pool-1",
                        machineType="BCC",
                        instanceName="web-node-" + str(i),
                        clusterRole="worker",
                    ),
                    status=dict(machine={"instanceID": uid}, instancePhase="Running"),
                )
                for i, uid in enumerate(ids[:3], 1)
            ],
            "bblb": [
                dict(
                    blbId="lb-web",
                    name="gateway-public",
                    vpcId="vpc-core",
                    address="192.0.2.20",
                    status="Available",
                )
            ],
            "balllis": [dict(listenerPort=443, listenerType="HTTPS")],
            "bpolicy": [
                dict(
                    id="policy-1",
                    groupType="Server",
                    appServerGroupId="group-1",
                    priority=5,
                    ruleList=[{"key": "host", "value": "api.example.com"}],
                ),
                dict(
                    id="policy-2", groupType="Ip", appIpGroupId="ip-group", priority=10
                ),
            ],
            "bgroup": [dict(id="group-1", name="web-servers")],
            "bmembers": [
                dict(
                    instanceId=ids[0],
                    privateIp="10.20.1.11",
                    weight=100,
                    portList=[{"backendPort": 8443}, {"backendPort": 9443}],
                )
            ],
            "bipg": [dict(id="ip-group", name="external-endpoints")],
            "bip": [dict(memberId="member-01", ip="192.0.2.101", port=8443, weight=0)],
        }
    return {
        "vlist": hosts,
        "vdisk": [
            dict(
                VolumeId=f"disk-{i}",
                VolumeName=f"ebs-data-0{i}",
                Size="100",
                VolumeType="ESSD",
                Status="Available" if i == 7 else "InUse",
                InstanceId=uid,
            )
            for i, uid in enumerate(ids + [""], 1)
        ],
        "vsnapshot": [
            dict(
                SnapshotId="snap-1",
                VolumeId="disk-1",
                SnapshotName="daily-snapshot",
                Status="available",
            )
        ],
        "vvpcs": [
            dict(
                VpcId="vpc-core",
                VpcName="data-network",
                CidrBlock="10.20.0.0/16",
                IsDefault=False,
            )
        ],
        "vsubnet": [
            dict(
                SubnetId="subnet-app",
                VpcId="vpc-core",
                SubnetName="compute-zone",
                CidrBlock="10.20.1.0/24",
                ZoneId="cn-beijing-a",
                AvailableIpAddressCount=204,
            )
        ],
        "venil": [
            dict(
                NetworkInterfaceId=f"eni-{i}",
                Attachment={"InstanceId": uid},
                SubnetId="subnet-app",
                VpcId="vpc-core",
                SecurityGroupIds=["sg-web"],
                PrivateIpSets={
                    "PrivateIpSet": [
                        dict(PrivateIpAddress=f"10.20.1.{10 + i}", Primary=True)
                    ]
                },
            )
            for i, uid in enumerate(ids, 1)
        ],
        "veip": [
            dict(
                AllocationId="eip-1",
                EipAddress="198.51.100.20",
                InstanceType="Clb",
                InstanceId="lb-web",
            )
        ],
        "vnat": [
            dict(
                NatGatewayId="nat-1",
                NatGatewayName="data-egress",
                VpcId="vpc-core",
                EipAddresses=[{"EipAddress": "198.51.100.40"}],
            )
        ],
        "vsnat": [
            dict(
                SnatEntryId="snat-1",
                SourceCidr="10.20.1.0/24",
                EipAddress="198.51.100.40",
            )
        ],
        "vdnat": [
            dict(
                DnatEntryId="dnat-1",
                ExternalIp="198.51.100.40",
                InternalIp="10.20.1.11",
                ExternalPort="443",
                InternalPort="8443",
                Protocol="tcp",
            )
        ],
        "vsgl": [{"SecurityGroupId": "sg-web"}],
        "vsg": {
            "sg-web": dict(
                SecurityGroupId="sg-web",
                SecurityGroupName="data-access",
                VpcId="vpc-core",
                Permissions=[
                    dict(
                        SecurityGroupRuleId="rule-in",
                        Direction="ingress",
                        Protocol="tcp",
                        PortStart=443,
                        PortEnd=443,
                        Policy="accept",
                        Priority=10,
                        CidrIp="10.20.0.0/16",
                    ),
                    dict(
                        SecurityGroupRuleId="rule-out",
                        Direction="egress",
                        Protocol="tcp",
                        PortStart=80,
                        PortEnd=80,
                        Policy="drop",
                        Priority=90,
                        CidrIp="0.0.0.0/0",
                    ),
                ],
            )
        },
        "vcluster": [
            dict(
                Id="cluster-1",
                Name="data-engine",
                KubernetesVersion="1.31",
                ClusterConfig={"VpcId": "vpc-core"},
                Status={"Phase": "Running"},
            )
        ],
        "vpool": [
            dict(
                Id="pool-1",
                ClusterId="cluster-1",
                Name="compute-pool",
                AutoScaling={"DesiredReplicas": 3},
            )
        ],
        "vnode": [
            dict(
                Id=f"node-{i}",
                ClusterId="cluster-1",
                Name=f"engine-{i}",
                NodePoolId="pool-1",
                InstanceId=uid,
                IsVirtual=i == 4,
                Roles=["worker"],
                Status={"Phase": "Running"},
            )
            for i, uid in enumerate(ids[:4], 1)
        ],
        "vclb": [
            dict(
                LoadBalancerId="lb-web",
                LoadBalancerName="data-public",
                EipAddress="198.51.100.20",
                VpcId="vpc-core",
                Status="Active",
            )
        ],
        "vclis": [
            dict(
                ListenerId="listener-1",
                LoadBalancerId="lb-web",
                Port=443,
                Protocol="HTTPS",
                ServerGroupId="group-1",
            )
        ],
        "vcrules": [
            dict(
                RuleId="r-1",
                ActionType="Forward",
                Domain="data.example.com",
                ServerGroupId="group-1",
            ),
            dict(
                RuleId="r-2",
                ActionType="Redirect",
                Domain="example.com",
                ServerGroupId="group-1",
            ),
        ],
        "vcgroups": [dict(ServerGroupId="group-1", ServerGroupName="data-servers")],
        "vcsgp": {
            "group-1": dict(
                ServerGroupId="group-1",
                LoadBalancerId="lb-web",
                Servers=[
                    dict(
                        Type="ecs",
                        ServerId="backend-1",
                        InstanceId=ids[0],
                        Port=8443,
                        Weight=100,
                    ),
                    dict(
                        Type="eni",
                        ServerId="backend-2",
                        InstanceId="eni-2",
                        Port=8443,
                        Weight=50,
                    ),
                ],
            )
        },
    }


class Replay:
    def __init__(self, provider):
        self.data = examples(provider == "baidu")

    def __call__(self, source, args):
        mode = SOURCES[source]["paging"]
        data = self.data[source]
        if isinstance(data, dict):
            data = data[next(iter(args.values()))]
        if mode == "single" and not root(source):
            return data
        result = {}
        dst = result
        keys = root(source).split(".")
        for name in keys[:-1]:
            dst = dst.setdefault(name, {})
        dst[keys[-1]] = data
        if mode == "marker/maxKeys":
            dst["truncated" if source == "bdisk" else "isTruncated"] = False
        if mode == "PageNumber/PageSize":
            dst.update(PageNumber=1, PageSize=50, TotalCount=len(data))
        if mode == "pageNo/pageSize":
            dst.update(pageNo=1, pageSize=50, totalCount=len(data))
        require(mode == "single" or isinstance(data, list))
        return result
