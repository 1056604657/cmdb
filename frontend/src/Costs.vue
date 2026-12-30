<script setup lang="ts">
import { ref, computed, reactive, watch, onUnmounted } from "vue";
import Optimization from "./Optimization.vue";
import Budgets from "./Budgets.vue";
import { api, downloadBills, type Scope } from "./api";
const props = defineProps<{
  memory: { filters?: ReturnType<typeof defaults> };
  version: number;
}>();
defineEmits<{ asset: [id: string, history: boolean] }>();
type Entry = {
  Scope: number;
  Period: string;
  Product: string;
  Segment: string | null;
  Amount: number;
};
type Job = {
  Scope: number;
  Period: string;
  State: string;
  Message: string;
  Completed: string;
  Lines: number;
};
type Link = {
  Kind: string;
  Product: string;
  ID: string;
  Account: string;
  Provider: string;
  Region: string;
  Native: string;
  Events: number;
};
type Line = {
  Scope: number;
  SKU: string;
  Native: string;
  Name: string;
  Region: string;
  Item: string;
  Unit: string;
  Owner: string;
  Mode: string;
  Due: number;
  Paid: number;
  PaidMissing: boolean;
  Original: number;
  Coupon: number;
  Discount: number;
  Bill: string;
  Tags: Record<string, string>;
  Payer: string;
  Price: string;
  Quantity: string;
  Spec: string;
  Category: string;
  Start: string;
  End: string;
  Reason: string;
  Now: number;
  Before: number;
  OldSpec: string;
  NewSpec: string;
  OldPrice: string;
  NewPrice: string;
  OldQty: string;
  NewQty: string;
  OldDiscount: number;
  NewDiscount: number;
};
type Report = {
  accounts: Scope[];
  jobs: Job[];
  detail: number[];
  sync: number[];
  export: number[];
  series: Entry[];
  facets: Record<string, string[]>;
  tags: { Key: string; Value: string }[];
  lines: Line[];
  changes: Line[];
  sums: { Count: number; Amount: number; Increase: number; Decrease: number };
  links: Link[];
};
const today = new Date(Date.now() + 28800000).toISOString().slice(0, 7);
function shift(m: string, n: number) {
  if (!/^\d{4}-(0[1-9]|1[012])$/.test(m)) return "";
  const d = new Date(m + "-01T00:00:00Z");
  d.setUTCMonth(d.getUTCMonth() + n);
  return d.toISOString().slice(0, 7);
}
function defaults() {
  return {
    from: shift(today, -12),
    to: shift(today, -1),
    month: shift(today, -1),
    metric: "due",
    provider: "",
    scope: "",
    product: "",
    sku: "",
    region: "",
    owner: "",
    mode: "",
    spec: "",
    tags: [] as string[],
    untagged: false,
    missing: "",
    key: "service",
    group: "scope",
    view: "overview",
    sort: "",
    q: "",
    page: 1,
  };
}
const f = reactive(props.memory.filters ?? defaults());
props.memory.filters = f;
const labels = {
  product: "产品",
  sku: "产品代码",
  region: "地域",
  mode: "计费方式",
  spec: "规格",
  owner: "资源账号",
};
const groups = {
  provider: "云厂商",
  scope: "账号",
  product: "产品",
  tag: "标签",
};
const vendors: Record<string, string> = {
  baidu: "百度智能云",
  volcengine: "火山引擎",
};
const metrics: Record<string, string> = {
  due: "账单应付",
  paid: "现金 / 实值",
  share: "摊销成本",
};
const jobLabels: Record<string, string> = {
  ready: "完成",
  failed: "失败",
  queued: "排队中",
};
const tabs = {
  overview: "费用总览",
  detail: "月度明细",
  delta: "增减分析",
  optimize: "成本优化",
  budgets: "预算与预警",
};
const colors = [
  "#3166db",
  "#12a498",
  "#9066d7",
  "#e99938",
  "#628ba4",
  "#b26396",
  "#8291a8",
];
const data = ref<Report>(),
  rows = ref<Report>(),
  busy = ref(false),
  err = ref(""),
  msg = ref(""),
  expanded = ref(-1),
  search = ref(f.q),
  tag = ref(""),
  status = ref(false);
