<script setup lang="ts">
import { ref, computed } from "vue";
import {
  api,
  mock,
  setToken,
  type Me,
  type Asset,
  type Edge,
  type Count,
  type Run,
} from "./api";
import { kinds, labels } from "./labels";
import Icon from "./Icon.vue";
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
  graph: ["关系拓扑", "graph"],
  runs: ["采集记录", "time"],
  access: ["我的权限", "shield"],
  admin: ["权限管理", "settings"],
};
const view = ref("list"),
  q = ref(""),
  kind = ref(""),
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
          me.value?.scopes
            .filter((s) => !scope.value || scope.value === s.id)
            .map((s) => s.provider + s.account),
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
  });
}
async function list() {
  const query = new URLSearchParams({
    q: q.value,
    scope: String(scope.value),
    kind: kind.value,
    page: String(page.value),
    limit: "8",
  });
  const res = await api<{ counts: Count[]; items: Asset[] }>(
    "resources?" + query,
  );
  counts.value = res.counts || [];
  rows.value = res.items;
}
async function links(id: string, offset = 0) {
  const res = await api<{ items: Edge[]; more: boolean }>(
    "resources/" + id + "/relations?offset=" + offset,
  );
  edges.value = offset ? [...edges.value, ...res.items] : res.items;
  more.value = res.more;
}
async function load(section: string, id = "") {
  open.value = false;
  const previous = asset.value;
  asset.value = undefined;
  edges.value = [];
  history.value = [];
  runs.value = [];
  me.value = await api<Me>("me/permissions");
  if (section === "graph" && !id) {
    id =
      previous?.id ||
      rows.value.find((r) => has(r.scope, "relation.read"))?.id ||
      "";
    if (!id) {
      const s = me.value.scopes.find((s) => has(s.id, "relation.read"));
      if (s)
        id =
          (await api<{ items: Asset[] }>("resources?limit=1&scope=" + s.id))
            .items[0]?.id || "";
    }
    if (!id) throw Error("暂无可查看的关联");
  }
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
function go(section: string, id = "") {
  run(() => load(section, id));
}
function filter(p = 1) {
  page.value = p;
  go("list");
}
function reset(id = 0) {
  q.value = "";
  scope.value = id;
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
function replay(id: number) {
  run(async () => {
    await api("scopes/" + id + "/replay", "POST");
    await load("runs");
  });
}
const sides = computed(() => [
  edges.value.filter((x) => !x.out),
  edges.value.filter((x) => x.out),
]);
const height = computed(
  () => Math.max(3, ...sides.value.map((x) => x.length)) * 98,
);
const y = (i: number, n: number) => height.value / 2 + (i - (n - 1) / 2) * 98;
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
      <div class="brand"><Icon name="stack" />CMDB <small>v0.5</small></div>
      <div class="label">资产管理</div>
      <template v-for="(entry, k) in nav" :key="k">
        <div v-if="k === 'access'" class="label">系统管理</div>
        <button
          v-if="
            k === 'history'
              ? false
              : k === 'admin'
                ? me.admin
                : k === 'runs'
                  ? any('coverage.read')
                  : k === 'graph'
                    ? any('relation.read')
                    : true
          "
          class="nav"
          :class="{ active: view === k }"
          @click="go(k)"
        >
          <Icon :name="entry[1]" />{{ entry[0] }}
        </button></template
      >
      <div class="bottom">
        <div class="label">云账号</div>
        <button
          v-for="s in me.scopes"
          :key="s.id"
          class="cloud"
          @click="reset(s.id)"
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
        >云资源管理 <Icon name="right" /><b>{{ nav[view][0] }}</b>
      </div>
      <div class="row">
        <span class="sub" v-if="me.scopes.some((s) => s.demo)">含合成数据</span
        ><button class="user" @click="go('access')">
          <span class="avatar">{{ me.name[0] }}</span>{{ me.name }}</button
        ><button v-if="!mock" aria-label="退出登录" @click="logout">
          <Icon name="exit" />
        </button>
      </div>
    </header>
    <main>
      <button v-if="asset" class="back" @click="go('list')">
        <Icon name="arrow" />返回资产台账
      </button>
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
            <Icon name="time" />采集记录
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
              v-if="has(asset.scope, 'asset.history.read')"
              :class="{ active: view === 'history' }"
              @click="go('history', asset.id)"
              >变更记录</a
            >
          </div>
          <template v-if="view === 'graph'"
            ><div class="spread pad">
              <b>引用当前资源</b><small>点击节点继续追踪</small
              ><b>当前资源引用</b>
            </div>
            <div class="scroll">
              <div class="diagram" :style="{ height: height + 'px' }">
                <svg width="100%" :height="height">
                  <defs>
                    <marker
                      id="arrow"
                      markerWidth="7"
                      markerHeight="7"
                      refX="6"
                      refY="3"
                      orient="auto"
                    >
                      <path d="M0 0 6 3 0 6Z" fill="#608ddd" />
                    </marker>
                  </defs>
                  <template v-for="(side, j) in sides">
                    <line
                      v-for="(_, i) in side"
                      :x1="j ? '63%' : '28%'"
                      :x2="j ? '72%' : '37%'"
                      :y1="j ? height / 2 : y(i, side.length)"
                      :y2="j ? y(i, side.length) : height / 2"
                      stroke="#86a7df"
                      stroke-width="1.8"
                      marker-end="url(#arrow)"
                    />
                  </template>
                </svg>
                <div class="node center" style="left: 37%; top: 50%">
                  <small>{{ asset.product }}</small>{{ asset.name }}
                </div>
                <template v-for="(side, j) in sides"
                  ><button
                    class="node"
                    v-for="(x, i) in side"
                    :style="{
                      left: j ? '72%' : '2%',
                      top: y(i, side.length) + 'px',
                    }"
                    @click="go('graph', x.id)"
                  >
                    <em>{{ x.relation }}</em><b>{{ x.name }}</b
                    ><small>{{ kinds[x.kind] }} · {{ x.native_id }}</small>
                  </button></template
                >
              </div>
            </div></template
          >
          <div v-else-if="view === 'history'" class="pad">
            <div v-for="h in history" class="pad">
              <b
                >批次 #{{ h.Batch }} ·
                {{ new Date(h.Time).toLocaleString() }}</b
              >
              <p v-for="(v, k) in h.Diff">{{ k }} · {{ v }}</p>
            </div>
          </div>
          <template v-else
            ><div class="pad" v-if="edges.length">
              <h2>关联资源</h2>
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
                    {{ value(v) }} {{ asset.sources?.[k]?.unit
                    }}<a
                      v-if="asset.sources?.[k]"
                      :href="asset.sources[k].url"
                      target="_blank"
                      rel="noreferrer"
                      >{{ asset.sources[k].path }} ↗
                      {{ asset.sources[k].retained ? "上次有效值" : "" }}</a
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
            <select v-model="scope" @change="filter()">
              <option :value="0">全部云账号</option>
              <option v-for="s in me.scopes" :value="s.id">
                {{ vendor(s.id) }} · {{ s.name }} / {{ s.region }}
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
      <section v-else-if="view === 'runs'" class="panel">
        <div class="pad">
          <button
            class="btn"
            v-for="s in me.scopes.filter(
              (s) => !mock && s.demo && has(s.id, 'cloud.sync.run'),
            )"
            @click="replay(s.id)"
          >
            回放{{ vendor(s.id) }} · {{ s.name }}
          </button>
        </div>
        <details v-for="r in runs">
          <summary>
            #{{ r.batch }} · {{ vendor(r.scope) }} ·
            {{ new Date(r.started).toLocaleString() }} · {{ r.status }}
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
            <span v-for="a in me.permissions[s.id]">{{ a }}</span>
          </div>
        </div>
      </section>
    </main>
  </div>
</template>
