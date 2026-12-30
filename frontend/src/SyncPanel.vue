<script setup lang="ts">
import ProductResults from "./ProductResults.vue";
import { computed, onMounted, onUnmounted, ref } from "vue";
import { api, mock, statusText, type Me, type Run } from "./api";
type Plan = {
  scope: number;
  minutes: number;
  revision: number;
  next: string | null;
  owner: string;
};
const props = defineProps<{ me: Me; runs: Run[] }>();
const emit = defineEmits<{ update: [Run[]] }>();
const plans = ref<Record<number, Plan>>({});
const drafts = ref<Record<number, number>>({});
const pending = ref(0),
  message = ref(""),
  ready = ref(false);
const can = (id: number, key: string) =>
  props.me.permissions[id]?.includes(key);
const last = (id: number) => props.runs.find((r) => r.scope === id);
const active = (id: number) =>
  ["queued", "running"].includes(last(id)?.status || "");
const date = (v?: string | null) =>
  v
    ? new Date(v).toLocaleString("zh-CN", {
        hour12: false,
        timeZone: "Asia/Shanghai",
      })
    : "—";

const scopes = computed(() =>
  props.me.scopes.filter((s) => can(s.id, "coverage.read")),
);
const dayKey = (offset: number) =>
  new Date(Date.now() + 8 * 3600000 + offset * 86400000)
    .toISOString()
    .slice(0, 10);
const day = ref(dayKey(-1)),
  daily = ref<Run[]>([]),
  loading = ref(false),
  dayError = ref("");
const modal = ref<HTMLDialogElement>(),
  selected = ref<Run>(),
  pollError = ref("");
