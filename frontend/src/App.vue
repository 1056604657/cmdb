<script setup lang="ts">
import { ref, computed, nextTick } from "vue";
import {
  api,
  statusText,
  tags,
  mock,
  setToken,
  type Me,
  type Asset,
  type Edge,
  type Count,
  type Run,
} from "./api";
import { kinds, labels, actionNames } from "./labels";
import Icon from "./Icon.vue";
import Topology from "./Topology.vue";
import SyncPanel from "./SyncPanel.vue";
import Explorer from "./Explorer.vue";
const explorer = ref<InstanceType<typeof Explorer>>();
import Atlas from "./Atlas.vue";
import Assignment from "./Assignment.vue";
import AccountSelect from "./AccountSelect.vue";
import { accounts, accountKey, accountParams } from "./api";
import Admin from "./Admin.vue";
const me = ref<Me>(),
  username = ref(""),
  password = ref(""),
  error = ref(""),
  open = ref(false),
  busy = ref(false);
const nav: Record<string, string[]> = {
  history: ["变更记录", "time"],
  list: ["资产台账", "stack"],
  atlas: ["账号全景", "cloud"],
  graph: ["关系拓扑", "graph"],
  runs: ["采集管理", "time"],
  access: ["我的权限", "shield"],
  admin: ["权限管理", "settings"],
};
const view = ref("list"),
  q = ref(""),
  tag = ref(""),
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
    { Batch: number; Time: string; Diff: Record<string, unknown> }[]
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
const state = (r: Asset) =>
  r.missing ? "待复核" : value(r.fields.state || r.fields.phase);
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
async function list() {
  const query = new URLSearchParams({
    q: q.value,
    tag: tag.value,
    ...accountParams(account.value),
    scope: String(scope.value),
    kind: kind.value,
    page: String(page.value),
    limit: "8",
  });
  const res = await api<{ counts: Count[]; items: Asset[] }>(
    "resources?" + query,
  );
  counts.value = res.counts || [];
  rows.value = res.items || [];
}
async function links(id: string, offset = 0) {
  const res = await api<{ items: Edge[]; more: boolean }>(
    "resources/" + id + "/relations?offset=" + offset,
  );
  edges.value = offset
    ? [...edges.value, ...(res.items || [])]
    : res.items || [];
  more.value = res.more;
}
async function load(section: string, id = "") {
  open.value = false;

  asset.value = undefined;
  edges.value = [];
  more.value = false;
  history.value = [];
  runs.value = [];
  me.value = await api<Me>("me/permissions");
  if (section === "graph" && !id) throw Error("请先选择资产");
  if (section === "atlas") atlasKey.value++;
  view.value = section;
  if (id) {
    const a = await api<Asset>("resources/" + id);
    asset.value = a;
    if (has(a.scope, "relation.read")) await links(id);
    if (has(a.scope, "asset.history.read"))
      history.value = (
        await api<{ items: typeof history.value }>(
          "resources/" + id + "/changes",
        )
      ).items;
  } else if (section === "list") await list();
  else if (section === "runs")
    runs.value = (await api<{ items: Run[] }>("runs")).items;
  window.scrollTo(0, 0);
}
const category = ref("");
const atlasKey = ref(0);
const candidates = computed(
  () => asset.value?.paths?.filter((p) => p.title.endsWith("NAT 候选")) || [],
);
const sessionKey = String(Math.random());
type LocationState = {
  key: string;
  section: string;
  id: string;
  name: string;
  scroll: number;
  category: string;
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
    size: edges.value.length,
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
async function restore(loc: LocationState) {
  [q.value, tag.value, kind.value, account.value, scope.value, page.value] =
    loc.filters;
  category.value = loc.category;
  await load(loc.section, loc.id);
  while (loc.id && edges.value.length < loc.size && more.value)
    await links(loc.id, edges.value.length);
  await nextTick();
  window.scrollTo(0, loc.scroll);
}
window.history.scrollRestoration = "manual";
window.addEventListener("popstate", (event) => {
  explorer.value?.close();
  const entry = event.state;
  if (!me.value || entry?.loc?.key !== sessionKey) return;
  run(async () => {
    trail.value = entry.trail;
    await restore(entry.loc);
  });
});
function go(section: string, id = "") {
  run(async () => {
    const from = snapshot();
    if (me.value) remember();
    const same = from.id === id && from.section === section;
    if (!same) category.value = "";
    await load(section, id);
    const changed = asset.value?.id !== from.id;
    if (!asset.value) trail.value = [];
    else if (changed && from.id)
      trail.value = [...trail.value, from].slice(-12);
    else if (changed) trail.value = [];
    remember(!!asset.value && changed);
  });
}
function backTo(i: number) {
  if (busy.value) return;
  remember();
  window.history.go(i - trail.value.length);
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
      <div class="brand"><Icon name="stack" />CMDB <small>v0.11</small></div>
      <div class="label">资产管理</div>
      <template v-for="(entry, k) in nav" :key="k">
        <div v-if="k === 'access'" class="label">系统管理</div>
        <button
          v-if="
            k === 'history' || k === 'graph'
              ? false
              : k === 'admin'
                ? me.admin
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
        >{{ view === "admin" || view === "access" ? "系统管理" : "云资源管理" }}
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
    <main>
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
      <div class="heading">
        <div>
          <h1>{{ title }}</h1>
          <p v-if="asset">
            {{ vendor(asset.scope) }} / {{ at(asset.scope)?.name }} ·
            {{ asset.product }} · {{ asset.native_id }}
          </p>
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
            v-if="view !== 'admin'"
            class="primary"
            :disabled="busy"
            @click="go(view, asset?.id)"
          >
            <Icon name="reload" />刷新
          </button>
        </div>
      </div>
      <div class="note danger" v-if="error">{{ error }}</div>
      <template v-if="asset">
        <section class="panel">
          <div class="tabs">
            <a
              :class="{ active: view === 'list' }"
              @click="go('list', asset.id)"
              >资源详情</a
            ><a
              v-if="has(asset.scope, 'relation.read')"
              :class="{ active: view === 'graph' }"
              @click="go('graph', asset.id)"
              >关系拓扑</a
            ><a
              v-if="has(asset.scope, 'relation.read')"
              @click="explorer?.preview(asset.id, 'impact')"
              >影响分析</a
            ><a
              v-if="has(asset.scope, 'asset.history.read')"
              :class="{ active: view === 'history' }"
              @click="go('history', asset.id)"
              >变更记录</a
            >
          </div>
          <Topology
            v-if="view === 'graph'"
            v-model="category"
            :asset="asset"
            :edges="edges"
            @jump="go('graph', $event)"
            @detail="go('list', $event)"
          />
          <div v-else-if="view === 'history'" class="pad">
            <div v-for="h in history" class="pad">
              <b
                >批次 #{{ h.Batch }} ·
                {{ new Date(h.Time).toLocaleString() }}</b
              >
              <p v-for="(v, k) in h.Diff">{{ k }} · {{ v }}</p>
            </div>
          </div>
          <template v-else>
            <Assignment
              :key="asset.id"
              :asset="asset"
              :write="!!has(asset.scope, 'asset.owner.write')"
            />
            <div class="pad">
              <h2>云标签</h2>
              <div class="chips">
                <button
                  v-for="t in tags(asset)"
                  :disabled="!!asset.missing"
                  @click="byTag(t)"
                >
                  {{ t }}
                </button>
                <small>{{
                  asset.missing
                    ? "上次采集 · 待复核"
                    : !asset.fields.tags
                      ? "未获取标签信息"
                      : tags(asset).length
                        ? "点击筛选相同标签"
                        : "已返回空标签集"
                }}</small>
              </div>
            </div>
            <div v-if="candidates.length" class="pad">
              <h2>NAT 候选路径</h2>
              <small
                >同一 VPC
                内按网卡地址或源网段匹配，需核实路由和安全策略。</small
              >
              <div class="trail" v-for="path in candidates">
                <small>{{ path.title }}</small>
                <div>
                  <template v-for="(node, i) in path.steps">
                    <Icon v-if="i" name="right" /><button
                      class="link"
                      :disabled="node.id === asset.id"
                      @click="go('list', node.id)"
                    >
                      {{ kinds[node.kind] }} · {{ node.name }} {{ node.note }}
                    </button>
                  </template>
                </div>
              </div>
            </div>
            <div class="pad" v-if="edges.length">
              <div class="spread">
                <h2>关联资源</h2>
                <button
                  class="link"
                  @click="explorer?.preview(asset.id, 'links')"
                >
                  快速浏览关联
                </button>
              </div>
              <div class="trail" v-for="path in asset.summary">
                <small>{{ path.title }}</small>
                <div>
                  <template v-for="(node, i) in path.items"
                    ><Icon v-if="i" name="right" /><a
                      @click="go('list', node.id)"
                      ><em>{{ node.product }}</em
                      >{{ node.name }}</a
                    ></template
                  >
                </div>
              </div>
              <div class="chips">
                <button v-for="x in edges" @click="go('list', x.id)">
                  <span
                    >{{ x.out ? "→" : "←" }} {{ x.relation }} ·
                    {{ x.name }}</span
                  >
                </button>
              </div>
            </div>
            <div class="pad">
              <h2>配置与归属</h2>
              <dl>
                <div v-for="(v, k) in asset.fields">
                  <dt>{{ labels[k] || k }}</dt>
                  <dd>
                    {{
                      k === "tags"
                        ? tags(asset).join("、") || "空标签集"
                        : value(v)
                    }}
                    {{ asset.field_meta?.[k]?.unit
                    }}<a
                      v-if="asset.sources?.[k]"
                      :href="asset.sources[k].url"
                      target="_blank"
                      rel="noreferrer"
                      >{{ asset.sources[k].path }} ↗
                    </a>
                    <small v-if="asset.field_meta?.[k]?.retained"
                      >上次有效值</small
                    >
                  </dd>
                </div>
              </dl>
            </div></template
          >
          <div class="pad" v-if="more">
            <button class="btn" @click="links(asset.id, edges.length)">
              加载更多关联
            </button>
          </div>
          <div class="pad" v-for="u in asset.unresolved">
            待核实 · {{ u.Relation }} {{ u.Target }}
          </div>
        </section></template
      >
      <template v-else-if="view === 'list'">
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
              aria-label="精确标签"
              v-model="tag"
              @change="filter()"
              placeholder="标签键=值"
              style="width: 125px; max-width: 100%"
            />
            <AccountSelect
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
            <select v-model="kind" @change="filter()">
              <option value="">全部资源类型</option>
              <option v-for="(v, k) in kinds" :value="k">
                {{ v }}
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
                        ><Icon
                          :name="
                            r.kind.startsWith('compute') ? 'server' : 'box'
                          "
                      /></span>
                      <div>
                        <strong>{{ r.name }}</strong><small class="mono">{{
                          r.native_id
                        }}</small>
                      </div>
                    </button>
                  </td>
                  <td class="wide">
                    {{ kinds[r.kind] }}<small>{{ r.product }}</small>
                    <small
                      v-if="r.kind === 'compute.instance' || r.fields.tags"
                      style="
                        color: #166f73;
                        max-width: 180px;
                        white-space: normal;
                        overflow-wrap: anywhere;
                      "
                      >{{
                        tags(r).join(" · ") ||
                        (r.fields.tags ? "空标签集" : "标签未知")
                      }}</small
                    >
                  </td>
                  <td>
                    {{ vendor(r.scope)
                    }}<small
                      >{{ at(r.scope)?.name }} ·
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
                    <button
                      v-if="has(r.scope, 'relation.read')"
                      class="link"
                      style="margin-right: 10px"
                      @click.stop="go('graph', r.id)"
                    >
                      <Icon name="graph" />拓扑
                    </button>
                    <button
                      class="link"
                      style="margin-right: 10px"
                      @click.stop="explorer?.preview(r.id)"
                    >
                      预览
                    </button>
                    <button class="link">详情 <Icon name="right" /></button>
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
        <SyncPanel :me="me" :runs="runs" @update="runs = $event" />
        <h2 class="pad">采集记录</h2>
        <details v-for="r in runs">
          <summary>
            #{{ r.batch }} · {{ vendor(r.scope) }} · {{ at(r.scope)?.name }} ·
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
            {{ r.error }}
          </summary>
          <table>
            <tbody>
              <tr v-for="c in r.counts">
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
      <Admin v-else-if="view === 'admin' && me.admin" />
      <section class="panel" v-else>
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
