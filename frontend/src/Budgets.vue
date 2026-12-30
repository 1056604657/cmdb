<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { api, type Scope } from "./api";
import { money } from "./savings";
type Budget = {
  Scope: number;
  Period: string;
  Threshold: number;
  LimitMicros: number;
  Actor: string;
};
type Row = {
  Scope: number;
  Period: string;
  Completed: string;
  Spend: number | null;
  Forecast: number | null;
};
type Report = {
  accounts: Scope[];
  limits: Budget[];
  rows: Row[];
  current: string;
  write: number[];
};
const props = defineProps<{ version: number }>();
const data = ref<Report>(),
  focus = ref(0),
  editing = ref(0),
  month = ref(""),
  limit = ref(""),
  threshold = ref(80),
  busy = ref(false),
  err = ref("");
const shift = (m: string, n: number) => {
  const d = new Date(m + "-01T00:00Z");
  d.setUTCMonth(d.getUTCMonth() + n);
  return d.toISOString().slice(0, 7);
};
function budget(id: number, m: string) {
  return data.value?.limits.find((x) => x.Scope === id && x.Period === m);
}
function lookup(id: number, m: string) {
  return data.value?.rows.find((x) => x.Scope === id && x.Period === m);
}
const items = computed(
  () =>
    data.value?.accounts
      .filter((x) => !focus.value || x.id === focus.value)
      .map((a) => {
        const m = data.value!.current,
          b = budget(a.id, m),
          row = lookup(a.id, m),
          used = row?.Spend,
          cap = b?.LimitMicros,
          forecast = row?.Forecast;
        const percent = used != null && cap ? (used / cap) * 100 : null;
        const label =
          used == null
            ? "账单未就绪"
            : !cap
              ? "未设预算"
              : used >= cap
                ? "已达预算"
                : forecast != null && forecast >= cap
                  ? "预计超支"
                  : percent! >= b!.Threshold
                    ? "达到预警线"
                    : "预算内";
        return { a, b, row, cap, used, forecast, percent, label };
      }) || [],
);
const trend = computed(() =>
  Array.from({ length: 12 }, (_, i) => {
    const m = shift(data.value!.current, i - 11);
    const total = (field: "used" | "cap") => {
      let n = 0;
      for (const x of items.value) {
        const v =
          field === "used"
            ? lookup(x.a.id, m)?.Spend
            : budget(x.a.id, m)?.LimitMicros;
        if (v == null || (field === "cap" && !v)) return null;
        n += v;
      }
      return n;
    };
    return { m, used: total("used"), cap: total("cap") };
  }),
);
const max = computed(() =>
  Math.max(1, ...trend.value.flatMap((t) => [t.used || 0, t.cap || 0])),
);
function edit(id: number, m: string) {
  editing.value = id;
  month.value = m;
  const v = budget(id, m);
  limit.value = v ? String(v.LimitMicros / 1e6) : "";
  threshold.value = v?.Threshold || 80;
}
async function load() {
  err.value = "";
  try {
    data.value = await api<Report>("cost/budgets");
  } catch (e) {
    data.value = undefined;
    err.value = String(e);
  }
}
watch(() => props.version, load, { immediate: true });
async function save() {
  busy.value = true;
  try {
    await api("cost/budgets", "PUT", {
      Scope: editing.value,
      Period: month.value,
      Limit: String(limit.value),
      Threshold: Number(threshold.value),
    });
    editing.value = 0;
    await load();
  } catch (e) {
    err.value = "请核对金额、预警比例及账号权限。" + String(e);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <section class="panel budget">
    <div v-if="err" class="note danger">{{ err }}</div>
    <template v-if="data">
      <div class="row">
        <h3>{{ data.current }} 账号预算</h3>
        <select aria-label="预算账号" v-model="focus" @change="editing = 0">
          <option :value="0">全部账号</option>
          <option v-for="s in data.accounts" :value="s.id">
            {{ s.name }} · {{ s.account }}
          </option>
        </select>
      </div>
      <p>
        按人民币应付金额统计。账期满 72
        小时后，按最近一次成功同步时的日均支出推算月末金额。包年订单、退款和出账延迟会影响预测。
      </p>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th>云账号</th>
              <th>本月预算</th>
              <th>累计应付</th>
              <th>使用进度</th>
              <th>预计月末</th>
              <th>状态</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="x in items" :key="x.a.id">
              <tr>
                <td>
                  {{ x.a.name }} · {{ x.a.account
                  }}<small>{{
                    x.a.provider === "baidu" ? "百度智能云" : "火山引擎"
                  }}</small>
                </td>
                <td>
                  {{ x.cap ? money(x.cap) : "—"
                  }}<small v-if="x.cap">预警线 {{ x.b?.Threshold }}%</small>
                </td>
                <td>
                  {{ money(x.used)
                  }}<small v-if="x.row?.Completed"
                    >更新于
                    {{ new Date(x.row.Completed).toLocaleString() }}</small
                  >
                </td>
                <td>
                  <template v-if="x.percent != null"
                    ><b>{{ x.percent.toFixed(1) }}%</b
                    ><progress max="100" :value="Math.max(0, x.percent)"
                  /></template>
                  <span v-else>—</span>
                </td>
                <td>{{ money(x.forecast) }}</td>
                <td :class="{ alert: x.label !== '预算内' && x.cap }">
                  {{ x.label }}
                </td>
                <td>
                  <button
                    v-if="data.write.includes(x.a.id)"
                    class="link"
                    @click="edit(x.a.id, data.current)"
                  >
                    设置预算
                  </button>
                </td>
              </tr>
              <tr v-if="editing === x.a.id">
                <td colspan="7">
                  <form @submit.prevent="save">
                    <select
                      aria-label="预算月份"
                      v-model="month"
                      @change="edit(x.a.id, month)"
                    >
                      <option>{{ data.current }}</option>
                      <option>{{ shift(data.current, 1) }}</option>
                    </select>
                    <label
                      >月预算（元）<input
                        type="number"
                        required
                        min="0"
                        step="0.01"
                        v-model="limit"
                    /></label>
                    <label
                      >预警线（%）<input
                        type="number"
                        required
                        min="1"
                        max="100"
                        v-model="threshold" /></label
                    ><button class="primary" :disabled="busy">保存预算</button>
                    <button type="button" class="btn" @click="editing = 0">
                      取消</button
                    ><small
                      >填 0 取消当月预算 ·
                      {{ budget(x.a.id, month)?.Actor || "尚未设置" }}</small
                    >
                  </form>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <h3>近 12 个月使用情况</h3>
      <p>
        蓝色为实际应付，竖线为预算。所选账号中有数据缺失时，对应合计显示为「—」。
      </p>
      <div class="track">
        <b>账期</b><span></span><b>实际应付</b><b>预算</b>
      </div>
      <div class="track" v-for="t in trend">
        <span>{{ t.m }}</span>
        <div>
          <i
            :style="{ width: Math.max(0, ((t.used || 0) / max) * 100) + '%' }"
          ></i
          ><em v-if="t.cap" :style="{ left: (t.cap / max) * 100 + '%' }"></em>
        </div>
        <span>{{ money(t.used) }}</span
        ><span>{{ money(t.cap) }}</span>
      </div>
    </template>
  </section>
</template>
<style scoped>
.budget {
  padding: 18px;
  min-width: 0;
}
.row,
form {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
form {
  max-width: 75vw;
  white-space: normal;
}
h3 {
  font-size: 16px;
  margin: 10px auto 10px 0;
}
input,
select {
  max-width: 100%;
  background: white;
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 7px;
}
.scroll {
  overflow: auto;
  margin: 18px 0;
}
p,
small {
  font-size: 13px;
  color: var(--muted);
}
progress {
  display: block;
  accent-color: var(--blue);
  height: 8px;
}
.alert {
  color: #b4441a;
  font-weight: 600;
}
.track {
  display: grid;
  grid-template-columns: 64px 1fr minmax(80px, 16%) minmax(80px, 16%);
  gap: 10px;
  align-items: center;
  font-size: 13px;
  padding: 7px 0;
  text-align: right;
  overflow-wrap: anywhere;
}
.track div {
  background: #edf2fe;
  position: relative;
}
.track i {
  display: block;
  height: 9px;
  background: var(--blue);
}
.track em {
  position: absolute;
  top: -4px;
  height: 17px;
  width: 2px;
  background: #1d3153;
}
@media (max-width: 500px) {
  .track {
    grid-template-columns: 58px 1fr 72px 72px;
    gap: 5px;
    font-size: 11px;
  }
}
</style>