const accounts = computed(
  () =>
    data.value?.accounts.filter(
      (s) => !f.provider || s.provider === f.provider,
    ) || [],
);
const selected = computed(() =>
  accounts.value.filter((s) => !f.scope || String(s.id) === f.scope),
);
function can(k: "detail" | "export") {
  return (
    !!selected.value.length &&
    selected.value.every((s) => data.value?.[k].includes(s.id))
  );
}
function account(id: number) {
  return data.value?.accounts.find((s) => s.id === id)!;
}
const name = (id: number) => {
  const a = account(id);
  return a?.name ? a.name + " · " + a.account : a?.account;
};
const months = computed(() => {
  let m = f.from;
  const a: string[] = [];
  while (m && m <= f.to && a.length < 36) {
    a.push(m);
    m = shift(m, 1);
  }
  return a;
});
const prev = computed(() => shift(f.month, -1));
const jobs = computed(
  () =>
    new Map((data.value?.jobs || []).map((j) => [j.Scope + "/" + j.Period, j])),
);
const job = (id: number, m: string) => jobs.value.get(id + "/" + m);
const complete = (m: string) =>
  selected.value.length > 0 &&
  selected.value.every((s) => job(s.id, m)?.State === "ready");
const missing = computed(() =>
  [shift(f.from, -1), ...months.value].filter((m) => !complete(m)),
);
const comparable = computed(() => complete(f.month) && complete(prev.value));
const tagList = computed(() => data.value?.tags || []);
const keyList = computed(() =>
  Array.from(new Set(tagList.value.map((t) => t.Key))),
);
const visible = computed(
  () => (f.view === "detail" ? rows.value?.lines : rows.value?.changes) || [],
);
function link(l: Line) {
  const a = account(l.Scope);
  const matches = rows.value?.links?.filter(
    (r) =>
      r.Provider === a.provider &&
      r.Account === a.account &&
      r.Native === l.Native &&
      (["BCC", "ECS"].includes(l.SKU.toUpperCase())
        ? r.Kind === "compute.instance"
        : r.Product.toUpperCase() === l.SKU.toUpperCase()) &&
      (!l.Region || r.Region === l.Region),
  );
  return matches?.length === 1 ? matches[0] : undefined;
}
function params(view: string) {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(f)) {
    if (["tags", "view", "page", "sort", "q"].includes(k) || !v) continue;
    p.set(k, v === true ? "1" : String(v));
  }
  f.tags.forEach((v) => p.append("tag", v));
  p.set("view", view);
  if (view !== "overview") {
    p.set("page", String(f.page));
    p.set("sort", f.sort);
    p.set("q", f.q);
  }
  return p.toString();
}
let controller: AbortController | undefined,
  timer: number | undefined,
  last = "";
async function load(force = false) {
  window.clearTimeout(timer);
  controller?.abort();
  if (["optimize", "budgets"].includes(f.view)) {
    busy.value = false;
    return;
  }
  const ac = (controller = new AbortController());
  err.value = "";
  expanded.value = -1;
  rows.value = undefined;
  busy.value = true;
  try {
    if (
      !f.from ||
      !f.to ||
      f.from > f.to ||
      f.to > today ||
      f.to > shift(f.from, 35)
    )
      throw Error("请选择不超过 36 个月的有效账期");
    const query = params("overview");
    const summaryKey = new URLSearchParams(query);
    summaryKey.delete("month");
    if (f.group !== "tag") {
      summaryKey.delete("group");
      summaryKey.delete("key");
    }
    const key = summaryKey.toString();
    if (force || key !== last) {
      const result = await api<Report>(
        "cost?" + query,
        "GET",
        undefined,
        ac.signal,
      );
      if (ac.signal.aborted) return;
      data.value = result;
      last = key;
    }
    if (
      f.view !== "overview" &&
      can("detail") &&
      (f.view !== "delta" || comparable.value)
    ) {
      const detail = await api<Report>(
        "cost?" + params(f.view),
        "GET",
        undefined,
        ac.signal,
      );
      if (ac.signal.aborted) return;
      rows.value = detail;
      if (data.value) data.value.jobs = detail.jobs;
    }
    if (
      data.value?.jobs?.some((j) => j.State === "queued") ||
      (data.value?.jobs?.length === 0 && f.to >= shift(today, -13))
    )
      timer = window.setTimeout(() => load(true), 6000);
  } catch (e) {
    if (!ac.signal.aborted) {
      err.value = String(e);
      last = "";
      data.value = undefined;
    }
  } finally {
    if (!ac.signal.aborted) busy.value = false;
  }
}
watch(
  () => [props.version, params(f.view)],
  ([version], old) => {
    void load(version !== old?.[0]);
  },
  { immediate: true },
);
watch(
  () => params("overview"),
  () => {
    f.page = 1;
    f.q = search.value = "";
    msg.value = "";
  },
  { flush: "sync" },
);
onUnmounted(() => {
  controller?.abort();
  window.clearTimeout(timer);
});
function range(start: string, end: string) {
  f.from = start;
  f.to = end;
  f.month = end;
}
function changeView(v: string) {
  f.view = v;
  f.page = 1;
  search.value = f.q = "";
}
function filterTag(t: string) {
  if (!t) return;
  f.tags = f.tags.filter((x) => x.split("=")[0] !== t.split("=")[0]).concat(t);
  f.untagged = false;
  f.missing = "";
  tag.value = "";
}
function drill(group: string, value: string | null) {
  if (group === "tag") {
    if (value === null) f.missing = f.key;
    else filterTag(f.key + "=" + value);
  } else if (group === "provider") {
    f.provider = value!;
  } else if (group === "scope") f.scope = value!;
  else f.product = value!;
  if (can("detail")) changeView("detail");
}
async function sync(id: number, m: string) {
  try {
    await api("cost/sync", "POST", { Scope: id, Period: m });
    msg.value = name(id) + " " + m + " 已提交更新";
    await load(true);
  } catch {
    msg.value = "提交失败，请检查托管凭据、权限或稍后重试";
  }
}
async function download() {
  try {
    await downloadBills(params("export"), f.month);
  } catch (e) {
    msg.value = String(e);
  }
}
const money = (n: number) =>
  n == null
    ? "—"
    : (n / 1e6).toLocaleString("zh-CN", {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
      });
