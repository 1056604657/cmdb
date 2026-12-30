<script setup lang="ts">
import { computed, ref } from "vue";
import {
  type Asset,
  type Scope,
  type Edge,
  tags,
  displayTags,
  staleTags,
  remaining,
  loaded,
} from "./api";
import { details, ordered, raw } from "./detail";
import { kinds, labels } from "./labels";
import Icon from "./Icon.vue";
import HostOverview from "./HostOverview.vue";
const p = defineProps<{
  asset: Asset;
  scope?: Scope;
  edges: Edge[];
  relations: boolean;
  relationsPending?: boolean;
  more: boolean;
}>();
const emit = defineEmits<{
  jump: [string];
  load: [string];
  preview: [];
  graph: [];
  tag: [string];
}>();
const data = computed(() => details(p.asset, p.edges, p.relations));
const expanded = ref(new Set<string>());
const groups = computed(() => {
  const d = new Map<string, Edge[]>();
  for (const e of p.edges) {
    const k = (e.out ? "→ " : "← ") + e.relation;
    if (!d.has(k)) d.set(k, []);
    d.get(k)!.push(e);
  }
  return d;
});
const isHost = computed(() => p.asset.kind === "compute.instance");
const visibleTags = computed(() => displayTags(p.asset));
const identity = computed(() => {
  const { asset, scope } = p;
  const info = [
    ["资源 ID", asset.native_id],
    [
      "云厂商",
      scope?.provider === "baidu"
        ? "百度智能云"
        : scope?.provider === "volcengine"
          ? "火山引擎"
          : scope?.provider,
    ],
    ["云产品", asset.product],
    ["云账号", scope?.name || scope?.account],
    ["地域", scope?.region],
    ["可用区", asset.field_meta?.zone?.retained ? "" : raw(asset.fields.zone)],
  ];
  return info.filter(
    ([label, value]) =>
      value &&
      !data.value.metrics.some(
        (m) =>
          m.sub === label || (m.sub === "云资源 ID" && label === "资源 ID"),
      ),
  );
});
const selectedGroup = defineModel<string>("hostGroup", { default: "" });
const hostGroups = computed(() => {
  if (!isHost.value || !p.relations) return [];
  const sections = data.value.sections;
  const categories = [
    { label: "网络与网卡", titles: ["网卡", "NAT 候选路径", "路由与下一跳"] },
    { label: "负载均衡", titles: ["负载均衡与入口", "伸缩组接入"] },
    { label: "安全规则", titles: ["入站规则", "出站规则", "方向未知规则"] },
    { label: "存储", titles: ["云盘与快照", "文件挂载"] },
    { label: "集群与伸缩", titles: ["节点池", "伸缩组与主机"] },
  ];
  const listed = new Set(categories.flatMap((g) => g.titles));
  const other = sections.filter((s) => !listed.has(s.title));
  if (other.length)
    categories.push({ label: "其他配置", titles: other.map((s) => s.title) });
  const available = categories
    .map((g) => ({
      label: g.label,
      sections: g.titles.flatMap((t) => sections.filter((s) => s.title === t)),
    }))
    .filter((g) => g.sections.length);
  available.push({ label: "直接关联", sections: [] });
  return available;
});
const activeGroup = computed(
  () =>
    hostGroups.value.find((g) => g.label === selectedGroup.value) ||
    hostGroups.value[0],
);
const sections = computed(() =>
  isHost.value ? activeGroup.value?.sections || [] : data.value.sections,
);
const fieldSearch = ref("");
const fields = computed(() =>
  ordered(p.asset).filter((k) =>
    [k, labels[k], raw(p.asset.fields[k])]
      .join(" ")
      .toLowerCase()
      .includes(fieldSearch.value.trim().toLowerCase()),
  ),
);
function scroll(i: number) {
  document.getElementById("section-" + i)?.scrollIntoView({ block: "start" });
}
</script>
<template>
  <div class="overview" :class="{ host: isHost }">
    <div v-if="asset.paused" class="note danger">
      此产品本次未更新，显示上次采到的批次 #{{
        asset.batch
      }}。关联须在重新采集后核实。
    </div>
    <div v-else-if="asset.missing" class="note danger">
      待复核 · {{ asset.hold || "本次清单没有返回此资源" }}，以下为批次 #{{
        asset.batch
      }}
      的采集值。
    </div>
    <div
      v-else-if="Object.values(asset.field_meta || {}).some((v) => v.retained)"
      class="note"
    >
      仅有上次有效值的字段 ·
      {{
        Object.keys(asset.field_meta || {})
          .filter((k) => asset.field_meta?.[k].retained)
          .map((k) => labels[k] || k)
          .join("、")
      }}
    </div>
    <HostOverview
      v-if="isHost"
      :asset="asset"
      :scope="scope"
      :focus="data.focus"
      :metrics="data.metrics"
      @jump="emit('jump', $event)"
    />
    <div v-else class="intro">
      <h2>{{ kinds[asset.kind] || asset.product }}概览</h2>
      <dl class="metrics">
        <div v-for="x in data.metrics" :key="x.sub">
          <dt>{{ x.sub }}</dt>
          <dd>{{ x.text }}</dd>
        </div>
      </dl>
      <dl class="identity" aria-label="基本信息">
        <div v-for="[key, value] in identity" :key="key">
          <dt>{{ key }}</dt>
          <dd>{{ value }}</dd>
        </div>
      </dl>
      <div v-for="line in data.focus" class="focusline">
        <small>{{ line.label }}</small>
        <template v-for="(x, i) in line.values"
          ><Icon name="right" v-if="i" />
          <button v-if="x.id" class="link" @click="emit('jump', x.id)">
            {{ x.text }} <small>{{ x.sub }}</small></button
          ><span v-else>{{ x.text }}</span>
        </template>
      </div>
    </div>
    <section :class="isHost ? 'host-tags' : 'pad'" aria-label="资源标签">
      <h2><Icon v-if="isHost" name="tag" />资源标签</h2>
      <div class="tagbox">
        <strong v-if="staleTags(asset) && visibleTags.length"
          >上次有效值</strong
        >
        <button
          v-for="t in visibleTags"
          :key="t"
          :disabled="staleTags(asset)"
          title="在资产台账中筛选此标签"
          @click="emit('tag', t)"
        >
          {{ t }}
        </button>
        <small v-if="!visibleTags.length">{{
          asset.fields.tags ? "暂无标签" : "未获取云标签"
        }}</small>
      </div>
    </section>
    <div class="bar" v-if="!isHost && data.sections.length">
      <button v-for="(s, i) in data.sections" @click="scroll(i)">
        {{ s.title }} <em>{{ s.rows.length }}</em>
      </button>
    </div>
    <slot />
    <div
      v-if="hostGroups.length"
      class="host-groups"
      role="group"
      aria-label="关联配置"
    >
      <button
        v-for="g in hostGroups"
        :key="g.label"
        :aria-pressed="activeGroup.label === g.label"
        @click="selectedGroup = g.label"
      >
        {{ g.label }}
      </button>
    </div>
    <div class="bar" v-if="remaining(asset).length">
      <small>分批展示</small>
      <button v-for="t in remaining(asset)" @click="emit('load', t)">
        加载更多{{ t }} · {{ loaded(asset, t) }} / {{ asset.path_counts?.[t] }}
      </button>
    </div>
    <div v-if="more" class="note">当前展示已加载的关联。可在下方继续加载。</div>
    <div
      class="block"
      :id="'section-' + i"
      v-for="(s, i) in sections"
      :key="s.title"
    >
      <h3>
        {{ s.title }} <small>{{ s.rows.length }}</small>
      </h3>
      <p v-if="s.note">{{ s.note }}</p>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th v-for="c in s.columns">{{ c }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in s.rows.slice(
                0,
                expanded.has(s.title) ? undefined : 5,
              )"
            >
              <td v-for="(x, column) in r" :data-label="s.columns[column]">
                <button
                  v-if="x.id && x.id !== asset.id"
                  class="link"
                  @click="emit('jump', x.id)"
                >
                  {{ x.text }}</button><span v-else>{{ x.text }}</span
                ><small v-if="x.sub">{{ x.sub }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <button
        class="link expand"
        v-if="s.rows.length > 5"
        @click="
          expanded.has(s.title)
            ? expanded.delete(s.title)
            : expanded.add(s.title)
        "
      >
        {{
          expanded.has(s.title)
            ? "收起"
            : "展开已加载的 " + s.rows.length + " 项"
        }}
      </button>
    </div>
    <div
      class="block"
      v-if="relations && (!isHost || activeGroup?.label === '直接关联')"
    >
      <div class="spread">
        <h3>直接关联</h3>
        <div class="row">
          <button v-if="edges.length" class="link" @click="emit('preview')">
            快速浏览关联</button
          ><button class="link" @click="emit('graph')">查看拓扑 →</button>
        </div>
      </div>
      <p v-if="!edges.length && !relationsPending">
        {{ asset.missing ? "待复核，暂不推断关系" : "暂无已确认的直接关联" }}
      </p>
      <div class="links" v-for="[name, list] in groups">
        <small>{{ name }}</small>
        <div>
          <button v-for="x in list" @click="emit('jump', x.id)">
            {{ kinds[x.kind] }} · {{ x.name }}
            <small>{{ x.basis || "历史记录 · 等待重采" }}</small>
          </button>
        </div>
      </div>
    </div>
    <details
      class="block technical"
      v-if="relations && edges.some((e) => e.api)"
    >
      <summary>关系来源 · 批次 #{{ asset.batch }}</summary>
      <p>
        已加载的直接关联按云端配置展示。父级查询表示通过指定父资源查询子资源，字段路径指向返回的子资源标识。实际网络连通性需另行验证。
      </p>
      <dl>
        <div v-for="x in edges.filter((e) => e.api)">
          <dt>{{ x.out ? "→" : "←" }} {{ x.relation }} · {{ x.name }}</dt>
          <dd>{{ x.basis }} · {{ x.api }} · {{ x.field_path }}</dd>
        </div>
      </dl>
    </details>
    <details class="block technical">
      <summary>完整字段与来源 · {{ Object.keys(asset.fields).length }}</summary>
      <input
        type="search"
        v-model="fieldSearch"
        placeholder="筛选名称、原始字段或值"
      />
      <dl>
        <div v-for="k in fields">
          <dt :title="k">{{ labels[k] || k }}</dt>
          <dd>
            {{
              k === "tags"
                ? tags(asset).join("、") || "空标签集"
                : raw(asset.fields[k]) || "—"
            }}
            {{ asset.field_meta?.[k]?.unit }}
            <small v-if="asset.field_meta?.[k]?.retained">上次有效值</small>
            <a
              v-if="asset.sources?.[k]"
              :href="asset.sources[k].url"
              rel="noreferrer"
              target="_blank"
              >{{ asset.sources[k].path }} ↗</a
            >
          </dd>
        </div>
      </dl>
    </details>
  </div>
</template>
<style scoped>
.overview {
  overflow-wrap: anywhere;
}
.intro:not(.host-summary),
.block {
  padding: 20px 22px;
}
.spread,
.row {
  flex-wrap: wrap;
}
.metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(195px, 100%), 1fr));
  gap: 12px;
  margin: 14px 0;
  padding: 15px 16px;
  background: #f4f8ff;
  border-radius: 8px;
}
.intro dt {
  color: var(--muted);
  font-size: 12px;
}
.intro dd {
  margin: 0;
}
.metrics dd {
  font-weight: 600;
  font-size: 16px;
  margin-top: 5px;
}
.identity {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(260px, 100%), 1fr));
  gap: 14px 24px;
  margin: 20px 0 10px;
  padding-bottom: 18px;
  border-bottom: 1px solid var(--line);
}
.identity > div {
  display: grid;
  grid-template-columns: 74px minmax(0, 1fr);
  align-items: baseline;
}
.identity dd {
  font-size: 14px;
}
small,
p {
  color: var(--muted);
  font-size: 12px;
}
.tagbox,
.bar,
.links > div,
.focusline {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
.tagbox button,
.bar button,
.links button {
  border-radius: 6px;
  background: #edf4ff;
  color: #2e579a;
  font-size: 12px;
  padding: 6px 10px;
}
.tagbox button {
  max-width: 100%;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  background: #e8f7f5;
  color: #127368;
}
button:hover:not(:disabled) {
  text-decoration: underline;
}
.focusline {
  padding: 6px 0;
}
.focusline svg {
  width: 14px;
  color: #8b9cb2;
}
.focusline > small,
.links > small {
  width: 102px;
}
.bar,
.block,
.overview :deep(.pad) {
  border-top: 1px solid var(--line);
}
.overview :deep(.pad) {
  padding: 16px 22px;
}
.overview :deep(.fields) {
  margin-top: 8px;
}
.bar {
  padding: 14px 22px;
}
em {
  font-style: normal;
  margin-left: 6px;
  color: #587397;
}
.block {
  scroll-margin-top: 80px;
}
.block h3,
.intro h2 {
  margin: 0;
  font-size: 15px;
}
.block h3 small {
  margin-left: 5px;
  font-weight: 400;
}
.block p {
  margin: 7px 0;
}
.block .scroll,
.expand,
.links {
  margin-top: 12px;
}
.links {
  display: flex;
  gap: 8px;
  align-items: baseline;
}
.links > div {
  flex: 1;
}
.technical summary {
  font-weight: 600;
}
.technical input {
  padding-inline: 12px;
  max-width: 100%;
  margin-top: 12px;
}
.technical dt {
  overflow-wrap: anywhere;
}
th,
td {
  padding: 11px 13px;
}
@media (max-width: 700px) {
  .intro:not(.host-summary),
  .block,
  .bar {
    padding: 14px;
  }
  .metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 7px;
  }
  .identity {
    gap: 10px;
  }
  .metrics dd {
    font-size: 15px;
  }
  .links,
  .focusline {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
  }
  .focusline svg {
    display: none;
  }
  .overview :deep(.pad) {
    padding: 14px;
  }
}
.host-tags {
  padding: 0 24px 17px;
  display: grid;
  grid-template-columns: 124px minmax(0, 1fr);
  align-items: baseline;
}
.host-tags h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #586c89;
  font-size: 13px;
  font-weight: 400;
}
.host-tags svg {
  width: 16px;
  height: 16px;
  color: #6b80a1;
}
.host-tags .tagbox button {
  color: #2853ac;
  background: #f0f5ff;
  border: 1px solid #dfe9ff;
  padding: 2px 9px;
  border-radius: 5px;
}
.host-tags .tagbox button:hover:enabled {
  background: #e2edff;
  text-decoration: none;
}
.host-groups {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  padding: 16px 24px;
  border-top: 1px solid var(--line);
  background: #f9fbfe;
}
.host-groups button {
  padding: 7px 14px;
  font-size: 13px;
  font-weight: 500;
  color: #475d79;
  border-radius: 6px;
}
.host-groups button:hover {
  background: #eaf1ff;
  text-decoration: none;
}
.host-groups button[aria-pressed="true"] {
  color: white;
  background: #2c61dc;
}
.host .block {
  padding: 18px 24px;
}
.host .block + .block:not(.technical) {
  border: 0;
  padding-top: 5px;
}
.host .block h3 {
  display: flex;
  align-items: center;
  gap: 4px;
}
.host .block h3 small {
  padding: 1px 6px;
  border-radius: 4px;
  background: #eef3fb;
  color: #506485;
}
.host .block .scroll {
  border: 1px solid var(--line);
  border-radius: 8px;
}
.host tr:last-child td {
  border-bottom: 0;
}
.host .technical {
  padding: 0 24px;
}
.host .technical summary {
  border: 0;
  padding: 16px 0;
  color: #465974;
}
.host .technical dl,
.host .technical dl > div {
  min-width: 0;
}
.host .technical dl > div {
  grid-template-columns: minmax(80px, 30%) minmax(0, 1fr);
}
.host .technical input {
  margin-top: 0;
}
.host .links button {
  max-width: 100%;
  text-align: left;
  overflow-wrap: anywhere;
  white-space: normal;
  flex-wrap: wrap;
}
@media (max-width: 710px) {
  .host-tags {
    padding-inline: 14px;
    grid-template-columns: 1fr;
    gap: 6px;
  }
  .host-groups {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 4px;
    padding: 12px;
  }
  .host-groups button {
    padding: 8px 0;
    font-size: 12px;
  }
  .host .block {
    padding: 14px;
  }
  .host .technical {
    padding: 0 14px;
  }
  .host .block table,
  .host .block tbody,
  .host .block tr {
    display: block;
    white-space: normal;
  }
  .host .block thead {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .host .block tr {
    padding: 9px 12px;
  }
  .host .block tr + tr {
    border-top: 1px solid var(--line);
  }
  .host .block td {
    display: grid;
    grid-template-columns: 88px minmax(0, 1fr);
    align-items: baseline;
    gap: 0 6px;
    border: none;
    padding: 5px 0;
    font-size: 13px;
  }
  .host .block td::before {
    content: attr(data-label);
    color: var(--muted);
    font-size: 12px;
  }
  .host .block td .link {
    font-size: 13px;
    white-space: normal;
    text-align: left;
    justify-content: flex-start;
    overflow-wrap: anywhere;
  }
  .host .block td small {
    grid-column: 2;
  }
}
</style>
