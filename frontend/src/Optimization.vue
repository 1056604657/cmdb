<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from "vue";
import Savings from "./Savings.vue";
import type { Offer, Verified } from "./savings";
import { api, type Scope } from "./api";
type Stat = { Count: number; Average: number; P95: number; Peak: number };
type Sample = {
  Running: boolean;
  Checked: string;
  Next: string;
  Message: string;
  Stats: Record<string, Stat>;
  Data?: Record<string, Record<string, number>>;
};
type Item = {
  id: string;
  scope: number;
  native: string;
  name: string;
  product: string;
  kind: string;
  amount?: number;
  tags: Record<string, string> | null;
  candidate: boolean;
  watch: { First: string; Last: string; Days: number; Evidence: string };
  monitor: Sample;
  fresh: boolean;
};
type Report = {
  suggestions: Record<string, Offer>;
  verified: Verified[];
  months: string[];
  scopes: Scope[];
  manage: number[];
  plans: {
    Scope: number;
    Enabled: boolean;
    Extended: boolean;
    UserID: string;
  }[];
  idle: Item[];
  hosts: Item[];
  warnings: string[];
  period: string;
};
const props = defineProps<{ version: number; memory: object }>();
defineEmits<{ asset: [id: string] }>();
const initial = {
  scope: 0,
  tab: "idle",
  q: "",
  tag: "",
  kind: "",
  page: 1,
  metric: "cpu",
  days: 14,
};
const memory = props.memory as { optimization?: typeof initial };
const f = reactive(memory.optimization ?? initial);
memory.optimization = f;
const data = ref<Report>(),
  busy = ref(false),
  error = ref(""),
  config = ref(false),
  users = reactive<Record<number, string>>({});
const extended = reactive<Record<number, boolean>>({});
const detail = ref<Sample>(),
  active = ref(""),
  pending = ref(false);
const kinds: Record<string, string> = {
  "storage.disk": "云盘",
  "storage.snapshot": "快照",
  "net.eip": "公网 IP",
  "lb.instance": "负载均衡",
  "compute.instance": "云服务器",
};
const labels: Record<string, string> = {
  cpu: "CPU 使用率",
  memory: "内存使用率",
  in: "网络入站",
  out: "网络出站",
  read: "磁盘读 IOPS",
  write: "磁盘写 IOPS",
};
let timer: number | undefined,
  request = 0;
const scope = (id: number) => data.value!.scopes.find((s) => s.id === id)!;
const scopeName = (s: Scope) =>
  (s.provider === "baidu" ? "百度云" : "火山引擎") +
  " · " +
  (s.name || s.account) +
  " (" +
  s.account +
  ") / " +
  s.region;
const enabled = (id: number) =>
  data.value?.plans.some((p) => p.Scope === id && p.Enabled);
const time = (date: string) =>
  date ? new Date(date).toLocaleString("zh-CN", { hour12: false }) : "—";
const cost = (v?: number) =>
  v == null
    ? "未匹配"
    : "¥" +
      (v / 1e6).toLocaleString("zh-CN", {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
      });
const fmt = (v?: number) =>
  v == null ? "—" : v.toLocaleString("zh-CN", { maximumFractionDigits: 2 });
