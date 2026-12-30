<script setup lang="ts">
import { ref, computed, watch } from "vue";
import { api, statusText, type Me, type Asset, type Route } from "./api";
import { kinds, labels } from "./labels";
import Branch from "./Branch.vue";
const props = defineProps<{ me: Me; seed?: Asset; coverage?: boolean }>();
type Row = Record<string, any>;
type Batch = { batch: number; published: string; baseline: boolean };
const scopes = computed(() =>
  props.me.scopes.filter((s) =>
    props.me.permissions[s.id]?.includes(
      props.coverage ? "coverage.read" : "asset.history.read",
    ),
  ),
);
const scope = ref(props.seed?.scope || scopes.value[0]?.id);
const can = (a: string) => props.me.permissions[scope.value]?.includes(a);
const modes: Record<string, string> = {
  events: "变更记录",
  assets: "历史清单",
  archive: "归档库",
};
const mode = ref(props.coverage ? "quality" : "events");
const page = ref(0),
  more = ref(false),
  q = ref(""),
  field = ref(""),
  risk = ref(""),
  product = ref(""),
  from = ref(""),
  to = ref(""),
  at = ref("");
const list = ref<Row[]>([]),
  runs = ref<Batch[]>([]),
  error = ref(""),
  busy = ref(false);
const trail = ref<string[]>([]),
  graph = ref(false),
  before = ref(0),
  after = ref(0),
  selected = ref(0);
const left = ref<Row>(),
  right = ref<Row>();
const current = computed(() => trail.value.at(-1) || "");
const time = (s: string) => new Date(s).toLocaleString();
const fmt = (x: unknown): string => {
  if (x == null || x === "") return "—";
  if (Array.isArray(x)) return x.map(fmt).join("、") || "空集合";
  if (typeof x === "boolean") return x ? "是" : "否";
  if (typeof x === "object")
    return (
      Object.entries(x)
        .map(([key, v]) => key + "=" + fmt(v))
        .join(" · ") || "空集合"
    );
  return String(x);
};
const show = (key: string, x: any) =>
  key === "归属"
    ? [x?.service, x?.team, x?.owner].filter(Boolean).join(" / ") || "未分配"
    : fmt(x);
const productOptions = ref<string[]>([]),
  showAll = ref(false),
  pathLimit = ref(30),
  cursor = ref(0);

const get = (params: Row) =>
  api<Row>("scopes/" + scope.value + "/history?" + new URLSearchParams(params));
let ticket = 0;
async function run(fn: (i: number) => Promise<void>) {
  const i = ++ticket;
  busy.value = true;
  error.value = "";
  try {
    await fn(i);
  } catch (e) {
    if (i === ticket) {
      error.value = String(e);
      left.value = right.value = undefined;
      list.value = [];
    }
  } finally {
    if (i === ticket) busy.value = false;
  }
}
function search(n = 0) {
  page.value = n;
  list.value = [];
  more.value = false;
  return run(async (i) => {
    const params: Row = {
      mode: mode.value,
      page: n,
      q: q.value.trim(),
      product: product.value.trim(),
      batch: selected.value,
      id: props.seed?.id || "",
    };
    if (mode.value === "events") {
      params.field = field.value.trim();
      params.risk = risk.value;
      if (from.value && to.value && from.value > to.value)
        throw Error("起始时间不能晚于结束时间");
      if (from.value) params.from = new Date(from.value).toISOString();
      if (to.value)
        params.to = new Date(
          new Date(to.value).getTime() + 59999,
        ).toISOString();
    }
    const res = await get(params);
    if (i !== ticket) return;
    list.value = res.items || [];
    more.value = res.more;
  });
}
let batchTicket = 0;
async function batches(params: Row = {}, append = false) {
  const request = ++batchTicket;
  const id = scope.value;
  if (!id || props.coverage) return;
  const rows: Batch[] = (await get({ mode: "batches", ...params })).items || [];
  if (request !== batchTicket || id !== scope.value) return;
  const keep = runs.value.filter((r) =>
    [selected.value, after.value, before.value].includes(r.batch),
  );
  const all = [...(append ? runs.value : keep), ...rows];
  runs.value = Array.from(new Map(all.map((r) => [r.batch, r])).values()).sort(
    (a, b) => b.batch - a.batch,
  );
  cursor.value = rows.length === 200 ? rows.at(-1)!.batch : 0;
  return rows;
}
const older = () =>
  batches({ before: cursor.value }, true).catch(
    (e) => (error.value = String(e)),
  );
