"use strict";
const $ = (s) => document.querySelector(s);
const esc = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (s) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        s
      ],
  );
const fmt = (v) =>
  esc(
    Array.isArray(v)
      ? v.map((i) => i ?? "—").join("、")
      : v === false
        ? "否"
        : v === true
          ? "是"
          : v,
  ) || "—";
const paths = {
  box: "M12 2 2 7v10l10 5 10-5V7L12 2M2 7l10 5 10-5M12 22V12M7 4.5l10 5",
  stack: "M2 7l10-5 10 5-10 5L2 7m0 5 10 5 10-5M2 17l10 5 10-5",
  graph: "M9 3h6v5H9zM2 16h6v5H2zM16 16h6v5h-6zM12 8v4M5 16v-4h14v4",
  time: "M3 11a9 9 0 1 1 2 7M3 5v6h6m3-4v6l3 2",
  shield: "M12 2 3 6v6q1 6 9 10 8-4 9-10V6L12 2M8 11l3 3 5-5",
  settings: "M15 6a3 3 0 1 1 0 .1M2 6h13m6 0h1M3 17a3 3 0 1 1 0 .1M9 17h13",
  server: "M3 3h18v7H3zM3 14h18v7H3zM7 6.5h.01M7 17.5h.01M11 6.5h3M11 17.5h3",
  cloud: "M6 19a5 5 0 1 1 .7-10A7 7 0 0 1 20 11a4 4 0 0 1-1 8H6",
  disk: "M3 6a9 3 0 1 0 18 0 9 3 0 1 0-18 0M3 6v12a9 3 0 0 0 18 0V6M3 12a9 3 0 0 0 18 0",
  search: "M3 10a7 7 0 1 0 14 0 7 7 0 1 0-14 0M15 15l6 6",
  reload: "M21 4v6h-6M3 20v-6h6M4 8a9 9 0 0 1 16 1M20 16a9 9 0 0 1-16-1",
  right: "m9 5 7 7-7 7",
  left: "m15 5-7 7 7 7",
  arrow: "M21 12H4M11 5l-7 7 7 7",
  menu: "M3 6h18M3 12h18M3 18h18",
  exit: "M11 3H4v18h7M9 12h13m-5-5 5 5-5 5",
};
const icon = (k) =>
  `<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${paths[k]}"/></svg>`;
