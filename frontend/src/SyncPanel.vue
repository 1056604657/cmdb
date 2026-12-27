<script setup lang="ts">
import { onMounted, onUnmounted, ref } from "vue";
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
  v ? new Date(v).toLocaleString("zh-CN", { hour12: false }) : "—";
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
      await refresh();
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
    message.value = String(e);
  } finally {
    pending.value = 0;
  }
}
onMounted(async () => {
  if (mock) return;
  try {
    const data = await api<{ items: Plan[] }>("schedules");
    for (const plan of data.items || []) {
      plans.value[plan.scope] = plan;
      drafts.value[plan.scope] = plan.minutes;
    }
    ready.value = true;
  } catch (e) {
    message.value = String(e);
  }
});
if (!mock)
  timer = window.setInterval(() => {
    if (!pending.value && !document.hidden)
      refresh().catch((e) => (message.value = String(e)));
  }, 5000);
onUnmounted(() => window.clearInterval(timer));
</script>
<template>
  <div class="pad sync">
    <h2>采集范围与计划</h2>
    <p>
      {{
        mock
          ? "离线样本仅供查看。连接服务后可提交采集和保存计划。"
          : "按账号和地域更新整个范围。手动采集立即入队，页面每 5 秒刷新记录。时间使用本机时区。"
      }}
    </p>
    <div
      v-for="s in me.scopes.filter((x) => can(x.id, 'coverage.read'))"
      :key="s.id"
      class="entry"
    >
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
                1440: '每天',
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
</style>
