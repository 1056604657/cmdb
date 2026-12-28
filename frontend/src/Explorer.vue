<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onUnmounted, watch } from "vue";
import {
  api,
  tags,
  staleTags,
  type Me,
  type Asset,
  type Edge,
  type Count,
  type Step,
} from "./api";
import { ordered } from "./detail";
import { labels, kinds } from "./labels";
import AccountSelect from "./AccountSelect.vue";
import { accountParams } from "./api";
import ServiceImpact from "./ServiceImpact.vue";
import { remaining, type Business } from "./api";
import Icon from "./Icon.vue";
const props = defineProps<{ me: Me }>();
const emit = defineEmits<{ navigate: [string, string] }>();
type Mode = "search" | "info" | "links" | "impact";
type Entry = {
  mode: Mode;
  id: string;
  title: string;
  scroll: number;
  filter: string;
  size: number;
};
type Impact = Business & {
  batch: number;
  truncated: boolean;
  items: { depth: number; steps: Step[] }[];
};
const modal = ref<HTMLDialogElement>(),
  body = ref<HTMLDivElement>(),
  input = ref<HTMLInputElement>();
const mode = ref<Mode>("search"),
  account = ref(""),
  query = ref(""),
  page = ref(1),
  total = ref(0),
  rows = ref<Asset[]>([]);
const focus = ref<Asset>(),
  links = ref<Edge[]>([]),
  more = ref(false),
  impact = ref<Impact>();
const history = ref<Entry[]>([]),
  loading = ref(false),
  error = ref(""),
  filter = ref("");
const scope = (id: number) => props.me.scopes.find((s) => s.id === id);
const canLink = computed(
  () =>
    focus.value &&
    props.me.permissions[focus.value.scope]?.includes("relation.read"),
);
const direct = computed(
  () => impact.value?.items.filter((i) => i.depth === 1) || [],
);
const indirect = computed(
  () => impact.value?.items.filter((i) => i.depth > 1) || [],
);
const candidates = computed(
  () => focus.value?.paths?.filter((p) => p.title.endsWith("候选")) || [],
);
const candidateCount = computed(() =>
  focus.value?.path_counts
    ? Object.entries(focus.value.path_counts).reduce(
        (n, [title, total]) => n + (title.endsWith("候选") ? total : 0),
        0,
      )
    : candidates.value.length,
);
const contexts = computed(
  () => focus.value?.paths?.filter((p) => !p.title.endsWith("候选")) || [],
);
const shown = computed(() =>
  links.value.filter((l) =>
    [l.name, l.native_id, l.relation, kinds[l.kind]]
      .join(" ")
      .toLowerCase()
      .includes(filter.value.trim().toLowerCase()),
  ),
);
let request = 0,
  timer: number | undefined;
