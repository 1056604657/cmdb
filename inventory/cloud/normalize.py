"""Only allowlisted leaf values survive a collection. References never join by IP."""

from dataclasses import dataclass, field

from .catalog import FIELDS, KEYS, require, root

VM = "compute.instance"
VPC = "net.vpc"
ENI = "net.eni"
SG = "policy.group"
LB = "lb.instance"
NODE = "k8s.node"
CLUSTER = "k8s.cluster"


def leaf(row, path):
    head, _, tail = path.partition(".")
    array = head.endswith("[]")
    require(isinstance(row, dict))
    value = row.get(head.removesuffix("[]"))
    if value is None:
        return None
    if array:
        require(isinstance(value, list))
        return [leaf(x, tail) if tail else x for x in value]
    return leaf(value, tail) if tail else value


def many(value):
    return value if isinstance(value, list) else [value]


def identity(value):
    require(
        isinstance(value, str)
        and value.strip()
        and len(value) <= 256
        and "\x00" not in value,
        "bad_identifier",
    )
    return value


def mapping():
    result = {}
    for field_spec in FIELDS:
        if field_spec["attribute"] in ("tag_keys", "tag_values"):
            continue
        for cloud in ("baidu", "volc"):
            key = field_spec[cloud + "_source"]
            if key:
                result.setdefault((field_spec["kind"], key), {})[
                    field_spec["attribute"]
                ] = field_spec[cloud + "_path"]
    return result


MAP = mapping()


@dataclass
class Item:
    kind: str
    product: str
    parent: str = ""
    fields: dict = field(default_factory=dict)
    sources: dict = field(default_factory=dict)
    refs: list = field(default_factory=list)

    @property
    def id(self):
        return identity(self.fields["native_id"])

    @property
    def key(self):
        return self.kind, self.parent, self.id

    def set(self, name, value, source, path):
        if value is None:
            return
        require(
            all(type(v) in (str, bool, int, float) or v is None for v in many(value)),
            "unexpected_structure",
        )
        if name in {"size", "vcpus", "memory"}:
            require(
                type(value) in (int, str)
                and str(value).isascii()
                and str(value).isdigit()
                and int(value) > 0,
                "invalid_capacity",
            )
            value = int(value)
        self.fields[name] = value
        self.sources[name] = {"api": source, "path": path}
        if name in ("size", "memory"):
            self.sources[name]["unit"] = (
                "GB"
                if source.startswith("b")
                else ("MiB" if name == "memory" else "GiB")
            )

    def read(self, source, row, prefix=None, **extra):
        if prefix is None:
            prefix = root(source) + ("[]" if "[]" in KEYS[source] else "")
        prefix = prefix + "." if prefix else ""
        paths = MAP.get((self.kind, source), {}) | {
            k: prefix + p for k, p in extra.items()
        }
        for name, path in paths.items():
            require(path.startswith(prefix), "mapping_context")
            self.set(name, leaf(row, path[len(prefix) :]), source, path)
        return self

    def link(self, rel, kind, target, source, parent=""):
        for value in many(target):
            if value not in (None, ""):
                self.refs.append((rel, (kind, parent, identity(value)), source))

    def ref(self, attr, rel, kind, parent=""):
        if attr in self.fields:
            self.link(rel, kind, self.fields[attr], self.sources[attr]["api"], parent)