const logo = `<svg viewBox="0 0 36 36" aria-hidden="true"><path fill="#79bfff" d="M18 1 34 9 18 17 2 9Z"/><path fill="#3a7fff" d="M2 12 18 20 34 12 34 19 18 27 2 19Z"/><path fill="#40dbca" d="M2 22 18 30 34 22 34 28 18 36 2 28Z"/></svg>`;
function cloud(s) {
  return `<svg viewBox="0 0 24 24" aria-hidden="true">${s.provider === "baidu" ? '<path fill="#367dff" d="M6 20A6 6 0 0 1 5 8a7.5 7.5 0 0 1 14.3 1A5.6 5.6 0 0 1 18 20Z"/><path fill="none" stroke="white" stroke-width="2" d="m7 14 5-6 5 6H7"/>' : '<path fill="#1a63ff" d="M12 2 21 18 15 18 9 7Z"/><path fill="#19b8f4" d="M8 9 14 20 2 20Z"/>'}</svg>`;
}
const kinds = {
  "compute.instance": "云服务器",
  "storage.disk": "云盘",
  "storage.snapshot": "快照",
  "k8s.cluster": "容器集群",
  "k8s.node": "集群节点",
  "k8s.pool": "节点池",
  "net.vpc": "私有网络",
  "net.subnet": "子网",
  "net.eni": "弹性网卡",
  "net.eip": "弹性公网 IP",
  "net.nat": "NAT 网关",
  "net.snat": "SNAT 规则",
  "net.dnat": "DNAT 规则",
  "policy.group": "安全组",
  "policy.rule": "安全组规则",
  "lb.instance": "负载均衡",
  "lb.listener": "监听器",
  "lb.group": "服务器组",
  "lb.ip_group": "IP 组",
  "lb.member": "后端成员",
  "lb.ip_member": "IP 成员",
  "lb.rule": "转发规则",
};
const labels = {
  name: "资源名称",
  native_id: "云资源 ID",
  hostname: "主机名",
  state: "原始状态",
  zone: "可用区",
  sku: "实例规格",
  vcpus: "虚拟 CPU",
  memory: "内存",
  os_name: "操作系统",
  os_version: "系统版本",
  arch: "系统架构",
  image_ref: "镜像 ID",
  billing: "计费方式",
  created_at: "创建时间",
  expires_at: "到期时间",
  deletion_protection: "删除保护",
  vpc_ref: "VPC",
  eni_refs: "网卡",
  subnet_ref: "子网",
  volume_refs: "云盘",
  private_ip: "私网地址",
  public_ip: "公网地址",
  org_group: "资源组",
  project: "项目",
  size: "容量",
  class: "存储类型",
  instance_ref: "实例引用",
  source_snapshot: "源快照",
  volume_ref: "源云盘",
  system_role: "磁盘角色",
  version: "集群版本",
  phase: "阶段",
  cluster_ref: "集群",
  pool_ref: "节点池",
  role: "节点角色",
  desired: "期望副本",
  min: "最小副本",
  max: "最大副本",
  virtual: "虚拟节点",
  machine_type: "底层机型",
  cidr: "地址段",
  ipv6: "IPv6 网段",
  default: "默认网络",
  free: "可用地址数",
  mac: "MAC 地址",
  primary: "主地址标识",
  groups: "安全组",
  address: "地址",
  pool: "公网地址池",
  attached_id: "绑定 ID",
  attached_type: "绑定类型",
  public_port: "公网端口",
  private_port: "私网端口",
  source: "源地址段",
  direction: "方向",
  protocol: "协议",
  port_expr: "端口范围",
  start: "起始端口",
  end: "结束端口",
  group_ref: "组引用",
  ip_group_ref: "IP 组引用",
  action: "动作",
  priority: "优先级",
  source_ip: "源 IP",
  destination_ip: "目的 IP",
  family: "地址族",
  prefix_list: "前缀列表",
  port: "端口",
  lb_ref: "负载均衡 ID",
  target_type: "后端类型",
  target_ref: "目标 ID",
  weight: "权重",
  value: "条件值",
  condition: "匹配条件",
  domain: "域名",
  url: "路径",
  backend_port: "后端端口",
};
const nav = {
  list: ["资产台账", "stack"],
  graph: ["关系拓扑", "graph"],
  runs: ["采集记录", "time"],
  access: ["我的权限", "shield"],
};
const offline = window.CMDB_SNAPSHOT;
let me,
  scopes,
  active,
  epoch = 0,
  graphEdges = [],
  focused,
  query = "",
  scope = "",
  kind = "",
  page = 1;
const limit = 8;
const date = (s) =>
  s
    ? new Date(s)
        .toLocaleString("sv-SE", { timeZone: "Asia/Shanghai" })
        .slice(0, 16)
    : "—";