function waiting(x: Item) {
  return (
    enabled(x.scope) &&
    (x.monitor.Running ||
      !x.monitor.Checked ||
      Date.parse(x.monitor.Next) <= Date.now())
  );
}
async function load() {
  window.clearTimeout(timer);
  const id = ++request;
  try {
    const r = await api<Report>("cost/optimization");
    if (id !== request) return;
    data.value = r;
    for (const p of r.plans)
      if (users[p.Scope] === undefined) users[p.Scope] = p.UserID;
    for (const p of r.plans)
      if (extended[p.Scope] === undefined) extended[p.Scope] = p.Extended;
    if (r.hosts.some((x) => x.fresh && waiting(x)))
      timer = window.setTimeout(load, 8000);
  } catch (e) {
    if (id === request) {
      data.value = undefined;
      error.value =
        "读取失败，请检查所有地域的费用明细与关系拓扑权限。" + String(e);
    }
  }
}
watch(
  () => props.version,
  () => {
    error.value = "";
    active.value = "";
    void load();
  },
  { immediate: true },
);
onUnmounted(() => {
  request++;
  window.clearTimeout(timer);
});
async function control(s: Scope, on: boolean) {
  busy.value = true;
  error.value = "";
  try {
    await api("cost/monitor", "POST", {
      Scope: s.id,
      Enabled: on,
      Extended: !!extended[s.id],
      UserID: users[s.id]?.trim() || "",
    });
    if (!on) users[s.id] = "";
    await load();
  } catch (e) {
    error.value = "设置失败，请检查托管凭据、用户 ID 和权限。" + String(e);
  } finally {
    busy.value = false;
  }
}
function state(x: Item) {
  if (!enabled(x.scope)) return "未启用";
  if (!x.fresh) return "资产待更新";
  if (waiting(x)) return "等待采集";
  if (x.monitor.Message) return x.monitor.Message;
  if (Date.now() - Date.parse(x.monitor.Checked) > 36 * 3600000)
    return "监控已过期";
  return Object.keys(labels).every(
    (k) => (x.monitor.Stats?.[k]?.Count ?? 0) >= 303,
  )
    ? "数据完整"
    : "数据不足";
}
const all = computed(() => [
  ...(data.value?.hosts || []),
  ...(data.value?.idle || []),
]);
const tags = (x: Item) =>
  Object.entries(x.tags || {}).map(([k, v]) => k + "=" + v);
const options = computed(() =>
  Array.from(
    new Set([
      ...all.value.flatMap(tags),
      ...Object.values(data.value?.suggestions || {}).flatMap((x) =>
        Object.entries(x.Tags || {}).map(([k, v]) => k + "=" + v),
      ),
    ]),
  ).sort(),
);
const matches = (x: Item) =>
  (!f.scope || x.scope === f.scope) &&
  (!f.tag || tags(x).includes(f.tag)) &&
  (x.native + " " + x.name).toLowerCase().includes(f.q.toLowerCase().trim());
const idle = computed(() => data.value?.idle.filter(matches) || []);
const candidates = computed(() => idle.value.filter((x) => x.candidate));
const priced = computed(() => candidates.value.filter((x) => x.amount != null));
const hosts = computed(() => data.value?.hosts.filter(matches) || []);
const rows = computed(() =>
  f.tab === "hosts"
    ? hosts.value
    : idle.value
        .filter((x) => !f.kind || x.kind === f.kind)
        .sort(
          (a, b) =>
            Number(b.candidate) - Number(a.candidate) ||
            (b.amount || 0) - (a.amount || 0),
        ),
);
const page = computed(() => rows.value.slice((f.page - 1) * 15, f.page * 15));
watch(
  () => [f.scope, f.tab, f.q, f.tag, f.kind],
  () => {
    f.page = 1;
    active.value = "";
  },
);
watch(
  () => f.page,
  () => (active.value = ""),
);
async function inspect(x: Item) {
  if (active.value === x.id) {
    active.value = "";
    return;
  }
  active.value = x.id;
  detail.value = undefined;
  pending.value = true;
  try {
    const result = await api<Sample>("cost/metrics/" + x.id);
    if (active.value === x.id) detail.value = result;
  } catch (e) {
    error.value = String(e);
  } finally {
    if (active.value === x.id) pending.value = false;
  }
}
const chart = computed(() => {
  const n = f.days * 24,
    end = Math.floor(Date.now() / 3600000);
  const values = Array.from(
    { length: n },
    (_, i) => detail.value?.Data?.[f.metric]?.[String((end - n + i) * 3600)],
  );
  const valid = values.filter((v): v is number => v != null);
  const percent = ["cpu", "memory"].includes(f.metric);
  const max = percent ? 100 : Math.max(1, ...valid);
  let path = "";
  values.forEach((v, i) => {
    if (v != null)
      path +=
        (values[i - 1] == null ? "M" : "L") +
        ((i * 810) / (n - 1)).toFixed(1) +
        " " +
        (145 - (v / max) * 135).toFixed(1) +
        " ";
  });
  const mean = valid.length
    ? valid.reduce((a, b) => a + b, 0) / valid.length
    : undefined;
  const sorted = valid.slice().sort((a, b) => a - b);
  return {
    path,
    max,
    mean,
    p95: sorted[Math.ceil(valid.length * 0.95) - 1],
    peak: sorted.at(-1),
    count: valid.length,
    n,
  };
});
const elapsed = (x: Item) =>
  Math.floor((Date.parse(x.watch.Last) - Date.parse(x.watch.First)) / 86400000);