watch(
  scope,
  () => {
    trail.value = [];
    selected.value = 0;
    runs.value = [];
    cursor.value = 0;
    before.value = after.value = 0;
    product.value = "";
    productOptions.value = [];
    at.value = "";
    const id = scope.value;
    if (!props.coverage && id)
      api<Row>("resources?options=products&scope=" + id)
        .then((r) => {
          if (scope.value === id) productOptions.value = r.products || [];
        })
        .catch(() => {});
    search();
    batches().catch((e) => (error.value = String(e)));
  },
  { immediate: true },
);
async function open(x: Row) {
  try {
    const id = scope.value;
    if (!runs.value.length || (!selected.value && mode.value === "assets"))
      await batches();
    if (id !== scope.value) return;
    const target =
      mode.value === "events"
        ? x.batch
        : selected.value ||
          (mode.value === "archive" ? x.batch : runs.value[0]?.batch) ||
          x.batch;
    if (
      !runs.value.some((r) => r.batch === target) ||
      !runs.value.some((r) => r.batch < target) ||
      mode.value === "events"
    )
      await batches({ batch: target });
    if (id !== scope.value) return;
    after.value = target;
    if (
      x.archived &&
      x.last_seen &&
      !runs.value.some((r) => r.batch === x.last_seen)
    )
      await batches({ batch: x.last_seen }, true);
    if (id !== scope.value) return;
    before.value =
      x.archived &&
      runs.value.some((r) => r.batch === x.last_seen) &&
      x.last_seen !== target
        ? x.last_seen
        : runs.value.find((r) => r.batch < target)?.batch || 0;
    graph.value = false;
    trail.value = [x.resource];
    compare();
  } catch (e) {
    error.value = String(e);
  }
}
function compare() {
  pathLimit.value = 30;
  showAll.value = false;
  left.value = right.value = undefined;
  run(async (i) => {
    const snapshot = (batch: number) =>
      batch
        ? get({ mode: "snapshot", id: current.value, batch })
        : Promise.resolve(undefined);
    const [a, b] = await Promise.all([
      snapshot(before.value),
      snapshot(after.value),
    ]);
    if (i === ticket) {
      left.value = a;
      right.value = b;
    }
  });
}
function back() {
  trail.value.pop();
  if (current.value) compare();
  else {
    left.value = right.value = undefined;
    search(page.value);
  }
}
function jump(id: string) {
  if (id !== current.value) {
    trail.value.push(id);
    compare();
  }
}
async function asOf() {
  if (!at.value) return;
  try {
    const rows = await batches({ at: new Date(at.value).toISOString() });
    if (!rows) return;
    if (!rows.length) {
      error.value = "该时间还没有可用发布";
      return;
    }
    if (current.value) {
      after.value = rows[0].batch;
      compare();
    } else {
      selected.value = rows[0].batch;
      search();
    }
  } catch (e) {
    error.value = String(e);
  }
}
const attributes = computed(() => {
  const fields = (x?: Row) =>
    x?.asset ? { ...x.asset.fields, 归属: x.owner } : ({} as Row);
  const a = fields(left.value),
    b = fields(right.value);
  return [...new Set([...Object.keys(a), ...Object.keys(b)])]
    .map((k) => ({
      k,
      a: a[k],
      b: b[k],
      changed: before.value && fmt(a[k]) !== fmt(b[k]),
    }))
    .sort((x, y) => Number(!!y.changed) - Number(!!x.changed));
});
function routes(s?: Row) {
  const out = new Map<
    string,
    { route: Route; signature: string; held: boolean }
  >();
  const nodes = new Map<string, Row>(
    (s?.nodes || []).map((n: Row) => [n.resource, n]),
  );
  for (const route of (s?.asset?.paths || []) as Route[]) {
    const key = JSON.stringify([
      route.title,
      route.steps.map((x) => [x.id, x.via]),
    ]);
    out.set(key, { route, signature: fmt(route.steps), held: false });
  }
  for (const l of s?.links || []) {
    const n = nodes.get(l.id);
    if (!n) continue;
    const route = {
      title: "直接关系",
      steps: [
        { id: s!.asset.id, name: s!.asset.name, kind: s!.asset.kind },
        {
          id: l.id,
          name: n.name,
          kind: n.kind,
          via: (l.out ? "→ " : "← ") + l.relation,
          note: [
            l.retained ? "待复核" : l.basis,
            l.api,
            l.field_path,
            n.fields?.port ? "端口 " + n.fields.port : "",
          ]
            .filter(Boolean)
            .join(" · "),
        },
      ],
    };
    out.set(JSON.stringify([l.id, l.relation, l.out]), {
      route,
      signature: fmt([
        l.basis,
        n.name,
        Object.entries(n.fields || {}).filter(
          ([k]) =>
            ![
              "state",
              "phase",
              "health",
              "sync_delay",
              "capacity_used",
              "storage_used",
            ].includes(k),
        ),
      ]),
      held: !!l.retained || !!s?.archived,
    });
  }
  return out;
}
const delta = computed(() => {
  const a = routes(left.value),
    b = routes(right.value);
  return [...new Set([...a.keys(), ...b.keys()])]
    .map((k) => {
      const x = a.get(k),
        y = b.get(k);
      const affected = (ref?: Row, route?: Route) =>
        route?.steps.some((step) =>
          ref?.links?.some((l: Row) => l.retained && l.id === step.id),
        );
      const status =
        affected(left.value, y?.route) ||
        affected(right.value, x?.route) ||
        x?.held ||
        y?.held ||
        [left.value, right.value].some(
          (s) => s?.asset?.paused || s?.asset?.missing || s?.archived,
        )
          ? "留存"
          : !before.value
            ? "当前"
            : !x
              ? "新增"
              : !y
                ? "移除"
                : x.signature !== y.signature
                  ? "修改"
                  : "不变";
      return {
        status,
        route: (y || x)!.route,
        old: status === "修改" ? x?.route : undefined,
      };
    })
    .sort((x, y) => Number(x.status === "不变") - Number(y.status === "不变"));
});
const differences = computed(() =>
  delta.value.filter((d) => d.status !== "不变"),
);
const visible = computed(() =>
  showAll.value ? delta.value : differences.value,
);
const event = (d: Row) =>
  d.event ||
  (d.added
    ? "新增关系 · " + d.added
    : d.removed
      ? "移除关系 · " + d.removed
      : d["归属调整"]
        ? "归属调整"
        : d.metrics
          ? "运行状态"
          : "配置修改");
