import { policyDirection, routeViews } from "./networkAdvice";
import { type Asset, type Edge, type Profile, type Route } from "./api";
import { kinds, labels } from "./labels";

export type Cell = { text: string; id?: string; sub?: string };
export type Section = {
  title: string;
  columns: string[];
  rows: Cell[][];
  note?: string;
};
export const raw = (v: unknown): string =>
  Array.isArray(v)
    ? v.map((x) => x ?? "—").join("、")
    : typeof v === "boolean"
      ? v
        ? "是"
        : "否"
      : String(v ?? "");
export const clean = (a: Asset, k: string) =>
  a.field_meta?.[k]?.retained ? "" : raw(a.fields[k]);
function pick(n: Profile | undefined, ...keys: string[]) {
  for (const k of keys) {
    const v = raw(n?.fields[k]);
    if (v) return v;
  }
  return "";
}
const terms: Record<string, string> = {
  running: "运行中",
  stopped: "已停止",
  active: "活跃",
  available: "可用",
  inuse: "使用中",
  healthy: "健康",
  unhealthy: "异常",
  enabled: "已启用",
  protected: "受保护",
  primary: "主节点",
  secondary: "从节点",
  private: "私网",
  public: "公网",
  readwrite: "读写",
  readonly: "只读",
  disabled: "已禁用",
  normal: "正常",
  online: "在线",
  offline: "离线",
  inservice: "服务中",
  bound: "已绑定",
  binding: "绑定中",
  unbound: "未绑定",
  unbinding: "解绑中",
  prepaid: "预付费",
  postpaid: "后付费",
  accept: "允许",
  allow: "允许",
  deny: "拒绝",
  reject: "拒绝",
  permit: "允许",
  block: "拒绝",
  drop: "拒绝",
  forward: "转发",
  redirect: "重定向",
  ingress: "入站",
  egress: "出站",
  in: "入站",
  out: "出站",
  inbound: "入站",
  outbound: "出站",
};
export const term = (v: string) =>
  Object.hasOwn(terms, v.toLowerCase()) ? terms[v.toLowerCase()] : v;
