<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { type Run } from "./api";
const props = defineProps<{ run: Run }>();
const live = computed(() => ["queued", "running"].includes(props.run.status));
const progress = computed(() => props.run.progress);
const now = ref(Date.now());
watch(
  live,
  (active, _, cleanup) => {
    if (!active) return;
    now.value = Date.now();
    const timer = window.setInterval(() => {
      now.value = Date.now();
    }, 1000);
    cleanup(() => window.clearInterval(timer));
  },
  { immediate: true },
);
const published = computed(() =>
  ["complete", "partial"].includes(props.run.status),
);
const verified = computed(
  () =>
    progress.value?.verified_by ||
    Object.values(props.run.results || {}).find(
      (v) => v.status === "ok" && v.count > 0,
    )?.label,
);
const clock = (value: string) =>
  new Date(value).toLocaleTimeString("zh-CN", {
    timeZone: "Asia/Shanghai",
    hour12: false,
  });
const seconds = (value: string) =>
  Math.max(
    0,
    Math.floor(
      ((props.run.finished ? Date.parse(props.run.finished) : now.value) -
        Date.parse(value)) /
        1000,
    ),
  );
function elapsed(value: string) {
  const n = seconds(value);
  return n < 60 ? n + " 秒" : Math.floor(n / 60) + " 分 " + (n % 60) + " 秒";
}
const warning = computed(() => {
  const r = props.run;
  if (!live.value) return "";
  if (r.status === "queued")
    return seconds(r.started) >= 60
      ? "排队超过 1 分钟，Worker 可能正在处理其他账号。请检查 Worker 是否运行及凭据是否已托管。"
      : "";
  if (!r.heartbeat || !r.progress)
    return seconds(r.started) >= 60
      ? "此批次没有进度上报，请检查 Worker 是否使用新版镜像、是否重启或数据库连接中断。"
      : "";
  if (r.progress.stage === "计算关系并写入数据库")
    return seconds(r.progress.updated) >= 120
      ? "发布用时较长。写入事务期间暂停心跳，请检查数据库锁等待及 Worker 日志。"
      : "";
  if (seconds(r.heartbeat) > 60)
    return "超过 1 分钟没有收到 Worker 心跳，请检查容器和数据库连接。";
  if (seconds(r.progress.updated) >= 120)
    return "Worker 仍在上报心跳，但超过 2 分钟没有新进展，请检查当前接口的超时或限流情况。";
  return "";
});
const recent = computed(() =>
  (progress.value?.recent || [])
    .slice()
    .reverse()
    .map((e) => ({
      ...e,
      item: e.key ? props.run.results?.[e.key] : undefined,
    })),
);
function resultText(key: string | undefined, count: number) {
  return key === "bcc_interfaces"
    ? "已核对 " + count + " 台服务器"
    : count + " 条";
}
function reasonText(value?: string) {
  return verified.value && value === "认证或授权失败"
    ? "此接口拒绝访问，请核对权限或签名"
    : value;
}
const groups = computed(() => {
  const rows = Object.entries(props.run.results || {});
  return [
    { key: "failed", label: "未更新的产品及原因" },
    {
      key: "ok",
      label: live.value
        ? "已读取，等待发布"
        : !published.value
          ? "读取成功但未发布"
          : "成功",
    },
    { key: "home", label: "账号级 · 由归属地域采集" },
  ]
    .map((g) => ({ ...g, items: rows.filter(([, r]) => r.status === g.key) }))
    .filter((g) => g.items.length);
});
</script>
<template>
  <div class="results">
    <div class="outcome">
      <span :class="{ verified: !!verified }"
        >{{ verified ? "凭据已验证" : live ? "等待云端验证" : "凭据未确认"
        }}<small v-if="verified"> · {{ verified }}</small></span
      >
      <span v-if="!live">{{ published ? "资产已发布" : "资产未发布" }}</span>
      <span v-if="run.status === 'partial'">未更新的产品保留原数据</span>
    </div>
    <p v-if="run.error && run.status !== 'partial'" role="alert">
      {{ run.error }}
    </p>
    <div v-if="live || progress" class="progress">
      <div class="summary">
        <b>{{
          run.status === "queued"
            ? "排队中，等待 Worker 领取"
            : run.status === "expired"
              ? "中断前 · " + progress?.stage
              : progress?.stage || "Worker 已领取，尚未上报进度"
        }}</b>
        <span
          >{{ run.status === "queued" ? "已等待" : "耗时" }}
          {{ elapsed(run.started) }}</span
        >
      </div>
      <template v-if="progress">
        <p v-if="progress.product">
          {{ progress.product }} · {{ progress.api }} · 第
          {{ progress.page }} 页
          <strong v-if="live && progress.awaiting" class="pending"
            >等待接口返回 · {{ elapsed(progress.updated) }}</strong
          >
        </p>
        <p>
          请求 {{ progress.requests }} 次 · 已读取 {{ progress.pages }} 页 ·
          {{ progress.records }} 条接口记录
        </p>
        <small
          >最后进展 {{ clock(progress.updated)
          }}<template v-if="live"
            >（{{ elapsed(progress.updated) }}前）<template
              v-if="run.heartbeat"
            >
              · Worker 心跳 {{ clock(run.heartbeat) }}</template
            ></template
          >
          · 北京时间</small
        >
      </template>
      <p v-if="warning" role="alert">{{ warning }}</p>
      <details v-if="live || recent.length" :open="live" class="activity">
        <summary>{{ live ? "实时日志" : "执行日志" }} · 最新在前</summary>
        <div class="log" role="log" aria-label="采集执行日志">
          <div v-if="!recent.length" class="event">
            <time>{{ clock(run.started) }}</time>
            <span>{{
              run.status === "queued"
                ? "已提交，等待 Worker 领取"
                : "任务已启动，等待 Worker 上报首条日志"
            }}</span>
          </div>
          <div v-for="(e, i) in recent" class="event" :key="e.at + '-' + i">
            <time>{{ clock(e.at) }}</time>
            <span v-if="e.message">{{ e.message }}</span>
            <span v-else :class="{ failed: e.item?.status === 'failed' }">
              {{ e.item?.label || e.key }} ·
              {{
                e.item?.status === "ok"
                  ? e.key === "bcc_interfaces"
                    ? resultText(e.key, e.item.count)
                    : "已读取 " + e.item.count + " 条"
                  : reasonText(e.item?.reason) || "未完成"
              }}
            </span>
          </div>
        </div>
      </details>
    </div>
    <p
      v-if="!groups.length && !live && (!run.error || run.status === 'partial')"
    >
      本批次没有产品明细，不能确认采集范围。
    </p>
    <section v-for="g of groups" :key="g.key" :class="g.key">
      <b>{{ g.label }} · {{ g.items.length }}</b>
      <div class="products">
        <div v-for="[key, item] of g.items" :key="key">
          <span>{{ item.label }}</span>
          <strong v-if="item.status === 'ok'">{{
            resultText(key, item.count)
          }}</strong>
          <small v-if="item.reason"
            >{{ item.api }} {{ reasonText(item.reason) }}</small
          >
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
.outcome {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px 16px;
  font-size: 13px;
  margin-bottom: 10px;
  color: var(--muted);
}
.verified {
  color: #117754;
  font-weight: 600;
}
.verified small {
  font-size: inherit;
  font-weight: 400;
}
.pending {
  display: block;
  margin-top: 6px;
  color: #2358b4;
}
.log {
  max-height: 218px;
  overflow: auto;
  overflow-anchor: none;
  overscroll-behavior: contain;
}
.log .event {
  flex-wrap: nowrap;
  align-items: baseline;
  line-height: 1.55;
}
.event time {
  flex-shrink: 0;
}
.event span {
  min-width: 0;
  overflow-wrap: anywhere;
}

.progress {
  background: #f4f8ff;
  padding: 14px;
  border-radius: 8px;
  margin-bottom: 12px;
}
.progress p {
  margin: 8px 0;
}
.progress details {
  margin-top: 12px;
}
.progress summary {
  cursor: pointer;
  padding: 6px 0;
}
.summary,
.event {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 14px;
  align-items: baseline;
}
.summary {
  justify-content: space-between;
}
.event {
  padding: 6px 0;
  font-size: 13px;
  border-top: 1px solid var(--line);
}
time,
.progress small {
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}
.results {
  font-size: 14px;
  padding: 8px 0;
}
.results section {
  margin: 12px 0;
}
.products {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 215px), 1fr));
  gap: 6px;
  margin-top: 8px;
}
.products > div {
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 9px;
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  justify-content: space-between;
}
small {
  width: 100%;
  overflow-wrap: anywhere;
}
.ok strong,
.ok b {
  color: #168367;
}
.failed,
[role="alert"] {
  color: #d45642;
}
.home {
  color: var(--muted);
}
</style>
