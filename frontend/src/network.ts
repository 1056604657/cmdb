import type { Asset, Route, Step } from "./api";

export const networkTitles = [
  "网络归属",
  "网关防护",
  "网关防护候选",
  "公网绑定",
  "负载转发",
  "负载转发候选",
  "周边网络",
  "安全策略",
  "子网策略",
  "路由配置",
  "路由候选",
  "SNAT 候选",
  "DNAT 候选",
];

export interface Placement {
  node: Step;
  children: Placement[];
  links: Set<string>;
  primary?: boolean;
}
export interface Related {
  node: Step;
  labels: Set<string>;
  candidate: boolean;
}
export function networkModel(paths: Route[], focus?: Asset) {
  const nodes = new Map<string, Placement>();
  const parents = new Map<string, Set<string>>();
  const guards = new Map<string, Related>();
  const protection = new Map<string, Related>();
  const routing = new Map<string, Related>();
  const unplaced: Placement[] = [];
  const remember = (node: Step) => {
    if (!nodes.has(node.id))
      nodes.set(node.id, { node, children: [], links: new Set() });
    return nodes.get(node.id)!;
  };
  // Containment is explicit. A NIC's subnet never becomes its host's subnet by inference.
  for (const { title, steps } of paths) {
    if (title !== "网络归属") continue;
    for (const [i, node] of steps.entries()) {
      const item = remember(node);
      const next = steps[i + 1];
      if (next?.kind === "net.eni") item.links.add("挂载 " + next.name);
      if (next?.kind !== "net.subnet" && next?.kind !== "net.vpc") continue;
      if (!parents.has(node.id)) parents.set(node.id, new Set());
      parents.get(node.id)!.add(next.id);
    }
  }
  if (focus?.kind === "compute.instance" && !focus.missing && !focus.paused) {
    const fresh = (key: string) =>
      focus.field_meta?.[key]?.retained ? "" : String(focus.fields[key] ?? "");
    const ip = fresh("private_ip");
    const host = remember({ id: focus.id, kind: focus.kind, name: focus.name });
    const primaryId =
      focus.product === "BCC" ? fresh("eni_refs") : fresh("primary_eni");
    const primary =
      primaryId &&
      [...nodes.values()].find(
        ({ node }) =>
          node.kind === "net.eni" &&
          focus.profiles?.[node.id]?.native_id === primaryId,
      );
    if (primary) {
      primary.primary = true;
    } else if (ip && !ip.includes(",")) {
      host.node = { ...host.node, note: "主网卡 · " + ip };
    } else if (primaryId || fresh("primary_mac")) {
      host.links.add("主网卡 · " + (fresh("primary_mac") || primaryId));
    }
    for (const k of ["public_ip", "nic_public_ips"]) {
      const value = fresh(k).split(",").filter(Boolean).join("、");
      if (
        value &&
        !paths.some(
          (r) =>
            r.title === "公网绑定" &&
            r.steps.some((n) => n.id === focus.id) &&
            r.steps.some(
              (n) =>
                n.kind === "net.eip" &&
                focus.profiles?.[n.id]?.fields.address === value,
            ),
        )
      )
        host.links.add("实例报告的公网地址 · " + value);
    }
    if (!parents.has(focus.id) && fresh("subnet_ref"))
      host.links.add("实例子网 ID · " + fresh("subnet_ref"));
    if (!parents.has(focus.id) && fresh("vpc_ref"))
      host.links.add("实例 VPC ID · " + fresh("vpc_ref"));
  }
  const roots: Placement[] = [];
  for (const item of nodes.values()) {
    const ids = Array.from(parents.get(item.node.id) || []);
    if (ids.length === 1) nodes.get(ids[0])!.children.push(item);
    else if (item.node.kind === "net.vpc") roots.push(item);
    else {
      item.links.add(
        ids.length
          ? "关联多个范围 · " +
              ids.map((id) => nodes.get(id)!.node.name).join("、")
          : "上级归属未确认",
      );
      unplaced.push(item);
    }
  }
  for (const { title, steps } of paths) {
    if (!networkTitles.includes(title) || title === "周边网络") continue;
    const candidate = title.endsWith("候选");
    function add(group: Map<string, Related>, node: Step, label: string) {
      if (nodes.has(node.id)) return;
      if (!group.has(node.id))
        group.set(node.id, { node, labels: new Set(), candidate });
      const entry = group.get(node.id)!;
      if (!candidate) entry.labels.delete("候选 · " + label);
      if (!candidate || !entry.labels.has(label))
        entry.labels.add((candidate ? "候选 · " : "") + label);
      if (!candidate) entry.candidate = false;
    }
    const nic =
      steps.find((s) => s.kind === "net.eni") ??
      steps.find((s) => s.kind === "compute.instance");
    const gateway = steps.find((s) => s.kind === "net.nat");
    const table = steps.find((s) => s.kind === "net.route_table");

    if (title.startsWith("网关防护") && gateway) {
      for (const n of steps)
        if (n.kind === "policy.firewall" || n.kind === "policy.boundary")
          add(guards, n, "防护对象 · " + gateway.name);
      continue;
    }
    for (const [i, node] of steps.entries()) {
      const prev = steps[i - 1],
        next = steps[i + 1];
      switch (node.kind) {
        case "policy.enterprise":
        case "policy.group":
        case "policy.acl":
          if (prev) add(protection, node, "绑定 " + prev.name);
          break;
        case "policy.acl_rule":
        case "policy.rule":
          if (prev) add(protection, node, "适用 " + prev.name);
          break;
        case "net.route_table":
          if (prev) add(routing, node, prev.name + " · " + node.via);
          break;
        case "net.route":
          if (table)
            add(routing, node, table.name + (next ? " → " + next.name : ""));
          break;
        case "net.snat":
        case "net.dnat":
          if (nic && gateway)
            add(
              routing,
              node,
              node.kind === "net.snat"
                ? nic.name + " → " + gateway.name
                : gateway.name + " → " + nic.name,
            );
          break;
        case "net.vpn":
        case "net.nat":
          add(
            routing,
            node,
            title.replace(/候选$/, "").trim() + (nic ? " · " + nic.name : ""),
          );
          break;
      }
    }
  }
  return {
    roots,
    unplaced,
    guards: [...guards.values()],
    protection: [...protection.values()],
    routing: [...routing.values()].sort(
      (a, b) =>
        Number(b.node.kind === "net.nat") - Number(a.node.kind === "net.nat"),
    ),
  };
}
