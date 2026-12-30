import type { Section } from "./detail";

export function resourceIcon(kind: string) {
  switch (kind.split(".")[0]) {
    case "compute":
      return "server";
    case "k8s":
      return "stack";
    case "policy":
    case "tls":
      return "shield";
    case "storage":
    case "data":
    case "mq":
      return "disk";
    case "net":
    case "lb":
    case "dns":
    case "edge":
      return "graph";
    default:
      return "box";
  }
}

type Category = [string, ...string[]];
const rules: Category = ["安全规则", "入站规则", "出站规则", "方向未知规则"];
const traffic: Category = ["监听与转发", "负载均衡与入口", "监听器"];
const targets: Category = ["后端与健康", "后端组", "组内成员", "健康检查"];
const network: Category = ["计算与网卡", "云服务器", "网卡"];
const services: Category = ["应用与数据", "应用与数据服务", "文件挂载"];
const routes: Category = ["路由与互联", "路由表", "路由与下一跳", "网络互联"];
const security: Category[] = [
  rules,
  ["绑定与引用", "绑定对象", "组引用"],
  network,
];
const databases: Category[] = [
  ["连接与节点", "连接端点", "服务节点", "实例节点"],
  ["备份与参数", "备份计划", "实例参数"],
  ["域名解析", "域名解析候选"],
];
const layouts: Record<string, Category[]> = {
  "compute.instance": [
    ["网络与网卡", "网卡", "NAT 候选路径", "路由与下一跳"],
    ["负载均衡", "负载均衡与入口", "伸缩组接入"],
    rules,
    ["存储", "云盘与快照", "文件挂载"],
    ["集群与伸缩", "节点池", "伸缩组与主机"],
  ],
  "net.vpc": [
    ["子网与路由", "子网清单", "路由表", "路由与下一跳"],
    network,
    ["网络服务", "网关与负载均衡", "网络互联"],
    ["访问控制", "访问控制"],
    services,
  ],
  "net.subnet": [
    network,
    routes,
    ["访问控制", "访问控制", ...rules.slice(1)],
    ["网络服务", "网关与负载均衡"],
    services,
  ],
  "policy.group": security,
  "policy.enterprise": security,
  "policy.acl": [rules, ["关联子网", "绑定对象"]],
  "net.eip": [
    ["公网绑定", "绑定资源"],
    traffic,
    targets,
    ["地址转换", "NAT 候选路径"],
    ["域名解析", "域名解析候选"],
    network,
  ],
  "net.nat": [
    ["地址转换", "DNAT 规则", "SNAT 规则"],
    ["候选路径", "NAT 候选路径"],
    routes,
  ],
  "lb.instance": [
    traffic,
    targets,
    rules,
    ["域名与伸缩", "域名解析候选", "伸缩组接入", "伸缩组与主机"],
  ],
  "data.database": databases,
  "data.cache": databases,
  "data.mongodb": databases,
};

export function detailGroups(kind: string, sections: Section[]) {
  // A new detail table always remains reachable, even before a custom layout exists.
  const unplaced = new Map(sections.map((s) => [s.title, s]));
  const groups: { label: string; sections: Section[] }[] = [];
  for (const [label, ...titles] of layouts[kind] || []) {
    const matched: Section[] = [];
    for (const title of titles) {
      const section = unplaced.get(title);
      if (section) matched.push(section);
      unplaced.delete(title);
    }
    if (matched.length) groups.push({ label, sections: matched });
  }
  if (unplaced.size)
    groups.push({
      label: groups.length ? "其他配置" : "关联配置",
      sections: [...unplaced.values()],
    });
  groups.push({ label: "直接关联", sections: [] });
  return groups;
}

// Only offer path pagination for tables that use these paths. Topology still
// paginates all paths, including those absent from the configuration tables.
const tablePaths: Record<string, string[]> = {
  文件挂载: ["文件挂载"],
  函数依赖: ["函数依赖"],
  日志归属: ["日志归属"],
  实例参数: ["实例配置"],
  备份计划: ["实例配置"],
  伸缩组与主机: ["伸缩成员"],
  伸缩组接入: ["伸缩接入"],
  域名解析候选: ["解析候选"],
  负载均衡与入口: ["负载转发", "监听规则", "后端健康"],
  健康检查: ["后端健康"],
  "NAT 候选路径": ["DNAT 候选", "SNAT 候选"],
  路由与下一跳: ["路由配置", "路由候选"],
  云盘与快照: ["存储依赖"],
  集群节点: ["容器归属"],
};
export function visiblePaths(
  kind: string,
  sections: Section[],
  remaining: string[],
) {
  const relevant = new Set(sections.flatMap((s) => tablePaths[s.title] || []));
  if (
    !["policy.group", "policy.enterprise", "policy.acl"].includes(kind) &&
    sections.some((s) => rules.includes(s.title))
  ) {
    relevant.add("安全策略");
    relevant.add("子网策略");
  }
  return remaining.filter((t) => relevant.has(t));
}

export function visibleColumns(section: Section, current: string): Section {
  // Hide only columns that contribute no value for any loaded row.
  const indexes = section.columns
    .map((_, i) => i)
    .filter((i) =>
      section.rows.some((row) => {
        const c = row[i];
        return c?.sub || (c?.text && c.text !== "—" && c.id !== current);
      }),
    );
  if (!indexes.length || indexes.length === section.columns.length)
    return section;
  return {
    ...section,
    columns: indexes.map((i) => section.columns[i]),
    rows: section.rows.map((row) => indexes.map((i) => row[i])),
  };
}
