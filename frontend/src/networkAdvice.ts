import type { Asset, Edge, Profile, Route, Step } from "./api";

type Fields = Profile["fields"];
export type Explanation = {
  id: string;
  direction: "in" | "out" | "unknown";
  state: string;
  text: string;
  source: string;
  category: string;
  via?: Step;
  target?: Step;
  priority?: string;
  service?: string;
  securityGroup?: boolean;
};
const text = (v: unknown): string =>
  Array.isArray(v)
    ? v.map(text).filter(Boolean).join("、")
    : String(v ?? "").trim();
const asPort = (s: string) =>
  s.replace(/[,，]/g, "、").replace(/(\d)[:-](?=\d)/g, "$1–");
function address(v: unknown) {
  const s = text(v);
  if (s === "0.0.0.0/0") return "任意 IPv4 地址（含公网）";
  if (s === "::/0") return "任意 IPv6 地址（含公网）";
  if (s.endsWith("/32") && s.includes(".") && !s.includes(":"))
    return s.slice(0, -3);
  if (s.endsWith("/128") && s.includes(":")) return s.slice(0, -4);
  return s.includes("/") ? s + " 网段" : s;
}
function service(f: Fields) {
  const protocol = text(f.protocol).toUpperCase();
  if (
    ["ALL", "ANY", "-1"].includes(protocol) &&
    !text(f.port_expr) &&
    !text(f.start)
  )
    return "所有协议";
  if (protocol.startsWith("ICMP")) return protocol + "（网络诊断，不使用端口）";
  const start = text(f.start),
    end = text(f.end);
  const port =
    text(f.port_expr) ||
    (start && end ? (start === end ? start : start + "-" + end) : "");
  const name = ["ALL", "ANY", "-1"].includes(protocol)
    ? "所有协议"
    : protocol || "协议未提供";
  if (
    ["all", "*", "1-65535", "1:65535", "0-65535", "0:65535", "-1--1"].includes(
      port.toLowerCase(),
    )
  )
    return name + " 全部端口";
  if (name === "所有协议" && ["0", "-1", "0-0"].includes(port)) return name;
  if (!port || port === "0" || port === "-1" || port === "0-0")
    return name + "（目标端口未明确）";
  return name + " " + asPort(port) + " 端口";
}
const policyTypes = ["policy.rule", "policy.acl_rule", "policy.firewall_rule"];
const owners = [
  "policy.group",
  "policy.enterprise",
  "policy.acl",
  "policy.firewall",
];
const nats = ["net.dnat", "net.snat"];
export const adviceTitles = [
  "安全策略",
  "子网策略",
  "边界防护",
  "地址转换",
  "DNAT 候选",
  "SNAT 候选",
  "负载转发",
  "负载转发候选",
  "公网绑定",
  "路由配置",
  "路由候选",
];
export const networkKinds = [
  "compute.instance",
  "net.eni",
  "net.subnet",
  "net.nat",
  "net.route",
  "net.route_table",
  "net.eip",
  "lb.instance",
  "lb.listener",
  ...owners,
  ...policyTypes,
  ...nats,
];
export function currentFields(a: Asset, id: string): Fields {
  if (id !== a.id) return a.profiles?.[id]?.fields || {};
  return Object.fromEntries(
    Object.entries(a.fields).filter(([k]) => !a.field_meta?.[k]?.retained),
  );
}
export function policyDirection(value: unknown): Explanation["direction"] {
  const raw = text(value).toLowerCase();
  if (["in", "ingress", "inbound"].includes(raw)) return "in";
  if (["out", "egress", "outbound"].includes(raw)) return "out";
  return "unknown";
}
export function policyAdvice(f: Fields, kind: string, subject: string) {
  const direction = policyDirection(f.direction);
  const incoming = direction === "in";
  const action = text(f.action).toLowerCase();
  const state = ["accept", "allow", "permit"].includes(action)
    ? "允许"
    : ["deny", "reject", "drop", "block"].includes(action)
      ? "拒绝"
      : "动作未明确";
  const priority = text(f.priority);
  const dest = service(f);
  const rule = {
    direction,
    state: direction === "unknown" ? "方向未明确" : state,
    priority,
    service: dest,
    securityGroup: kind === "policy.rule",
  };
  if (direction === "unknown")
    return {
      ...rule,
      text: "规则未明确访问方向，无法判断谁访问谁。涉及 " + dest + "。",
    };
  const group = text(incoming ? f.group_ref : f.destination_group);
  const peer =
    [
      address(incoming ? f.source_ip : f.destination_ip) || address(f.cidr),
      group && "安全组 " + group + " 中的资源",
      f.prefix_list && "地址列表 " + text(f.prefix_list),
    ]
      .filter(Boolean)
      .join("、") || (incoming ? "未指明的来源" : "未指明的目标");
  const local =
    address(incoming ? f.destination_ip : f.source_ip) || address(f.local_ip);
  const scope =
    kind === "policy.acl_rule"
      ? "该子网内的资源"
      : kind === "policy.firewall_rule"
        ? "防火墙保护的资源"
        : subject;
  const endpoint = local ? scope + "（地址需匹配 " + local + "）" : scope;
  const from = incoming ? peer : endpoint,
    to = incoming ? endpoint : peer;
  const srcPort = text(f.source_port);
  const msg =
    from +
    (srcPort ? " 从 " + asPort(srcPort) + " 源端口" : "") +
    " 访问" +
    (to === subject || to === scope ? "" : " ") +
    to +
    "的 " +
    dest +
    "。";
  return {
    ...rule,
    text:
      (state === "动作未明确" ? "规则涉及 " : "本条规则" + state + " ") +
      msg +
      (state === "动作未明确" ? "云端未明确返回允许或拒绝。" : ""),
  };
}
function socket(ip: unknown, port: unknown) {
  const addr = text(ip) || "地址未提供",
    p = text(port);
  return (
    addr + (p && p !== "0" ? "的 " + asPort(p) + " 端口" : "（端口未明确）")
  );
}
export function natAdvice(f: Fields, inbound: boolean, host: boolean) {
  const protocol = text(f.protocol).toUpperCase();
  if (inbound)
    return (
      (protocol ? protocol + " 请求" : "请求") +
      "发往 " +
      socket(f.public_ip, f.public_port) +
      "时，网关将目标改为 " +
      socket(f.private_ip, f.private_port) +
      "。" +
      (host ? "目标地址与本机匹配，实际转发待核实。" : "")
    );
  return (
    "来自 " +
    (address(f.source) || "未指明来源") +
    " 的请求经过网关时，来源地址可改为 " +
    (text(f.pool) || "未提供的出口地址") +
    "。" +
    (host ? "本机地址匹配该范围，是否使用此出口取决于路由。" : "")
  );
}
const step = (p: Route, ...k: string[]) =>
  p.steps.find((n) => k.includes(n.kind));
