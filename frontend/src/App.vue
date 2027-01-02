<script setup lang="ts">
import { ref, computed, nextTick } from "vue";
import {
  api,
  statusText,
  displayTags,
  staleTags,
  mock,
  setToken,
  type Me,
  type Asset,
  type Edge,
  type Profile,
  loadPaths,
  loaded,
  remaining,
  type Count,
  type Run,
} from "./api";
import { resourceIcon } from "./resourceLayout";
import { ledgerKinds } from "./ledgerKinds";
import { kinds, actionNames } from "./labels";
import Icon from "./Icon.vue";
import Topology from "./Topology.vue";
import ProductResults from "./ProductResults.vue";
import SyncPanel from "./SyncPanel.vue";
import Explorer from "./Explorer.vue";
const explorer = ref<InstanceType<typeof Explorer>>();
import Atlas from "./Atlas.vue";
import ImpactPanel from "./ImpactPanel.vue";
import AssetDetail from "./AssetDetail.vue";
import AccountSelect from "./AccountSelect.vue";
import { accounts, accountKey, accountParams } from "./api";
import History from "./History.vue";
import Admin from "./Admin.vue";
import Costs from "./Costs.vue";
const costState = ref({}),
  costVersion = ref(0);
import Security from "./Security.vue";
import Automation from "./Automation.vue";
import GitLabSettings from "./GitLabSettings.vue";
import CloudAccounts from "./CloudAccounts.vue";
const me = ref<Me>(),
  username = ref(""),
  password = ref(""),
  error = ref(""),
  open = ref(false),
  busy = ref(false);
const nav: Record<string, string[]> = {
  impact: ["影响分析", "graph"],
  history: ["变更记录", "time"],
  list: ["资产台账", "stack"],
  timeline: ["变更中心", "time"],
  atlas: ["账号全景", "cloud"],
  graph: ["关系拓扑", "graph"],
  runs: ["采集管理", "time"],
  cost: ["成本中心", "graph"],
  security: ["主机巡检", "shield"],
  automation: ["批量执行", "branch"],
  access: ["我的权限", "shield"],
  accounts: ["云账号管理", "cloud"],
  gitlab: ["GitLab 接入", "branch"],
  admin: ["权限管理", "settings"],
};
const accountVersion = ref(0);
const view = ref("list"),
  q = ref(""),
  tag = ref(""),
  options = ref<{ products: string[]; tags: string[] }>({
    products: [],
    tags: [],
  }),
  kind = ref(""),
  account = ref(""),
  scope = ref(0),
  page = ref(1);
const counts = ref<Count[]>([]),
  rows = ref<Asset[]>([]),
  asset = ref<Asset>(),
  edges = ref<Edge[]>([]),
  more = ref(false),
  runs = ref<Run[]>([]),
  history = ref<
    { batch: number; time: string; diff: Record<string, unknown> }[]
  >([]);
const total = computed(() =>
  counts.value
    .filter((x) => !kind.value || x.kind === kind.value)
    .reduce((n, x) => n + x.n, 0),
);
const regions = computed(() =>
  (me.value?.scopes || []).filter(
    (s) => !account.value || accountKey(s) === account.value,
  ),
);
const stats = computed(
  () =>
    [
      ["资源总数", counts.value.reduce((n, x) => n + x.n, 0), "box", ""],
      [
        "云服务器",
        counts.value.reduce(
          (n, x) => n + (x.kind === "compute.instance" ? x.n : 0),
          0,
        ),
        "server",
        "violet",
      ],
      [
        "资源类型",
        new Set(counts.value.map((x) => x.kind)).size,
        "stack",
        "green",
      ],
      [
        "云账号",
        new Set(
          regions.value
            .filter((s) => !scope.value || scope.value === s.id)
            .map(accountKey),
        ).size,
        "cloud",
        "orange",
      ],
    ] as const,
);
const at = (id: number) => me.value?.scopes.find((s) => s.id === id);
const vendor = (id: number) =>
  at(id)?.provider === "baidu" ? "百度智能云" : "火山引擎";