const can = (id, action) => scopes[id].actions.includes(action);
const nameOf = (s) => (s.provider === "baidu" ? "百度智能云" : "火山引擎");
function glyph(type) {
  const [symbol, tone] = {
    compute: ["server", ""],
    storage: ["disk", "orange"],
    net: ["graph", "green"],
    lb: ["stack", "violet"],
    k8s: ["box", "violet"],
    policy: ["shield", "green"],
  }[type.split(".")[0]] || ["box", ""];
  return `<span class="icon ${tone}">${icon(symbol)}</span>`;
}
function badge(row) {
  if (row.missing) return '<span class="pill bad">待复核</span>';
  const state = row.state?.toLowerCase() || "";
  const name = {
    running: "运行中",
    active: "可用",
    available: "可用",
    stopped: "已停止",
    inuse: "使用中",
    complete: "已完成",
    failed: "失败",
  }[state];
  return state
    ? `<span class="pill ${["running", "available", "active", "inuse", "complete"].includes(state) ? "good" : state === "failed" ? "bad" : ""}">${esc(name || row.state)}</span>`
    : '<span class="sub">—</span>';
}
function toast(text) {
  $(".toast")?.remove();
  document.body.insertAdjacentHTML(
    "beforeend",
    `<div class="toast" role="status">${esc(text)}</div>`,
  );
  const el = $(".toast");
  setTimeout(() => el.remove(), 2400);
}
async function api(path, method = "GET") {
  if (offline) {
    if (path.startsWith("resources?")) {
      const filter = new URLSearchParams(path.split("?")[1]),
        scope = Number(filter.get("scope")),
        kind = filter.get("kind"),
        page = Number(filter.get("page")),
        limit = Number(filter.get("limit")),
        query = filter.get("q") || "";
      const rows = offline.items.filter(
        (r) =>
          (!scope || r.scope == scope) &&
          (!query ||
            [
              r.native_id,
              r.name,
              r.product,
              JSON.stringify(offline["resources/" + r.id].fields),
            ]
              .join(" ")
              .toLowerCase()
              .includes(query.toLowerCase())),
      );
      return {
        items: rows
          .filter((r) => !kind || r.kind == kind)
          .slice((page - 1) * limit, page * limit),
        counts: rows.map((r) => ({ scope_id: r.scope, kind: r.kind, n: 1 })),
      };
    }
    return offline[path];
  }
  const options = { method };
  if (method == "POST")
    options.headers = { "X-CSRFToken": $("#logout input").value };
  const response = await fetch("/v1/" + path, options);
  if (response.status === 401) {
    location.href = "/login/";
    throw Error("登录已到期");
  }
  if (!response.ok)
    throw Error(
      (await response.json().catch(() => null))?.error ||
        "读取失败，请稍后再试",
    );
  return response.json();
}
function shell(view) {
  const links = (links) =>
    links
      .filter(
        (k) =>
          k !== "runs" ||
          me.scopes.some((s) => s.actions.includes("coverage.read")),
      )
      .filter(
        (k) =>
          k !== "graph" ||
          me.scopes.some((s) => s.actions.includes("relation.read")),
      )
      .map(
        (k) =>
          `<a class="nav ${view === k ? "active" : ""}" href="#${k}">${icon(nav[k][1])}${nav[k][0]}</a>`,
      )
      .join("");
  $("#app").innerHTML =
    `<aside><a class="brand" href="#list">${logo}CMDB <small>v0.4</small></a><div class="label">资产管理</div>${links(["list", "graph", "runs"])}<div class="label">系统管理</div>${links(["access"])}
 ${me.admin && !offline ? `<a class="nav" href="/admin/">${icon("settings")}管理后台</a>` : ""}
 <div class="bottom"><div class="label">云账号</div>${me.scopes.map((s) => `<button class="cloud" data-scope="${s.id}">${cloud(s)}${nameOf(s)}<span>${esc(s.name)}</span></button>`).join("")}</div></aside>
 <div class="mask" data-menu></div><header><div class="crumb"><button class="mobile" data-menu aria-label="菜单">${icon("menu")}</button>云资源管理 ${icon("right")}<b>${nav[view][0]}</b></div>
 <div class="row">${me.scopes.some((s) => s.demo) ? `<span class="sub">${offline ? "离线演示" : "含合成数据"}</span>` : ""}
 <a href="#access" class="user"><span class="avatar">${esc(me.name[0])}</span>${esc(me.name)}</a>${offline ? "" : `<button form="logout" aria-label="退出登录" title="退出登录">${icon("exit")}</button>`}</div></header><main></main>`;
}
function stats(counts) {
  const total = counts.reduce((a, c) => a + c.n, 0);
  const servers = counts
    .filter((c) => c.kind === "compute.instance")
    .reduce((a, c) => a + c.n, 0);
  return `<div class="stats">${[
    ["资源总数", total, "box", ""],
    ["云服务器", servers, "server", "violet"],
    ["资源类型", new Set(counts.map((c) => c.kind)).size, "stack", "green"],
    [
      "云账号",
      new Set(
        me.scopes
          .filter((s) => !scope || s.id == scope)
          .map((s) => s.provider + s.account),
      ).size,
      "cloud",
      "orange",
    ],
  ]
    .map(
      ([name, n, ic, tone]) =>
        `<div class="stat"><span class="icon ${tone}">${icon(ic)}</span><div><small>${name}</small><b>${n.toLocaleString()}</b></div></div>`,
    )
    .join("")}</div>`;
}
function rowHTML(r) {
  const s = scopes[r.scope];
  return `<tr data-open="${r.id}"><td><a class="pair" href="#detail/${r.id}">${glyph(r.kind)}<div><strong>${esc(r.name)}</strong><small class="mono">${esc(r.native_id)}</small></div></a></td>
 <td class="wide">${kinds[r.kind]}<small>${esc(r.product)}</small></td>
 <td><div class="provider">${cloud(s)}${nameOf(s)}</div><small>${esc(s.name)} · ${esc(s.region)}</small></td>
 <td class="compact mono">${fmt(r.address)}${r.cpu ? `<small>${fmt(r.cpu)} 核 · ${fmt(r.memory)} ${esc(r.unit)}</small>` : ""}</td>
 <td class="wide">${badge(r)}</td><td class="optional sub">${date(r.observed)}</td>
 <td><a class="link row" href="#detail/${r.id}">详情 ${icon("right")}</a></td></tr>`;
}
function pager(total) {
  const pages = Math.max(1, Math.ceil(total / limit));
  let mid = Math.max(1, Math.min(page - 2, pages - 4));
  return `<div class="page spread"><span>共 ${total} 项</span><div class="row"><button data-page="${page - 1}" aria-label="上一页" ${page <= 1 ? "disabled" : ""}>${icon("left")}</button>${Array.from({ length: Math.min(5, pages) }, (_, i) => `<button data-page="${mid + i}" class="${mid + i === page ? "selected" : ""}">${mid + i}</button>`).join("")}<button data-page="${page + 1}" aria-label="下一页" ${page >= pages ? "disabled" : ""}>${icon("right")}</button></div></div>`;
}
async function list(token) {
  const { items, counts } = await api(
    "resources?" +
      new URLSearchParams({ page, limit, q: query, scope: scope || 0, kind }),
  );
  if (token !== epoch) return;
  const n = counts
    .filter((c) => !kind || c.kind === kind)
    .reduce((a, c) => a + c.n, 0);
  const select = (id, options, value) =>
    `<select aria-label="${id === "scope" ? "云账号" : "资源类型"}" id="${id}">${options.map(([v, t]) => `<option value="${v}" ${v == value ? "selected" : ""}>${esc(t)}</option>`).join("")}</select>`;
  const focus = document.activeElement?.id === "query",
    pos = focus ? $("#query").selectionStart : 0;
  $("main").innerHTML =
    `<div class="heading"><div><h1>资产台账</h1></div><div class="row">
 ${me.scopes.some((s) => s.actions.includes("coverage.read")) ? `<a href="#runs" class="btn">${icon("time")}采集记录</a>` : ""}
 <button class="primary" data-refresh>${icon("reload")}刷新</button></div></div>
 ${stats(counts)}
 <section class="panel"><div class="filters"><h2>资源清单</h2><label class="search">${icon("search")}<input id="query" type="search" maxlength="100" value="${esc(query)}" placeholder="搜索名称、ID、IP 或属性" aria-label="搜索资源"><kbd>/</kbd></label>
 ${select("scope", [["", "全部云账号"], ...me.scopes.map((s) => [s.id, nameOf(s) + " · " + s.name + " / " + s.region])], scope)}
 ${select("kind", [["", "全部资源类型"], ...Object.entries(kinds)], kind)}
 <button class="link wide" data-reset>重置</button></div>
 <div class="scroll"><table><thead><tr><th>资源名称 / ID</th><th class="wide">资源类型</th><th>云厂商 / 账号</th><th class="compact">地址 / 规格</th><th class="wide">状态</th><th class="optional">最近采集</th><th>操作</th></tr></thead><tbody>${items.map(rowHTML).join("")}</tbody></table></div>${!items.length ? '<div class="empty">没有符合条件的资源　<button class="link" data-reset>清空筛选</button></div>' : ""}${pager(n)}</section>`;
  if (focus) {
    $("#query").focus();
    $("#query").setSelectionRange(pos, pos);
  }
}
function graphMarkup(r, edges, more) {
  const node = (e) =>
    `<a href="#graph/${e.resource.id}" class="node ${e.out ? "out" : "in"}"><em>${esc(e.relation)}</em><b>${esc(e.resource.name)}</b><small>${kinds[e.resource.kind]} · ${esc(e.resource.native_id)}</small></a>`;
  return `<div class="spread pad"><b>引用当前资源</b><span class="sub">点击节点展开关联</span><b>当前资源引用</b></div>
 <div class="scroll"><div class="graph"><svg id="wires" aria-hidden="true"></svg>
 <div>${
   edges
     .filter((e) => !e.out)
     .map(node)
     .join("") || "<small>暂无反向引用</small>"
 }</div>
 <div class="node center"><small>${kinds[r.kind]} · ${esc(r.product)}</small><h2>${esc(r.name)}</h2><small>${esc(r.native_id)}</small></div>
 <div>${
   edges
     .filter((e) => e.out)
     .map(node)
     .join("") || "<small>暂无正向引用</small>"
 }</div>
 </div></div>${more ? '<div class="pad"><button class="btn" data-more>加载更多关联</button></div>' : ""}
 ${r.unresolved?.length ? `<div class="pad">待核实引用 ${r.unresolved.map((u) => esc(u.relation + " · " + u.native_id)).join(" / ")}</div>` : ""}`;
}
function wires() {
  const svg = $("#wires");
  if (!svg) return;
  const c = $(".center").getBoundingClientRect(),
    p = svg.getBoundingClientRect();
  svg.innerHTML =
    '<defs><marker id="arrow" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto"><path d="M0 0 7 3.5 0 7Z" fill="#83a1d7"/></marker></defs>' +
    Array.from(document.querySelectorAll(".node:not(.center)"))
      .map((el) => {
        const a = el.getBoundingClientRect();
        const [from, to] = el.classList.contains("out") ? [c, a] : [a, c];
        const x = from.right - p.left,
          y = from.top - p.top + from.height / 2,
          u = to.left - p.left,
          v = to.top - p.top + to.height / 2;
        return `<path fill="none" d="M${x} ${y} C${(x + u) / 2} ${y},${(x + u) / 2} ${v},${u - 2} ${v}" stroke="#83a1d7" stroke-width="1.65" marker-end="url(#arrow)"/>`;
      })
      .join("");
}
function attributes(r) {
  return `<div class="pad"><div class="spread"><h2>配置与归属</h2><small>采集批次 #${r.batch}</small></div>
 <dl>${Object.entries(r.fields)
   .map(([k, v]) => {
     const src = r.sources?.[k];
     const unit =
       src?.unit ||
       (k === "memory"
         ? r.unit
         : k === "size"
           ? scopes[r.scope].provider === "baidu"
             ? "GB"
             : "GiB"
           : "");
     return `<div><dt>${esc(labels[k] || k)}</dt><dd>${fmt(v)} ${esc(unit)} ${r.retained.includes(k) ? "<small>上次有效值</small>" : ""}${src ? `<a href="${esc(src.url)}" target="_blank" rel="noopener noreferrer" title="${esc(src.label)}">${esc(src.path)} ↗</a>` : ""}</dd></div>`;
   })
   .join("")}</dl></div>`;
}
function historyHTML(list) {
  return (
    list
      .map(
        ({
          batch,
          time,
          changes: c,
        }) => `<div class="pad"><h3>批次 #${batch} · ${date(time)}</h3><p>${esc(c.event || "资源变化")}</p>
 ${Object.entries(c.fields || {})
   .map(([k, [a, b]]) => `<p>${esc(labels[k] || k)}　${fmt(a)} → ${fmt(b)}</p>`)
   .join("")}
 ${c.added?.length ? `<p>新增 ${c.added.length} 条关联</p>` : ""}
 ${c.removed?.length ? `<p>移除 ${c.removed.length} 条关联</p>` : ""}</div>`,
      )
      .join("") || '<div class="empty">暂无变化</div>'
  );
}
async function detail(tab, id, token) {
  if (!id) {
    const eligible =
      me.scopes.find(
        (s) => s.actions.includes("relation.read") && (!scope || s.id == scope),
      ) || me.scopes.find((s) => s.actions.includes("relation.read"));
    if (!eligible) throw Error("没有拓扑查看权限");
    if (
      focused &&
      can(focused.scope, "relation.read") &&
      focused.scope === eligible.id
    )
      id = focused.id;
    else
      id = (
        await api(`resources?scope=${eligible.id}&page=1&limit=1`)
      ).items.find((r) => can(r.scope, "relation.read"))?.id;
    if (!id) throw Error("当前范围没有可用资源");
    if (epoch === token) location.replace("#graph/" + id);
    return;
  }
  if (!/^[a-f0-9-]{36}$/.test(id)) throw Error("无效资源编号");
  const r = await api("resources/" + id);
  if (!r) throw Error("未找到资源");
  const s = scopes[r.scope],
    allowed = (key) => can(r.scope, key);
  const tabs = [
    ["detail", "资源详情", true],
    ["graph", "关系拓扑", allowed("relation.read")],
    ["changes", "变更记录", allowed("asset.history.read")],
  ].filter((x) => x[2]);
  if (!tabs.some((x) => x[0] === tab)) throw Error("未授权");
  let html;
  if (tab === "graph") {
    const res = await api(`resources/${id}/relations`);
    if (epoch !== token) return;
    graphEdges = res.items;
    html = graphMarkup(r, graphEdges, res.more);
  } else if (tab === "changes")
    html = historyHTML((await api(`resources/${id}/changes`)).items);
  else html = pathsHTML(r) + attributes(r);
  if (epoch !== token) return;
  focused = r;
  $("main").innerHTML =
    `<a class="back" href="#list">${icon("arrow")}返回资产台账</a>
 <div class="heading detail">${glyph(r.kind)}<div><h1>${esc(r.name)}</h1><p>${nameOf(s)} / ${esc(s.name)} / ${esc(s.region)}　·　${kinds[r.kind]} ${esc(r.product)}</p></div>${badge(r)}</div>
 ${r.missing ? '<div class="note">本轮未采到此资源，下方显示最后一次有效配置。</div>' : ""}
 <section class="panel"><div class="tabs">${tabs.map(([k, n]) => `<a class="${k === tab ? "active" : ""}" href="#${k}/${id}">${n}</a>`).join("")}</div><div id="section">${html}</div></section>`;
  if (tab === "graph")
    requestAnimationFrame(() => {
      if (!$(".graph")) return;
      const p = $(".graph").parentElement;
      p.scrollLeft = (p.scrollWidth - p.clientWidth) / 2;
      wires();
    });
}
async function runs(token) {
  const { items } = await api("runs");
  if (token !== epoch) return;
  $("main").innerHTML =
    `<div class="heading"><h1>采集记录</h1><button class="btn" data-refresh>${icon("reload")}刷新</button></div>
 ${me.scopes
   .filter((s) => s.replay && !offline)
   .map(
     (s) =>
       `<div class="note spread">${nameOf(s)} · ${esc(s.name)}<button class="link" data-replay="${s.id}">重新回放合成数据</button></div>`,
   )
   .join("")}
 <section class="panel"><div class="pad"><h2>最近批次</h2><p class="sub">时间按北京时间显示。展开批次可查看各读取操作的页数、返回条数及官方说明。</p></div>
 ${
   items
     .map(
       (
         r,
       ) => `<details><summary>${badge({ state: r.status })} #${r.batch}　${nameOf(scopes[r.scope])} · ${esc(scopes[r.scope].name)}　${date(r.started)}　${Object.keys(r.counts).length} 项读取操作 ${esc(r.error)}</summary>
 <table><thead><tr><th>接口</th><th>页数</th><th>记录数</th></tr></thead><tbody>${Object.entries(
   r.counts,
 )
   .map(
     ([k, c]) =>
       `<tr><td><a href="${esc(c.url)}" target="_blank" rel="noreferrer">${esc(c.label)} · ${esc(k)} ↗</a></td><td>${c.pages}</td><td>${c.records}</td></tr>`,
   )
   .join("")}</tbody></table></details>`,
     )
     .join("") || '<div class="empty">暂无采集记录</div>'
 }</section>`;
}
function access() {
  $("main").innerHTML =
    `<div class="heading"><h1>我的权限</h1></div><div class="panel">${
      me.scopes
        .map(
          (s) =>
            `<section class="pad"><h2>${cloud(s)} ${nameOf(s)} / ${esc(s.name)}</h2><p>${esc(s.account)} · ${esc(s.region)} ${s.demo ? "· 合成数据" : ""}</p><div class="chips">${s.actions
              .filter((a) => !offline || a !== "cloud.sync.run")
              .map(
                (a) => `<span title="${esc(a)}">${esc(me.actions[a])}</span>`,
              )
              .join("")}</div></section>`,
        )
        .join("") || '<div class="empty">暂无授权范围，请联系平台管理员。</div>'
    }</div>`;
}
async function render(reload = false) {
  const token = ++epoch;
  try {
    const [route, id] = location.hash.slice(1).split("/");
    const view = ["graph", "access", "runs"].includes(route) ? route : "list";
    if (!me || reload) {
      const current = await api("me/permissions");
      if (token !== epoch) return;
      me = current;
      scopes = Object.fromEntries(me.scopes.map((s) => [s.id, s]));
    }
    if (active !== view || reload) {
      shell(view);
      active = view;
    }
    if (!me.scopes.length || view === "access") access();
    else if (view === "runs") await runs(token);
    else if (["changes", "detail", "graph"].includes(route))
      await detail(route, id, token);
    else await list(token);
  } catch (err) {
    if (epoch === token) {
      $("main").innerHTML =
        `<div class="panel empty">${esc(err.message)}　<a href="#list">返回台账</a>　<button class="link" data-refresh>重试</button></div>`;
    }
  }
}
function reset() {
  kind = scope = query = "";
  page = 1;
}
document.addEventListener("click", async (e) => {
  const button = e.target.closest("button");
  const b = button?.dataset || {};
  if ("menu" in b || e.target.matches(".mask")) {
    document.body.classList.toggle("open");
    return;
  }
  document.body.classList.remove("open");
  if ("refresh" in b) {
    await render(true);
    return;
  }
  if ("more" in b) {
    const token = epoch;
    try {
      const result = await api(
        `resources/${focused.id}/relations?offset=${graphEdges.length}`,
      );
      if (epoch !== token) return;
      graphEdges.push(...result.items);
      $("#section").innerHTML = graphMarkup(focused, graphEdges, result.more);
      wires();
    } catch (err) {
      toast(err.message);
    }
    return;
  }
  if (b.replay) {
    button.disabled = true;
    try {
      await api("scopes/" + b.replay + "/replay", "POST");
      await render(true);
      toast("合成数据已更新");
    } catch (err) {
      toast(err.message);
    } finally {
      button.disabled = false;
    }
    return;
  }
  if (b.page) {
    page = Number(b.page);
    render();
    return;
  }
  if ("reset" in b || b.scope) {
    reset();
    scope = b.scope || "";
    location.hash = "#list";
    render();
    return;
  }
  const row = e.target.closest("[data-open]");
  if (row) location.hash = "detail/" + row.dataset.open;
});
document.addEventListener("change", (e) => {
  if (e.target.id === "scope" || e.target.id === "kind") {
    scope = $("#scope").value;
    kind = $("#kind").value;
    page = 1;
    render();
  }
});
let timer;
document.addEventListener("input", (e) => {
  if (e.target.id !== "query" || e.isComposing) return;
  query = e.target.value;
  page = 1;
  clearTimeout(timer);
  timer = setTimeout(render, 180);
});
document.addEventListener("keydown", (e) => {
  if (e.key === "/" && $("#query") && document.activeElement !== $("#query")) {
    e.preventDefault();
    $("#query").focus();
  }
  if (e.key === "Escape") document.body.classList.remove("open");
});
window.addEventListener("resize", wires);
window.addEventListener("hashchange", () => {
  window.scrollTo(0, 0);
  render(true);
});
render();
function pathsHTML(r) {
  if (!r.summary?.length) return "";
  const rows = r.summary.map((row) =>
    row.more
      ? `<div class="sub">仅显示前 60 条，可在关系拓扑中查看其余关联。</div>`
      : `<div class="trail"><small>${esc(row.title)}</small><div>${row.items.map((a) => `<a href="#detail/${a.id}"><em>${esc(a.product)}</em>${esc(a.name)}</a>`).join(icon("right"))}</div></div>`,
  );
  return `<div class="pad"><h2>关联资源</h2>${rows.join("")}</div>`;
}
