export interface Scope {
  id: number;
  name: string;
  provider: string;
  account: string;
  region: string;
  demo: boolean;
}
export const accountKey = (s: Scope) => s.provider + "/" + s.account;
export function accounts(scopes: Scope[]) {
  return scopes.filter(
    (s, i) => scopes.findIndex((x) => accountKey(x) === accountKey(s)) === i,
  );
}
export function accountParams(key: string) {
  return {
    provider: key.split("/")[0],
    account: key.slice(key.indexOf("/") + 1),
  };
}
export interface Me {
  name: string;
  admin: boolean;
  scopes: Scope[];
  permissions: Record<number, string[]>;
}
export interface Node {
  id: string;
  scope: number;
  name: string;
  kind: string;
  native_id: string;
}
export interface Profile extends Omit<Node, "scope"> {
  fields: Record<string, unknown>;
  product: string;
  units?: Record<string, string>;
}
export interface Asset extends Node {
  network_gaps?: string[];
  profiles?: Record<string, Profile>;
  paths?: Route[];
  paused?: boolean;
  graph_pending?: boolean;
  path_counts?: Record<string, number>;
  summary?: {
    title: string;
    items: { id: string; product: string; name: string }[];
  }[];
  hold?: string;
  missing_since?: string;
  generation?: number;
  missing: number;
  product: string;
  batch: number;
  fields: Record<string, unknown>;
  field_meta?: Record<string, { unit?: string | null; retained: boolean }>;
  sources?: Record<
    string,
    { url: string; unit?: string; path: string; retained?: boolean }
  >;
  unresolved?: { relation: string; target: string; reason?: string }[];
}
export interface Edge extends Node {
  basis?: string;
  api?: string;
  field_path?: string;
  relation: string;
  out: boolean;
}
export interface Count {
  kind: string;
  n: number;
  scope_id: number;
}
export function statusText(s: string) {
  return (
    (
      {
        queued: "排队中",
        running: "采集中",
        complete: "已完成",
        partial: "已完成",
        unpublished: "已读取 · 未发布",
        expired: "已超时",
        cancelled: "已取消",
        failed: "失败",
      } as Record<string, string>
    )[s] || s
  );
}
export interface Run {
  heartbeat?: string;
  progress?: {
    stage: string;
    product?: string;
    api?: string;
    page?: number;
    pages: number;
    requests: number;
    records: number;
    updated: string;
    verified_by?: string;
    awaiting?: boolean;
    recent?: { at: string; key?: string; message?: string }[];
  };
  results?: Record<
    string,
    {
      label: string;
      status: string;
      count: number;
      api?: string;
      reason?: string;
    }
  >;
  actor: string;
  trigger: string;
  finished?: string;
  batch: number;
  started: string;
  scope: number;
  status: string;
  error: string;
  counts: Record<
    string,
    {
      label: string;
      url: string;
      pages: number;
      records: number;
      status?: string;
    }
  >;
}
export const mock = (window as Window & { CMDB_MOCK?: Record<string, unknown> })
  .CMDB_MOCK;
