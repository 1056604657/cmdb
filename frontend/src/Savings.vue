<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { api, type Scope } from "./api";
import { money, type Offer, type Decision, type Verified } from "./savings";
const props = defineProps<{
  offers: Record<string, Offer>;
  verified: Verified[];
  scopes: Scope[];
  scope: number;
  q: string;
  tag: string;
  months: string[];
}>();
const emit = defineEmits<{ asset: [id: string]; reload: [] }>();
const state = ref("all"),
  page = ref(1),
  id = ref(""),
  note = ref(""),
  quote = ref(""),
  error = ref(""),
  busy = ref(false),
  history = ref<Decision[]>([]),
  confirmMonth = ref(""),
  actual = ref("");
const status: Record<string, string> = {
  open: "待处理",
  working: "处理中",
  done: "已实施",
  snooze: "忽略 30 天",
  ignore: "长期忽略",
  excluded: "条件不足",
};
const classify = (x: Offer) =>
  x.Status === "open" && !x.Eligible ? "excluded" : x.Status;
const scopeName = (id: number) => {
  const s = props.scopes.find((s) => s.id === id);
  return s ? s.account + " / " + s.region : "—";
};
const group = computed(() =>
  Object.values(props.offers).filter(
    (x) =>
      (!props.scope || x.Scope === props.scope) &&
      (!props.tag ||
        Object.entries(x.Tags || {}).some(
          ([k, v]) => k + "=" + v === props.tag,
        )) &&
      (x.Name + " " + x.Native)
        .toLowerCase()
        .includes(props.q.toLowerCase().trim()),
  ),
);
const visible = computed(() =>
  group.value
    .filter((x) =>
      state.value === "all"
        ? !["excluded", "ignore", "snooze"].includes(classify(x))
        : classify(x) === state.value,
    )
    .sort(
      (a, b) =>
        (b.Baseline || 0) - (a.Baseline || 0) ||
        a.Resource.localeCompare(b.Resource),
    ),
);
const monthly = (x: Offer) =>
  x.Baseline != null && x.Quote != null ? x.Baseline - x.Quote : null;