// Route pages contain both the table's own configuration and paths through
// that configuration indexed for every machine in the subnet.
export function routeViews(kind: string, paths: Route[]): Route[] {
  if (!["net.route", "net.route_table", "net.subnet"].includes(kind))
    return paths;
  const unique = new Map<string, Route>();
  for (const path of paths) {
    const rule = step(path, "net.route");
    if (!rule) continue;
    const sub = step(path, "net.subnet");
    const key = [
      step(path, "net.route_table")?.id,
      rule.id,
      sub?.id,
      path.steps.at(-1)?.id,
    ].join("/");
    const old = unique.get(key);
    if (
      !old ||
      (old.title.endsWith("候选") && !path.title.endsWith("候选")) ||
      (path.title === old.title && path.steps.length < old.steps.length)
    )
      unique.set(key, path);
  }
  return [...unique.values()];
}
export function networkAdvice(a: Asset, edges: Edge[] = []): Explanation[] {
  if (
    a.paused ||
    a.missing ||
    a.graph_pending ||
    !networkKinds.includes(a.kind)
  )
    return [];
  const host = a.kind === "compute.instance",
    nic = a.kind === "net.eni";
  const rows = new Map<string, Explanation>();
  const fields = (s: Step) => currentFields(a, s.id);
  const subject = host
    ? "这台服务器"
    : nic
      ? "这张网卡"
      : a.kind === "policy.group" || a.kind === "policy.enterprise"
        ? "组内资源"
        : "受这条规则约束的资源";
  // BCC reports the primary NIC as one ID, ECS lists every interface.
  const own = host && a.fields ? currentFields(a, a.id) : {};
  const primary = text(a.product === "BCC" ? own.eni_refs : own.primary_eni);
  function add(n: Step, via?: Step, device?: Step) {
    const samePrimary =
      device && primary && a.profiles?.[device.id]?.native_id === primary;
    const f = fields(n),
      key = n.id + "/" + (samePrimary ? "" : device?.id || "");
    if (!Object.keys(f).length || rows.has(key)) return;
    if (policyTypes.includes(n.kind)) {
      const title =
        n.kind === "policy.acl_rule"
          ? "子网访问控制"
          : n.kind === "policy.firewall_rule"
            ? "防火墙"
            : via?.kind === "policy.enterprise"
              ? "企业安全组"
              : "安全组";
      rows.set(key, {
        id: n.id,
        category: title,
        source:
          title +
          (via && via.id !== a.id ? " · " + via.name : "") +
          (device ? " · " + device.name : ""),
        via,
        ...policyAdvice(f, n.kind, subject),
      });
    } else if (nats.includes(n.kind)) {
      const input = n.kind === "net.dnat";
      rows.set(key, {
        id: n.id,
        category: "NAT",
        source:
          (input ? "入口地址转换 DNAT" : "出口地址转换 SNAT") +
          (via ? " · " + via.name : ""),
        via,
        direction: input ? "in" : "out",
        state: host || nic ? "地址匹配" : "转换配置",
        text: natAdvice(f, input, host || nic),
      });
    }
  }
  if ([...policyTypes, ...nats].includes(a.kind)) add(a);
  for (const path of a.paths || []) {
    if (
      !adviceTitles.includes(path.title) ||
      !path.steps.some((s) => s.id === a.id)
    )
      continue;
    const rule = step(path, ...policyTypes, ...nats);
    if (rule) {
      if (
        host ||
        nic ||
        a.kind === "net.subnet" ||
        owners.includes(a.kind) ||
        a.kind === "net.nat"
      )
        add(
          rule,
          step(path, ...owners, "net.nat"),
          host ? step(path, "net.eni") : undefined,
        );
      continue;
    }
    if (
      !host &&
      !nic &&
      a.kind !== "lb.instance" &&
      a.kind !== "lb.listener" &&
      a.kind !== "net.eip"
    )
      continue;
    const candidate = path.title.endsWith("候选");
    if (path.title.startsWith("负载转发")) {
      const lb = step(path, "lb.instance"),
        listen = step(path, "lb.listener"),
        member = step(path, "lb.member", "lb.ip_member");
      if (!lb || !listen || !member) continue;
      const l = fields(listen),
        m = fields(member);
      const server = step(path, "compute.instance");
      // The backend may target a secondary NIC. The instance's primary IP
      // is not evidence of the address selected on that NIC.
      const adapter = step(path, "net.eni");
      const ipFields = adapter ? fields(adapter) : server ? fields(server) : {};
      const ip = ipFields.primary_ip || ipFields.private_ip;
      const addressOfServer =
        text(m.address) ||
        (Array.isArray(ip) && ip.length !== 1 ? "" : text(ip));
      const dest = host
        ? "这台服务器"
        : nic
          ? "这张网卡"
          : server
            ? server.name +
              (addressOfServer ? "（" + addressOfServer + "）" : "")
            : text(m.address) || member.name;
      const route = step(path, "lb.rule");
      const match = route ? fields(route) : {};
      const condition =
        [text(match.domain), text(match.url)].filter(Boolean).join("") ||
        text(match.conditions) ||
        [text(match.condition), text(match.value)].filter(Boolean).join(" ");
      const defaultRoute = path.steps.some((n) => n.via === "默认转发");
      const addr = step(path, "net.eip");
      const address = addr ? text(fields(addr).address) : "";
      const zero =
        text(m.weight) === "0" ||
        path.steps.some((n) => n.via?.endsWith("权重 0"));
      rows.set(path.steps.map((n) => n.id).join("/"), {
        id: listen.id,
        category: "负载均衡",
        direction: "in",
        state: zero ? "权重为零" : candidate ? "地址匹配" : "转发配置",
        source: "负载均衡 · " + lb.name,
        via: lb,
        target: server,
        text:
          (defaultRoute ? "未命中其他转发规则时，" : "") +
          "访问 " +
          socket(address || lb.name, l.port) +
          (text(l.protocol) ? "（" + text(l.protocol) + "）" : "") +
          (condition ? " 并匹配 " + condition : "") +
          " 的请求，" +
          (candidate ? "可能转到 " : "配置的转发目标为 ") +
          socket(dest, m.port || l.backend_port) +
          "。" +
          (zero ? "权重为零，不能据此认定正在接收请求。" : ""),
      });
    }
    if ((host || nic) && path.title === "公网绑定") {
      const ip = step(path, "net.eip");
      if (ip)
        rows.set(ip.id, {
          id: ip.id,
          category: "公网地址",
          direction: "in",
          source: "弹性公网 IP",
          state: "已绑定",
          text:
            "公网地址 " +
            (text(fields(ip).address) || ip.name) +
            " 关联到" +
            subject +
            "，绑定本身不会放行端口。",
        });
    }
  }
  const routes = (a.paths || []).filter(
    (path) =>
      path.title.startsWith("路由") && path.steps.some((n) => n.id === a.id),
  );
  for (const path of routeViews(a.kind, routes)) {
    if (
      !["net.route", "net.route_table", "net.subnet"].includes(a.kind) &&
      !(host && path.steps[0].id === a.id) &&
      !(
        nic &&
        (path.steps[0].id === a.id ||
          (path.steps[0].kind === "compute.instance" &&
            path.steps[1]?.id === a.id))
      )
    )
      continue;
    const route = step(path, "net.route");
    if (!route) continue;
    const f = fields(route),
      hop = path.steps.at(-1)!,
      table = step(path, "net.route_table");
    const dest = text(f.destination);
    const subnet = step(path, "net.subnet");
    const candidate = path.title.endsWith("候选");
    rows.set(path.steps.map((n) => n.id).join("/"), {
      id: route.id,
      category: "路由",
      via: table,
      target: hop.id !== route.id ? hop : undefined,
      direction: "out",
      state: candidate ? "路由待核实" : "路由配置",
      source: ["路由表", table?.name, (!host && !nic && subnet?.name) || ""]
        .filter(Boolean)
        .join(" · "),
      text:
        (text(f.source) ? "来自 " + address(f.source) + " 的请求" : "") +
        "访问 " +
        (dest === "0.0.0.0/0" || dest === "::/0"
          ? "没有更具体路由的 " + (dest === "::/0" ? "IPv6" : "IPv4") + " 地址"
          : address(dest) || "未指明的地址") +
        " 时，" +
        (candidate ? "可能" : "按这条路由") +
        "先发往 " +
        (hop.id === route.id
          ? text(f.hop_id) || "未知的下一站"
          : (hop.kind === "net.nat" ? "NAT 网关 " : "") + hop.name) +
        "。",
    });
  }
  // A reference to another security group is not a rule owned by it.
  for (const e of edges) {
    if (
      e.out ||
      ![
        "所属安全组",
        "所属企业安全组",
        "所属网络 ACL",
        "适用子网",
        "所属网关",
        "所属防火墙",
      ].includes(e.relation)
    )
      continue;
    add(e, a);
  }
  return [...rows.values()].sort(
    (a, b) => Number(!!b.securityGroup) - Number(!!a.securityGroup),
  );
}