const has = (id: number, a: string) => me.value?.permissions[id]?.includes(a);
const any = (a: string) => me.value?.scopes.some((s) => has(s.id, a));
const value = (v: unknown) =>
  Array.isArray(v)
    ? v.join("、")
    : v === false
      ? "否"
      : v === true
        ? "是"
        : String(v ?? "—");
const ledgerKind = (kind: string) =>
  kind === "net.vpc" ? "私有网络（VPC）" : kinds[kind] || kind;
const state = (r: Asset) =>
  r.paused
    ? "本次未更新"
    : r.missing
      ? "待复核"
      : value(r.fields.state || r.fields.phase);
const title = computed(() =>
  asset.value ? asset.value.name : nav[view.value][0],
);
async function run(fn: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await fn();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function login() {
  await run(async () => {
    const res = await api<{ token: string }>("auth/login", "POST", {
      name: username.value,
      password: password.value,
    });
    password.value = "";
    setToken(res.token);
    await load("list");
    remember();
  });
}
function targetLabel(key: string) {
  try {
    const [kind, , id] = JSON.parse(key);
    return (kinds[kind] || kind) + " · " + id;
  } catch {
    return key;
  }
}
function refreshPermissions() {
  run(async () => {
    me.value = await api<Me>("me/permissions");
  });
}
let optRequest = 0;
async function updateOptions() {
  const request = ++optRequest;
  options.value = { products: [], tags: [] };
  if (mock) return;
  const query = new URLSearchParams({
    ...accountParams(account.value),
    scope: String(scope.value),
    options: "1",
  });
  try {
    const data = await api<typeof options.value>("resources?" + query);
    if (request === optRequest) options.value = data;
  } catch {
    if (request === optRequest) error.value = "候选值暂不可用，可手动输入。";
  }
}
async function list(signal?: AbortSignal) {
  options.value = { products: [], tags: [] };
  optRequest++;
  const query = new URLSearchParams({
    q: q.value,
    tag: tag.value,
    ...accountParams(account.value),
    scope: String(scope.value),
    kind: kind.value,
    page: String(page.value),
    limit: "8",
    view: "ledger",
  });
  return api<{ counts: Count[]; items: Asset[] }>(
    "resources?" + query,
    "GET",
    undefined,
    signal,
  );
}
type RelationPage = {
  network_gaps?: string[];
  items: Edge[];
  more: boolean;
  profiles?: Record<string, Profile>;
  batch: number;
};
function relations(id: string, offset = 0, signal?: AbortSignal) {
  const query = new URLSearchParams({ offset: String(offset) });
  if (offset === 0) query.set("include_path_profiles", "1");
  return api<RelationPage>(
    "resources/" + id + "/relations?" + query,
    "GET",
    undefined,
    signal,
  );
}
function mergeProfiles(target: Asset, res: RelationPage) {
  if (res.batch !== target.batch) throw Error("采集批次已变化，请刷新详情");
  target.profiles = { ...target.profiles, ...res.profiles };
  if (res.network_gaps) target.network_gaps = res.network_gaps;
}
async function links(id: string, offset: number) {
  const target = asset.value;
  const res = await relations(id, offset);
  if (!target || target !== asset.value || target.id !== id) return;
  mergeProfiles(target, res);
  edges.value.push(...(res.items || []));
  more.value = res.more;
}
const pending = ref("");
let navigation: AbortController | undefined;
// Reads can supersede each other. Only the latest destination may publish.
async function navigate(
  label: string,
  fn: (signal: AbortSignal) => Promise<void>,
) {
  navigation?.abort();
  const current = new AbortController();
  navigation = current;
  pending.value = label;
  error.value = "";
  try {
    await fn(current.signal);
  } catch (e) {
    if (!current.signal.aborted) error.value = String(e);
  } finally {
    if (navigation === current) {
      navigation = undefined;
      pending.value = "";
    }
  }
}
const loadingRelations = "正在加载资源关联和拓扑节点…";
const relationState = ref("");
// Keep the resource summary in place as the slower related resources arrive.
const detailLoading = computed(
  () =>
    view.value === "list" &&
    !!asset.value &&
    relationState.value === loadingRelations,
);
let relationRequest: AbortController | undefined;
let relationTask: Promise<void> | undefined;
async function loadFirstRelations(target: Asset) {
  relationRequest?.abort();
  const request = new AbortController();
  relationRequest = request;
  relationState.value = loadingRelations;
  try {
    const result = await relations(target.id, 0, request.signal);
    if (request.signal.aborted || asset.value !== target) return;
    mergeProfiles(target, result);
    edges.value = result.items || [];
    more.value = result.more;
    relationState.value = "";
  } catch (e) {
    if (!request.signal.aborted && asset.value === target)
      relationState.value = "资源关联加载失败 · " + String(e);
  }
}

const changesState = ref("");
let changesRequest: AbortController | undefined;
async function readChanges(id: string) {
  const request = new AbortController();
  changesRequest = request;
  history.value = [];
  changesState.value = "正在加载原始变更记录…";
  try {
    const result = await api<{ items: typeof history.value }>(
      "resources/" + id + "/changes",
      "GET",
      undefined,
      request.signal,
    );
    if (request.signal.aborted) return;
    history.value = result.items || [];
    changesState.value = "";
  } catch (e) {
    if (!request.signal.aborted)
      changesState.value = "原始变更记录加载失败 · " + String(e);
  }
}
async function load(
  section: string,
  id = "",
  signal?: AbortSignal,
  refresh = false,
  restoredCategory?: string,
) {
  open.value = false;
  if (section === "graph" && !id) throw Error("请先选择资产");
  const get = <T,>(path: string) => api<T>(path, "GET", undefined, signal);
  const same = !!id && id === asset.value?.id && !refresh;
  const [user, detail, listing, jobs] = await Promise.all([
    !refresh && (section === "list" || !!id) && me.value
      ? me.value
      : get<Me>("me/permissions"),
    same
      ? asset.value
      : id
        ? get<Asset>("resources/" + id + "?view=overview")
        : undefined,
    section === "list" && !id ? list(signal) : undefined,
    section === "runs" ? get<{ items: Run[] }>("runs") : undefined,
  ]);
  if (signal?.aborted) return;
  // Commit data and view in the same Vue update. Never render the ledger
  // or a generic section while replacing one asset with another.
  if (section === "cost") costVersion.value++;
  if (section === "atlas") atlasKey.value++;
  if (section === "accounts") accountVersion.value++;
  if (listing) {
    counts.value = listing.counts || [];
    rows.value = listing.items || [];
  }
  if (!same) {
    relationRequest?.abort();
    relationTask = undefined;
    edges.value = [];
    more.value = false;
    relationState.value = "";
  }
  runs.value = jobs?.items || [];
  me.value = user;
  category.value =
    restoredCategory ?? (id === asset.value?.id ? category.value : "");
  if (id !== asset.value?.id) {
    detailGroup.value = "";
    expandedTables.value = [];
  }
  asset.value = detail;
  view.value = section;
  window.scrollTo(0, 0);
  if (!same && asset.value && has(asset.value.scope, "relation.read")) {
    relationTask = loadFirstRelations(asset.value);
  }
  changesRequest?.abort();
  if (detail && section === "history") void readChanges(detail.id);
}
const category = ref("");
const detailGroup = ref("");
const expandedTables = ref<string[]>([]);
const atlasKey = ref(0);

const sessionKey = String(Math.random());
type LocationState = {
  key: string;
  section: string;
  id: string;
  name: string;
  scroll: number;
  category: string;
  detailGroup: string;
  expandedTables: string[];
  sizes: Record<string, number>;
  size: number;
  filters: [string, string, string, string, number, number];
};
const trail = ref<LocationState[]>([]);
function snapshot(): LocationState {
  return {
    key: sessionKey,
    section: view.value,
    id: asset.value?.id || "",
    name: asset.value?.name || nav[view.value][0],
    scroll: window.scrollY,
    category: category.value,
    detailGroup: detailGroup.value,
    expandedTables: [...expandedTables.value],
    size: edges.value.length,
    sizes: asset.value
      ? Object.fromEntries(
          Object.keys(asset.value.path_counts || {}).map((t) => [
            t,
            loaded(asset.value!, t),
          ]),
        )
      : {},
    filters: [
      q.value,
      tag.value,
      kind.value,
      account.value,
      scope.value,
      page.value,
    ],
  };
}
function remember(push = false) {
  const data = {
    loc: snapshot(),
    trail: JSON.parse(JSON.stringify(trail.value)),
  };
  if (push) window.history.pushState(data, "");
  else window.history.replaceState(data, "");
}
async function restore(
  loc: LocationState,
  previousTrail: LocationState[],
  signal: AbortSignal,
) {
  [q.value, tag.value, kind.value, account.value, scope.value, page.value] =
    loc.filters;
  await load(loc.section, loc.id, signal, false, loc.category);
  if (signal.aborted) return;
  detailGroup.value = loc.detailGroup;
  expandedTables.value = loc.expandedTables;
  trail.value = previousTrail;
  if (loc.size && edges.value.length < loc.size) await relationTask;
  if (signal.aborted) return;
  while (
    !signal.aborted &&
    loc.id &&
    edges.value.length < loc.size &&
    more.value
  )
    await links(loc.id, edges.value.length);
  const restored = asset.value;
  if (restored)
    for (const [title, count] of Object.entries(loc.sizes)) {
      while (
        !signal.aborted &&
        loaded(restored, title) < count &&
        remaining(restored).includes(title)
      )
        await loadPaths(restored, title);
    }
  await nextTick();
  if (!signal.aborted) window.scrollTo(0, loc.scroll);
}
window.history.scrollRestoration = "manual";
window.addEventListener("popstate", (event) => {
  explorer.value?.close();
  const entry = event.state;
  if (!me.value || entry?.loc?.key !== sessionKey) return;
  navigate("正在返回…", (signal) => restore(entry.loc, entry.trail, signal));
});
function go(section: string, id = "", refresh = false) {
  navigate(
    id ? "正在打开资源…" : section === "list" ? "正在更新清单…" : "正在加载…",
    async (signal) => {
      const from = snapshot();
      if (me.value) remember();
      await load(section, id, signal, refresh);
      if (signal.aborted) return;
      const changed = id !== from.id;
      if (!asset.value) trail.value = [];
      else if (changed && (from.id || from.section === "cost"))
        trail.value = [...trail.value, from].slice(-12);
      else if (changed) trail.value = [];
      remember(!!asset.value && changed);
    },
  );
}
function backTo(i: number) {
  if (busy.value) return;
  remember();
  window.history.go(i - trail.value.length);
}
function nextPage(title: string) {
  const a = asset.value;
  if (a) run(() => loadPaths(a, title));
}
function moreEdges() {
  const id = asset.value?.id;
  if (id) run(() => links(id, edges.value.length));
}
function filter(p = 1) {
  page.value = p;
  go("list");
}
function reset(key = "") {
  q.value = "";
  tag.value = "";
  account.value = key;
  scope.value = 0;
  kind.value = "";
  filter();
}
function logout() {
  run(async () => {
    navigation?.abort();
    await api("auth/logout", "POST");
    setToken("");
    location.reload();
  });
}
function byTag(t: string) {
  q.value = "";
  kind.value = "";
  tag.value = t;
  filter();
}
if (mock) go("list");
</script>
<template>
  <div v-if="!me" class="login">
    <form class="panel" @submit.prevent="login">
      <div class="brand"><Icon name="stack" />CMDB</div>
      <h1>登录资产管理平台</h1>
      <label
        >用户名<input
          name="username"
          required
          autocomplete="username"
          v-model="username" /></label
      ><label
        >密码<input
          type="password"
          name="password"
          required
          autocomplete="current-password"
          v-model="password"
      /></label>
      <p class="danger">{{ error }}</p>
      <button :disabled="busy" class="primary">登录</button>
    </form>
  </div>
  <div v-else :class="{ open }">
    <aside>
      <div class="brand"><Icon name="stack" />CMDB <small>v0.27.0</small></div>
      <div class="label">资产管理</div>
      <template v-for="(entry, k) in nav" :key="k">
        <div v-if="k === 'cost' && !mock && any('cost.read')" class="label">
          费用管理
        </div>
        <div
          v-if="k === 'automation' && !mock && any('automation.read')"
          class="label"
        >
          自动化
        </div>
        <div
          v-if="k === 'security' && !mock && any('security.read')"
          class="label"
        >
          安全中心
        </div>
        <div v-if="k === 'access'" class="label">系统管理</div>
        <button
          v-if="
            k === 'history' || k === 'graph' || k === 'impact'
              ? false
              : k === 'admin' || k === 'accounts' || k === 'gitlab'
                ? me.admin
                : k === 'security'
                  ? !mock && any('security.read')
                  : k === 'automation'
                    ? !mock && any('automation.read')
                    : k === 'cost'
                      ? !mock && any('cost.read')
                      : k === 'timeline'
                        ? !mock && any('asset.history.read')
                        : k === 'runs'
                          ? any('coverage.read')
                          : k === 'atlas'
                            ? any('relation.read')
                            : true
          "
          class="nav"
          :class="{ active: (asset ? 'list' : view) === k }"
          @click="go(k)"
        >
          <Icon :name="entry[1]" />{{ entry[0] }}
        </button></template
      >
      <div class="bottom">
        <div class="label">云账号</div>
        <button
          v-for="s in accounts(me.scopes)"
          :title="s.account"
          :key="s.id"
          class="cloud"
          @click="reset(accountKey(s))"
        >
          <Icon name="cloud" />{{ vendor(s.id) }}<span>{{ s.name }}</span>
        </button>
      </div>
    </aside>
    <div class="mask" @click="open = false"></div>
    <header>
      <div class="crumb">
        <button class="mobile" aria-label="菜单" @click="open = true">
          <Icon name="menu" /></button
        >{{
          view === "admin" ||
          view === "accounts" ||
          view === "gitlab" ||
          view === "access"
            ? "系统管理"
            : view === "security"
              ? "安全中心"
              : view === "automation"
                ? "自动化"
                : view === "cost"
                  ? "费用管理"
                  : "云资源管理"
        }}
        <Icon name="right" /><b>{{ nav[view][0] }}</b>
      </div>
      <div class="row">
        <Explorer ref="explorer" :me="me" @navigate="go" />
        <span class="sub" v-if="me.scopes.some((s) => s.demo)">含合成数据</span
        ><button class="user" @click="go('access')">
          <span class="avatar">{{ me.name[0] }}</span>{{ me.name }}</button
        ><button v-if="!mock" aria-label="退出登录" @click="logout">
          <Icon name="exit" />
        </button>
      </div>
    </header>
    <main :aria-busy="!!pending">
      <div v-if="pending" role="status" class="loading-route">
        {{ pending }}
      </div>
      <div v-if="asset" class="routebar">
        <button
          v-if="trail.length"
          class="back"
          @click="backTo(trail.length - 1)"
        >
          <Icon name="arrow" />返回 {{ trail[trail.length - 1].name }}
        </button>
        <button class="back" @click="go('list')">返回资产台账</button>
        <template v-if="trail.length > 1"
          ><button
            v-for="(loc, i) in trail.slice(0, -1)"
            class="link"
            @click="backTo(i)"
          >
            {{ loc.name }}
          </button></template
        >
      </div>
      <div class="heading" :class="{ 'resource-heading': !!asset }">
        <div>
          <span v-if="asset" class="resource-icon"
            ><Icon :name="resourceIcon(asset.kind)"
          /></span>
          <h1>{{ title }}</h1>
        </div>
        <div class="row">
          <button
            v-if="view === 'list' && !asset && any('coverage.read')"
            class="btn"
            @click="go('runs')"
          >
            <Icon name="time" />采集管理
          </button>
          <button
            v-if="!['admin', 'gitlab', 'automation', 'security'].includes(view)"
            class="primary"
            :disabled="busy || !!pending"
            @click="go(view, asset?.id, true)"
          >
            <Icon name="reload" />刷新
          </button>
        </div>
      </div>
      <div class="note danger" v-if="error">{{ error }}</div>
      <template v-if="asset">
        <section class="panel">
          <div class="tabs asset-tabs">
            <button
              type="button"
              :aria-pressed="view === 'list'"
              :class="{ active: view === 'list' }"
              @click="go('list', asset.id)"
            >
              资源详情</button
            ><button
              type="button"
              v-if="has(asset.scope, 'relation.read')"
              :aria-pressed="view === 'graph'"
              :class="{ active: view === 'graph' }"
              @click="go('graph', asset.id)"
            >
              关系拓扑</button
            ><button
              type="button"
              v-if="has(asset.scope, 'relation.read')"
              :aria-pressed="view === 'impact'"
              :class="{ active: view === 'impact' }"
              @click="go('impact', asset.id)"
            >
              影响分析</button
            ><button
              type="button"
              v-if="has(asset.scope, 'asset.history.read')"
              :aria-pressed="view === 'history'"
              :class="{ active: view === 'history' }"
              @click="go('history', asset.id)"
            >
              变更记录
            </button>
            <button
              v-if="
                !mock &&
                asset.kind === 'compute.instance' &&
                has(asset.scope, 'security.read')
              "
              type="button"
              :class="{ active: view === 'security' }"
              :aria-pressed="view === 'security'"
              @click="go('security', asset.id)"
            >
              安全
            </button>
          </div>
          <p v-if="asset.graph_pending" class="pad">
            本批次使用旧版关联规则，已隐藏旧路径。请在采集管理重新采集本账号和地域，核对更新后的关系。
          </p>
          <div
            v-if="
              relationState &&
              !detailLoading &&
              (view === 'list' || view === 'graph')
            "
            class="pad"
            role="status"
          >
            {{ relationState }}
            <button
              v-if="relationState.startsWith('资源关联加载失败')"
              class="link"
              @click="relationTask = loadFirstRelations(asset)"
            >
              重试加载关联
            </button>
          </div>
          <Security
            v-if="view === 'security'"
            :key="asset.id"
            :me="me"
            :host="asset.id"
            :host-scope="asset.scope"
          />
          <Topology
            v-else-if="view === 'graph'"
            v-model="category"
            :asset="asset"
            :edges="edges"
            :more="more"
            :relations-pending="!!relationState"
            :key="asset.id"
            @load="nextPage"
            @expand="moreEdges"
            @jump="go('graph', $event)"
            @detail="go('list', $event)"
          />
          <ImpactPanel
            v-else-if="view === 'impact' && has(asset.scope, 'relation.read')"
            class="pad"
            :key="asset.id"
            :focus="asset"
            @jump="go('list', $event)"
          />
          <div v-else-if="view === 'history'" class="pad">
            <History v-if="!mock" :me="me" :seed="asset" :key="asset.id" />
            <details>
              <summary>原始变更记录（含升级前）</summary>
              <p v-if="changesState" role="status">{{ changesState }}</p>
              <div v-for="h in history" class="pad">
                <b
                  >批次 #{{ h.batch }} ·
                  {{ new Date(h.time).toLocaleString() }}</b
                >
                <p v-for="(v, k) in h.diff">{{ k }} · {{ v }}</p>
              </div>
            </details>
          </div>
          <AssetDetail
            v-else
            v-model:detail-group="detailGroup"
            v-model:expanded-tables="expandedTables"
            :scope="at(asset.scope)"
            :asset="asset"
            :key="asset.id"
            :edges="edges"
            :more="more"
            :relations-pending="!!relationState"
            :relations="!!has(asset.scope, 'relation.read')"
            @jump="go('list', $event)"
            @load="nextPage"
            @expand="moreEdges"
            @preview="explorer?.preview(asset.id, 'links')"
            @tag="byTag"
            @graph="
              category = '网络架构';
              go('graph', asset.id);
            "
          >
            <div v-if="detailLoading" class="pad" role="status">
              {{ relationState }}
            </div>
          </AssetDetail>
          <div class="pad" v-if="more && view === 'list'">
            <button class="btn" @click="moreEdges">加载更多关联</button>
          </div>
          <details class="pad" v-if="asset.unresolved?.length" :key="asset.id">
            <summary>关联待核实（{{ asset.unresolved.length }} 条）</summary>
            <p>
              云接口可能只返回资源标识，或本批次没有取得独立记录。以下引用不能证明资源不存在。
            </p>
            <div v-for="u in asset.unresolved">
              {{ u.relation }} · {{ targetLabel(u.target) }} ·
              {{ u.reason || "仅有引用，暂无独立记录" }}
            </div>
          </details>
        </section></template
      >
      <Security
        v-else-if="view === 'security'"
        :me="me"
        @start="go('automation')"
      />
      <Automation v-else-if="view === 'automation'" :me="me" />
      <Costs
        v-else-if="view === 'cost'"
        :memory="costState"
        :version="costVersion"
        @asset="(id, history) => go(history ? 'history' : 'list', id)"
      />
      <History v-else-if="view === 'timeline'" :me="me" /><template
        v-else-if="view === 'list'"
      >
        <div class="stats">
          <div class="stat" v-for="s in stats">
            <span class="icon" :class="s[3]"><Icon :name="s[2]" /></span>
            <div>
              <small>{{ s[0] }}</small><b>{{ s[1] }}</b>
            </div>
          </div>
        </div>
        <section class="panel">
          <form class="filters" @submit.prevent="filter()">
            <h2>资源清单</h2>
            <label class="search"
              ><button aria-label="搜索"><Icon name="search" /></button
              ><input
                type="search"
                v-model="q"
                placeholder="名称、ID、IP 或属性"
            /></label>
            <input
              list="live-tags"
              @focus="updateOptions()"
              aria-label="精确标签"
              v-model="tag"
              @change="filter()"
              placeholder="标签键=值"
              style="width: 125px; max-width: 100%"
            />
            <datalist id="live-tags">
              <option v-for="v in options.tags" :value="v" /></datalist
            ><AccountSelect
              :scopes="me.scopes"
              v-model="account"
              @update:model-value="
                scope = 0;
                filter();
              "
            />
            <select aria-label="账号地域" v-model="scope" @change="filter()">
              <option :value="0">全部地域</option>
              <option v-for="s in regions" :value="s.id">
                {{ account ? s.region : s.name + " / " + s.region }}
              </option>
            </select>
            <select
              class="ledger-kind"
              aria-label="资源类型"
              v-model="kind"
              @change="filter()"
            >
              <option value="">全部资源类型</option>
              <option
                v-for="item in ledgerKinds"
                :key="item.kind"
                :value="item.kind"
              >
                {{ item.label }}
              </option></select
            ><button type="button" class="link" @click="reset()">重置</button>
          </form>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>资源名称 / ID</th>
                  <th class="wide">资源类型</th>
                  <th>云厂商 / 账号</th>
                  <th class="compact">地址 / 规格</th>
                  <th class="wide">状态</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="r in rows"
                  :key="r.id"
                  data-open
                  @click="go('list', r.id)"
                >
                  <td>
                    <button class="pair">
                      <span class="icon"
                        ><Icon :name="resourceIcon(r.kind)"
                      /></span>
                      <div>
                        <strong>{{ r.name }}</strong>
                        <small class="ledger-type">{{
                          ledgerKind(r.kind)
                        }}</small>
                        <small class="mono">{{ r.native_id }}</small>
                      </div>
                    </button>
                  </td>
                  <td class="wide">
                    {{ ledgerKind(r.kind) }}<small>{{ r.product }}</small>
                    <small
                      v-if="r.kind === 'compute.instance' || r.fields.tags"
                      style="
                        color: #166f73;
                        max-width: 180px;
                        white-space: normal;
                        overflow-wrap: anywhere;
                      "
                      >{{
                        (staleTags(r) && r.fields.tags ? "上次有效值 · " : "") +
                        (displayTags(r).join(" · ") ||
                          (r.fields.tags ? "暂无标签" : "标签未知"))
                      }}</small
                    >
                  </td>
                  <td>
                    {{ vendor(r.scope)
                    }}<small
                      >{{ at(r.scope)?.name }} / {{ at(r.scope)?.region }} ·
                      {{ at(r.scope)?.region }}</small
                    >
                  </td>
                  <td class="compact mono">
                    {{
                      value(
                        r.fields.private_ip ||
                          r.fields.address ||
                          r.fields.cidr,
                      )
                    }}<small v-if="r.fields.vcpus"
                      >{{ r.fields.vcpus }} 核 · {{ r.fields.memory }}
                      {{ r.product === "BCC" ? "GB" : "MiB" }}</small
                    >
                  </td>
                  <td class="wide">
                    <span
                      class="pill"
                      :class="{
                        good: /running|active|available|inuse/i.test(state(r)),
                      }"
                      >{{ state(r) }}</span
                    >
                  </td>
                  <td>
                    <button class="link" @click.stop="explorer?.preview(r.id)">
                      预览
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="page spread">
            共 {{ total }} 项
            <div class="row">
              <button :disabled="page <= 1" @click="filter(page - 1)">‹</button
              >{{ page }} / {{ Math.max(1, Math.ceil(total / 8))
              }}<button :disabled="page * 8 >= total" @click="filter(page + 1)">
                ›
              </button>
            </div>
          </div>
        </section></template
      >
      <Atlas
        v-else-if="view === 'atlas'"
        :key="atlasKey"
        :me="me"
        @preview="explorer?.preview($event)"
        @graph="go('graph', $event)"
        @runs="go('runs')"
      />
      <section v-else-if="view === 'runs'" class="panel">
        <details v-if="!mock" class="pad">
          <summary>采集质量与脱敏诊断</summary>
          <History :me="me" coverage />
        </details>
        <SyncPanel :me="me" :runs="runs" @update="runs = $event" />
        <h2 class="pad">采集记录</h2>
        <p class="pad">
          每个云账号保留最近两次已结束的采集，展开查看各产品结果。
        </p>
        <details v-for="r in runs" :key="r.batch">
          <summary>
            #{{ r.batch }} · {{ vendor(r.scope) }} · {{ at(r.scope)?.name }} /
            {{ at(r.scope)?.region }} ·
            {{
              r.trigger === "manual"
                ? "手动"
                : r.trigger === "scheduled"
                  ? "定时"
                  : "直接执行"
            }}
            · {{ r.actor }} ·
            {{ new Date(r.started).toLocaleString("zh-CN", { hour12: false }) }}
            ·
            {{ statusText(r.status) }}
            <template v-if="r.status === 'running' && r.progress">
              · {{ r.progress.product || r.progress.stage }}
              {{ r.progress.api }}</template
            >
          </summary>
          <ProductResults :run="r" />
          <table>
            <tbody>
              <tr v-for="c in r.counts">
                <td>{{ c.status === "ok" ? "成功" : c.status }}</td>
                <td>
                  <a :href="c.url" target="_blank" rel="noreferrer">{{
                    c.label
                  }}</a>
                </td>
                <td>{{ c.pages }} 页</td>
                <td>{{ c.records }} 条</td>
              </tr>
            </tbody>
          </table>
        </details>
      </section>
      <GitLabSettings v-else-if="view === 'gitlab' && me.admin" />
      <CloudAccounts
        v-else-if="view === 'accounts' && me.admin"
        :me="me"
        :key="accountVersion"
      />
      <Admin
        @permissions-changed="refreshPermissions"
        v-else-if="view === 'admin' && me.admin"
      />
      <section
        v-else-if="view === 'admin' || view === 'accounts' || view === 'gitlab'"
        class="panel pad"
      >
        当前用户没有管理权限。
      </section>
      <section class="panel" v-else>
        <div v-if="!me.scopes.length" class="pad">
          <p>当前用户尚未获得任何云账号和地域的资产访问授权。</p>
          <button
            v-if="me.admin"
            type="button"
            class="btn"
            @click="go('admin')"
          >
            打开权限管理
          </button>
        </div>
        <div class="pad" v-for="s in me.scopes">
          <h2>{{ vendor(s.id) }} / {{ s.name }}</h2>
          {{ s.account }} · {{ s.region }}
          <div class="chips">
            <span v-for="a in me.permissions[s.id]" :title="a">{{
              actionNames[a] || a
            }}</span>
          </div>
        </div>
      </section>
    </main>
  </div>
</template>
<style scoped>
@media (max-width: 520px) {
  .asset-tabs {
    justify-content: space-evenly;
    gap: 0;
    padding: 0 4px;
    flex-wrap: wrap;
  }
  .asset-tabs button {
    font-size: 13px;
    flex: 1;
    min-width: 56px;
  }
}

.loading-route {
  position: fixed;
  top: 10px;
  left: 50%;
  transform: translateX(-50%);
  padding: 8px 16px;
  border-radius: 8px;
  background: #174ba6;
  color: white;
  font-size: 13px;
  z-index: 50;
  pointer-events: none;
  box-shadow: 0 3px 14px #15365c22;
}
</style>