function fixture(path: string) {
  if (!mock) return;
  if (path.includes("/paths?")) return mock[path];
  if (!path.startsWith("resources?")) return mock[path.split("?")[0]];
  const params = new URLSearchParams(path.split("?")[1]);
  const scope = Number(params.get("scope")),
    page = Number(params.get("page")),
    limit = Number(params.get("limit")),
    kind = params.get("kind");
  const q = params.get("q")?.toLowerCase() || "";
  const permitted = (mock["me/permissions"] as Me).scopes.filter(
    (s) =>
      !params.get("account") ||
      (s.account === params.get("account") &&
        s.provider === params.get("provider")),
  );
  const rows = (mock.rows as Asset[]).filter(
    (r) =>
      permitted.some((s) => s.id === r.scope) &&
      (!scope || scope === r.scope) &&
      (!params.get("tag") ||
        (!staleTags(r) && tags(r).includes(params.get("tag")!))) &&
      JSON.stringify([r.id, r.name, r.native_id, r.fields, r.product])
        .toLowerCase()
        .includes(q),
  );
  return {
    counts: rows.map((r) => ({ kind: r.kind, scope_id: r.scope, n: 1 })),
    items: rows
      .filter((r) => !kind || r.kind === kind)
      .slice((page - 1) * limit, page * limit),
  };
}
let token = "";
export function setToken(t: string) {
  token = t;
}
export async function api<T>(
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  if (mock && method !== "GET") throw Error("离线演示只读");
  if (mock) return fixture(path) as T;
  const r = await fetch("/api/v1/" + path, {
    method,
    signal,
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: "Bearer " + token } : {}),
    },
    body: JSON.stringify(body),
  });
  if (r.status === 401 && token) {
    setToken("");
    location.reload();
  }
  if (!r.ok && path === "automation/jobs" && r.status === 400) {
    const data = await r.json().catch(() => ({}));
    throw new Error(
      data.error === "Bad Request"
        ? "请检查执行内容、并发数及选机范围"
        : data.error || "提交参数错误",
    );
  }
  if (!r.ok)
    throw new Error(
      (
        {
          401: "请核对账号和密码",
          403: "当前用户没有执行此操作的权限",
          404: "无权访问或对象已不存在",
          409: "提交失败，请检查输入或刷新后重试",
          429: "请求频繁，请稍后重试",
        } as Record<number, string>
      )[r.status] || "请求失败 " + r.status,
    );
  return r.status === 204 ? (undefined as T) : await r.json();
}

export interface Step {
  id: string;
  name: string;
  kind: string;
  via?: string;
  inferred?: boolean;
  warning?: string;
  note?: string;
}
export interface Route {
  title: string;
  steps: Step[];
}
export const staleTags = (r: Asset) =>
  Boolean(r.missing || r.paused || r.field_meta?.tags?.retained);
const tagEntries = (r: Asset) =>
  Object.entries((r.fields.tags ?? {}) as Record<string, string>);
const tagText = ([k, v]: [string, string]) => k + "=" + v;
export const tags = (r: Asset) => tagEntries(r).map(tagText);

// Only suppress the provider's default project in display lists. Raw field
// inspection, billing and exact queries still use all tags.
export const displayTags = (r: Asset) =>
  tagEntries(r)
    .filter(
      ([k, v]) => k.trim() !== "默认项目" && String(v).trim() !== "默认项目",
    )
    .map(tagText);

export type Business = {
  batch: number;
  hosts_truncated: boolean;
  hosts: {
    id: string;
    name: string;
    service: string;
    team: string;
    owner: string;
    basis: string;
  }[];
};
export const loaded = (a: Asset, title: string) =>
  a.paths?.filter((x) => x.title === title).length || 0;
export const remaining = (a: Asset) =>
  Object.keys(a.path_counts || {}).filter(
    (t) => loaded(a, t) < a.path_counts![t],
  );
export async function loadPaths(a: Asset, title: string) {
  const offset = loaded(a, title);
  const q = new URLSearchParams({
    title,
    offset: String(offset),
    batch: String(a.batch),
  });
  const res = await api<{
    batch: number;
    items: Route[];
    profiles: Record<string, Profile>;
  }>("resources/" + a.id + "/paths?" + q);
  if (!res || res.batch !== a.batch || !res.items.length)
    throw Error("路径批次已变化，请刷新详情");
  if (loaded(a, title) !== offset) return;
  a.profiles = { ...a.profiles, ...res.profiles };
  a.paths = [...(a.paths || []), ...res.items];
}

export type Impact = Business & {
  truncated: boolean;
  items: { depth: number; steps: Step[] }[];
};

export async function readImpact(asset: Asset, signal?: AbortSignal) {
  const result = await api<Impact>(
    "resources/" + asset.id + "/impact",
    "GET",
    undefined,
    signal,
  );
  if (result.batch !== asset.batch)
    throw Error("采集批次已变化，请刷新资源后重试");
  return result;
}

export async function downloadBills(params: string, month: string) {
  const response = await fetch("/api/v1/cost?" + params, {
    headers: { Authorization: "Bearer " + token },
  });
  if (!response.ok) throw Error("账单导出失败，请检查权限或缩小筛选范围");
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement("a");
  link.href = url;
  link.download = "cost-" + month + ".xlsx";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

export function requestUUID() {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  return Array.from(
    bytes,
    (n, i) =>
      ([4, 6, 8, 10].includes(i) ? "-" : "") + n.toString(16).padStart(2, "0"),
  ).join("");
}