const scope = computed(() =>
  scopes.value.find((s) => s.id === selected.value?.scope),
);
const waiting = (r: Run) => ["queued", "running"].includes(r.status);
const summary = (r: Run) => {
  const all = Object.values(r.results || {});
  if (!all.length) return r.error || "暂无产品明细";
  const ok = all.filter((v) => v.status === "ok").length;
  const failed = all.filter((v) => v.status === "failed");
  return (
    (r.status === "failed" ? "未发布" : "成功 " + ok + " 项") +
    " · 失败 " +
    failed.length +
    " 项" +
    (failed.length ? "（" + failed.map((v) => v.label).join("、") + "）" : "")
  );
};
let request = 0;
let today = dayKey(0);
async function loadDay(value: string) {
  day.value = value;
  const seq = ++request;
  daily.value = [];
  dayError.value = "";
  loading.value = true;
  try {
    if (!value) throw Error("请选择日期");
    const data = await api<{ items: Run[] }>("runs?day=" + value);
    if (seq === request) daily.value = data.items || [];
  } catch (e) {
    if (seq === request) dayError.value = String(e);
  } finally {
    if (seq === request) loading.value = false;
  }
}
function show(run: Run) {
  selected.value = run;
  pollError.value = "";
  if (!modal.value?.open) modal.value?.showModal();
}
const tracking = ref<number[]>([]);
async function poll(batch: number) {
  const data = await api<{ items: Run[] }>("runs?batch=" + batch);
  const r = data.items?.[0];
  if (!r) {
    tracking.value = tracking.value.filter((id) => id !== batch);
    throw Error("无法查看批次 #" + batch + "，请检查采集记录权限。");
  }
  if (selected.value?.batch === batch) {
    selected.value = r;
    pollError.value = "";
  }
  if (!waiting(r)) {
    tracking.value = tracking.value.filter((id) => id !== batch);
    if (r.status !== "complete" && !modal.value?.open) show(r);
  }
}
let busy = false;
async function tick() {
  if (busy || pending.value || document.hidden) return;
  busy = true;
  try {
    if (today !== dayKey(0)) {
      const wasYesterday =
        day.value ===
        new Date(Date.parse(today) - 86400000).toISOString().slice(0, 10);
      today = dayKey(0);
      if (wasYesterday) await loadDay(dayKey(-1));
    }
    const ids = new Set(tracking.value);
    if (selected.value && waiting(selected.value))
      ids.add(selected.value.batch);
    await Promise.all([refresh(), ...[...ids].map(poll)]);
    if (
      !loading.value &&
      (day.value === dayKey(0) || daily.value.some(waiting))
    ) {
      const before = request;
      const data = await api<{ items: Run[] }>("runs?day=" + day.value);
      if (before === request) daily.value = data.items || [];
    }
  } catch (e) {
    message.value = pollError.value = String(e);
  } finally {
    busy = false;
  }
}
let timer: number | undefined;
async function refresh() {
  const [data, configs] = await Promise.all([
    api<{ items: Run[] }>("runs"),
    api<{ items: Plan[] }>("schedules"),
  ]);
  for (const config of configs.items || []) {
    const id = config.scope;
    const prev = plans.value[id];
    if ((prev?.revision ?? 0) > config.revision) continue;
    if ((drafts.value[id] ?? 0) === (prev?.minutes ?? 0)) {
      plans.value[id] = config;
      drafts.value[id] = config.minutes;
    }
  }
  emit("update", data.items || []);
}
async function configure(id: number, manual = false) {
  if (mock || pending.value) return;
  pending.value = id;
  message.value = "";
  try {
    const root = "scopes/" + id;
    if (manual) {
      const job = await api<{ batch: number }>(root + "/sync", "POST");
      message.value = "已提交采集 #" + job.batch + "，处理进度见下方记录。";
      tracking.value.push(job.batch);
      show({
        batch: job.batch,
        scope: id,
        status: "queued",
        actor: "",
        started: new Date().toISOString(),
        error: "",
        trigger: "manual",
        counts: {},
      });
      await Promise.all([poll(job.batch), refresh()]);
    } else {
      const plan = await api<Plan>(root + "/schedule", "PUT", {
        minutes: drafts.value[id],
        revision: plans.value[id]?.revision || 0,
      });
      plans.value[id] = plan;
      message.value = plan.minutes
        ? "定时计划已保存"
        : "已关闭定时采集，已提交的任务继续执行。";
    }
  } catch (e) {
    message.value = pollError.value = String(e);
  } finally {
    pending.value = 0;
  }
}
onMounted(async () => {
  if (mock) return;
  try {
    void loadDay(day.value);
    const data = await api<{ items: Plan[] }>("schedules");
    for (const plan of data.items || []) {
      plans.value[plan.scope] = plan;
      drafts.value[plan.scope] = plan.minutes;
    }
    ready.value = true;
  } catch (e) {
    message.value = pollError.value = String(e);
  }
});
if (!mock) timer = window.setInterval(tick, 5000);
onUnmounted(() => window.clearInterval(timer));
</script>
<template>
  <div class="pad sync">
    <h2>采集范围与计划</h2>
    <p>
      {{
        mock
          ? "离线样本仅供查看。连接服务后可提交采集和保存计划。"
          : "自动采集全部已接入产品。选择每天 00:00 并保存计划即可开启凌晨同步。页面每 5 秒刷新，时间均为北京时间。"
      }}
    </p>
    <div v-for="s in scopes" :key="s.id" class="entry">
      <div>
        <strong>{{ s.name }} · {{ s.region }}</strong>
        <small
          >{{ s.provider === "baidu" ? "百度智能云" : "火山引擎" }} /
          {{ s.account }} {{ s.demo ? "· 演示回放" : "" }}</small
        >
        <small v-if="last(s.id)"
          >#{{ last(s.id)?.batch }} · {{ statusText(last(s.id)!.status) }} ·
          {{ date(last(s.id)?.finished || last(s.id)?.started) }}</small
        >
        <small v-if="active(s.id) && last(s.id)?.progress"
          >{{ last(s.id)?.progress?.product || last(s.id)?.progress?.stage }}
          {{ last(s.id)?.progress?.api }} ·
          {{ last(s.id)?.progress?.records }} 条接口记录</small
        >
      </div>
      <div>
        <div v-if="can(s.id, 'cloud.sync.schedule')" class="controls">
          <select
            :aria-label="s.name + '采集间隔'"
            :value="drafts[s.id] ?? 0"
            @change="
              drafts[s.id] = Number(($event.target as HTMLSelectElement).value)
            "
            :disabled="!ready || !!pending"
          >
            <option
              v-for="(label, n) in {
                0: '关闭定时',
                5: '每 5 分钟',
                15: '每 15 分钟',
                30: '每 30 分钟',
                60: '每小时',
                360: '每 6 小时',
                720: '每 12 小时',
                1440: '每天 00:00（北京时间）',
                10080: '每周',
              }"
              :value="n"
            >
              {{ label }}
            </option>
            <option
              v-if="
                plans[s.id] &&
                ![0, 5, 15, 30, 60, 360, 720, 1440, 10080].includes(
                  plans[s.id].minutes,
                )
              "
              :value="plans[s.id].minutes"
            >
              每 {{ plans[s.id].minutes }} 分钟
            </option>
          </select>
          <button
            class="btn"
            :disabled="
              !ready ||
              !!pending ||
              (drafts[s.id] ?? 0) === (plans[s.id]?.minutes ?? 0)
            "
            @click="configure(s.id)"
          >
            保存计划
          </button>
        </div>
        <small v-if="ready">{{
          plans[s.id]?.next
            ? "下次采集 " + date(plans[s.id].next) + " · " + plans[s.id].owner
            : "定时采集已关闭"
        }}</small>
      </div>
      <button class="btn" v-if="active(s.id)" @click="show(last(s.id)!)">
        查看进度
      </button>
      <button
        class="primary"
        v-if="can(s.id, 'cloud.sync.run')"
        :disabled="!!mock || !!pending || active(s.id)"
        @click="configure(s.id, true)"
      >
        {{ active(s.id) ? statusText(last(s.id)!.status) : "立即采集" }}
      </button>
    </div>

    <p role="status">{{ message }}</p>
    <template v-if="!mock">
      <div class="controls">
        <h2>定时采集日报</h2>
        <button class="btn" @click="loadDay(dayKey(-1))">昨天</button>
        <button class="btn" @click="loadDay(dayKey(0))">今天</button>
        <input
          type="date"
          aria-label="日报日期"
          :value="day"
          :max="dayKey(0)"
          @change="loadDay(($event.target as HTMLInputElement).value)"
        />
      </div>
      <p>
        按北京时间的任务开始日期统计。凌晨执行的任务计入当天，手动采集单独列在下方记录。
      </p>
      <p v-if="loading">正在查询…</p>
      <p v-else-if="dayError" role="alert">{{ dayError }}</p>
      <template v-else>
        <section v-for="s in scopes" :key="s.id" class="daily">
          <strong>{{ s.name }} · {{ s.account }} / {{ s.region }}</strong>
          <p v-if="!daily.some((r) => r.scope === s.id)">
            当日无定时执行记录 ·
            {{
              plans[s.id]?.next
                ? "当前已启用，请核对计划和 Worker"
                : "当前未启用定时"
            }}
          </p>
          <div
            class="entry"
            v-for="r of daily.filter((r) => r.scope === s.id)"
            :key="r.batch"
          >
            <div>
              <b :class="{ warn: !waiting(r) && r.status !== 'complete' }">{{
                statusText(r.status)
              }}</b>
              · #{{ r.batch }} · {{ date(r.started)
              }}<small>{{ summary(r) }}</small>
            </div>
            <button class="btn" @click="show(r)">查看结果</button>
          </div>
        </section>
      </template>
      <dialog
        ref="modal"
        aria-labelledby="result-title"
        @close="selected = undefined"
      >
        <template v-if="selected">
          <header class="entry">
            <h2 id="result-title">
              采集结果 #{{ selected.batch }} · {{ statusText(selected.status) }}
            </h2>
            <button autofocus class="btn" @click="modal?.close()">关闭</button>
          </header>
          <p>
            {{ scope?.name }} · {{ scope?.account }} / {{ scope?.region }} ·
            {{ date(selected.started) }}
          </p>
          <p v-if="pollError" role="alert">{{ pollError }}</p>
          <ProductResults :run="selected" />
          <p>
            条数包含子资源。成功 0
            条表示本次清单为空，账号级产品请查看归属地域的执行记录。
          </p>
        </template>
      </dialog>
    </template>
  </div>
</template>
<style scoped>
.sync p,
.entry small {
  color: var(--muted);
  font-size: 13px;
}
.entry,
.controls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.entry {
  border-top: 1px solid var(--line);
  padding: 18px 0;
  justify-content: space-between;
}
.entry > div:first-child {
  min-width: 245px;
}
.entry small {
  display: block;
  margin-top: 5px;
}
.sync [role="status"] {
  color: #2358b4;
}

.daily {
  margin-top: 18px;
}
.daily .entry > div {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.warn,
.sync [role="alert"] {
  color: #d45642;
}
dialog {
  width: min(760px, 94vw);
  max-height: 85vh;
  box-sizing: border-box;
  background: var(--panel, Canvas);
  color: inherit;
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 0 20px 16px;
  margin: auto;
}
dialog::backdrop {
  background: #0f172a80;
}
header.entry {
  position: sticky;
  top: 0;
  background: inherit;
  border-top: none;
  border-bottom: 1px solid var(--line);
}
</style>