class Inventory:
    def __init__(self, reader):
        self.api = reader
        self.b = reader.provider == "baidu"
        self.items = {}

    def add(self, item):
        for name, rel, kind in [
            ("vpc_ref", "所属网络", VPC),
            ("subnet_ref", "所属子网", "net.subnet"),
            ("cluster_ref", "所属集群", CLUSTER),
            ("groups", "绑定安全组", SG),
            ("source_snapshot", "源快照", "storage.snapshot"),
            ("volume_ref", "源云盘", "storage.disk"),
        ]:
            item.ref(name, rel, kind)
        require(item.key not in self.items, "duplicate_resource")
        self.items[item.key] = item
        return item

    def compute(self):
        for row in self.api.rows("blist" if self.b else "vlist"):
            if self.b:
                item = Item(VM, "BCC").read("blist", row)
                key = identity(row["id"])
                detail = self.api.detail("bdetail", key, instanceId=key)
                item.read(
                    "bdetail",
                    detail,
                    private_ip="internalIp",
                    subnet_ref="subnetId",
                    public_ip="publicIp",
                    os_version="osVersion",
                )
            else:
                item = Item(VM, "ECS").read(
                    "vlist",
                    row,
                    private_ip="NetworkInterfaces[].PrimaryIpAddress",
                    subnet_ref="NetworkInterfaces[].SubnetId",
                    public_ip="EipAddress.IpAddress",
                )
            self.add(item)
        for row in self.api.rows("bdisk" if self.b else "vdisk"):
            if self.b:
                key = identity(row["id"])
                item = Item("storage.disk", "CDS").read(
                    "bvolume", self.api.detail("bvolume", key, volumeId=key)
                )
            else:
                item = Item("storage.disk", "EBS").read("vdisk", row)
            item.ref("instance_ref", "挂载主机", VM)
            self.add(item)
        for row in self.api.rows("bsnapshot" if self.b else "vsnapshot"):
            self.add(
                Item("storage.snapshot", "CDS" if self.b else "EBS").read(
                    "bsnapshot" if self.b else "vsnapshot", row
                )
            )

    def containers(self):
        product = "CCE" if self.b else "VKE"
        src = "bccecluster" if self.b else "vcluster"
        for row in self.api.rows(src):
            cluster = self.add(Item(CLUSTER, product).read(src, row))
            args = (
                {"clusterID": cluster.id}
                if self.b
                else {"Filter": {"ClusterIds": [cluster.id]}}
            )
            for kind, source in [
                ("k8s.pool", "bccepool" if self.b else "vpool"),
                (NODE, "bccenodes" if self.b else "vnode"),
            ]:
                for child in self.api.rows(source, **args):
                    x = Item(kind, product, cluster.id).read(source, child)
                    require(
                        x.fields.get("cluster_ref") == cluster.id, "cluster_mismatch"
                    )
                    if kind == NODE:
                        x.ref("pool_ref", "所属节点池", "k8s.pool", cluster.id)
                        if self.b:
                            x.read(source, child, machine_type="spec.machineType")
                            machine = x.fields.get("machine_type") == "BCC"
                        else:
                            x.read(source, child, virtual="IsVirtual")
                            machine = x.fields.get("virtual") is False
                        if machine:
                            x.ref("instance_ref", "运行于", VM)
                    self.add(x)

    def network(self):
        api = self.api
        if self.b:
            for row in api.rows("bvpcs"):
                vpc = self.add(Item(VPC, "VPC").read("bvpcs", row))
                for sub in api.rows("bsubnet", vpcId=vpc.id):
                    require(sub.get("vpcId") == vpc.id, "vpc_mismatch")
                    self.add(Item("net.subnet", "VPC").read("bsubnet", sub))
                for nic in api.rows("benil", vpcId=vpc.id):
                    key = identity(nic["eniId"])
                    data = api.detail("benid", key, eniId=key)
                    require(data.get("vpcId") == vpc.id, "vpc_mismatch")
                    x = self.add(Item(ENI, "ENI").read("benid", data))
                    x.ref("instance_ref", "挂载主机", VM)
        else:
            for kind, source in [
                (VPC, "vvpcs"),
                ("net.subnet", "vsubnet"),
                (ENI, "venil"),
            ]:
                for row in api.rows(source):
                    x = Item(kind, "ENI" if kind == ENI else "VPC").read(source, row)
                    if kind == ENI:
                        x.read(source, row, name="NetworkInterfaceName", state="Status")
                        x.ref("instance_ref", "挂载主机", VM)
                    self.add(x)
        source = "beip" if self.b else "veip"
        for row in api.rows(source):
            x = self.add(Item("net.eip", "EIP").read(source, row))
            attached = str(x.fields.get("attached_type", "")).lower()
            kind = {
                "bcc": VM,
                "ecs": VM,
                "eni": ENI,
                "blb": LB,
                "clb": LB,
                "nat": "net.nat",
                "natgateway": "net.nat",
            }.get(attached)
            if kind:
                x.ref("attached_id", "绑定对象", kind)
        for row in api.rows("bnat" if self.b else "vnat"):
            gateway = Item("net.nat", "NAT")
            if self.b:
                gateway.read(
                    "bnat",
                    row,
                    native_id="id",
                    name="name",
                    state="status",
                    vpc_ref="vpcId",
                    pool="bindEips[]",
                )
            else:
                gateway.read(
                    "vnat",
                    row,
                    native_id="NatGatewayId",
                    name="NatGatewayName",
                    state="Status",
                    vpc_ref="VpcId",
                    subnet_ref="SubnetId",
                    pool="EipAddresses[].EipAddress",
                )
            self.add(gateway)
            for kind in ("snat", "dnat"):
                src = ("b" if self.b else "v") + kind
                args = {"natId": gateway.id} if self.b else {"NatGatewayId": gateway.id}
                for rule in api.rows(src, **args):
                    x = self.add(Item("net." + kind, "NAT", gateway.id).read(src, rule))
                    x.link("所属网关", gateway.kind, gateway.id, src)

    def policies(self):
        a = self.api
        for row in a.rows("bsg" if self.b else "vsgl"):
            if self.b:
                key = identity(row["id"])
                src, field = "bsgd", "rules"
                data = a.detail(src, key, securityGroupId=key)
                extra = {
                    "source_ip": "sourceIp",
                    "destination_ip": "destIp",
                    "family": "ethertype",
                }
            else:
                key = identity(row["SecurityGroupId"])
                src, field = "vsg", "Permissions"
                data = a.detail(src, key, SecurityGroupId=key)
                extra = {"cidr": "CidrIp", "prefix_list": "PrefixListId"}
            self.add(Item(SG, "SG").read(src, data))
            rules = data.get(field)
            require(isinstance(rules, list), "missing_rules")
            for rule in rules:
                prefix = "rules[]" if self.b else "Result.Permissions[]"
                x = self.add(
                    Item("policy.rule", "SG", key).read(src, rule, prefix, **extra)
                )
                x.link("所属安全组", SG, key, src)
                x.ref("group_ref", "引用安全组", SG)

    def collect(self):
        self.compute()
        self.network()
        self.policies()
        self.containers()
        if self.b:
            self.balancers_baidu()
        else:
            self.balancers_volc()
        return self.items

    def balancers_baidu(self):
        api = self.api
        for row in api.rows("bblb"):
            lb = self.add(Item(LB, "BLB").read("bblb", row, address="address"))
            for lis in api.rows("balllis", blbId=lb.id):
                listener = Item("lb.listener", "BLB", lb.id).read("balllis", lis)
                port, protocol = listener.fields["port"], listener.fields["protocol"]
                listener.set(
                    "native_id",
                    f"{protocol}-{port}",
                    "balllis",
                    "listenerList[].listenerType + listenerPort",
                )
                self.add(listener)
                listener.link("所属负载均衡", LB, lb.id, "balllis")
                if protocol.upper() not in ("HTTP", "HTTPS"):
                    continue
                for policy in api.rows(
                    "bpolicy", blbId=lb.id, port=port, type=protocol
                ):
                    rule = Item("lb.rule", "BLB", f"{lb.id}/{listener.id}").read(
                        "bpolicy",
                        policy,
                        target_type="groupType",
                        ip_group_ref="appIpGroupId",
                        backend_port="backendPort",
                        condition="ruleList[].key",
                        value="ruleList[].value",
                    )
                    rule.link("所属监听", "lb.listener", listener.id, "bpolicy", lb.id)
                    group = str(policy.get("groupType", "")).lower()
                    if group == "server":
                        rule.ref("group_ref", "转发至", "lb.group", lb.id)
                    elif group in ("ip", "ipgroup"):
                        rule.ref("ip_group_ref", "转发至", "lb.ip_group", lb.id)
                    self.add(rule)
            for row in api.rows("bgroup", blbId=lb.id):
                group = self.add(Item("lb.group", "BLB", lb.id).read("bgroup", row))
                group.link("所属负载均衡", LB, lb.id, "bgroup")
                for member in api.rows("bmembers", blbId=lb.id, sgId=group.id):
                    ports = member.get("portList")
                    require(isinstance(ports, list), "missing_ports")
                    for port in ports or [{}]:
                        x = Item("lb.member", "BLB", f"{lb.id}/{group.id}")
                        x.read("bmembers", member | {"portList": [port]})
                        x.set(
                            "native_id",
                            f"{identity(member['instanceId'])}-{port.get('portId') or port.get('backendPort', 'default')}",
                            "bmembers",
                            "backendServerList[].instanceId + portList[].portId",
                        )
                        x.link("所属服务器组", "lb.group", group.id, "bmembers", lb.id)
                        x.ref("target_ref", "后端主机", VM)
                        self.add(x)
            for row in api.rows("bipg", blbId=lb.id):
                group = self.add(
                    Item("lb.ip_group", "BLB", lb.id).read(
                        "bipg", row, native_id="id", name="name"
                    )
                )
                group.link("所属负载均衡", LB, lb.id, "bipg")
                for row in api.rows("bip", blbId=lb.id, ipGroupId=group.id):
                    x = self.add(
                        Item("lb.ip_member", "BLB", f"{lb.id}/{group.id}").read(
                            "bip", row
                        )
                    )
                    x.link("所属 IP 组", group.kind, group.id, "bip", lb.id)

    def balancers_volc(self):
        api = self.api
        for row in api.rows("vclb"):
            self.add(
                Item(LB, "CLB").read(
                    "vclb",
                    row,
                    address="EipAddress",
                    private_ip="EniAddress",
                    subnet_ref="SubnetId",
                )
            )
        for row in api.rows("vclis"):
            listener = self.add(
                Item("lb.listener", "CLB").read(
                    "vclis",
                    row,
                    name="ListenerName",
                    state="Status",
                    group_ref="ServerGroupId",
                    lb_ref="LoadBalancerId",
                )
            )
            listener.ref("lb_ref", "所属负载均衡", LB)
            listener.ref("group_ref", "默认服务器组", "lb.group")
            if row.get("Protocol", "").upper() not in ("HTTP", "HTTPS"):
                continue
            for route in api.rows("vcrules", ListenerId=listener.id):
                x = self.add(
                    Item("lb.rule", "CLB", listener.id).read(
                        "vcrules",
                        route,
                        action="ActionType",
                        domain="Domain",
                        url="Url",
                    )
                )
                x.link("所属监听", listener.kind, listener.id, "vcrules")
                if route.get("ActionType") == "Forward":
                    x.ref("group_ref", "转发至", "lb.group")
        for row in api.rows("vcgroups"):
            group = self.add(
                Item("lb.group", "CLB").read("vcgroups", row, target_type="Type")
            )
            data = api.detail("vcsgp", group.id, ServerGroupId=group.id)
            group.link("所属负载均衡", LB, data.get("LoadBalancerId"), "vcsgp")
            members = data.get("Servers")
            require(isinstance(members, list), "missing_members")
            for member in members:
                x = self.add(
                    Item("lb.member", "CLB", group.id).read(
                        "vcsgp", member, "Result.Servers[]", target_type="Type"
                    )
                )
                x.link("所属服务器组", group.kind, group.id, "vcsgp")
                if member.get("Type") == "ecs":
                    x.ref("target_ref", "后端主机", VM)
                elif member.get("Type") == "eni":
                    x.ref("target_ref", "后端网卡", ENI)
