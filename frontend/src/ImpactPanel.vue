<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { readImpact, remaining, type Asset, type Impact } from "./api";
import { kinds } from "./labels";
import ServiceImpact from "./ServiceImpact.vue";

const props = defineProps<{ focus: Asset; initial?: Impact }>();
const emit = defineEmits<{ jump: [string] }>();
const impact = ref<Impact>();
const error = ref("");
// The search drawer supplies its own result so it can restore scroll after loading.
watch(
  () => props.focus,
  async (asset, _, cleanup) => {
    error.value = "";
    impact.value = props.initial;
    if (props.initial) return;
    const controller = new AbortController();
    cleanup(() => controller.abort());
    try {
      const result = await readImpact(asset, controller.signal);
      if (!controller.signal.aborted) impact.value = result;
    } catch (e) {
      if (!controller.signal.aborted) error.value = String(e);
    }
  },
  { immediate: true },
);
const direct = computed(
  () => impact.value?.items.filter((i) => i.depth === 1) || [],
);
const indirect = computed(
  () => impact.value?.items.filter((i) => i.depth > 1) || [],
);
const candidates = computed(
  () => props.focus.paths?.filter((p) => p.title.endsWith("候选")) || [],
);
const candidateCount = computed(() =>
  props.focus.path_counts
    ? Object.entries(props.focus.path_counts).reduce(
        (n, [title, total]) => n + (title.endsWith("候选") ? total : 0),
        0,
      )
    : candidates.value.length,
);
const contexts = computed(
  () => props.focus.paths?.filter((p) => !p.title.endsWith("候选")) || [],
);
</script>
<template>
  <div class="impact-panel">
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <p v-else-if="!impact" role="status">正在加载影响分析…</p>
    <template v-else>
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
        @jump="emit('jump', $event)"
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
          <small>{{ kinds[row.steps[0].kind] }} · {{ row.depth }} 跳</small>
          <template v-for="step in row.steps"
            ><span v-if="step.via"> {{ step.via }} → </span
            ><button
              :disabled="step.id === focus.id"
              @click="emit('jump', step.id)"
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
        仅展示已加载的路径，可在关系拓扑中继续展开。
      </p>
      <div
        class="chain"
        v-for="p in [...contexts, ...candidates]"
        :class="{ candidate: p.title.endsWith('候选') }"
      >
        <small
          >{{ p.title
          }}{{ p.title.endsWith("候选") ? " · 推断关系，待核实" : "" }}</small
        >
        <template v-for="step in p.steps"
          ><span v-if="step.via"> {{ step.via }} → </span
          ><button
            :disabled="step.id === focus.id"
            @click="emit('jump', step.id)"
          >
            {{ step.name }}
          </button></template
        >
      </div>
    </template>
  </div>
</template>
<style scoped>
.impact-panel {
  overflow-wrap: anywhere;
  min-width: 0;
}
p:not(.danger) {
  color: var(--muted);
  font-size: 13px;
}
.chain small {
  display: block;
  color: #62748c;
  margin: 3px 0;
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
h3 {
  margin: 20px 0 9px;
  font-size: 15px;
}
p {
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

@media (max-width: 500px) {
  .metrics div {
    padding: 8px;
    font-size: 12px;
  }
}
</style>