const signed = (n: number) => (n > 0 ? "+" : "") + money(n);
const pct = (a: number, b: number) =>
  b > 0 ? ((100 * a) / b).toFixed(1) + "%" : "—";
const tone = (n: number) => (n > 0 ? "up" : n < 0 ? "down" : "");
const sum = (items: Entry[], month?: string) =>
  items.reduce(
    (v, x) =>
      v + ((month ? x.Period === month : x.Period >= f.from) ? x.Amount : 0),
    0,
  );
const series = computed(() => data.value?.series || []);
const total = computed(() => sum(series.value)),
  now = computed(() => sum(series.value, f.month)),
  before = computed(() => sum(series.value, prev.value));
function split(group: string) {
  const map = new Map<string | null, Entry[]>();
  for (const x of series.value) {
    const value =
      group === "product"
        ? x.Product
        : group === "scope"
          ? String(x.Scope)
          : group === "provider"
            ? account(x.Scope).provider
            : x.Segment;
    if (!map.has(value)) map.set(value, []);
    map.get(value)!.push(x);
  }
  return Array.from(map, ([value, a]) => {
    const current = sum(a, f.month),
      old = sum(a, prev.value);
    return {
      value,
      label:
        group === "scope"
          ? name(Number(value))
          : group === "provider"
            ? vendors[value!]
            : (value ?? "未标记"),
      year: sum(a),
      current,
      old,
      diff: current - old,
      values: months.value.map((m) => sum(a, m)),
    };
  }).sort((a, b) => b.year - a.year);
}
const groupsList = computed(() => split(f.group)),
  products = computed(() => split("product"));
const largest = computed(
  () =>
    groupsList.value
      .slice()
      .sort((a, b) => Math.abs(b.diff) - Math.abs(a.diff))[0],
);
const stacks = computed(() => {
  const list = groupsList.value;
  if (list.length <= 7) return list;
  return [
    ...list.slice(0, 6),
    {
      label: "其他",
      values: months.value.map((_, i) =>
        list.slice(6).reduce((v, x) => v + x.values[i], 0),
      ),
    },
  ];
});
const chart = computed(() =>
  months.value.map((m, i) => {
    const parts = stacks.value.map((g, j) => ({
      label: g.label,
      v: g.values[i],
      color: colors[j],
    }));
    return {
      m,
      parts,
      total: sum(series.value, m),
      max: parts.reduce((a, b) => a + Math.max(b.v, 0), 0),
      min: parts.reduce((a, b) => a + Math.min(b.v, 0), 0),
    };
  }),
);
const top = computed(() => Math.max(1, ...chart.value.map((x) => x.max))),
  bottom = computed(() =>
    Math.abs(Math.min(0, ...chart.value.map((x) => x.min))),
  );
