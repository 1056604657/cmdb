<script setup lang="ts">
import { computed, ref, watch, provide } from "vue";
import TopologyPreview from "./TopologyPreview.vue";
import { highlightKey } from "./highlight";
import { networkTitles } from "./network";
import NetworkMap from "./NetworkMap.vue";
import Diagram from "./Diagram.vue";
import Branch from "./Branch.vue";
import ServiceImpact from "./ServiceImpact.vue";
import {
  api,
  displayTags,
  staleTags,
  type Asset,
  type Business,
  type Edge,
  type Step,
} from "./api";
import { kinds } from "./labels";
const p = defineProps<{
  asset: Asset;
  edges: Edge[];
  more: boolean;
  relationsPending?: boolean;
}>();
const emit = defineEmits<{
  jump: [string];
  detail: [string];
  load: [string];
  expand: [];
}>();
const selected = defineModel<string>({ default: "" });
const views: Record<string, string[]> = {
  网络架构: ["网络归属"],
  边缘服务: ["边缘服务", "回源候选"],
  边界防护: ["边界防护", "网关防护", "网关防护候选"],
  专线互联: ["专线互联"],
  资源归属: ["容器归属", "主机配置", "伸缩成员", "伸缩接入"],
  入口与转发: [
    "公网绑定",
    "负载转发",
    "负载转发候选",
    "监听规则",
    "后端健康",
    "DNAT 候选",
  ],
  路由与出口: ["路由配置", "路由候选", "SNAT 候选", "地址转换"],
  安全策略: ["安全策略", "子网策略"],
  文件与挂载: ["文件挂载"],
  函数与日志: ["函数依赖", "日志归属"],
  数据服务: ["实例与节点", "连接端点", "实例配置"],
  域名解析: ["域名记录", "解析候选"],
  存储依赖: ["存储依赖"],
  业务依赖: [],
  直接关系: ["直接关系"],
};
const instruction: Record<string, string> = {
  网关防护: "按已配置路由查找网关防护关系，防火墙并非下一跳。",
  网关防护候选:
    "主机与网关仅为候选关联，防护对象来自云端配置。不能据此确认实际流量。",
  伸缩成员: "组内成员与云主机按实例 ID 关联。",
  伸缩接入: "伸缩组关联的负载均衡，实际转发目标还需查看监听规则。",
  回源候选: "仅按同批次唯一源站地址匹配，未确认当前流量。",
  解析候选:
    "仅匹配当前范围的唯一地址或端点域名。仍需核实启用状态、线路及 DNS 生效情况。",
  连接端点: "端点来自实例详情，应用是否使用此地址需单独核实。",
  负载转发候选:
    "负载均衡 IP 组的地址唯一匹配同一私有网络中的主机或网卡，尚未确认后端身份。",
  负载转发: "按监听、规则和端口追踪。权重为 0 的成员仍会列出。",
  监听规则: "未展开到后端的动作和条件。重定向不视为转发。",
  后端健康: "仅代表采集到的健康记录，不推断业务流量。",
  路由配置: "核对源网段、目的网段和下一跳。还需核实路由优先级。",
  路由候选: "网卡命中同一 VPC 路由表的源地址范围，未确认子网绑定。",
  "SNAT 候选": "同一 VPC 内源网段包含网卡地址。源转换规则不证明实际出口。",
  "DNAT 候选": "网关目标 IP 唯一匹配当前 VPC 内的网卡，实际可达性待核实。",
  安全策略: "区分负载均衡绑定和网卡绑定。缺少策略动作时不能推断放行。",
  子网策略: "子网级 ACL 还需结合网卡安全组核对。",
  直接关系: "箭头从引用方指向被引用方，包含已解析的配置关系。",
  公网绑定: "按云端返回的资源 ID 显示绑定。还需核对监听、路由与访问控制。",
};
const routes = computed(() => {
  const byTitle = new Map<string, Step[][]>();
  for (const path of p.asset.paths || []) {
    if (!byTitle.has(path.title)) byTitle.set(path.title, []);
    byTitle.get(path.title)!.push(path.steps);
  }
  const center = { id: p.asset.id, name: p.asset.name, kind: p.asset.kind };
  if (p.edges.length)
    byTitle.set(
      "直接关系",
      p.edges.map((e) =>
        e.out
          ? [center, { ...e, via: e.relation, note: e.basis }]
          : [e, { ...center, via: e.relation, note: e.basis }],
      ),
    );
  return byTitle;
});
const available = computed(() =>
  Object.keys(views).filter(
    (k) =>
      (k === "网络架构" &&
        p.asset.kind === "compute.instance" &&
        !p.asset.missing &&
        !p.asset.paused) ||
      views[k].some((t) => routes.value.has(t)) ||
      (k === "业务依赖" && routes.value.size > 0),
  ),
);
const active = computed(() => {
  if (available.value.includes(selected.value)) return selected.value;
  const kind = p.asset.kind;
  if (
    available.value.includes("网络架构") &&
    ["compute.instance", "net.eni", "net.vpc", "net.subnet"].includes(kind)
  )
    return "网络架构";
  const productView: Record<string, string> = {
    "compute.function": "函数与日志",
    "log.project": "函数与日志",
    "log.topic": "函数与日志",
    "storage.mount": "文件与挂载",
    "storage.fs": "文件与挂载",
    "mq.rabbit": "数据服务",
  };
  if (available.value.includes(productView[kind])) return productView[kind];
  const preferred = kind.startsWith("data.")
    ? "数据服务"
    : kind.startsWith("dns.")
      ? "域名解析"
      : kind.startsWith("lb.")
        ? "入口与转发"
        : kind.startsWith("policy.")
          ? "安全策略"
          : kind.startsWith("net.") &&
              ["nat", "snat", "route", "route_table"].includes(kind.slice(4))
            ? "路由与出口"
            : kind.startsWith("storage.")
              ? "存储依赖"
              : "资源归属";
  return available.value.includes(preferred)
    ? preferred
    : available.value.find((v) => v !== "业务依赖") || "";
});
const displayed = computed(() =>
  (views[active.value] || [])
    .filter((title) => title !== "网络归属")
    .map((title) => {
      const rows = routes.value.get(title) || [];
      const total = p.asset.path_counts?.[title] || rows.length;
      const inferred = title.endsWith("候选");
      return {
        rows,
        total,
        title,
        inferred,
        tone: inferred
          ? "#a3630b"
          : active.value === "安全策略"
            ? "#7955ad"
            : active.value === "路由与出口"
              ? "#11766f"
              : "#215eb0",
        depth: rows.reduce((d, r) => Math.max(d, r.length), 1),
      };
    })
    .filter((g) => g.rows.length),
);
const closed = ref(new Set<string>());
const business = ref<Business>(),
  error = ref("");