</script>
<template>
  <section class="opt panel">
    <div class="toolbar">
      <h3>闲置检查与云监控</h3>
      <button class="btn" @click="config = !config">
        监控设置 {{ config ? "▴" : "▾" }}
      </button>
    </div>
    <p v-if="error" class="note danger">
      {{ error }}
      <button
        class="link"
        @click="
          error = '';
          load();
        "
      >
        重试
      </button>
    </p>
    <template v-if="data">
      <div v-if="config" class="settings">
        <p>
          启用后每天读取该地域 BCC / ECS 已有指标，首次回查 14
          天。不会安装插件、修改云资源或开通云服务。请先确认 API 调用额度。
        </p>
        <div class="toolbar config" v-for="s in data.scopes" :key="s.id">
          <b>{{ scopeName(s) }}</b>
          <span
            >{{ enabled(s.id) ? "每日采集" : "已关闭" }}
            {{ s.demo ? " · 模拟数据" : "" }}</span
          >
          <template v-if="data.manage.includes(s.id)">
            <label
              ><input type="checkbox" v-model="extended[s.id]" /> 同时读取 RDS
              和 EIP 指标</label
            >
            <input
              v-if="s.provider === 'baidu' && !s.demo"
              aria-label="BCM 用户 ID"
              placeholder="百度云用户 ID（非 AK）"
              v-model="users[s.id]"
              maxlength="128"
            />
            <button
              class="btn"
              :disabled="
                busy ||
                (!s.demo && s.provider === 'baidu' && !users[s.id]?.trim())
              "
              @click="control(s, true)"
            >
              {{ enabled(s.id) ? "立即更新" : "启用并采集" }}
            </button>
            <button
              v-if="enabled(s.id)"
              class="link"
              :disabled="busy"
              @click="control(s, false)"
            >
              关闭采集
            </button>
          </template>
        </div>
      </div>
      <div class="toolbar">
        <select aria-label="账号与地域" v-model="f.scope">
          <option :value="0">全部授权账号与地域</option>
          <option v-for="s in data.scopes" :value="s.id">
            {{ scopeName(s) }}
          </option>
        </select>
        <select aria-label="资产标签" v-model="f.tag">
          <option value="">全部资产标签</option>
          <option v-for="t in options">{{ t }}</option>
        </select>
        <input placeholder="搜索资源名称、ID" v-model="f.q" />
        <button
          class="link"
          @click="
            f.scope = 0;
            f.tag = f.kind = f.q = '';
          "
        >
          重置筛选
        </button>
      </div>
      <details v-if="data.warnings.length">
        <summary>有 {{ data.warnings.length }} 个地域需要核对采集情况</summary>
        <p v-for="v in data.warnings">{{ v }}</p>
      </details>
      <div class="kpis" v-if="f.tab !== 'saving'">
        <div>
          建议核查<strong>{{ candidates.length }} 项</strong>观察中
          {{ idle.length - candidates.length }} 项
        </div>
        <div>
          建议核查资源上月应付<strong>{{
            priced.length
              ? cost(priced.reduce((a, x) => a + x.amount!, 0))
              : "—"
          }}</strong
          >{{ data.period }} · 已匹配 {{ priced.length }} /
          {{ candidates.length }} 项
        </div>
        <div>
          主机监控完整<strong
            >{{ hosts.filter((x) => state(x) === "数据完整").length }} /
            {{ hosts.length }}</strong
          >过去 14 天 · 每小时均值
        </div>
      </div>
      <div class="toolbar">
        <button
          :class="f.tab === 'idle' ? 'primary' : 'btn'"
          @click="f.tab = 'idle'"
        >
          闲置资源
        </button>
        <button
          :class="f.tab === 'hosts' ? 'primary' : 'btn'"
          @click="f.tab = 'hosts'"
        >
          主机监控
        </button>
        <button
          :class="f.tab === 'saving' ? 'primary' : 'btn'"
          @click="f.tab = 'saving'"
        >
          规格建议与节省追踪
        </button>
        <select v-if="f.tab === 'idle'" aria-label="检查类型" v-model="f.kind">
          <option value="">全部类型</option>
          <option
            v-for="k in [
              'storage.disk',
              'net.eip',
              'lb.instance',
              'storage.snapshot',
            ]"
            :value="k"
          >
            {{ kinds[k] }}
          </option>
        </select>
      </div>
      <Savings
        v-if="f.tab === 'saving'"
        :offers="data.suggestions"
        :months="data.months"
        :verified="data.verified"
        :scopes="data.scopes"
        :scope="f.scope"
        :tag="f.tag"
        :q="f.q"
        @reload="load"
        @asset="(id) => $emit('asset', id)"
      />
      <template v-else>
        <p v-if="f.tab === 'idle'">
          未挂载云盘、未绑定公网 IP、无后端负载均衡连续观察 7
          天，源盘缺失快照观察 30 天。间隔超过 36
          小时重新计时。账单金额仅供核查，实际节省需确认业务和合同。
        </p>
        <p v-else>
          每项指标至少需要 303
          个小时样本。未返回的指标显示为「—」，不会当作零负载。P95
          和峰值均按小时均值计算。
        </p>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>资源 / 账号</th>
                <th>{{ data.period }} 应付</th>
                <template v-if="f.tab === 'idle'"
                  ><th>检查依据</th>
                  <th>观察进度</th>
                  <th>状态</th></template
                >
                <template v-else
                  ><th>CPU P95</th>
                  <th>内存 P95</th>
                  <th>最近查询</th>
                  <th>监控状态</th></template
                >
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="x in page" :key="x.id"
                ><tr>
                  <td>
                    <button class="link" @click="$emit('asset', x.id)">
                      {{ x.name || x.native }}</button><small
                      >{{ x.product }} · {{ x.native }}</small
                    ><small>{{ scopeName(scope(x.scope)) }}</small>
                  </td>
                  <td>{{ cost(x.amount) }}</td>
                  <template v-if="f.tab === 'idle'"
                    ><td class="reason">
                      {{ x.watch.Evidence
                      }}<small
                        >首次 {{ time(x.watch.First) }} · 最近
                        {{ time(x.watch.Last) }}</small
                      >
                    </td>
                    <td>
                      {{ elapsed(x) }} / {{ x.watch.Days }} 天<progress
                        :value="elapsed(x)"
                        :max="x.watch.Days"
                      />
                    </td>
                    <td>{{ x.candidate ? "建议核查" : "观察中" }}</td>
                    <td>
                      <button class="link" @click="$emit('asset', x.id)">
                        核对资产
                      </button>
                    </td></template
                  >
                  <template v-else>
                    <td v-for="k in ['cpu', 'memory']">
                      {{
                        x.monitor.Stats?.[k]
                          ? fmt(x.monitor.Stats[k].P95) + "%"
                          : "—"
                      }}
                    </td>
                    <td>{{ time(x.monitor.Checked) }}</td>
                    <td class="reason">{{ state(x) }}</td>
                    <td>
                      <button
                        v-if="x.monitor.Checked"
                        class="link"
                        @click="inspect(x)"
                      >
                        {{
                          active === x.id ? "收起" : "历史趋势"
                        }}</button><span v-else>—</span>
                    </td>
                  </template>
                </tr>
                <tr v-if="active === x.id">
                  <td colspan="7">
                    <div class="trend" v-if="detail">
                      <div class="toolbar">
                        <select aria-label="监控指标" v-model="f.metric">
                          <option v-for="(label, key) in labels" :value="key">
                            {{ label }}
                          </option></select
                        ><button
                          v-for="d in [7, 14, 30]"
                          :class="f.days === d ? 'primary' : 'btn'"
                          @click="f.days = d"
                        >
                          {{ d }} 天
                        </button>
                      </div>
                      <div class="toolbar">
                        <b
                          >{{ labels[f.metric] }} ·
                          {{
                            ["cpu", "memory"].includes(f.metric)
                              ? "%"
                              : ["read", "write"].includes(f.metric)
                                ? "次/秒"
                                : scope(x.scope).provider === "baidu"
                                  ? "Bytes / 采样周期"
                                  : "云端速率"
                          }}</b
                        >
                        <span>均值 {{ fmt(chart.mean) }}</span
                        ><span>P95 {{ fmt(chart.p95) }}</span
                        ><span>峰值 {{ fmt(chart.peak) }}</span
                        ><span
                          >覆盖 {{ chart.count }} / {{ chart.n }} 小时</span
                        >
                      </div>
                      <template v-if="chart.count">
                        <div>{{ fmt(chart.max) }}</div>
                        <svg
                          viewBox="0 0 810 150"
                          role="img"
                          :aria-label="labels[f.metric] + '历史曲线'"
                        >
                          <path
                            d="M0 10H810 M0 77H810 M0 145H810"
                            stroke="#dde5f0"
                            fill="none"
                          />
                          <path
                            :d="chart.path"
                            fill="none"
                            stroke="#2663dc"
                            stroke-width="2"
                          />
                        </svg>
                        <div class="toolbar">
                          <span>0 · {{ f.days }} 天前</span
                          ><span style="margin-left: auto">当前</span>
                        </div></template
                      >
                      <p v-else>此指标暂时没有有效样本</p>
                    </div>
                    <p v-else>{{ pending ? "读取历史监控…" : "暂无数据" }}</p>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
        <p v-if="!rows.length">
          {{
            f.tab === "hosts"
              ? "当前范围没有云服务器"
              : "当前范围没有符合条件的观测记录，请确认已完成资产采集。"
          }}
        </p>
        <div class="toolbar pager">
          共 {{ rows.length }} 项<button
            class="btn"
            :disabled="f.page <= 1"
            @click="f.page--"
          >
            上一页</button
          >{{ f.page
          }}<button
            class="btn"
            :disabled="f.page * 15 >= rows.length"
            @click="f.page++"
          >
            下一页
          </button>
        </div>
      </template>
    </template>
    <p v-else-if="!error">正在读取资产检查结果…</p>
  </section>
