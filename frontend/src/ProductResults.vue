<script setup lang="ts">
import { computed } from "vue";
import { type Run, statusText } from "./api";
const props = defineProps<{ run: Run }>();
const groups = computed(() => {
  const rows = Object.entries(props.run.results || {});
  return [
    { key: "failed", label: "失败或依赖未完成" },
    {
      key: "ok",
      label: props.run.status === "failed" ? "读取成功但未发布" : "成功",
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
    <p v-if="!groups.length">
      {{
        ["running", "queued"].includes(run.status)
          ? statusText(run.status) + "，等待 Worker 返回结果…"
          : "本批次没有产品明细，不能确认采集范围。"
      }}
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
