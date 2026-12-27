"""Bounded, same-release read model for detail pages. These are config paths only."""

from collections import defaultdict


def label(r):
    f = r.fields
    if r.kind == "policy.rule":
        port = f.get("port_expr") or (
            "–".join(
                str(v)
                for v in dict.fromkeys([f.get("start"), f.get("end")])
                if v is not None
            )
        )
        peer = (
            f.get("source_ip")
            or f.get("destination_ip")
            or f.get("cidr")
            or f.get("group_ref")
            or f.get("prefix_list")
        )
        return (
            " · ".join(
                str(x) for x in [f.get("protocol"), port, peer, f.get("action")] if x
            )
            or r.native_id
        )
    if r.kind == "lb.listener":
        return f"{f.get('protocol', '?')} / {f.get('port', '?')}"
    if r.kind in ("lb.member", "lb.ip_member"):
        ports = f.get("port")
        port = ports[0] if isinstance(ports, list) and ports else ports
        return f"{f.get('address') or f.get('target_ref') or r.native_id} · {port or '未指定端口'}"
    return r.name


def build(edges, resources):
    out = defaultdict(list)
    incoming = defaultdict(list)
    for edge in edges:
        out[edge.src_id, edge.relation].append(edge.dst)
        incoming[edge.dst_id, edge.relation].append(edge.src)

    def paths(r):
        if r.kind == "compute.instance":
            for node in incoming[r.pk, "运行于"]:
                clusters = out[node.pk, "所属集群"]
                pools = out[node.pk, "所属节点池"]
                yield "容器归属", [*clusters, *pools, node]
            for x in incoming[r.pk, "挂载主机"]:
                if x.kind == "storage.disk":
                    yield "挂载云盘", [x]
                if x.kind == "net.eni":
                    yield (
                        "网卡归属",
                        [*out[x.pk, "所属网络"], *out[x.pk, "所属子网"], x],
                    )
                    for group in out[x.pk, "绑定安全组"]:
                        yield "安全组", [x, group]
            for target in [r, *incoming[r.pk, "挂载主机"]]:
                for rel in ("后端主机", "后端网卡"):
                    for member in incoming[target.pk, rel]:
                        for group in out[member.pk, "所属服务器组"]:
                            yield (
                                "后端成员",
                                [*out[group.pk, "所属负载均衡"], group, member],
                            )
        if r.kind == "policy.group":
            for rule in incoming[r.pk, "所属安全组"]:
                direction = {"ingress": "入站", "egress": "出站"}.get(
                    str(rule.fields.get("direction")).lower(), "方向待核实"
                )
                yield direction, [rule]
        if r.kind == "lb.instance":
            for listener in incoming[r.pk, "所属负载均衡"]:
                if listener.kind != "lb.listener":
                    continue
                yield "监听", [listener]
                for group in out[listener.pk, "默认服务器组"]:
                    yield "默认目标", [listener, group]
                for rule in incoming[listener.pk, "所属监听"]:
                    for group in out[rule.pk, "转发至"]:
                        yield "转发规则", [listener, rule, group]
        if r.kind in ("lb.group", "lb.ip_group"):
            for rel in ("所属服务器组", "所属 IP 组"):
                for member in incoming[r.pk, rel]:
                    yield (
                        "后端目标",
                        [
                            member,
                            *out[member.pk, "后端主机"],
                            *out[member.pk, "后端网卡"],
                        ],
                    )

    for r in resources:
        r.summary = []
        for title, chain in paths(r):
            if len(r.summary) == 60:
                r.summary.append({"more": True})
                break
            r.summary.append(
                {
                    "title": title,
                    "items": [
                        {"id": str(x.pk), "product": x.product, "name": label(x)}
                        for x in chain
                    ],
                }
            )