function clear() {
  request++;
  window.clearTimeout(timer);
  loading.value = false;
  error.value = "";
}
function close() {
  clear();
  modal.value?.close();
  history.value = [];
  focus.value = undefined;
  rows.value = [];
  query.value = "";
}
function show() {
  if (!modal.value?.open) modal.value?.showModal();
}
function search() {
  clear();
  show();
  mode.value = "search";
  focus.value = undefined;
  history.value = [];
  page.value = 1;
  query.value = "";
  rows.value = [];
  total.value = 0;
  nextTick(() => input.value?.focus());
}
function shortcut(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    search();
  }
}
onMounted(() => window.addEventListener("keydown", shortcut));
onUnmounted(() => {
  clear();
  window.removeEventListener("keydown", shortcut);
});
watch([query, account], () => {
  if (mode.value !== "search") return;
  clear();
  rows.value = [];
  total.value = 0;
  page.value = 1;
  if (query.value.trim()) {
    loading.value = true;
    timer = window.setTimeout(() => find(1), 200);
  }
});
async function find(n: number) {
  clear();
  const term = query.value.trim();
  if (!term) return;
  const version = request;
  loading.value = true;
  const params = new URLSearchParams({
    ...accountParams(account.value),
    page: String(n),
    limit: "10",
    [term.indexOf("=") > 0 ? "tag" : "q"]: term,
  });
  try {
    const data = await api<{ items: Asset[]; counts: Count[] }>(
      "resources?" + params,
    );
    if (version !== request) return;
    rows.value = data.items || [];
    page.value = n;
    total.value = (data.counts || []).reduce((s, x) => s + x.n, 0);
    body.value?.scrollTo(0, 0);
  } catch (e) {
    if (version === request) error.value = String(e);
  } finally {
    if (version === request) loading.value = false;
  }
}
async function preview(
  id: string,
  tab: Mode = "info",
  push = true,
  previous?: Entry,
) {
  const active = modal.value?.open;
  if (active && push && id !== focus.value?.id)
    history.value.push({
      mode: mode.value,
      id: focus.value?.id || "",
      title: focus.value?.name || "搜索结果",
      scroll: body.value?.scrollTop || 0,
      filter: filter.value,
      size: links.value.length,
    });
  clear();
  show();
  const version = request;
  mode.value = tab;
  loading.value = true;
  filter.value = previous?.filter || "";
  focus.value = undefined;
  links.value = [];
  impact.value = undefined;
  more.value = false;
  try {
    const a = await api<Asset>("resources/" + id);
    if (version !== request) return;
    focus.value = a;
    if (tab === "impact" && canLink.value) {
      const result = await api<Impact>("resources/" + id + "/impact");
      if (version !== request) return;
      if (result.batch !== a.batch)
        throw Error("采集批次已变化，请重新打开影响分析");
      impact.value = result;
    } else if (tab === "links" && canLink.value) {
      do {
        await loadLinks();
      } while (
        version === request &&
        !error.value &&
        more.value &&
        links.value.length < (previous?.size || 0)
      );
    } else mode.value = "info";
  } catch (e) {
    if (version === request) error.value = String(e);
  } finally {
    if (version === request) {
      loading.value = false;
      await nextTick();
      body.value?.scrollTo(0, previous?.scroll || 0);
    }
  }
}
async function loadLinks() {
  const version = request;
  loading.value = true;
  try {
    const res = await api<{ items: Edge[]; more: boolean }>(
      "resources/" +
        focus.value!.id +
        "/relations?offset=" +
        links.value.length,
    );
    if (version !== request) return;
    links.value.push(...(res.items || []));
    more.value = res.more;
  } catch (e) {
    if (version === request) error.value = String(e);
  } finally {
    if (version === request) loading.value = false;
  }
}
async function back() {
  const last = history.value.pop();
  if (!last) return;
  if (last.id) return preview(last.id, last.mode, false, last);
  clear();
  mode.value = "search";
  focus.value = undefined;
  await nextTick();
  body.value?.scrollTo(0, last.scroll);
  input.value?.focus({ preventScroll: true });
}
function full(view: string) {
  const id = focus.value!.id;
  close();
  emit("navigate", view, id);
}
function display(k: string, v: unknown) {
  if (k === "tags")
    return (
      (staleTags(focus.value!) ? "上次有效值 · " : "") +
      (tags(focus.value!).join(" · ") || "空标签集")
    );
  return Array.isArray(v)
    ? v.join("、")
    : typeof v === "boolean"
      ? v
        ? "是"
        : "否"
      : String(v ?? "—");
}
defineExpose({ preview, close });
</script>
<template>
  <button class="trigger" aria-label="全局搜索" @click="search">
    <Icon name="search" /><span>全局搜索资产</span><kbd>Ctrl K</kbd>
  </button>
  <dialog
    ref="modal"
    class="explorer"
    aria-label="资产浏览"
    @cancel.prevent="close"
    @click.self="close"
  >
    <div class="shell">
      <div class="top">
        <button v-if="history.length" class="link" @click="back">
          <Icon name="arrow" />返回 {{ history.at(-1)?.title }}
        </button>
        <strong v-else>{{
          mode === "search" ? "全局搜索" : "资产预览"
        }}</strong>
        <button aria-label="关闭侧栏" class="dismiss" @click="close">×</button>
      </div>
      <form v-if="mode === 'search'" class="query" @submit.prevent="find(1)">
        <input
          ref="input"
          v-model="query"
          placeholder="资产名称、IP、资源 ID 或 标签键=值"
          aria-label="搜索全部授权资产"
        />
        <button class="primary">搜索</button>
      </form>
      <AccountSelect
        style="margin: 0 20px 12px"
        v-if="mode === 'search'"
        v-model="account"
        :scopes="me.scopes"
      />
      <div v-if="focus" class="identity">
        <small
          >{{
            scope(focus.scope)?.provider === "baidu" ? "百度智能云" : "火山引擎"
          }}
          / {{ scope(focus.scope)?.name }} /
          {{ scope(focus.scope)?.region }}</small
        >
        <h2>{{ focus.name }}</h2>
        <span
          >{{ kinds[focus.kind] }} · {{ focus.product }} ·
          {{ focus.native_id }}</span
        >
        <nav>
          <button
            v-for="(label, key) in {
              info: '详情',
              links: '关联资源',
              impact: '影响分析',
            }"
            v-show="key === 'info' || canLink"
            :class="{ chosen: mode === key }"
            @click="preview(focus.id, key, false)"
          >
            {{ label }}
          </button>
        </nav>
      </div>
      <div ref="body" class="content">
        <p v-if="error" role="alert">{{ error }}</p>
        <p v-else-if="loading" role="status">正在加载…</p>
        <template v-else-if="mode === 'search'">
          <div v-if="!query.trim()" class="hint">
            <Icon name="search" />
            <h2>搜索授权范围内的资产</h2>
            <p>输入名称、地址或 ID 查找资产。使用键值对精确匹配标签。</p>
            <code>env=prod</code>
          </div>
          <template v-else>
            <p role="status">
              {{
                total
                  ? "共 " + total + " 项 · 点击预览"
                  : "没有匹配的资产，请检查关键词或标签大小写。"
              }}
            </p>
            <button
              class="result"
              v-for="r in rows"
              :key="r.id"
              @click="preview(r.id)"
            >
              <span class="symbol"
                ><Icon :name="r.kind === 'compute.instance' ? 'server' : 'box'"
              /></span>
              <span
                ><strong>{{ r.name }}</strong
                ><small
                  >{{ r.product }} · {{ r.native_id }} ·
                  {{ scope(r.scope)?.name }} /
                  {{ scope(r.scope)?.region }}</small
                >
                <small>{{
                  [
                    r.fields.private_ip,
                    r.fields.address,
                    ...(staleTags(r) ? [] : tags(r)),
                  ]
                    .filter(Boolean)
                    .join(" · ")
                }}</small></span
              ><Icon name="right" />
            </button>
            <div v-if="total > 10" class="pages">
              <button :disabled="page === 1" @click="find(page - 1)">
                上一页</button
              >{{ page }} / {{ Math.ceil(total / 10)
              }}<button :disabled="page * 10 >= total" @click="find(page + 1)">
                下一页
              </button>
            </div>
          </template>
        </template>
        <template v-else-if="focus">
          <template v-if="mode === 'info'">
            <p v-if="focus.missing">待复核资产，当前显示上次采集信息。</p>
            <div class="facts" v-for="k in ordered(focus)" :key="k">
              <span>{{ labels[k] || k }}</span><b
                >{{ display(k, focus.fields[k]) }}
                {{ focus.field_meta?.[k]?.unit }}
                {{ focus.field_meta?.[k]?.retained ? "（上次有效值）" : "" }}</b
              >
            </div>
          </template>
          <template v-if="mode === 'links'">
            <input
              aria-label="过滤关联资源"
              v-model="filter"
              placeholder="筛选已加载的关联名称、ID 或关系"
            />
            <p v-if="!shown.length">没有匹配的直接关联</p>
            <button class="result" v-for="l in shown" @click="preview(l.id)">
              <span
                ><small
                  >{{ l.out ? "当前资源 →" : "当前资源 ←" }}
                  {{ l.relation }}</small
                ><strong>{{ l.name }}</strong> · {{ kinds[l.kind]
                }}<small>{{ l.native_id }}</small></span
              ><Icon name="right" />
            </button>
            <button class="btn" v-if="more" @click="loadLinks">
              加载更多关联
            </button>
          </template>
          <template v-if="mode === 'impact' && impact">
            <div class="metrics">
              <div>
                <strong>{{ direct.length }}</strong>直接引用
              </div>
              <div>
                <strong>{{ indirect.length }}</strong>间接引用
              </div>
              <div>
                <strong>{{ candidateCount }}</strong>待核实路径
              </div>
            </div>
            <p>
              沿配置引用反查最多三跳，每项展示一条最短路径。变更前请核查这些资源，实际业务影响取决于运行状态和冗余配置。
            </p>
            <p v-if="focus.graph_pending">
              请重新采集后核对路径和业务归属，已隐藏旧版多跳路径。
            </p>
            <ServiceImpact
              :root="focus.id"
              :data="impact"
              @jump="preview($event)"
            />
            <p v-if="impact.truncated">仅显示前 200 项，范围不完整。</p>
            <p v-if="focus.missing">待复核资产，暂不推断影响。</p>
            <template
              v-for="group in [
                { title: '直接引用', items: direct },
                { title: '间接引用', items: indirect },
              ]"
            >
              <h3 v-if="group.items.length">{{ group.title }}</h3>
              <div class="chain" v-for="row in group.items">
                <small
                  >{{ kinds[row.steps[0].kind] }} · {{ row.depth }} 跳</small
                >
                <template v-for="step in row.steps"
                  ><span v-if="step.via"> {{ step.via }} → </span
                  ><button
                    :disabled="step.id === focus.id"
                    @click="preview(step.id)"
                  >
                    {{ step.name }}
                  </button></template
                >
              </div>
            </template>
            <p v-if="!impact.items.length && !focus.missing">
              当前范围没有发现引用本资产的资源。
            </p>
            <h3 v-if="contexts.length">相关配置路径</h3>
            <p v-if="contexts.length">
              用于核对转发、归属及安全策略，不计入引用数量。
            </p>
            <p v-if="remaining(focus).length">
              显示各类路径首页，可打开拓扑分批展开。
            </p>
            <div
              class="chain"
              v-for="p in [...contexts, ...candidates]"
              :class="{ candidate: p.title.endsWith('候选') }"
            >
              <small
                >{{ p.title
                }}{{
                  p.title.endsWith("候选") ? " · 仅地址匹配，待核实" : ""
                }}</small
              >
              <template v-for="step in p.steps"
                ><span v-if="step.via"> {{ step.via }} → </span
                ><button
                  :disabled="step.id === focus.id"
                  @click="preview(step.id)"
                >
                  {{ step.name }}
                </button></template
              >
            </div>
          </template>
        </template>
      </div>
      <footer v-if="focus">
        <button class="btn" v-if="canLink" @click="full('graph')">
          <Icon name="graph" />打开拓扑</button
        ><button class="primary" @click="full('list')">打开完整详情</button>
      </footer>
    </div>
  </dialog>
