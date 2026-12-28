<script setup lang="ts">
import { computed, ref, inject } from "vue";
import { highlightKey } from "./highlight";
const highlight = inject(highlightKey, null);
import type { Business } from "./api";
const p = defineProps<{ data: Business; root: string }>();
const emit = defineEmits<{ jump: [string] }>();
const filter = ref("");
const groups = computed(() => {
  const groups = new Map<string, Business["hosts"]>();
  for (const h of p.data.hosts) {
    if (
      ![h.name, h.service, h.team, h.owner, h.basis]
        .join(" ")
        .toLowerCase()
        .includes(filter.value.trim().toLowerCase())
    )
      continue;
    const label = h.service || "未登记业务";
    if (!groups.has(label)) groups.set(label, []);
    groups.get(label)!.push(h);
  }
  return [...groups];
});
</script>
<template>
  <div class="services">
    <div class="spread">
      <b
        >业务与主机 · {{ data.hosts.length
        }}{{ data.hosts_truncated ? "＋" : "" }}</b
      >
      <input
        v-if="data.hosts.length > 4"
        v-model="filter"
        type="search"
        placeholder="业务、主机、团队或负责人"
      />
    </div>
    <p>
      按已采集的配置路径汇总主机，优先使用人工归属。橙色为含候选的路径。切换流量前还需核实健康状态、权重和备用实例。
    </p>
    <p v-if="data.hosts_truncated">仅显示前 200 台主机。</p>
    <p v-if="!groups.length">
      {{ filter ? "无匹配结果" : "未找到关联主机，不能据此认定没有业务影响。" }}
    </p>
    <details
      v-for="[service, hosts] in groups"
      :key="service"
      :open="groups.length <= 6"
    >
      <summary>{{ service }} · {{ hosts.length }} 台</summary>
      <div class="host" v-for="h in hosts">
        <button
          class="link"
          :data-highlight="highlight?.(h.id)"
          :disabled="root === h.id && !highlight"
          @click="emit('jump', h.id)"
        >
          {{ h.name }}
        </button>
        <span :class="{ warn: h.basis.includes('候选') }">{{ h.basis }}</span>
        <small
          >{{ h.team || "团队未登记" }} · {{ h.owner || "负责人未登记" }}</small
        >
      </div>
    </details>
  </div>
</template>
<style scoped>
.services {
  padding: 16px;
  border: 1px solid var(--line);
  border-radius: 10px;
  margin: 14px 0;
  overflow-wrap: anywhere;
  background: white;
}
.spread {
  flex-wrap: wrap;
}
.services input {
  padding: 0 10px;
  max-width: 100%;
}
p,
small {
  color: var(--muted);
  font-size: 12px;
}
.services summary {
  font-weight: 600;
  color: #315588;
  padding: 9px 0;
}
details {
  border-top: 1px solid var(--line);
}
.host {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin: 4px 0 12px;
  border-left: 2px solid #c8dafc;
  padding-left: 14px;
}
.host span {
  color: #166c65;
  background: #ecf8f6;
  padding: 3px 6px;
  border-radius: 4px;
  font-size: 12px;
}
.host .warn {
  color: #805207;
  background: #fff1d4;
}
.host small {
  margin-left: auto;
}
</style>