watch(
  active,
  async (v) => {
    if (v !== "业务依赖" || business.value) return;
    error.value = "";
    try {
      const res = await api<Business>("resources/" + p.asset.id + "/impact");
      if (res.batch !== p.asset.batch) throw Error("批次变化，请刷新资源");
      business.value = res;
    } catch (e) {
      error.value = String(e);
    }
  },
  { immediate: true },
);
const selection = ref("");
const showing = ref(false);
const linked = computed(() => {
  const ids = new Set<string>();
  const titles =
    active.value === "网络架构" ? networkTitles : views[active.value] || [];
  for (const title of titles)
    for (const row of routes.value.get(title) || []) {
      if (row.some((s) => s.id === selection.value))
        for (const s of row) ids.add(s.id);
    }
  return ids;
});
provide(highlightKey, (id) =>
  !selection.value
    ? undefined
    : selection.value === id
      ? "selected"
      : linked.value.has(id)
        ? "linked"
        : "muted",
);
function jump(id: string) {
  selection.value = id;
  showing.value = true;
}
function clear() {
  showing.value = false;
  selection.value = "";
}
watch(active, clear);
function navigate(id: string, center: boolean) {
  clear();
  if (center) emit("jump", id);
  else emit("detail", id);
}
</script>
<template>
  <div class="map">
    <TopologyPreview
      v-if="showing"
      :key="selection"
      :id="selection"
      :root="asset"
      @close="clear"
      @pin="showing = false"
      @detail="navigate($event, false)"
      @center="navigate($event, true)"
    />
    <button v-else-if="selection" class="unpin" @click="clear">
      清除高亮 ×
    </button>
    <div class="maphead">
      <b>{{ kinds[asset.kind] }} · {{ asset.name }}</b
      ><span
        class="tag"
        v-for="t in staleTags(asset) ? [] : displayTags(asset)"
        >{{ t }}</span
      ><small>批次 #{{ asset.batch }} · 配置关系不代表实际可达</small>
    </div>
    <div class="switches">
      <button
        v-for="name in available"
        :class="{ on: active === name }"
        :aria-pressed="active === name"
        @click="selected = name"
      >
        {{ name }}
      </button>
    </div>
    <div
      v-if="available.length && active !== '业务依赖' && active !== '网络架构'"
      class="legend"
    >
      <span>▣ 当前资源</span><span>━━ 已确认配置</span><span>┄┄ 推导候选</span
      ><span>△ 异常或待核实</span>
    </div>
    <p v-if="!available.length && !relationsPending">
      {{
        asset.missing
          ? "资产待复核，暂不展示关系"
          : "本批次没有已确认的资源关系"
      }}
    </p>
    <p v-if="asset.unresolved?.length" class="alert">
      {{ asset.unresolved.length }}
      项仅有标识或存在冲突，详见图下方。没有单独的记录不代表资源不存在。
    </p>
    <Diagram v-if="active === '网络架构'" title="网络架构" fluid
      ><NetworkMap
        :asset="asset"
        :pending="relationsPending"
        @jump="jump"
        @load="emit('load', $event)"
    /></Diagram>
    <template v-if="active === '业务依赖'">
      <ServiceImpact
        v-if="business"
        :root="asset.id"
        :data="business"
        @jump="jump"
      />
      <p v-else>{{ error || "正在读取业务归属…" }}</p>
    </template>
    <section
      v-for="g in displayed"
      :key="g.title"
      :class="{ possible: g.inferred }"
      :style="{ '--tone': g.tone }"
    >
      <button
        class="caption"
        :aria-expanded="!closed.has(g.title)"
        @click="
          closed.has(g.title) ? closed.delete(g.title) : closed.add(g.title)
        "
      >
        <b>{{ closed.has(g.title) ? "▸" : "▾" }} {{ g.title }}</b>
        <span
          >{{ g.rows.length }}{{ g.total > g.rows.length ? " / " + g.total : ""
          }}{{ g.title === "直接关系" && more ? "＋" : "" }} 条</span
        >
        <small>{{
          instruction[g.title] || "点击资源预览配置和关联路径。"
        }}</small>
      </button>
      <template v-if="!closed.has(g.title)">
        <div
          class="canvas"
          :style="{
            '--w':
              'clamp(95px, calc((100cqw - 44px - ' +
              (g.depth - 1) * 68 +
              'px) / ' +
              g.depth +
              '), 174px)',
          }"
        >
          <Diagram :title="g.title" :tone="g.tone"
            ><Branch :routes="g.rows" :focus="asset.id" @jump="jump"
          /></Diagram>
        </div>
        <button
          v-if="g.rows.length < g.total"
          class="link next"
          @click="emit('load', g.title)"
        >
          继续加载{{ g.title }} · 还有 {{ g.total - g.rows.length }} 条
        </button>
        <button
          v-if="g.title === '直接关系' && more"
          class="link next"
          @click="emit('expand')"
        >
          加载更多关联
        </button>
      </template>
    </section>
  </div>