const height = (v: number) =>
  (Math.abs(v) / (top.value + bottom.value)) * 162 + "px";
const compact = (v: number) =>
  Math.abs(v) >= 1e10
    ? (v / 1e10).toFixed(2) + "万"
    : Math.round(v / 1e6).toLocaleString();
const deltaMax = computed(() =>
  Math.max(1, ...visible.value.map((l) => Math.abs(l.Now - l.Before))),
);
</script>
<template>
  <div class="cost">
    <section class="panel">
      <div class="tabs">
        <button
          v-for="(title, k) in tabs"
          :class="{ active: f.view === k }"
          @click="changeView(k)"
        >
          {{ title }}</button><button
          v-if="!['optimize', 'budgets'].includes(f.view)"
          style="margin-left: auto"
          @click="status = !status"
        >
          账单同步 {{ status ? "▴" : "▾" }}
        </button>
      </div>
      <div v-if="!['optimize', 'budgets'].includes(f.view)" class="box">
        <div class="controls">
          <select aria-label="费用口径" v-model="f.metric">
            <option v-for="(v, k) in metrics" :value="k">{{ v }}（元）</option>
          </select>
          <button
            class="btn"
            @click="range(shift(today, -12), shift(today, -1))"
          >
            近 12 个完整月
          </button>
          <button class="btn" @click="range(today.slice(0, 4) + '-01', today)">
            今年
          </button>
          <button
            class="btn"
            @click="
              range(
                shift(today, -12).slice(0, 4) + '-01',
                shift(today, -12).slice(0, 4) + '-12',
              )
            "
          >
            去年
          </button>
          <input
            aria-label="起始月份"
            type="month"
            :max="today"
            v-model="f.from"
            @change="f.month = f.to"
          />至<input
            aria-label="结束月份"
            type="month"
            :max="today"
            v-model="f.to"
            @change="if (f.to) f.month = f.to;"
          />
        </div>
        <div class="controls">
          <select
            aria-label="云厂商"
            v-model="f.provider"
            @change="f.scope = ''"
          >
            <option value="">全部云厂商</option>
            <option
              v-for="(v, k) in vendors"
              :value="k"
              :disabled="!data?.accounts.some((a) => a.provider === k)"
            >
              {{ v }}
            </option>
          </select>
          <select aria-label="云账号" v-model="f.scope">
            <option value="">全部云账号</option>
            <option v-for="s in accounts" :value="String(s.id)">
              {{ name(s.id) }}
            </option>
          </select>
          <select v-for="(v, k) in labels" :aria-label="v" v-model="f[k]">
            <option value="">全部{{ v }}</option>
            <option
              v-for="x in new Set([
                ...(data?.facets[k] || []),
                ...(f[k] ? [f[k]] : []),
              ])"
            >
              {{ x }}
            </option>
          </select>
          <select
            aria-label="添加资源标签"
            v-model="tag"
            @change="filterTag(tag)"
          >
            <option value="">＋ 资源标签</option>
            <option v-for="t in tagList">{{ t.Key }}={{ t.Value }}</option>
          </select>
          <label
            ><input
              type="checkbox"
              v-model="f.untagged"
              @change="
                f.tags = [];
                f.missing = '';
              "
            />无标签</label
          >
          <button
            class="link"
            @click="
              Object.assign(f, defaults());
              search = '';
            "
          >
            重置
          </button>
        </div>
        <button
          class="chip"
          v-for="t in f.tags"
          @click="f.tags = f.tags.filter((x) => x !== t)"
        >
          {{ t }} ×
        </button>
        <button class="chip" v-if="f.missing" @click="f.missing = ''">
          未标记 {{ f.missing }} ×
        </button>
        <div class="controls">
          <b>分析月份</b
          ><select aria-label="分析月份" v-model="f.month">
            <option v-for="m in months">{{ m }}</option>
          </select>
          <span v-if="f.to === today" class="up"
            >本月尚未结账，金额与环比为暂估</span
          >
          <small v-if="f.metric === 'paid'"
            >百度云现金 · 火山引擎 RealValue，非银行流水</small
          >
          <small v-if="busy">加载中…</small>
        </div>
      </div>
    </section>
    <Budgets v-if="f.view === 'budgets'" :version="version" />
    <Optimization
      v-else-if="f.view === 'optimize'"
      :version="version"
      :memory="props.memory"
      @asset="(id) => $emit('asset', id, false)"
    />
    <div class="note danger" v-else-if="err">
      {{ err }} <button @click="load(true)">重试</button>
    </div>
    <template v-else-if="data">
      <div class="warn" v-if="missing.length">
        含上期基准在内有
        {{ missing.length }}
        个月账单不完整，合计仅含已入库金额，缺失月份不计算环比。
        <button class="link" @click="status = true">查看同步情况</button>
      </div>
      <div
        v-if="
          data.jobs?.some(
            (j) => j.State === 'ready' && j.Message && j.Message !== '模拟账单',
          )
        "
        class="warn"
      >
        部分计费项未能逐笔核对，已保留资源月账单。
        <button class="link" @click="status = true">查看说明</button>
      </div>
      <div v-if="msg">{{ msg }}</div>
      <section class="panel box" v-if="status">
        <h3>账单同步 · 每日北京时间 02:00 更新本月和上月</h3>
        <div class="scroll jobs">
          <table>
            <thead>
              <tr>
                <th>账号</th>
                <th>账期</th>
                <th>状态</th>
                <th>条数</th>
                <th>上次成功</th>
                <th>说明</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="m in [shift(f.from, -1), ...months].reverse()"
                ><tr v-for="s in selected">
                  <td>{{ name(s.id) }}</td>
                  <td>{{ m }}</td>
                  <td>
                    {{ jobLabels[job(s.id, m)?.State || ""] || "未采集" }}
                  </td>
                  <td>{{ job(s.id, m)?.Lines ?? "—" }}</td>
                  <td>
                    {{
                      job(s.id, m)?.Completed
                        ? new Date(job(s.id, m)!.Completed).toLocaleString()
                        : "—"
                    }}
                  </td>
                  <td>{{ job(s.id, m)?.Message }}</td>
                  <td>
                    <button
                      class="link"
                      v-if="data.sync.includes(s.id)"
                      @click="sync(s.id, m)"
                    >
                      重新采集
                    </button>
                  </td>
                </tr></template
              >
            </tbody>
          </table>
        </div>
      </section>
      <template v-if="f.view === 'overview'">
        <div class="cards">
          <div class="panel box">
            <small>所选期间 · {{ metrics[f.metric] }}</small
            ><strong>{{
              months.every(complete) ? "¥" + money(total) : "待核对"
            }}</strong
            ><small v-if="months.every(complete)"
              >月均 {{ money(total / months.length) }}</small
            ><small v-else>已入库 {{ money(total) }} 元</small>
          </div>
          <div class="panel box">
            <small>{{ f.month }} · {{ metrics[f.metric] }}</small
            ><strong>{{
              complete(f.month) ? "¥" + money(now) : "待核对"
            }}</strong
            ><small>上月 {{ complete(prev) ? money(before) : "—" }}</small>
          </div>
          <div class="panel box">
            <small>环比增减</small
            ><strong :class="comparable ? tone(now - before) : ''">{{
              comparable ? signed(now - before) : "—"
            }}</strong
            ><small>{{ comparable ? pct(now - before, before) : "—" }}</small>
          </div>
          <div class="panel box">
            <small>费用最高月份</small
            ><strong>{{
              months.every(complete)
                ? chart.slice().sort((a, b) => b.total - a.total)[0]?.m
                : "—"
            }}</strong
            ><small>统计 {{ selected.length }} 个云账号</small>
          </div>
        </div>
        <section class="panel box">
          <div class="controls">
            <h3>费用分布</h3>
            <button
              v-for="(v, k) in groups"
              :class="f.group === k ? 'primary' : 'btn'"
              @click="
                f.group = k;
                if (k === 'tag' && !keyList.includes(f.key))
                  f.key = keyList[0] || '';
              "
            >
              {{ v }}
            </button>
            <select
              aria-label="标签键"
              v-if="f.group === 'tag'"
              v-model="f.key"
            >
              <option v-for="k in keyList">{{ k }}</option>
            </select>
          </div>
          <div class="pair">
            <div>
              <h3>月度趋势 · 元</h3>
              <div class="legend">
                <span v-for="(g, i) in stacks"
                  ><i :style="{ background: colors[i] }"></i>{{ g.label }}</span
                >
              </div>
              <div class="scroll">
                <div class="chart">
                  <button
                    v-for="x in chart"
                    @click="f.month = x.m"
                    :aria-label="x.m + ' ' + money(x.total)"
                    :class="{ picked: f.month === x.m }"
                    :title="
                      x.m +
                      ' ' +
                      x.parts.map((p) => p.label + ' ' + money(p.v)).join(' / ')
                    "
                  >
                    <small>{{
                      complete(x.m) ? compact(x.total) : "缺失"
                    }}</small>
                    <div class="plot">
                      <div class="positive" :style="{ height: height(top) }">
                        <div
                          v-for="p in x.parts.filter((y) => y.v > 0)"
                          :style="{ height: height(p.v), background: p.color }"
                        ></div>
                      </div>
                      <div
                        v-for="p in x.parts.filter((y) => y.v < 0)"
                        :style="{ height: height(p.v), background: p.color }"
                      ></div>
                    </div>
                    {{ x.m.slice(2).replace("-", "/") }}
                  </button>
                </div>
              </div>
            </div>
            <div>
              <h3>期间产品构成</h3>
              <div class="rank">
                <button
                  v-for="p in products"
                  @click="drill('product', p.value)"
                >
                  <span>{{ p.label }} · {{ pct(p.year, total) }}</span
                  ><b>{{ money(p.year) }}</b
                  ><i
                    :style="{
                      width:
                        Math.max(
                          0,
                          Math.min(
                            100,
                            (p.year / (products[0]?.year || 1)) * 100,
                          ),
                        ) + '%',
                    }"
                  ></i>
                </button>
              </div>
            </div>
          </div>
          <div class="summary" v-if="largest && comparable">
            {{ f.month }} 较上月 {{ signed(now - before) }} 元，变化最大的是
            <b>{{ largest.label }}</b>（{{ signed(largest.diff) }} 元）。
            <button
              v-if="can('detail')"
              class="link"
              @click="changeView('delta')"
            >
              查看增减原因 →
            </button>
          </div>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>{{ groups[f.group as keyof typeof groups] }}</th>
                  <th>期间合计</th>
                  <th>占比</th>
                  <th>{{ prev }}</th>
                  <th>{{ f.month }}</th>
                  <th>增减金额</th>
                  <th>环比</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="g in groupsList">
                  <td>
                    <button class="link" @click="drill(f.group, g.value)">
                      {{ g.label || "空值" }}
                    </button>
                  </td>
                  <td>{{ money(g.year) }}</td>
                  <td>{{ pct(g.year, total) }}</td>
                  <td>{{ complete(prev) ? money(g.old) : "—" }}</td>
                  <td>{{ complete(f.month) ? money(g.current) : "—" }}</td>
                  <td :class="tone(g.diff)">
                    {{ comparable ? signed(g.diff) : "—" }}
                  </td>
                  <td>{{ comparable ? pct(g.diff, g.old) : "—" }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-if="!groupsList.length">当前筛选条件下暂无费用记录</p>
        </section></template
      >
      <div v-else-if="!can('detail')" class="warn">
        请选择已获得全部地域费用明细权限的云账号。
      </div>
      <div v-else-if="f.view === 'delta' && !comparable" class="warn">
        两个月的账单均采集成功后才能比较。
      </div>
      <section class="panel box" v-else>
        <form
          class="controls"
          @submit.prevent="
            f.q = search;
            f.page = 1;
          "
        >
          <input
            v-model="search"
            placeholder="资源名称、ID、账单或计费项"
          /><button class="btn">查询</button>
          <select
            v-if="f.view === 'detail'"
            v-model="f.sort"
            aria-label="排序"
            @change="f.page = 1"
          >
            <option value="">金额从高到低</option>
            <option value="asc">金额从低到高</option>
            <option value="name">按名称</option>
            <option value="time">按开始时间</option>
          </select>
          <button
            type="button"
            v-if="can('export') && f.view === 'detail'"
            class="primary"
            @click="download"
          >
            导出 Excel
          </button>
        </form>
        <template v-if="rows">
          <h3 v-if="f.view === 'detail'">
            {{ f.month }} · {{ rows.sums.Count }} 条 · 合计 ¥{{
              money(rows.sums.Amount)
            }}
          </h3>
          <div v-else class="summary">
            {{ prev }} → {{ f.month }}　增加
            <b class="up">{{ signed(rows.sums.Increase) }}</b>　减少
            <b class="down">{{ signed(rows.sums.Decrease) }}</b>　净变动
            {{ signed(rows.sums.Increase + rows.sums.Decrease) }} 元<br /><small
              >按筛选范围内的计费记录比较，标签调整也会影响归属。同期资产变更供核对，不代表确定原因。</small
            >
          </div>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>资源 / ID</th>
                  <th>账号 / 地域</th>
                  <th>产品 / 计费项</th>
                  <template v-if="f.view === 'detail'"
                    ><th>用量</th>
                    <th>原价</th>
                    <th>优惠及券</th>
                    <th>{{ metrics[f.metric] }}</th></template
                  ><template v-else
                    ><th>上月</th>
                    <th>本月</th>
                    <th>变动金额</th>
                    <th>变化线索</th></template
                  >
                  <th>资产</th>
                </tr>
              </thead>
              <tbody>
                <template v-for="(l, i) in visible"
                  ><tr>
                    <td>
                      <button
                        class="link"
                        @click="expanded = expanded === i ? -1 : i"
                      >
                        {{ expanded === i ? "▾" : "▸" }}
                        {{ l.Name || l.Native || "未关联资源" }}</button
                      ><small>{{ l.Native }}</small>
                    </td>
                    <td>
                      {{ name(l.Scope) }}<small>{{ l.Region }}</small>
                    </td>
                    <td>
                      {{ l.SKU }}<small>{{ l.Item }}</small>
                    </td>
                    <template v-if="f.view === 'detail'"
                      ><td>{{ l.Quantity }} {{ l.Unit }}</td>
                      <td>{{ money(l.Original) }}</td>
                      <td>{{ money(l.Discount + l.Coupon) }}</td>
                      <td>
                        <b>{{
                          f.metric === "paid" && l.PaidMissing
                            ? "—"
                            : money(f.metric === "paid" ? l.Paid : l.Due)
                        }}</b>
                      </td></template
                    >
                    <template v-else
                      ><td>{{ money(l.Before) }}</td>
                      <td>{{ money(l.Now) }}</td>
                      <td :class="tone(l.Now - l.Before)">
                        {{ signed(l.Now - l.Before) }}
                        <div class="bar">
                          <i
                            :style="{
                              width:
                                (Math.abs(l.Now - l.Before) / deltaMax) * 50 +
                                '%',
                              left: l.Now >= l.Before ? '50%' : 'auto',
                              right: l.Now < l.Before ? '50%' : 'auto',
                            }"
                          ></i>
                        </div>
                      </td>
                      <td>{{ l.Reason }}</td></template
                    >
                    <td>
                      <template v-if="link(l)"
                        ><button
                          class="link"
                          @click="$emit('asset', link(l)!.ID, false)"
                        >
                          查看资产</button
                        ><button
                          class="link"
                          v-if="link(l)!.Events"
                          @click="$emit('asset', link(l)!.ID, true)"
                        >
                          同期变更 {{ link(l)!.Events }}
                        </button></template
                      ><small v-else>—</small>
                    </td>
                  </tr>
                  <tr v-if="expanded === i">
                    <td colspan="8">
                      <div class="fields">
                        <div
                          v-for="(v, k) in f.view === 'detail'
                            ? {
                                账单编号: l.Bill,
                                资源账号: l.Owner,
                                付款账号: l.Payer,
                                计费方式: l.Mode,
                                类别: l.Category,
                                规格: l.Spec,
                                开始: l.Start,
                                结束: l.End,
                                单价: l.Price,
                                折扣优惠: money(l.Discount),
                                券: money(l.Coupon),
                                标签: Object.entries(l.Tags || {})
                                  .map(([k, v]) => k + '=' + v)
                                  .join(' · '),
                              }
                            : {
                                资源账号: l.Owner,
                                计费方式: l.Mode,
                                规格:
                                  (l.OldSpec || '—') +
                                  ' → ' +
                                  (l.NewSpec || '—'),
                                用量:
                                  (l.OldQty || '—') +
                                  ' → ' +
                                  (l.NewQty || '—') +
                                  l.Unit,
                                单价:
                                  (l.OldPrice || '—') +
                                  ' → ' +
                                  (l.NewPrice || '—'),
                                优惠:
                                  money(l.OldDiscount) +
                                  ' → ' +
                                  money(l.NewDiscount),
                              }"
                        >
                          <small>{{ k }}</small>{{ v || "—" }}
                        </div>
                      </div>
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>
          <div class="controls">
            <span>{{ rows.sums.Count }} 条 · 第 {{ f.page }} 页</span
            ><button class="btn" :disabled="f.page <= 1" @click="f.page--">
              上一页</button
            ><button
              class="btn"
              :disabled="f.page * 25 >= rows.sums.Count"
              @click="f.page++"
            >
              下一页
            </button>
          </div>
        </template>
      </section>
    </template>
  </div>
