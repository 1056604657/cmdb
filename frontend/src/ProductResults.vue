<script setup lang="ts">
import { computed } from "vue";
import { type Run } from "./api";
const props = defineProps<{ run: Run }>();
const live = computed(() => ["queued", "running"].includes(props.run.status));
const progress = computed(() => props.run.progress);
const clock = (value: string) =>
  new Date(value).toLocaleTimeString("zh-CN", {
    timeZone: "Asia/Shanghai",
    hour12: false,
  });
const seconds = (value: string) =>
  Math.max(
    0,
    Math.floor(
      ((props.run.finished ? Date.parse(props.run.finished) : Date.now()) -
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
    .map((e) => ({ ...e, item: props.run.results?.[e.key] })),
);
const groups = computed(() => {
  const rows = Object.entries(props.run.results || {});
  return [
    { key: "failed", label: "失败或依赖未完成" },
    {
      key: "ok",
      label: live.value
        ? "已读取，等待发布"
        : ["failed", "expired"].includes(props.run.status)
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
    <p v-if="run.error" role="alert">{{ run.error }}</p>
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
      <details v-if="recent.length" :open="live">
        <summary>最近产品日志（最新 {{ recent.length }} 条）</summary>
        <div class="event" v-for="e in recent" :key="e.key">
          <time>{{ clock(e.at) }}</time>
          <span>{{ e.item?.label || e.key }}</span>
          <span :class="{ failed: e.item?.status === 'failed' }">{{
            e.item?.status === "ok"
              ? "已读取 " + e.item.count + " 条"
              : e.item?.reason || "未完成"
          }}</span>
        </div>
      </details>
    </div>
    <p v-if="!groups.length && !live && !run.error">
      本批次没有产品明细，不能确认采集范围。
    </p>
    <section v-for="g of groups" :key="g.key" :class="g.key">
      <b>{{ g.label }} · {{ g.items.length }}</b>
      <div class="products">
        <div v-for="[key, item] of g.items" :key="key">
          <span>{{ item.label }}</span>
          <strong v-if="item.status === 'ok'">{{ item.count }} 条</strong>
          <small v-if="item.reason">{{ item.api }} {{ item.reason }}</small>
        </div>
      </div>
    </section>
  </div>
</template>
<style scoped>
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