</template>
<style scoped>
.map :deep([data-highlight="muted"]) {
  opacity: 0.36;
}
.map :deep(button[data-highlight="selected"]) {
  outline: 3px solid #1457cb;
  outline-offset: 2px;
  box-shadow: 0 0 0 6px #90bbff44;
}
.map :deep(button[data-highlight="linked"]) {
  box-shadow: 0 0 0 2px #388b9477;
}
.map :deep(g[data-highlight="linked"] path) {
  stroke-width: 3;
}
.unpin {
  position: sticky;
  top: 10px;
  float: right;
  z-index: 4;
  background: #174ba6;
  color: white;
  padding: 8px 14px;
  border-radius: 6px;
}

.map {
  padding: 20px;
  container-type: inline-size;
}
.maphead,
.switches,
.caption,
.legend {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.maphead b {
  font-size: 16px;
  overflow-wrap: anywhere;
}
.maphead small {
  margin-left: auto;
}
.tag,
.caption span {
  padding: 3px 7px;
  background: #eaf6f6;
  color: #157073;
  border-radius: 4px;
  font-size: 12px;
  overflow-wrap: anywhere;
}
.switches {
  margin: 16px 0;
  gap: 6px;
}
.switches button {
  padding: 8px 14px;
  border: 1px solid var(--line);
  border-radius: 7px;
  font-size: 13px;
}
.switches button.on,
.switches button:hover {
  background: #e9f1ff;
  color: #195ac5;
  border-color: #acccff;
}
.legend {
  font-size: 12px;
  gap: 15px;
  color: #435676;
}
.legend span:first-child {
  color: #2156bd;
}
.legend span:nth-child(3) {
  color: #995900;
}
.legend span:last-child,
.alert {
  color: #aa4731;
}
section {
  margin-top: 15px;
  border: 1px solid var(--line);
  border-radius: 10px;
  overflow: hidden;
}
.possible {
  border-color: #e8cd9d;
}
.caption {
  height: auto;
  padding: 12px 16px;
  width: 100%;
  text-align: left;
  justify-content: flex-start;
  border-bottom: 1px solid var(--line);
}
.caption b {
  color: var(--tone);
}
.caption span {
  background: #f1f5fa;
  color: #456;
}
.caption small {
  color: var(--muted);
  font-size: 12px;
}
.canvas {
  background:
    radial-gradient(#dce5f2 0.8px, transparent 0.9px) 0 0/15px 15px,
    #f8fbff;
  padding: 16px;
  overflow: auto;
}
.possible .canvas {
  background-color: #fffbf1;
}
.next {
  margin: 12px 16px;
}
@container (max-width:960px) {
  .maphead small {
    margin-left: 0;
  }
  .canvas {
    padding: 10px;
  }
}
</style>