const keys: Record<string, string[]> = {
  "net.vpn": ["state", "bandwidth", "local_ip", "peer_ip"],
  "lb.ip_group": ["type", "state", "check_enabled", "check_port"],
  "storage.bucket": ["region", "created_at", "project", "multi_az"],
  "tls.certificate": ["domain", "expires_at", "issuer", "state"],
  "edge.cdn": ["state", "cname", "origins", "tls"],
  "edge.waf": ["protection", "type", "cname", "state"],
  "policy.boundary": ["state", "region", "boundary_type", "firewall_ref"],
  "policy.firewall": ["state", "region", "border", "bound_count"],
  "policy.firewall_rule": ["action", "direction", "protocol", "port_expr"],
  "net.circuit": ["state", "carrier", "bandwidth", "access_point"],
  "net.interface": ["state", "vlan", "route_type", "peer_ip"],
  "net.dc_gateway": ["state", "asn", "created_at"],
  "net.peer": ["state", "vpc_ref", "peer_vpc", "peer_region"],
  "net.cen": ["state", "project", "created_at"],
  "net.cen_attachment": ["type", "region", "state", "cen_ref"],
  "compute.scaling": [
    "state",
    "node_count",
    "desired_nodes",
    "min_nodes",
    "max_nodes",
    "cooldown_seconds",
  ],
  "compute.scaling_member": [
    "state",
    "instance_ref",
    "scale_protected",
    "zone",
    "type",
  ],
  "data.mongodb": [
    "state",
    "engine_version",
    "type",
    "zone",
    "storage_type",
    "port",
  ],
  "data.mongo_node": [
    "state",
    "role",
    "zone",
    "component_ref",
    "private_ip",
    "sku",
  ],
  "storage.fs": ["state", "protocol", "fs_used", "fs_total"],
  "storage.mount": ["state", "domain", "private_ip", "permission_group"],
  "log.project": ["topic_count", "created_at", "updated_at"],
  "log.topic": ["log_project", "retention_days", "shard_count", "log_type"],
  "compute.function": ["runtime", "handler", "timeout_seconds", "memory_mb"],
  "mq.rabbit": ["state", "engine_version", "sku", "storage_used"],
  "config.parameters": ["parameter_count", "safe_parameters"],
  "config.backup": [
    "auto_backup",
    "backup_days",
    "backup_time",
    "backup_hour",
    "retention_days",
  ],
  "mq.kafka": ["state", "engine_version", "node_count", "sku"],

  "data.database": [
    "state",
    "engine_version",
    "sku",
    "node_count",
    "storage_gb",
    "storage_space",
  ],
  "data.cache": ["state", "engine_version", "shards", "capacity"],
  "data.node": ["state", "role", "zone", "shard_id"],
  "data.endpoint": ["domain", "port", "network_type", "address", "private_ip"],
  "dns.zone": ["state", "record_count", "project", "edition", "expires_at"],
  "dns.record": ["record_type", "target", "ttl", "line", "state"],
  "compute.instance": [
    "state",
    "sku",
    "vcpus",
    "memory",
    "private_ip",
    "public_ip",
    "os_name",
    "hostname",
    "zone",
    "expires_at",
  ],
  "lb.instance": [
    "state",
    "public_ip",
    "address",
    "dns",
    "private_ip",
    "vpc_ref",
    "zone",
    "zones",
    "billing_method",
  ],
  "lb.listener": [
    "protocol",
    "port",
    "backend_port",
    "scheduler",
    "check_enabled",
    "check_port",
    "certs",
    "cert_ref",
    "state",
  ],
  "lb.rule": [
    "action",
    "domain",
    "url",
    "priority",
    "conditions",
    "value",
    "group_ref",
    "ip_group_ref",
    "backend_port",
    "forward_groups",
    "group_weights",
  ],
  "lb.group": [
    "state",
    "target_type",
    "type",
    "check_enabled",
    "check_port",
    "interval",
  ],
  "lb.member": [
    "address",
    "port",
    "target_ref",
    "weight",
    "health",
    "listener_port",
    "policy_id",
  ],
  "lb.ip_member": ["address", "port", "weight", "health"],
  "lb.health": ["state", "address", "port", "member_ref", "group_ref"],
  "storage.disk": [
    "state",
    "size",
    "class",
    "system_role",
    "zone",
    "instance_ref",
    "source_snapshot",
    "expires_at",
  ],
  "storage.snapshot": ["state", "size", "volume_ref", "created_at"],
  "net.nat": ["state", "pool", "vpc_ref", "subnet_ref"],
  "net.snat": ["source", "pool", "state"],
  "net.dnat": [
    "protocol",
    "public_ip",
    "public_port",
    "private_ip",
    "private_port",
  ],
  "net.eip": ["address", "attached_type", "attached_id", "state"],
  "net.vpc": ["cidr", "ipv6", "default", "project"],
  "net.subnet": ["cidr", "zone", "free", "vpc_ref", "table_ref", "acl_ref"],
  "net.route": ["source", "destination", "hop_type", "hop_id", "state"],
  "net.route_table": ["vpc_ref", "type", "subnet_ids"],
  "net.eni": [
    "private_ip",
    "primary_ip",
    "mac",
    "instance_ref",
    "groups",
    "vpc_ref",
    "subnet_ref",
  ],
  "k8s.cluster": [
    "phase",
    "version",
    "network_mode",
    "pod_cidr",
    "service_cidr",
    "vpc_ref",
  ],
  "k8s.pool": ["desired", "min", "max", "cluster_ref"],
  "k8s.node": [
    "phase",
    "role",
    "instance_ref",
    "pool_ref",
    "cluster_ref",
    "node_ip",
    "runtime",
    "os_name",
  ],
  "policy.rule": [
    "direction",
    "protocol",
    "action",
    "priority",
    "source_ip",
    "destination_ip",
    "destination_group",
    "group_ref",
    "cidr",
    "port_expr",
    "start",
    "end",
    "remark",
  ],
  "policy.acl_rule": [
    "direction",
    "protocol",
    "port_expr",
    "action",
    "priority",
    "source_ip",
    "destination_ip",
  ],
  "image.machine": ["state", "os_name", "arch", "type", "created_at"],
  "spec.instance": [
    "family",
    "cpu_model",
    "cpu_limit",
    "eni_limit",
    "bandwidth_limit",
  ],
};
export function ordered(a: Asset) {
  return [
    ...new Set([...(keys[a.kind] || []), ...Object.keys(a.fields)]),
  ].filter((k) => a.fields[k] != null);
}
export function details(a: Asset, edges: Edge[], read: boolean) {
  const profiles = a.profiles || {};
  const readable = read && !a.missing && !a.paused;
  const direct = [...new Set(readable ? edges.map((e) => e.id) : [])]
    .map((id) => profiles[id])
    .filter(Boolean);
  const related = (...kinds: string[]) =>
    direct.filter((x) => kinds.includes(x.kind));
  const routes = (...t: string[]) =>
    (readable ? a.paths || [] : []).filter((p) => t.includes(p.title));
  const byKind = (p: Route, ...k: string[]) =>
    p.steps.find((x) => k.includes(x.kind));
  const current: Profile = {
    ...a,
    fields: Object.fromEntries(
      Object.entries(a.fields).filter(([k]) => !a.field_meta?.[k]?.retained),
    ),
  };
  const get = (p: Route, ...k: string[]) => {
    const id = byKind(p, ...k)?.id;
    return id === a.id ? current : id ? profiles[id] : undefined;
  };
  const part = (...k: string[]) => pick(current, ...k);
  const cell = (text: string, sub?: string): Cell => ({
    text: text || "—",
    sub,
  });
  const link = (x?: Profile, sub?: string, alt?: string): Cell =>
    x ? { text: alt || x.name, id: x.id, sub } : cell("");
  const tag = (k: string) =>
    clean(a, k) + (a.field_meta?.[k]?.unit ? " " + a.field_meta[k].unit : "");
  const sections: Section[] = [];
  const add = (
    title: string,
    columns: string[],
    rows: Cell[][],
    note?: string,
  ) => {
    if (rows.length) sections.push({ title, columns, rows, note });
  };
  const metrics: { text: string; sub: string }[] = [];
  const metric = (label: string, text: string) =>
    metrics.push({ text: text || "未获取", sub: label });
  const isHost = a.kind === "compute.instance",
    lb = a.kind.startsWith("lb."),
    cluster = a.kind.startsWith("k8s.");
  const titles = (...kinds: string[]) =>
    related(...kinds)
      .map((o) => o.name)
      .join("、");
  const focus: { label: string; values: Cell[] }[] = [];
  const line = (label: string, ...values: Cell[]) => {
    if (values.some((v) => v.text !== "—"))
      focus.push({ label, values: values.filter((v) => v.text !== "—") });
  };
  const chain = routes("容器归属");
  const isGroup = ["policy.group", "policy.enterprise", "policy.acl"].includes(
    a.kind,
  );
  // Only count an explicit binding to this policy, never a referenced peer group.
  const boundIds = new Set(
    edges
      .filter(
        (e) =>
          !e.out &&
          ["绑定安全组", "绑定企业安全组", "绑定网络 ACL"].includes(e.relation),
      )
      .map((e) => e.id),
  );
  const bound = isGroup ? direct.filter((x) => boundIds.has(x.id)) : [];
  if (isHost) {
    metric("实例状态", a.missing ? "待复核" : term(part("state")));
    metric("私网地址", part("private_ip"));
    metric(
      "CPU / 内存",
      [part("vcpus") && part("vcpus") + " 核", part("memory") && tag("memory")]
        .filter(Boolean)
        .join(" · "),
    );
    metric("操作系统", part("os_name"));
    line(
      "网络归属",
      ...related("net.vpc", "net.subnet")
        .sort((x, y) => y.kind.localeCompare(x.kind))
        .map((x) => link(x, pick(x, "cidr"))),
    );
    for (const p of chain)
      line(
        "集群与节点",
        ...p.steps.slice(0, -1).map((s) => link(profiles[s.id])),
      );
    line(
      "公网地址",
      ...related("net.eip").map((x) => link(x, undefined, pick(x, "address"))),
      cell(part("public_ip")),
    );
  } else {
    for (const k of ordered(a)
      .filter(
        (k) =>
          !["native_id", "name", "tags"].includes(k) &&
          clean(a, k) &&
          !(k === "address" && clean(a, k) === part("public_ip")),
      )
      .slice(0, 4))
      metric(
        labels[k] || k,
        ["state", "phase", "action", "direction", "billing", "health"].includes(
          k,
        )
          ? term(tag(k))
          : tag(k),
      );
    if (readable && ["policy.group", "policy.enterprise"].includes(a.kind)) {
      const rules = related("policy.rule").filter((r) =>
        edges.some((e) => e.id === r.id && e.relation.startsWith("所属")),
      );
      for (const dir of ["ingress", "egress"])
        metric(
          "已加载" + term(dir) + "规则",
          rules.filter(
            (r) =>
              policyDirection(pick(r, "direction")) === policyDirection(dir),
          ).length + " 条",
        );
      metric("已加载绑定对象", bound.length + " 个");
    }
    if (!metrics.length) metric("云资源 ID", a.native_id);
    if (a.kind === "storage.disk")
      line(
        "挂载主机",
        ...related("compute.instance").map((x) => link(x)),
        cell(
          !titles("compute.instance") &&
            readable &&
            !part("instance_ref") &&
            a.fields.instance_ref != null &&
            !a.field_meta?.instance_ref?.retained
            ? "未挂载"
            : "",
        ),
      );
    if (lb)
      line(
        "绑定安全组",
        ...related("policy.group", "policy.enterprise").map((x) => link(x)),
      );
    if (lb) line("关联负载均衡", ...related("lb.instance").map((x) => link(x)));
    if (cluster && readable && a.kind !== "k8s.node") {
      const nodes = related("k8s.node");
      line(
        "已加载节点",
        cell(nodes.length + " 个"),
        ...Object.entries(
          nodes.reduce<Record<string, number>>((x, n) => {
            const key = term(pick(n, "phase")) || "未知";
            x[key] = (x[key] || 0) + 1;
            return x;
          }, {}),
        ).map(([k, v]) => cell(k + " " + v)),
      );
    }
    if (cluster)
      line("所属集群", ...related("k8s.cluster").map((x) => link(x)));
  }
  if (!readable) return { metrics, focus, sections, direct };

  if (a.kind === "net.vpc" || a.kind === "net.subnet") {
    const resources = (title: string, ...types: string[]) =>
      add(
        title,
        ["资源", "类型", "地址或网段", "状态"],
        related(...types).map((x) => [
          link(x, x.native_id),
          cell(kinds[x.kind] || x.product),
          cell(
            pick(
              x,
              "address",
              "public_ip",
              "private_ip",
              "pool",
              "cidr",
              "domain",
            ),
          ),
          cell(term(pick(x, "state", "phase"))),
        ]),
      );
    resources(
      "网关与负载均衡",
      "net.nat",
      "net.vpn",
      "lb.instance",
      "net.dc_gateway",
    );
    resources(
      "访问控制",
      "policy.group",
      "policy.enterprise",
      "policy.acl",
      "policy.firewall",
      "edge.waf",
    );
    resources(
      "应用与数据服务",
      "data.database",
      "data.mongodb",
      "data.cache",
      "mq.kafka",
      "mq.rabbit",
      "k8s.cluster",
      "compute.function",
      "compute.scaling",
      "storage.fs",
    );
    resources("网络互联", "net.peer", "net.cen_attachment", "net.interface");
    add(
      "路由表",
      ["路由表", "类型", "关联子网 ID"],
      related("net.route_table").map((x) => [
        link(x, x.native_id),
        cell(pick(x, "type")),
        cell(pick(x, "subnet_ids")),
      ]),
    );
  }
  if (a.kind === "net.eip") {
    const linked = new Set(
      edges
        .filter((e) =>
          ["绑定对象", "绑定公网 IP", "关联网卡公网地址"].includes(e.relation),
        )
        .map((e) => e.id),
    );
    add(
      "绑定资源",
      ["资源", "类型", "云资源 ID", "私网地址", "状态"],
      direct
        .filter((x) => linked.has(x.id))
        .map((x) => [
          link(x),
          cell(kinds[x.kind] || x.product, x.product),
          cell(x.native_id),
          cell(pick(x, "private_ip", "primary_ip")),
          cell(term(pick(x, "state", "phase"))),
        ]),
    );
  }
  if (a.kind === "lb.instance") {
    add(
      "后端组",
      ["名称", "组类型", "目标类型", "健康检查", "检查端口"],
      related("lb.group", "lb.ip_group").map((x) => [
        link(x, x.native_id),
        cell(kinds[x.kind]),
        cell(pick(x, "target_type", "type")),
        cell(pick(x, "check_enabled")),
        cell(pick(x, "check_port")),
      ]),
    );
  }

  add(
    "文件挂载",
    ["文件系统", "挂载点", "子网", "私有网络"],
    routes("文件挂载").map((p) => {
      const m = get(p, "storage.mount");
      return [
        link(get(p, "storage.fs")),
        link(m, pick(m, "domain", "private_ip")),
        link(get(p, "net.subnet")),
        link(get(p, "net.vpc")),
      ];
    }),
  );
  add(
    "函数依赖",
    ["云函数", "依赖类型", "关联资源", "日志项目"],
    routes("函数依赖").map((p) => {
      const fs = get(p, "storage.fs");
      return [
        link(get(p, "compute.function")),
        cell(fs ? "文件挂载" : "日志写入"),
        link(fs || get(p, "log.topic")),
        link(get(p, "log.project")),
      ];
    }),
  );
  add(
    "日志归属",
    ["日志项目", "日志集或主题", "保留天数"],
    routes("日志归属").map((p) => [
      link(get(p, "log.project")),
      link(get(p, "log.topic")),
      cell(pick(get(p, "log.topic"), "retention_days")),
    ]),
  );
  const configs = routes("实例配置");
  const owner = (p: Route) =>
    get(p, "data.database", "data.cache", "data.mongodb", "mq.rabbit");
  add(
    "备份计划",
    ["所属实例", "备份策略", "备份日", "时间", "保留天数"],
    configs
      .filter((p) => byKind(p, "config.backup"))
      .map((p) => {
        const b = get(p, "config.backup");
        return [
          link(owner(p)),
          link(b),
          cell(pick(b, "backup_days")),
          cell(pick(b, "backup_time", "backup_hour")),
          cell(pick(b, "retention_days")),
        ];
      }),
  );
  add(
    "实例参数",
    ["所属实例", "配置", "参数总数", "可展示参数"],
    configs
      .filter((p) => byKind(p, "config.parameters"))
      .map((p) => {
        const c = get(p, "config.parameters");
        return [
          link(owner(p)),
          link(c),
          cell(pick(c, "parameter_count")),
          cell(pick(c, "safe_parameters")),
        ];
      }),
    "总数按接口返回统计，仅保存和展示白名单内的参数值。",
  );
  if (a.kind.startsWith("compute.") || a.kind === "lb.instance") {
    add(
      "伸缩组与主机",
      ["伸缩组", "组内成员", "主机", "状态"],
      routes("伸缩成员").map((p) => [
        link(get(p, "compute.scaling")),
        link(get(p, "compute.scaling_member")),
        link(get(p, "compute.instance")),
        cell(term(pick(get(p, "compute.scaling_member"), "state"))),
      ]),
    );
    add(
      "伸缩组接入",
      ["伸缩组", "负载均衡"],
      routes("伸缩接入").map((p) => [
        link(get(p, "compute.scaling")),
        link(get(p, "lb.instance")),
      ]),
    );
  }
  if (a.kind.startsWith("data.")) {
    line(
      "网络归属",
      ...[...related("net.vpc"), ...related("net.subnet")].map((x) =>
        link(x, pick(x, "cidr")),
      ),
    );
    line(
      "所属实例",
      ...related("data.database", "data.cache", "data.mongodb")
        .filter((x) =>
          edges.some((e) => e.id === x.id && e.relation === "所属实例"),
        )
        .map((x) => link(x)),
    );
    line(
      "备份策略",
      cell(part("backup_days") ? "备份日 " + part("backup_days") : ""),
      cell(part("backup_time")),
      cell(
        part("retention_days") ? "保留 " + part("retention_days") + " 天" : "",
      ),
    );
    add(
      "连接端点",
      ["端点", "网络", "域名", "IP", "端口", "读写模式"],
      related("data.endpoint").map((x) => [
        link(
          x,
          undefined,
          ["domain", "address", "private_ip", "public_ip"].some(
            (k) => pick(x, k) === x.name,
          )
            ? "查看端点"
            : x.name,
        ),
        cell(term(pick(x, "network_type"))),
        cell(pick(x, "domain")),
        cell(
          [
            pick(x, "address", "private_ip"),
            pick(x, "public_ip"),
            pick(x, "ipv6"),
          ]
            .filter(Boolean)
            .join("、"),
        ),
        cell(pick(x, "port")),
        cell(term(pick(x, "rw_mode"))),
      ]),
    );
    add(
      "服务节点",
      ["节点", "角色", "可用区", "分片", "只读", "状态"],
      related("data.node", "data.mongo_node").map((x) => [
        link(x),
        cell(term(pick(x, "role"))),
        cell(pick(x, "zone")),
        cell(pick(x, "shard_id", "component_ref")),
        cell(pick(x, "read_only")),
        cell(term(pick(x, "state"))),
      ]),
    );
  }
  if (a.kind === "data.database" && !related("data.node").length) {
    // Some RDS responses only include node IDs on the instance.
    const members = (key: string, role: string) => {
      const field = current.fields[key];
      return (Array.isArray(field) ? field : [field])
        .filter((id) => typeof id === "string" && id)
        .map((id) => [cell(String(id)), cell(role)]);
    };
    add(
      "实例节点",
      ["节点 ID", "角色"],
      [
        ...members("masters", "主节点"),
        ...members("replica_nodes", "只读副本"),
      ],
    );
  }
  if (a.kind === "dns.zone") {
    add(
      "解析记录",
      ["名称", "类型", "目标", "线路", "TTL（秒）", "状态"],
      related("dns.record").map((x) => [
        link(x),
        cell(pick(x, "record_type")),
        cell(pick(x, "target")),
        cell(pick(x, "line")),
        cell(pick(x, "ttl")),
        cell(pick(x, "state")),
      ]),
      "仅保留 A、AAAA 和 CNAME 的有效目标值，其他记录只显示元数据。",
    );
  }
  add(
    "域名解析候选",
    ["记录", "类型", "解析值", "匹配资源", "关联对象"],
    routes("解析候选").map((p) => {
      const rec = get(p, "dns.record");
      return [
        link(rec),
        cell(pick(rec, "record_type")),
        cell(pick(rec, "target")),
        link(get(p, "data.endpoint", "net.eip", "lb.instance")),
        link(get(p, "data.database", "data.cache", "lb.instance")),
      ];
    }),
    "只按本范围的唯一值匹配，不能证明流量已到达。",
  );
  const listeners = related("lb.listener");
  add(
    "监听器",
    ["监听器", "前端协议 / 端口", "默认组 / 后端端口", "证书", "调度算法"],
    listeners.map((l) => [
      link(l),
      cell([pick(l, "protocol"), pick(l, "port")].filter(Boolean).join(" / ")),
      cell(pick(l, "group_ref", "backend_port")),
      cell(pick(l, "certs", "cert_ref")),
      cell(pick(l, "scheduler")),
    ]),
  );
  const forwards = routes("负载转发", "监听规则");
  const health = routes("后端健康");
  const targets = forwards.map((p) => {
    const l = get(p, "lb.listener"),
      rule = get(p, "lb.rule"),
      g = get(p, "lb.group", "lb.ip_group"),
      m = get(p, "lb.member", "lb.ip_member"),
      host = get(p, "compute.instance");
    const h = health.find(
      (h) =>
        l &&
        m &&
        get(h, "lb.listener")?.id === l.id &&
        get(h, "lb.member")?.id === m.id &&
        (!pick(get(h, "lb.health"), "port") ||
          pick(get(h, "lb.health"), "port") === pick(m, "port")),
    );
    const status = pick(m, "health") || pick(h && get(h, "lb.health"), "state");
    return [
      link(get(p, "lb.instance"), pick(get(p, "net.eip"), "address")),
      link(l, undefined, [pick(l, "protocol"), pick(l, "port")].join(" ")),
      rule
        ? link(
            rule,
            [
              term(pick(rule, "action")) || (g ? "转发" : ""),
              pick(rule, "priority") ? "优先级 " + pick(rule, "priority") : "",
            ]
              .filter(Boolean)
              .join(" · "),
            [
              pick(rule, "condition"),
              pick(rule, "domain", "value"),
              pick(rule, "url"),
              pick(rule, "conditions"),
            ]
              .filter(Boolean)
              .join(" "),
          )
        : cell("默认转发"),
      link(g, p.steps.find((x) => x.id === g?.id)?.via?.split(" · ")[1]),
      m
        ? link(
            m,
            undefined,
            [pick(m, "address", "target_ref") || m.name, pick(m, "port")]
              .filter(Boolean)
              .join(":"),
          )
        : cell(g ? "端口待核实" : ""),
      ...(!isHost ? [link(host)] : []),
      cell(pick(m, "weight")),
      cell(term(status)),
    ];
  });
  add(
    "负载均衡与入口",
    [
      "入口",
      "监听",
      "规则 / 条件",
      "目标组",
      "后端 / 端口",
      ...(!isHost ? ["后端主机"] : []),
      "权重",
      "健康",
    ],
    targets,
    "配置记录不代表端到端可达。健康状态按采集粒度展示。",
  );
  if (!isHost)
    add(
      "健康检查",
      ["监听 / 服务器组", "成员", "端口", "状态", "后端主机"],
      health.map((p) => {
        const m = get(p, "lb.member"),
          h = get(p, "lb.health");
        return [
          link(get(p, "lb.listener", "lb.group")),
          link(m || h),
          cell(pick(h, "port") || pick(m, "port")),
          cell(term(pick(h, "state") || pick(m, "health"))),
          link(get(p, "compute.instance")),
        ];
      }),
    );
  if (!isHost)
    add(
      "组内成员",
      ["成员", "后端地址或实例", "端口", "权重", "健康状态"],
      related("lb.member", "lb.ip_member").map((m) => [
        link(m),
        cell(pick(m, "address", "target_ref")),
        cell(pick(m, "port")),
        cell(pick(m, "weight")),
        cell(term(pick(m, "health"))),
      ]),
    );
  const nats = routes("DNAT 候选", "SNAT 候选");
  const natRules = related("net.dnat", "net.snat");
  if (a.kind === "net.nat") {
    add(
      "DNAT 规则",
      ["规则", "协议", "公网地址", "转换目标"],
      natRules
        .filter((x) => x.kind === "net.dnat")
        .map((r) => [
          link(r),
          cell(pick(r, "protocol")),
          cell(
            [pick(r, "public_ip"), pick(r, "public_port")]
              .filter(Boolean)
              .join(":"),
          ),
          cell(
            [pick(r, "private_ip"), pick(r, "private_port")]
              .filter(Boolean)
              .join(":"),
          ),
        ]),
    );
    add(
      "SNAT 规则",
      ["规则", "源网段", "公网地址池"],
      natRules
        .filter((x) => x.kind === "net.snat")
        .map((r) => [link(r), cell(pick(r, "source")), cell(pick(r, "pool"))]),
    );
  }
  add(
    "NAT 候选路径",
    ["类型", "网关", "规则", "转换配置", "主机", "匹配依据"],
    nats.map((p) => [
      cell(p.title),
      link(get(p, "net.nat")),
      link(get(p, "net.dnat", "net.snat")),
      cell(byKind(p, "net.snat", "net.dnat")?.note || ""),
      link(get(p, "compute.instance")),
      cell(p.title === "DNAT 候选" ? "目标 IP 唯一匹配" : "源网段包含网卡地址"),
    ]),
    "仅供核查，仍需确认实际路由、访问控制与主机监听。",
  );
  add(
    "路由与下一跳",
    ["适用范围", "路由表", "源地址", "目的网段", "下一跳", "依据"],
    routeViews(a.kind, routes("路由配置", "路由候选")).map((p) => {
      const r = get(p, "net.route");
      return [
        link(get(p, "compute.instance", "net.subnet", "net.vpc")),
        link(get(p, "net.route_table")),
        cell(pick(r, "source")),
        link(r, undefined, pick(r, "destination")),
        p.steps.at(-1)?.via === "下一跳" &&
        (p.steps.at(-1)!.id === current.id || profiles[p.steps.at(-1)!.id])
          ? link(
              p.steps.at(-1)!.id === current.id
                ? current
                : profiles[p.steps.at(-1)!.id],
              pick(r, "hop_type"),
              pick(r, "hop_id") || "未解析",
            )
          : cell(pick(r, "hop_id") || "未解析", pick(r, "hop_type")),
        cell(p.title === "路由候选" ? "源地址匹配" : "路由表配置"),
      ];
    }),
  );
  const policies = routes("安全策略", "子网策略");
  const rules = new Map<string, [Profile, Profile | undefined]>();
  for (const x of related("policy.rule", "policy.acl_rule"))
    if (edges.some((e) => e.id === x.id && e.relation.startsWith("所属")))
      rules.set(x.id, [x, current]);
  for (const p of policies) {
    const r = get(p, "policy.rule", "policy.acl_rule");
    const owner = get(p, "policy.group", "policy.enterprise", "policy.acl");
    if (r && (!isGroup || owner?.id === current.id))
      rules.set(r.id, [r, owner]);
  }
  for (const d of ["ingress", "egress", "unknown"]) {
    const inb = d === "ingress";
    const rows = [...rules.values()].filter(([r]) => {
      return policyDirection(pick(r, "direction")) === policyDirection(d);
    });
    add(
      (inb ? "入站" : d === "egress" ? "出站" : "方向未知") + "规则",
      [
        "规则",
        "所属策略",
        "优先级",
        "协议",
        "端口",
        inb ? "来源" : "目的",
        "动作",
        "备注",
      ],
      rows.map(([r, g]) => {
        const start = pick(r, "start"),
          end = pick(r, "end");
        return [
          link(r),
          link(g),
          cell(pick(r, "priority")),
          cell(pick(r, "protocol").toUpperCase()),
          cell(
            pick(r, "port_expr") ||
              (end && end !== start ? start + "–" + end : start),
          ),
          cell(
            pick(
              r,
              inb ? "source_ip" : "destination_ip",
              "cidr",
              inb ? "group_ref" : "destination_group",
              "prefix_list",
            ),
          ),
          cell(term(pick(r, "action")) || "未提供"),
          cell(pick(r, "remark")),
        ];
      }),
    );
  }
  if (isGroup) {
    add(
      "绑定对象",
      ["资源", "类型", "地址"],
      bound.map((x) => [
        link(x),
        cell(kinds[x.kind] || x.product, x.product),
        cell(pick(x, "private_ip", "address", "cidr", "public_ip")),
      ]),
    );
    add(
      "组引用",
      ["引用规则", "对端组", "方向"],
      related("policy.rule")
        .filter((r) => pick(r, "group_ref", "destination_group"))
        .map((r) => [
          link(r),
          cell(pick(r, "destination_group", "group_ref")),
          cell(term(pick(r, "direction"))),
        ]),
    );
  }
  const nodes = related("k8s.node");
  if (cluster || isHost) {
    add(
      "节点池",
      ["节点池", "期望节点数", "最小节点数", "最大节点数"],
      related("k8s.pool").map((x) => [
        link(x),
        cell(pick(x, "desired")),
        cell(pick(x, "min")),
        cell(pick(x, "max")),
      ]),
    );
    if (!isHost)
      add(
        "集群节点",
        ["节点", "节点池", "角色", "阶段", "底层主机", "运行时"],
        nodes.map((n) => {
          const p = chain.find((p) => get(p, "k8s.node")?.id === n.id);
          return [
            link(n),
            p ? link(get(p, "k8s.pool")) : cell(pick(n, "pool_ref")),
            cell(pick(n, "role")),
            cell(term(pick(n, "phase"))),
            p
              ? link(get(p, "compute.instance"))
              : cell(
                  pick(n, "virtual") === "是"
                    ? "虚拟节点"
                    : pick(n, "instance_ref"),
                ),
            cell(pick(n, "runtime")),
          ];
        }),
      );
  }
  const primaryId =
    a.product === "BCC" ? part("eni_refs") : part("primary_eni");
  const nics = isGroup ? [] : related("net.eni");
  const interfaces = nics.map((x) => [
    cell(isHost && x.native_id === primaryId ? "主网卡" : "弹性网卡"),
    link(x),
    cell(pick(x, "private_ip")),
    cell(pick(x, "mac")),
    cell(pick(x, "subnet_ref")),
    cell(pick(x, "groups")),
  ]);
  if (
    isHost &&
    !nics.some((n) => n.native_id === primaryId) &&
    (primaryId ||
      part("primary_mac") ||
      (part("private_ip") && !Array.isArray(a.fields.private_ip)))
  ) {
    interfaces.unshift([
      cell("主网卡"),
      cell(primaryId || "实例内置"),
      cell(part("private_ip")),
      cell(part("primary_mac")),
      cell(part("subnet_ref")),
      cell(part("groups")),
    ]);
  }
  add(
    "网卡",
    ["类型", "网卡", "私有地址", "MAC", "子网", "安全组"],
    interfaces,
  );
  add(
    "云盘与快照",
    ["磁盘", "类型", "容量", "挂载状态", "快照"],
    related("storage.disk").map((x) => [
      link(x),
      cell(pick(x, "class")),
      cell([pick(x, "size"), x.units?.size].filter(Boolean).join(" ")),
      cell(term(pick(x, "state"))),
      cell(
        routes("存储依赖")
          .filter((p) => get(p, "storage.disk")?.id === x.id)
          .map((p) => get(p, "storage.snapshot")?.name)
          .filter(Boolean)
          .join("、"),
      ),
    ]),
  );
  if (!isHost && !isGroup && !part("subnet_ref"))
    add(
      "子网清单",
      ["子网", "网段", "可用区", "可用地址"],
      related("net.subnet").map((x) => [
        link(x),
        cell(pick(x, "cidr")),
        cell(pick(x, "zone")),
        cell(pick(x, "free")),
      ]),
    );
  if (!isGroup)
    add(
      "云服务器",
      ["主机", "私网地址", "规格", "状态"],
      related("compute.instance").map((x) => [
        link(x),
        cell(pick(x, "private_ip")),
        cell(pick(x, "sku")),
        cell(term(pick(x, "state"))),
      ]),
    );
  return { metrics, focus, sections, direct };
}