</template>
<style scoped>
.opt {
  padding: 18px;
  min-width: 0;
  font-variant-numeric: tabular-nums;
}
.toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin: 10px 0;
}
.toolbar h3 {
  margin: 0 auto 0 0;
  font-size: 16px;
}
.toolbar select,
.toolbar input {
  border: 1px solid #d6deea;
  border-radius: 7px;
  padding: 7px 10px;
  background: white;
  width: auto;
  max-width: 100%;
}
.settings,
details {
  padding: 10px 16px;
  border-radius: 8px;
  background: #f3f7fe;
}
details {
  color: #94591a;
  background: #fff7e8;
  cursor: pointer;
}
.config {
  padding-top: 8px;
  border-top: 1px solid var(--line);
}
.kpis {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  margin: 18px 0;
}
.kpis > div {
  padding: 16px;
  border: 1px solid var(--line);
  border-radius: 9px;
  color: var(--muted);
  font-size: 13px;
}
.kpis strong {
  display: block;
  font-size: 24px;
  margin: 4px 0;
  color: var(--fg);
  overflow-wrap: anywhere;
}
p,
small {
  color: var(--muted);
  font-size: 13px;
}
.scroll {
  overflow: auto;
}
.reason {
  white-space: normal;
  min-width: 148px;
}
.trend {
  max-width: min(810px, 74vw);
  white-space: normal;
}
.trend svg,
progress {
  display: block;
  width: 100%;
}
progress {
  height: 8px;
  accent-color: var(--blue);
}
.pager {
  justify-content: flex-end;
}
@media (max-width: 700px) {
  .kpis {
    grid-template-columns: 1fr;
  }
  .opt {
    padding: 12px;
  }
}
</style>
