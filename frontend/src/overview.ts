import { policyDirection } from "./networkAdvice";
import type { Asset, Scope } from "./api";
import { clean, type details, raw, term, type Cell } from "./detail";
import { kinds, labels } from "./labels";

type Fact = { label: string; value?: string; copy?: boolean; id?: string };
type Group = { name: string; icon: string; rows: Fact[] };
type Metric = { sub: string; text: string; copy?: boolean };
type Data = ReturnType<typeof details>;

const timeFormat = new Intl.DateTimeFormat("zh-CN", {
  timeZone: "Asia/Shanghai",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
function date(v: string) {
  // Provider values without a timezone must not be interpreted as browser-local time.
  return /(?:Z|[+-]\d\d:?\d\d)$/i.test(v) && Number.isFinite(Date.parse(v))
    ? timeFormat.format(new Date(v)).replaceAll("/", "-") + " (UTC+8)"
    : v;
}

export function overview(
  asset: Asset,
  scope: Scope | undefined,
  data: Data,
  relations: boolean,
  pending: boolean,
) {
  const { kind, product } = asset;
  const host = kind === "compute.instance";
  const provider =
    scope?.provider === "baidu"
      ? "百度智能云"
      : scope?.provider === "volcengine"
        ? "火山引擎"
        : scope?.provider;
  const field = (...keys: string[]) =>
    keys.map((k) => clean(asset, k)).find(Boolean) || "";
  const quantity = (key: string, unit = "") =>
    field(key)
      ? [field(key), asset.field_meta?.[key]?.unit || unit]
          .filter(Boolean)
          .join(" ")
      : "";
  const related = (...types: string[]) =>
    data.direct.filter((x) => types.includes(x.kind));
  const section = (title: string) =>
    data.sections.find((s) => s.title === title)?.rows || [];
  const metrics: Metric[] = [];
  const metric = (sub: string, text: string, copy = false) => {
    if (text) metrics.push({ sub, text, copy });
  };
  const showRelations = relations && !asset.missing && !asset.paused;
  const count = (label: string, n: number, unit = "个") => {
    if (showRelations)
      metric(
        "已加载" + (/^[A-Z]/.test(label) ? " " : "") + label,
        pending ? "—" : n + " " + unit,
      );
  };
  const row = (label: string, value: string, copy = false): Fact => ({
    label,
    value,
    copy,
  });
  const reference = (
    label: string,
    idKey: string,
    ...types: string[]
  ): Fact => {
    const value = field(idKey);
    const target = related(...types).find((x) => x.native_id === value);
    return { label, value: target?.name || value, id: target?.id };
  };
  const groups: Group[] = [];
  const group = (
    name: string,
    icon: string,
    rows: Fact[],
    keepEmpty = false,
  ) => {
    if (!keepEmpty) rows = rows.filter((r) => r.value);
    if (rows.length) groups.push({ name, icon, rows });
  };
  const zone = field("zones", "zone");
  const project = field("project", "org_group");
  group(
    host ? "实例信息" : (kinds[kind] || product) + "信息",
    "cloud",
    [
      row(host ? "实例 ID" : "资源 ID", asset.native_id, true),
      row("云账号", scope?.name || scope?.account || ""),
      row("云厂商", [provider, product].filter(Boolean).join(" · ")),
      row("地域", scope?.region || field("region")),
      row("可用区", zone),
      ...(!host && project.trim() !== "默认项目" ? [row("项目", project)] : []),
    ],
    host,
  );
  const lifecycle = [
    row("计费方式", term(field("billing", "billing_method"))),
    row("创建时间", date(field("created_at"))),
    row("到期时间", date(field("expires_at"))),
    row("删除保护", field("deletion_protection")),
  ];
  const state = term(field("state", "phase"));
  const vpc = reference("所属 VPC", "vpc_ref", "net.vpc");
  const subnet = reference("所属子网", "subnet_ref", "net.subnet");
  const net = [vpc, subnet];
  const focus = data.focus.filter(
    (line) => !pending || line.label !== "已加载节点",
  );
  const links = (label: string, ...types: string[]) => {
    const targets = related(...types);
    if (!targets.length) return;
    const values: Cell[] = targets
      .slice(0, 4)
      .map((x) => ({ id: x.id, text: x.name, sub: raw(x.fields.address) }));
    if (targets.length > 4)
      values.push({ text: "另有 " + (targets.length - 4) + " 个，见直接关联" });
    focus.push({ label, values });
  };
  switch (kind) {
    case "compute.instance": {
      for (const m of data.metrics)
        metric(m.sub, m.text, m.sub === "私网地址" && !!field("private_ip"));
      const image =
        showRelations && !pending
          ? Object.values(asset.profiles || {}).find(
              (x) =>
                x.kind === "image.machine" &&
                x.native_id === field("image_ref"),
            )
          : undefined;
      group(
        "系统配置",
        "cpu",
        [
          row("主机名", field("hostname")),
          row("实例规格", field("sku")),
          row("系统架构", field("arch")),
          { label: "镜像 ID", value: field("image_ref"), id: image?.id },
          ...(field("primary_mac")
            ? [row("主网卡 MAC", field("primary_mac"))]
            : []),
        ],
        true,
      );
      break;
    }
    case "net.vpc":
      metric("IPv4 网段", field("cidr"), true);
      count("子网", section("子网清单").length);
      count("云服务器", section("云服务器").length, "台");
      count("负载均衡", related("lb.instance").length);
      group("网络配置", "graph", [
        row("网络状态", state),
        row("默认网络", field("default")),
        row("IPv6 网段", field("ipv6"), true),
      ]);
      links("路由表", "net.route_table");
      links("网关", "net.nat", "net.vpn", "net.dc_gateway");
      break;
    case "net.subnet":
      metric("IPv4 网段", field("cidr"), true);
      metric("可用地址数", field("free"));
      count("云服务器", section("云服务器").length, "台");
      count("网卡", section("网卡").length, "张");
      group("网络接入", "graph", [
        vpc,
        row("子网状态", state),
        reference("路由表", "table_ref", "net.route_table"),
        reference("网络 ACL", "acl_ref", "policy.acl"),
        row("IPv6 网段", field("ipv6"), true),
      ]);
      break;
    case "policy.group":
    case "policy.enterprise":
    case "policy.acl": {
      metric("策略类型", kinds[kind]);
      count("入站规则", section("入站规则").length, "条");
      count("出站规则", section("出站规则").length, "条");
      count("绑定对象", section("绑定对象").length);
      const types = new Map<string, number>();
      for (const [, type] of section("绑定对象"))
        types.set(type.text, (types.get(type.text) || 0) + 1);
      group("策略范围", "shield", [
        vpc,
        row("策略状态", state),
        row(
          "已加载绑定",
          Array.from(types, ([name, n]) => name + " × " + n).join("、"),
        ),
        row(
          "方向未知",
          section("方向未知规则").length
            ? section("方向未知规则").length + " 条"
            : "",
        ),
        row("说明", field("remark", "description")),
      ]);
      break;
    }
    case "net.eip": {
      metric("公网地址", field("address"), true);
      metric("地址状态", state);
      metric("带宽上限", quantity("bandwidth_mbps", "Mbps"));
      const binding = section("绑定资源").find(
        (r) => r[2].text === field("attached_id"),
      );
      metric(
        "绑定类型",
        binding
          ? [binding[1].text, binding[1].sub].filter(Boolean).join(" · ")
          : field("attached_type"),
      );
      group("绑定与带宽", "graph", [
        { label: "绑定资源", value: binding?.[0].text, id: binding?.[0].id },
        row("绑定 ID", field("attached_id"), true),
        row("共享带宽 ID", field("shared_bandwidth")),
        row("带宽模式", field("bandwidth_mode")),
        row(
          "计费类型",
          field("billing") !== field("billing_method") && field("billing")
            ? term(field("billing_method"))
            : "",
        ),
      ]);
      break;
    }
    case "net.nat": {
      const pool = asset.fields.pool;
      const multiple = field("pool") && Array.isArray(pool) && pool.length > 1;
      metric(
        "公网地址池",
        multiple ? pool.length + " 个地址" : field("pool"),
        !multiple,
      );
      metric("网关状态", state);
      count("DNAT", section("DNAT 规则").length, "条");
      count("SNAT", section("SNAT 规则").length, "条");
      group("网关配置", "graph", [
        ...net,
        row("公网地址", multiple ? field("pool") : ""),
      ]);
      links("边界防护", "policy.firewall", "policy.boundary");
      break;
    }
    case "lb.instance": {
      const address = field("public_ip", "address", "private_ip", "dns");
      metric("实例状态", state);
      metric(field("public_ip") ? "公网地址" : "服务地址", address, true);
      count("监听器", section("监听器").length);
      count("后端组", section("后端组").length);
      group("接入与转发", "graph", [
        ...net,
        row(
          "私网地址",
          field("private_ip") !== address ? field("private_ip") : "",
          true,
        ),
        row("域名", field("dns") !== address ? field("dns") : "", true),
        row("跨区转发", field("cross_zone")),
        row("访问日志", field("access_log")),
        row("会话保持", field("keep_session")),
      ]);
      links("关联公网 IP", "net.eip");
      links("边缘防护", "edge.waf");
      break;
    }
    case "net.dnat":
    case "net.snat": {
      const endpoint = (side: string) => {
        const ip = field(side + "_ip");
        const port = field(side + "_port");
        if (!ip) return port ? "端口 " + port : "";
        return port
          ? (ip.includes(":") ? "[" + ip + "]" : ip) + ":" + port
          : ip;
      };
      metric("规则状态", state);
      if (kind === "net.dnat") {
        metric("协议", field("protocol").toUpperCase());
        metric("公网入口", endpoint("public"), !!field("public_ip"));
        metric("转换目标", endpoint("private"), !!field("private_ip"));
      } else {
        metric("哪些地址使用此规则", field("source"), true);
        metric("可用的公网出口", field("pool"), true);
      }
      links("所属网关", "net.nat");
      break;
    }
    case "policy.rule":
    case "policy.acl_rule":
    case "policy.firewall_rule": {
      metric("方向", term(field("direction")));
      metric("动作", term(field("action")) || "未提供");
      metric("协议", field("protocol").toUpperCase());
      const start = field("start"),
        end = field("end");
      metric(
        "端口",
        field("port_expr") ||
          (start && end && end !== start ? start + "–" + end : start),
      );
      group("匹配条件", "shield", [
        row("优先级", field("priority", "rule_number")),
        row("地址族", field("family")),
        row(
          "谁发起访问",
          field("source_ip") ||
            (policyDirection(field("direction")) === "in"
              ? field("cidr", "group_ref")
              : ""),
        ),
        row("发起方端口", field("source_port")),
        row(
          "访问谁",
          field("destination_ip", "destination_group") ||
            (policyDirection(field("direction")) === "out"
              ? field("cidr")
              : ""),
        ),
        ...(policyDirection(field("direction")) === "unknown"
          ? [row("网段", field("cidr"))]
          : []),
        row("前缀列表", field("prefix_list")),
        row("备注", field("remark")),
      ]);
      break;
    }
    case "lb.group":
    case "lb.ip_group":
      metric("组类型", kinds[kind]);
      metric("组状态", state);
      metric("目标类型", field("target_type", "type"));
      count("成员", section("组内成员").length);
      group("健康检查", "shield", [
        row("健康检查", field("check_enabled")),
        row("检查端口", field("check_port")),
        row("检查间隔", field("interval")),
      ]);
      break;
    case "net.eni":
      metric("私网地址", field("primary_ip", "private_ip"), true);
      metric("网卡状态", state);
      metric("MAC 地址", field("mac"), true);
      metric("端口安全", field("port_security"));
      group("挂载配置", "graph", [
        reference("挂载主机", "instance_ref", "compute.instance"),
        row("随实例释放", field("delete_on_release")),
        row("IPv6 地址", field("ipv6")),
      ]);
      links("绑定安全组", "policy.group", "policy.enterprise");
      links("关联公网 IP", "net.eip");
      break;
    case "net.route_table":
      metric("路由表类型", field("type"));
      count("路由条目", related("net.route").length, "条");
      count("关联子网", related("net.subnet").length);
      break;
    case "data.database":
    case "data.cache":
    case "data.mongodb": {
      const engine =
        field("engine") ||
        (kind === "data.cache"
          ? "Redis"
          : kind === "data.mongodb"
            ? "MongoDB"
            : product.replace(/^RDS /, ""));
      metric("实例状态", state);
      metric(
        "引擎版本",
        [engine, field("engine_version")].filter(Boolean).join(" "),
      );
      if (field("shards")) metric("分片数", field("shards"));
      else if (field("node_count")) metric("节点数", field("node_count"));
      else count("服务节点", section("服务节点").length);
      const memory =
        quantity("ram_gb", "GB") ||
        quantity("ram_mb", "MB") ||
        quantity("memory_gb", "GB");
      const cpu = quantity("cpu_count", "核") || quantity("cpu_total", "核");
      if (cpu || memory)
        metric(
          cpu && memory ? "CPU / 内存" : cpu ? "CPU" : "内存",
          [cpu, memory].filter(Boolean).join(" · "),
        );
      else if (field("port")) metric("服务端口", field("port"));
      else if (field("max_connections"))
        metric("最大连接数", field("max_connections"));
      // Do not assume the same capacity unit on both providers.
      const storage = quantity("storage_gb", "GB") || quantity("storage_space");
      const capacity = quantity("capacity");
      const untyped = (key: string) =>
        field(key) && !asset.field_meta?.[key]?.unit;
      group("实例配置", "disk", [
        row("实例规格", field("sku")),
        row("架构", field("architecture", "category", "type")),
        row(
          untyped("db_memory") ? "内存原值" : "内存",
          !memory ? quantity("db_memory") : "",
        ),
        row(
          untyped("storage_space") && !field("storage_gb")
            ? "存储原值"
            : "存储容量",
          storage,
        ),
        row("存储类型", field("disk_type", "storage_type")),
        row("存储引擎", field("storage_engine")),
        row(untyped("capacity") ? "容量原值" : "容量", capacity),
        row(
          untyped("capacity_used") ? "已用原值" : "已用容量",
          quantity("capacity_used"),
        ),
        row("副本数", field("replica_count")),
        row("多可用区", field("multi_az")),
        row("字符集", field("character_set")),
        row("公网访问", term(field("public_access"))),
      ]);
      break;
    }
    default: {
      for (const m of data.metrics) {
        if (
          [
            "云资源 ID",
            "VPC",
            "子网",
            "项目",
            "可用区",
            "地域",
            "创建时间",
            "到期时间",
            "计费方式",
            "删除保护",
          ].includes(m.sub)
        )
          continue;
        let caption = m.sub;
        if (caption === "原始状态") caption = "运行状态";
        if (caption === "容器运行时" && kind === "compute.function")
          caption = "运行环境";
        if (caption === "备份保留天数" && kind === "log.topic")
          caption = "日志保留天数";
        metric(
          caption,
          ["节点角色", "网络类型", "读写模式"].includes(m.sub)
            ? term(m.text)
            : m.text,
          ["公网地址", "私网地址", "域名", "地址段", "地址"].includes(m.sub),
        );
      }
      const properties = [
        "description",
        "remark",
        "architecture",
        "network_type",
        "billing_method",
        "check_type",
        "db_role",
        "storage_type",
        "health_check",
        "role",
        "address",
        "private_ip",
        "public_ip",
        "domain",
        "protocol",
        "port",
        "source_ip",
        "destination_ip",
      ];
      const secondary = properties
        .filter((k) => field(k) && !metrics.some((m) => m.sub === labels[k]))
        .slice(0, 5)
        .map((k) => row(labels[k] || k, field(k)));
      group("资源配置", "settings", secondary);
    }
  }
  group("计费与生命周期", "calendar", lifecycle, host);
  if (!host) {
    // Pack short attribute lists into the identity grid instead of leaving sparse columns.
    for (let i = groups.length - 1; i > 0; i--) {
      if (groups[i].rows.length <= 2)
        groups[0].rows.push(...groups.splice(i, 1)[0].rows);
    }
    if (!metrics.length) metric("资源类型", kinds[kind] || product);
  }
  return { groups, metrics, focus };
}