const qualityStatus: Row = {
  unconfirmed: "详情未确认删除",
  denied: "认证或授权失败",
  failed: "失败",
  partial: "采集中断",
  ok: "成功",
};
async function download(batch: number) {
  await run(async () => {
    const res = await get({ mode: "export", batch });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(
      new Blob([JSON.stringify(res.items?.[0]?.counts || {}, null, 2)], {
        type: "application/json",
      }),
    );
    a.download = "diagnostics.json";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });
}
</script>
<template>
  <section class="panel journal pad">
    <div class="bar">
      <select
        v-if="!seed"
        aria-label="历史账号地域"
        v-model="scope"
        :disabled="!!current"
      >
        <option v-for="s in scopes" :value="s.id">
          {{ s.name }} · {{ s.provider }} / {{ s.account }} / {{ s.region }}
        </option>
      </select>
      <template v-if="!current && !coverage">
        <button
          v-for="(v, k) in modes"
          :class="{ primary: mode === k }"
          @click="
            mode = String(k);
            search();
          "
        >
          {{ v }}
        </button>
      </template>
      <button v-if="current" @click="back">
        ← 返回{{ trail.length > 1 ? "上个资产" : "列表" }}
      </button>
      <span v-if="busy">正在查询…</span>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="coverage">
      <details v-for="r in list">
        <summary>
          #{{ r.batch }} · {{ time(r.started) }} · {{ statusText(r.status) }} ·
          保护 {{ r.release.protected }} 项
        </summary>
        <p v-if="r.error && r.status !== 'partial'">{{ r.error }}</p>
        <button @click="download(r.batch)">导出脱敏计数</button>
        <p v-for="(v, k) in r.release.products">
          {{ k }}
          {{
            v.failed
              ? "· 失败"
              : v.home
                ? "· 归属地域采集"
                : v.disabled
                  ? "· 未执行"
                  : ""
          }}　已观测 {{ v.observed || 0 }}　未更新 {{ v.paused || 0 }}　待复核
          {{ v.review || 0 }}　未解析
          {{ v.unresolved || 0 }}
        </p>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>操作</th>
                <th>结果</th>
                <th>调用</th>
                <th>页</th>
                <th>记录</th>
                <th>毫秒</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(v, k) in r.counts">
                <td>{{ v.label }} · {{ k }}</td>
                <td>
                  {{ qualityStatus[v.status] || "—" }}
                  {{ v.records === 0 && v.status === "ok" ? "空集" : "" }}
                </td>
                <td>{{ v.calls }}</td>
                <td>{{ v.pages }}</td>
                <td>{{ v.records }}</td>
                <td>{{ v.duration_ms }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </details>
    </template>
    <template v-else>
      <div class="bar">
        <label v-if="current"
          >从
          <select v-model="before" @change="compare">
            <option :value="0">不对比</option>
            <option v-for="b in runs" :value="b.batch">
              #{{ b.batch }} · {{ time(b.published) }}
              {{ b.baseline ? "迁移基线" : "" }}
            </option>
          </select></label
        >
        <label v-if="current"
          >到
          <select v-model="after" @change="compare">
            <option v-for="b in runs" :value="b.batch">
              #{{ b.batch }} · {{ time(b.published) }}
              {{ b.baseline ? "迁移基线" : "" }}
            </option>
          </select></label
        >
        <select
          v-else
          v-model="selected"
          @change="search()"
          aria-label="发布批次"
        >
          <option :value="0">
            {{ mode === "events" ? "全部发布" : "最新发布" }}
          </option>
          <option v-for="b in runs" :value="b.batch">
            #{{ b.batch }} · {{ time(b.published) }}
            {{ b.baseline ? "迁移基线" : "" }}
          </option>
        </select>
        <button v-if="cursor" @click="older">加载更早批次</button>
        <button
          v-if="at"
          @click="
            at = '';
            batches().catch((e) => (error = String(e)));
          "
        >
          加载最新批次
        </button>
        <input
          v-model="at"
          type="datetime-local"
          step="1"
          aria-label="历史时间"
        /><button @click="asOf">定位到该时间</button>
      </div>
      <template v-if="!current">
        <form class="bar" @submit.prevent="search()">
          <input v-if="!seed" placeholder="名称、ID、归属" v-model="q" /><input
            list="history-products"
            placeholder="产品，如 BCC"
            v-model="product"
          />
          <datalist id="history-products">
            <option v-for="v in productOptions" :value="v" /></datalist
          ><template v-if="mode === 'events'">
            <input placeholder="字段，如 port" v-model="field" />
            <select v-model="risk" aria-label="风险">
              <option value="">所有类型</option>
              <option v-for="k in ['高风险', '普通', '采集', '运行状态']">
                {{ k }}
              </option>
            </select>
            <label>起 <input type="datetime-local" v-model="from" /></label
            ><label
              >止 <input type="datetime-local" v-model="to"
            /></label> </template
          ><button class="primary">查询</button>
        </form>
        <small
          >按浏览器本地时间显示 CMDB
          观测和发布时间。云端实际变更时间和操作人未知。历史归属取发布时的值。</small
        >
        <article v-for="x in list">
          <div class="bar">
            <button class="link" @click="open(x)">{{ x.name }}</button><span
              >{{ x.product }} · {{ kinds[x.kind] || x.kind }} ·
              {{ x.native_id }}</span
            >
            <b v-if="x.diff" :class="{ red: x.risk === '高风险' }"
              >{{ x.risk }} · {{ event(x.diff) }}</b
            >
            <span v-else
              >{{ x.owner?.service }} {{ x.owner?.team }} {{ x.owner?.owner }}
              {{ x.hold }} {{ x.retained && x.tags ? "上次有效标签 · " : "" }}
              {{ x.tags ? fmt(x.tags) : "" }}</span
            >
          </div>
          <small
            >#{{ x.batch }} {{ x.time ? "· 观测 " + time(x.time) : "" }}
            {{ x.published ? "· 发布 " + time(x.published) : "" }}</small
          >
          <p v-if="x.diff?.['归属调整']">
            归属 · {{ show("归属", x.diff["归属调整"][0]) }} →
            {{ show("归属", x.diff["归属调整"][1]) }}
          </p>
          <p
            v-if="x.diff"
            v-for="(pair, k) in x.diff?.fields || x.diff?.metrics || {}"
          >
            {{ labels[k] || k }}　{{ fmt(pair[0]) }} → {{ fmt(pair[1]) }}
          </p>
        </article>
        <div class="bar">
          <button :disabled="!page" @click="search(page - 1)">上一页</button
          >{{ page + 1
          }}<button :disabled="!more" @click="search(page + 1)">下一页</button>
        </div>
      </template>
      <template v-else-if="right">
        <h3>{{ right.asset?.name || left?.asset?.name || current }}</h3>
        <p v-for="s in [left, right].filter(Boolean) as Row[]">
          #{{ s.batch }} ·
          {{
            s.absent
              ? "该批次没有此资产"
              : s.archived
                ? "已归档"
                : s.asset.paused
                  ? "本次未更新"
                  : s.asset.missing
                    ? "待复核"
                    : "已观测"
          }}
          {{ s.asset?.hold }}
          {{ s.last_seen ? "· 最后观测 #" + s.last_seen : "" }}
        </p>
        <div class="bar">
          <button :class="{ primary: !graph }" @click="graph = false">
            资源详情</button
          ><button
            v-if="can('relation.read')"
            :class="{ primary: graph }"
            @click="graph = true"
          >
            关系拓扑
          </button>
        </div>
        <template v-if="graph">
          <div v-if="before" class="bar">
            变更或待核实 {{ differences.length }} 条 · 未变化
            {{ delta.length - differences.length }} 条
            <label v-if="delta.length > differences.length"
              ><input type="checkbox" v-model="showAll" /> 显示未变化关系</label
            >
          </div>
          <p>
            箭头表示关系方向。留存关系未经本次采集确认。点击节点可沿用当前批次查看。
          </p>
          <div
            class="scroll"
            v-for="d in visible.slice(0, pathLimit)"
            :class="{
              red: d.status === '移除',
              green: d.status === '新增',
              orange: d.status === '修改',
            }"
          >
            <b>{{ d.status }} · {{ d.route.title }}</b>
            <Branch
              v-if="d.old"
              :routes="[d.old.steps]"
              :focus="current"
              @jump="jump"
            />
            <Branch :routes="[d.route.steps]" :focus="current" @jump="jump" />
          </div>
          <button v-if="visible.length > pathLimit" @click="pathLimit += 30">
            查看更多关系（剩余 {{ visible.length - pathLimit }} 条）
          </button>
          <p v-if="delta.length && !visible.length">
            两个批次的关系相同，可勾选显示未变化关系。
          </p>
          <p v-if="!delta.length">没有可展示的关系</p>
        </template>
        <div class="scroll" v-else>
          <table>
            <thead>
              <tr>
                <th>字段</th>
                <th v-if="before">#{{ before }}</th>
                <th>#{{ after }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="f in attributes" :class="{ orange: f.changed }">
                <td>{{ labels[f.k] || f.k }}</td>
                <td v-if="before">
                  {{ show(f.k, f.a) }}
                  <small v-if="left?.asset?.field_meta?.[f.k]?.retained"
                    >上次有效值</small
                  >
                </td>
                <td>
                  {{ show(f.k, f.b) }}
                  <small v-if="right?.asset?.field_meta?.[f.k]?.retained"
                    >上次有效值</small
                  >
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </template>
    <p v-if="!current && !busy && !error && !list.length">当前条件下没有记录</p>
  </section>
</template>
<style scoped>
.journal {
  --w: 170px;
  --tone: #28539d;
  overflow-wrap: anywhere;
  min-width: 0;
  margin-bottom: 16px;
}
.bar {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  align-items: center;
  margin: 10px 0;
}
input,
select,
label {
  max-width: 100%;
  min-width: 0;
}
article,
details,
.scroll {
  border-top: 1px solid var(--line);
  padding: 12px 0;
}
summary {
  cursor: pointer;
  font-weight: 600;
}
.link {
  color: var(--blue);
  font-weight: 600;
}
small {
  color: var(--muted);
}
.scroll {
  overflow: auto;
  max-height: 64vh;
}
td {
  white-space: normal;
  max-width: 420px;
}
.red,
[role="alert"] {
  color: #ab2039;
  background: #fff2f3;
}
.green {
  color: #00764a;
  background: #e9fff5;
}
.orange {
  color: #984308;
  background: #fff5e5;
}
</style>