</template>
<style scoped>
.cost {
  display: grid;
  gap: 16px;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
  font-variant-numeric: tabular-nums;
}
.box {
  padding: 18px;
  min-width: 0;
}
.controls,
.legend {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin: 0 0 12px;
}
.controls:last-child {
  margin: 0;
}
.controls select,
.controls input {
  max-width: 100%;
  min-width: 0;
  width: auto;
}
.controls select {
  max-width: min(240px, 100%);
}
.controls input:not([type="checkbox"]),
.controls select {
  padding: 7px 10px;
  border: 1px solid #d9e1ed;
  border-radius: 7px;
  background: white;
}
.controls input[type="checkbox"] {
  vertical-align: middle;
}
.controls label {
  white-space: nowrap;
}
h3 {
  font-size: 15px;
  margin: 4px 0 12px;
}
.controls h3 {
  margin: 0 auto 0 0;
}
small,
.legend {
  color: var(--muted);
  font-size: 12px;
}
.cards {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.cards strong {
  display: block;
  font-size: clamp(18px, 1.6vw, 26px);
  margin: 6px 0;
  overflow-wrap: anywhere;
}
.pair {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: 22px;
  margin-top: 22px;
}
.legend i {
  display: inline-block;
  width: 10px;
  height: 10px;
  border-radius: 2px;
  margin-right: 6px;
}
.chart {
  display: flex;
  gap: 3px;
}
.chart button {
  display: block;
  white-space: nowrap;
  flex: 1;
  min-width: 46px;
  padding: 8px 2px;
  font-size: 11px;
  border-radius: 6px;
  color: var(--muted);
}
.chart small {
  font-size: 11px;
  white-space: nowrap;
}
.chart button:hover,
.picked,
.chip,
.summary {
  background: #eff5ff;
  color: #1f54bd;
}
.chip {
  padding: 4px 10px;
  margin: 0 8px 12px 0;
  border-radius: 6px;
}
.plot {
  width: 74%;
  max-width: 64px;
  margin: 8px auto;
}
.positive {
  display: flex;
  flex-direction: column-reverse;
  border-bottom: 1px solid #c4cfdd;
}
.rank {
  max-height: 270px;
  overflow: auto;
}
.rank button {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  width: 100%;
  margin-bottom: 10px;
  font-size: 13px;
  position: relative;
  padding: 0 0 10px;
}
.rank i {
  height: 5px;
  background: var(--blue);
  border-radius: 4px;
  position: absolute;
  bottom: 0;
}
.rank button:hover {
  color: var(--blue);
}
.scroll {
  overflow: auto;
  min-width: 0;
}
.jobs {
  max-height: 350px;
}
.summary,
.warn {
  padding: 12px 16px;
  border-radius: 7px;
  margin: 16px 0;
}
.warn {
  background: #fff5df;
  color: #875018;
  margin: 0;
}
.up {
  color: #b4461c;
}
.down {
  color: #007b6c;
}
.bar {
  position: relative;
  height: 5px;
  width: 124px;
  margin-top: 4px;
  background: #eef2f7;
}
.bar i {
  position: absolute;
  height: 100%;
  background: currentColor;
}
.fields {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  white-space: normal;
  overflow-wrap: anywhere;
  max-width: 870px;
}
td,
th {
  text-align: right;
  padding: 12px;
}
td:first-child,
th:first-child,
.fields {
  text-align: left;
}
td button {
  display: block;
}
.tabs {
  overflow: auto;
  white-space: nowrap;
}
@media (max-width: 1100px) {
  .pair {
    grid-template-columns: minmax(0, 1fr);
  }
  .cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 600px) {
  .cost {
    gap: 10px;
  }
  .box {
    padding: 12px;
  }
  .cards {
    gap: 8px;
  }
  .controls {
    gap: 6px;
  }
  .controls select {
    max-width: 100%;
  }
  .tabs button {
    font-size: 13px;
    padding: 10px;
  }
  .fields {
    max-width: 300px;
    grid-template-columns: 1fr 1fr;
  }
}
</style>
