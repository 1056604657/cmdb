<script setup lang="ts">
import { computed } from "vue";
import Branch from "./Branch.vue";
import { tags, type Asset, type Edge, type Route } from "./api";
const p = defineProps<{ asset: Asset; edges: Edge[] }>();
const emit = defineEmits<{ jump: [string]; detail: [string] }>();
const selected = defineModel<string>({ default: "" });
const themes: Record<string, string> = {
  负载转发: "#1966c2",
  后端健康: "#147864",
  路由配置: "#3761ad",
  子网策略: "#966019",
  主机配置: "#5b54a7",
  监听规则: "#a05d17",
  网络归属: "#147b80",
  容器归属: "#7854b4",
  安全策略: "#aa5720",
  存储依赖: "#3f6eb1",
  地址转换: "#007476",
  "DNAT 候选": "#b15c0b",
  "SNAT 候选": "#98620b",
};
const groups = computed(() => {
  const routes: Route[] = p.asset.paths || [];
  const all = Object.entries(themes).map(([title, tone]) => ({
    title,
    tone,
    rows: routes.filter((x) => x.title === title).map((x) => x.steps),
  }));
  const center = { id: p.asset.id, name: p.asset.name, kind: p.asset.kind };
  all.push({
    title: "直接关系",
    tone: "#465e82",
    rows: p.edges.map((e) =>
      e.out
        ? [center, { ...e, via: e.relation }]
        : [e, { ...center, via: e.relation }],
    ),
  });
  return all.filter((g) => g.rows.length);
});
const instruction: Record<string, string> = {
  负载转发: "按配置从入口读到后端，权重为 0 的成员也保留展示。",
  安全策略: "按资源实际绑定关系展示，入站和出站以受保护的主机为准。",
  直接关系: "箭头从引用方指向被引用方。",
  地址转换: "按网关查看源地址和目标地址转换规则。",
  "SNAT 候选":
    "网卡私网地址落入同 VPC 的 SNAT 源网段。需进一步核对实际路由及放行规则。",
  "DNAT 候选": "同一 VPC 内目标地址唯一匹配网卡，实际绑定和可达性待核实。",
  监听规则: "未关联服务器组的监听动作，包含重定向。",
};
function jump(id: string) {
  if (id === p.asset.id) emit("detail", id);
  else emit("jump", id);
}
</script>
<template>
  <div class="map">
    <div class="maphead">
      <b>资源关系图</b><span v-for="t in tags(asset)" class="tag">{{ t }}</span>
      <small>蓝底为当前资源 · 点击节点追踪 · 配置关系不代表实际可达</small>
    </div>
    <div class="switches">
      <button
        v-for="name in ['', ...groups.map((g) => g.title)]"
        :class="{ on: selected === name }"
        @click="selected = name"
      >
        {{ name || "全部" }}
      </button>
    </div>
    <p v-if="!groups.length">本批次没有已确认的资源关系</p>
    <p v-if="asset.paths?.length === 60">
      已达到 60 条路径展示上限，可从直接关系继续追踪。
    </p>
    <section
      v-for="g in groups.filter((g) => !selected || selected === g.title)"
      :key="g.title"
      :style="{ '--tone': g.tone }"
    >
      <header>
        <b>{{ g.title }}</b><span>{{ g.rows.length }} 条</span
        ><small>{{
          instruction[g.title] || "按箭头上的动作从起点依次阅读。"
        }}</small>
      </header>
      <div
        class="canvas"
        :style="{
          '--w':
            'clamp(80px, calc((100cqw - 40px - ' +
            (Math.max(...g.rows.map((r) => r.length)) - 1) * 60 +
            'px) / ' +
            Math.max(...g.rows.map((r) => r.length)) +
            '), 170px)',
        }"
      >
        <Branch :routes="g.rows" :focus="asset.id" @jump="jump" />
      </div>
    </section>
  </div>
</template>
<style scoped>
.map {
  padding: 20px;
  container-type: inline-size;
}
.maphead,
.switches,
header {
  display: flex;
  gap: 10px;
  align-items: center;
  flex-wrap: wrap;
}
.maphead b {
  font-size: 17px;
  margin-right: 5px;
}
.maphead small {
  margin-left: auto;
}
.tag,
header span {
  padding: 2px 7px;
  background: #eaf6f6;
  color: #157073;
  border-radius: 4px;
  font-size: 12px;
  overflow-wrap: anywhere;
}
.switches {
  margin: 15px 0;
  gap: 5px;
}
.switches button {
  padding: 6px 12px;
  border: 1px solid var(--line);
  border-radius: 6px;
  font-size: 13px;
}
.switches button.on,
.switches button:hover {
  background: #e9f1ff;
  color: #195ac5;
  border-color: #acccff;
}
section {
  margin-top: 15px;
  border: 1px solid var(--line);
  border-radius: 10px;
  overflow: hidden;
}
.map header {
  position: static;
  height: auto;
  padding: 11px 16px;
  border-bottom: 1px solid var(--line);
  justify-content: flex-start;
  margin: 0;
}
header b {
  color: var(--tone);
  padding-left: 9px;
  border-left: 3px solid;
}
header span {
  background: #f1f5fa;
  color: #456;
}
.canvas {
  background:
    radial-gradient(#dce5f2 0.8px, transparent 0.9px) 0 0/15px 15px,
    #f8fbff;
  padding: 16px;
  overflow: auto;
}
@container (max-width:960px) {
  .maphead small {
    margin: 0;
  }
  .canvas {
    padding: 10px;
  }
}
</style>