</template>
<style scoped>
.trigger {
  border: 1px solid #dce4f0;
  background: #f6f8fc;
  padding: 7px 10px;
  border-radius: 7px;
  color: #58708e;
  gap: 10px;
}
.trigger kbd {
  font-size: 11px;
  border: 1px solid #d7dfe9;
  background: white;
  border-radius: 4px;
  padding: 1px 5px;
}
.explorer {
  position: fixed;
  inset: 0 0 0 auto;
  margin: 0;
  border: 0;
  padding: 0;
  width: min(580px, 100vw);
  max-width: none;
  height: 100dvh;
  max-height: none;
  box-shadow: -12px 0 50px #12243b18;
  color: var(--fg);
  text-align: left;
  font-size: 14px;
}
.explorer::backdrop {
  background: #0e214c55;
}
:global(body:has(.explorer[open])) {
  overflow: hidden;
}
.shell {
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow-wrap: anywhere;
  background: #fff;
}
.top,
.query,
footer,
.pages {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 24px;
  border-bottom: 1px solid var(--line);
}
.top {
  font-size: 16px;
}
.top .link {
  font-size: 14px;
}
.dismiss {
  width: 30px;
  height: 30px;
  border-radius: 6px;
  font-size: 23px;
  background: #f1f4f9;
  flex: none;
}
.query input,
.content input {
  width: 100%;
  min-width: 0;
  padding: 0 12px;
}
.query button {
  flex: none;
}
.identity {
  padding: 19px 24px 0;
  background: linear-gradient(#f3f7ff, #fff);
  border-bottom: 1px solid var(--line);
}
.identity h2 {
  margin: 5px 0;
  font-size: 21px;
}
.identity span,
.content p,
.chain span {
  color: var(--muted);
  font-size: 13px;
}
nav {
  display: flex;
  gap: 24px;
  margin-top: 14px;
}
nav button {
  padding: 8px 0 11px;
  border-bottom: 2px solid transparent;
}
nav .chosen {
  border-color: var(--blue);
  color: var(--blue);
  font-weight: 600;
}
.content {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 10px 24px 22px;
  overscroll-behavior: contain;
}
.hint {
  text-align: center;
  padding: 18% 0;
}
.hint svg {
  width: 32px;
  height: 32px;
  color: var(--blue);
  margin-bottom: 16px;
}
.hint code {
  color: #186f68;
  background: #edf8f6;
  padding: 4px 8px;
  border-radius: 4px;
}
.result {
  width: 100%;
  display: flex;
  text-align: left;
  justify-content: space-between;
  gap: 14px;
  padding: 14px 6px;
  border-bottom: 1px solid var(--line);
}
.result:hover {
  background: #f3f7ff;
}
.result span:not(.symbol) {
  flex: 1;
}
.result small,
.chain small {
  display: block;
  color: #62748c;
  margin: 3px 0;
}
.symbol {
  background: #ebf2ff;
  color: #215dad;
  border-radius: 9px;
  padding: 10px;
  display: flex;
}
.facts {
  display: grid;
  grid-template-columns: 32% 1fr;
  gap: 14px;
  padding: 11px 0;
  border-bottom: 1px solid var(--line);
  font-size: 13px;
}
.facts span {
  color: var(--muted);
}
.facts b {
  font-weight: 500;
}
.metrics {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
  margin-top: 10px;
}
.metrics div {
  background: #eff5ff;
  color: #335880;
  border-radius: 8px;
  padding: 12px;
  font-size: 13px;
}
.metrics strong {
  display: block;
  color: #164aa5;
  font-size: 24px;
}
.metrics div:last-child {
  background: #fff6e8;
  color: #925813;
}
.metrics div:last-child strong {
  color: #925813;
}
.chain {
  padding: 11px 14px;
  border-left: 3px solid #95b6ec;
  background: #f6f8fc;
  margin: 9px 0;
  border-radius: 4px;
  line-height: 1.9;
}
.chain span {
  margin: 0 6px;
  color: #405979;
  font-size: 12px;
  white-space: nowrap;
}
.content h3 {
  margin: 20px 0 9px;
  font-size: 15px;
}
.content p {
  margin: 12px 0;
}
.chain button {
  color: #1655be;
  display: inline;
  text-align: left;
}
.chain button:disabled {
  opacity: 1;
  color: var(--fg);
  font-weight: 600;
}
.chain button:not(:disabled):hover {
  text-decoration: underline;
}
.candidate {
  background: #fffaef;
  border-color: #dc972e;
}
footer {
  justify-content: flex-end;
  border-top: 1px solid var(--line);
}
@media (max-width: 1000px) {
  .trigger span,
  .trigger kbd {
    display: none;
  }
  .trigger {
    padding: 6px;
  }
  .query,
  .content,
  .identity,
  .top,
  footer {
    padding-left: 16px;
    padding-right: 16px;
  }
}
@media (max-width: 500px) {
  :global(header .sub) {
    display: none;
  }
  .metrics div {
    padding: 8px;
    font-size: 12px;
  }
}
</style>