const active = computed(() =>
  group.value.filter((x) => x.Status === "working" && monthly(x) != null),
);
const estimated = computed(() =>
  active.value.reduce((n, x) => n + monthly(x)!, 0),
);
const verified = computed(() =>
  props.verified.filter(
    (v) =>
      (!props.scope || v.Scope === props.scope) &&
      (!(props.tag || props.q) ||
        group.value.some((x) => x.Resource === v.Resource)),
  ),
);
const trend = computed(() =>
  props.months.map((m) => {
    const rows = verified.value.filter((v) => v.Month === m);
    return {
      month: m,
      n: rows.length,
      value: rows.reduce((s, v) => s + v.Value, 0),
    };
  }),
);
const high = computed(() => Math.max(1, ...trend.value.map((x) => x.value)));
const preview = computed(() => {
  const d = props.offers[id.value];
  if (!d || !d.Baseline || !quote.value) return null;
  const v = Number(quote.value) * 1e6;
  return v >= 0 && v < d.Baseline ? d.Baseline - v : null;
});
function clear() {
  note.value =
    quote.value =
    confirmMonth.value =
    actual.value =
    error.value =
      "";
  history.value = [];
}
watch(
  () => [props.q, props.scope, props.tag, state.value],
  () => {
    page.value = 1;
    id.value = "";
  },
);
async function expand(x: Offer) {
  clear();
  id.value = id.value === x.Resource ? "" : x.Resource;
  if (!id.value || !x.ID) return;
  try {
    const res = await api<Decision[]>("cost/decision/" + x.Resource);
    if (id.value === x.Resource) history.value = res;
  } catch (e) {
    error.value = String(e);
  }
}
async function submit(x: Offer, action: string) {
  error.value = "";
  if (!note.value.trim() && action !== "open") {
    error.value = "请填写处理或核对依据";
    return;
  }
  if (
    action === "working" &&
    quote.value &&
    (preview.value == null || (Number(quote.value) === 0 && x.Rule !== "idle"))
  ) {
    error.value = "目标月费须低于基准，只有释放可以填零";
    return;
  }
  busy.value = true;
  try {
    if (action === "verify")
      await api("cost/verify", "POST", {
        Resource: x.Resource,
        Month: confirmMonth.value,
        ConfirmedZero: x.ZeroReview?.includes(confirmMonth.value) === true,
        Decision: x.ID,
        Value: String(actual.value),
        Note: note.value,
      });
    else
      await api("cost/decision", "POST", {
        Resource: x.Resource,
        Status: action,
        Version: x.ID,
        Quote: String(quote.value),
        Note: note.value,
      });
    id.value = "";
    clear();
    state.value =
      action === "verify" ? "done" : action === "open" ? "all" : action;
    emit("reload");
  } catch (e) {
    error.value = "未保存，请检查金额、权限和建议状态。" + String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div class="advice">
    <div class="totals">
      <div>
        待核查建议<b
          >{{ group.filter((x) => classify(x) === "open").length }} 项</b
        >不含忽略和数据不足
      </div>
      <div>
        预计每月节省<b>{{ active.length ? money(estimated) : "待报价" }}</b
        >处理中且有报价 {{ active.length }} 项 · 年化
        {{ active.length ? money(estimated * 12) : "—" }}
      </div>
      <div>
        近 12 个月已核实节省<b>{{
          verified.length
            ? money(verified.reduce((n, v) => n + v.Value, 0))
            : "—"
        }}</b
        >{{ verified.length }} 条已核对记录
      </div>
    </div>
    <details>
      <summary>每月已核实节省与核对记录</summary>
      <div v-for="v in trend" class="track">
        <span>{{ v.month }}</span>
        <div><i :style="{ width: (v.value / high) * 100 + '%' }"></i></div>
        <strong>{{ v.n ? money(v.value) : "未核对" }}</strong>
      </div>
      <div class="scroll" v-if="verified.length">
        <table>
          <thead>
            <tr>
              <th>账期</th>
              <th>资源</th>
              <th>已核实</th>
              <th>核对人</th>
              <th>依据</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="v in verified">
              <td>{{ v.Month }}</td>
              <td>{{ offers[v.Resource]?.Name || v.Resource }}</td>
              <td>{{ money(v.Value) }}</td>
              <td>{{ v.Actor }}</td>
              <td class="wrap">{{ v.Note }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </details>
    <div class="line">
      <select aria-label="处理状态" v-model="state">
        <option value="all">当前建议</option>
        <option v-for="(s, k) in status" :value="k">
          {{ s }} · {{ group.filter((x) => classify(x) === k).length }}
        </option></select
      ><span>{{ visible.length }} 项 · 仅登记处理进度，不更改云资源</span>
    </div>
    <p>
      按最近 14
      天小时均值筛查。目标为评估档位，需复核短时峰值、业务依赖、可售规格和合同价格。包年包月按摊销对比，续费时再评估。
    </p>
    <div class="scroll">
      <table>
        <thead>
          <tr>
            <th>资源 / 账号</th>
            <th>优化建议</th>
            <th>基准月费</th>
            <th>预计月节省</th>
            <th>状态</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <template
            v-for="x in visible.slice((page - 1) * 12, page * 12)"
            :key="x.Resource"
          >
            <tr>
              <td>
                <button
                  v-if="x.Live"
                  class="link"
                  @click="$emit('asset', x.Resource)"
                >
                  {{ x.Name }}</button><span v-else>{{ x.Name }}</span
                ><small>{{ x.Product }} · {{ x.Native }}</small
                ><small>{{ scopeName(x.Scope) }}</small>
              </td>
              <td class="wrap">
                {{ classify(x) === "excluded" ? x.Reason : x.Target
                }}<small>{{ x.Current }}</small>
              </td>
              <td>
                {{ money(x.Baseline)
                }}<small
                  >{{ x.Period }} · {{ x.Renewal ? "摊销" : "应付" }}</small
                >
              </td>
              <td>
                {{ money(monthly(x))
                }}<small v-if="x.Quote != null"
                  >报价 {{ money(x.Quote) }}</small
                >
              </td>
              <td>
                {{ status[classify(x)] }}<small>{{ x.Actor }}</small>
              </td>
              <td>
                <button class="link" @click="expand(x)">
                  {{ id === x.Resource ? "收起" : "查看依据" }}
                </button>
              </td>
            </tr>
            <tr v-if="id === x.Resource">
              <td colspan="6">
                <div class="expanded">
                  <strong>{{ x.Evidence || x.Reason }}</strong>
                  <p v-if="x.ID">{{ x.Note }}</p>
                  <p v-if="x.Status === 'working' && !x.Eligible">
                    当前检测条件已变化，实施前请再次核实。
                  </p>
                  <template v-if="x.Status === 'done'">
                    <p>
                      从实施后的首个完整月比较同一资源费用。账单缺失不计为零，正差额须核对后才计入实际节省。
                    </p>
                    <div class="line" v-for="m in x.ZeroReview" :key="m">
                      {{ m }} · 已归档，账单无此资源，请核对云账单和释放记录
                      <span
                        v-if="
                          verified.some(
                            (v) => v.Resource === x.Resource && v.Month === m,
                          )
                        "
                        >已登记</span
                      >
                      <button
                        v-else-if="x.Writable"
                        class="btn"
                        @click="
                          confirmMonth = m;
                          actual = '';
                          note = '';
                        "
                      >
                        已核对零费用
                      </button>
                    </div>
                    <div class="line" v-for="(delta, m) in x.Savings">
                      {{ m }} · 当月 {{ money(x.Baseline! - delta) }} · 差额
                      {{ money(delta) }}
                      <span
                        v-if="
                          verified.some(
                            (v) => v.Resource === x.Resource && v.Month === m,
                          )
                        "
                        >已登记</span
                      >
                      <button
                        v-else-if="delta > 0 && x.Writable"
                        class="btn"
                        @click="
                          confirmMonth = String(m);
                          actual = '';
                        "
                      >
                        核对本月
                      </button>
                    </div>
                  </template>
                  <template v-if="x.Writable">
                    <div
                      class="line"
                      v-if="x.Status === 'open' && x.Eligible && x.Baseline"
                    >
                      <label
                        >目标月费（元）
                        <input
                          inputmode="decimal"
                          placeholder="按合同报价，可留空"
                          v-model="quote"
                      /></label>
                      <span>预计每月节省 {{ money(preview) }}</span>
                    </div>
                    <div v-if="confirmMonth" class="line">
                      <label
                        >{{ confirmMonth }} 核实节省（元）
                        <input inputmode="decimal" v-model="actual"
                      /></label>
                    </div>
                    <div v-if="classify(x) !== 'excluded'" class="line">
                      <input
                        v-model="note"
                        maxlength="500"
                        aria-label="处理依据"
                        placeholder="报价来源、变更单或核对依据"
                      />
                      <button
                        class="primary"
                        :disabled="busy"
                        v-if="confirmMonth"
                        @click="submit(x, 'verify')"
                      >
                        确认节省
                      </button>
                      <template v-else-if="x.Status === 'open' && x.Eligible">
                        <button
                          class="primary"
                          :disabled="busy"
                          @click="submit(x, 'working')"
                        >
                          开始处理
                        </button>
                        <button
                          class="btn"
                          :disabled="busy"
                          @click="submit(x, 'snooze')"
                        >
                          忽略 30 天
                        </button>
                        <button
                          class="btn"
                          :disabled="busy"
                          @click="submit(x, 'ignore')"
                        >
                          长期忽略
                        </button>
                      </template>
                      <template v-else-if="x.Status !== 'open'">
                        <button
                          v-if="x.Status === 'working'"
                          class="primary"
                          :disabled="busy"
                          @click="submit(x, 'done')"
                        >
                          登记已实施
                        </button>
                        <button
                          class="btn"
                          :disabled="busy"
                          @click="submit(x, 'open')"
                        >
                          恢复待评估
                        </button>
                      </template>
                    </div>
                  </template>
                  <p v-if="error" class="note danger">{{ error }}</p>
                  <div v-for="v in history" :key="v.ID" class="log">
                    {{ new Date(v.CreatedAt).toLocaleString() }} ·
                    {{ v.Actor }} · {{ status[v.Status] }} · {{ v.Note }}
                  </div>
                </div>
              </td>
            </tr></template
          >
        </tbody>
      </table>
    </div>
    <p v-if="!visible.length">
      当前范围暂无此类建议。可在处理状态中查看「条件不足」及具体原因。
    </p>
    <div class="line" v-if="visible.length > 12">
      <button class="btn" :disabled="page <= 1" @click="page--">上一页</button
      >{{ page
      }}<button
        class="btn"
        :disabled="page * 12 >= visible.length"
        @click="page++"
      >
        下一页
      </button>
    </div>
  </div>
</template>
<style scoped>
.totals {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}
.totals > div,
details {
  padding: 14px;
  background: #f4f8ff;
  border-radius: 9px;
  font-size: 13px;
  overflow-wrap: anywhere;
}
b {
  display: block;
  font-size: 22px;
  margin: 5px 0;
}
.line {
  display: flex;
  gap: 10px;
  align-items: center;
  flex-wrap: wrap;
  margin: 12px 0;
}
input,
select {
  padding: 8px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: white;
  max-width: 100%;
}
details {
  margin: 12px 0;
}
.scroll {
  overflow: auto;
}
.wrap {
  white-space: normal;
  min-width: 180px;
  max-width: 310px;
}
.expanded {
  white-space: normal;
  overflow-wrap: anywhere;
  max-width: min(850px, 78vw);
}
p,
.log {
  font-size: 13px;
  color: var(--muted);
}
.track {
  display: grid;
  grid-template-columns: 72px 1fr 112px;
  gap: 8px;
  align-items: center;
  margin: 8px 0;
}
.track div {
  background: #e4eaf4;
}
.track i {
  display: block;
  height: 7px;
  background: #197c72;
}
@media (max-width: 740px) {
  .totals {
    grid-template-columns: 1fr;
  }
}
</style>
