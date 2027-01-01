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
import NetworkAdvice from "./NetworkAdvice.vue";
import ResourceOverview from "./ResourceOverview.vue";
import CopyButton from "./CopyButton.vue";
import { visibleColumns, visiblePaths, detailGroups } from "./resourceLayout";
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
  expand: [];
  graph: [];
  tag: [string];
}>();
const data = computed(() =>
  details(p.asset, p.edges, p.relations && !p.relationsPending),
);
const expanded = defineModel<string[]>("expandedTables", { default: () => [] });
function toggleTable(title: string) {
  expanded.value = expanded.value.includes(title)
    ? expanded.value.filter((name) => name !== title)
    : [...expanded.value, title];
}
const groups = computed(() => {
  const d = new Map<string, Edge[]>();
  for (const e of p.edges) {
    const k = (e.out ? "→ " : "← ") + e.relation;
    if (!d.has(k)) d.set(k, []);
    d.get(k)!.push(e);
  }
  return d;
});
const visibleTags = computed(() => displayTags(p.asset));
const selectedGroup = defineModel<string>("detailGroup", { default: "" });
const categories = computed(() =>
  detailGroups(p.asset.kind, data.value.sections),
);
const activeGroup = computed(
  () =>
    categories.value.find((g) => g.label === selectedGroup.value) ||
    categories.value[0],
);
const sections = computed(() =>
  activeGroup.value.sections.map((s) => visibleColumns(s, p.asset.id)),
);
const morePaths = computed(() =>
  visiblePaths(p.asset.kind, sections.value, remaining(p.asset)),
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
</script>
<template>
  <div class="overview">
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
    <ResourceOverview
      :asset="asset"
      :scope="scope"
      :data="data"
      :relations="relations"
      :pending="!!relationsPending"
      @jump="emit('jump', $event)"
    />
    <section class="resource-tags" aria-label="资源标签">
      <h2><Icon name="tag" />资源标签</h2>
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
    <slot />
    <NetworkAdvice
      v-if="!relationsPending && (relations || ['policy.rule','policy.acl_rule','policy.firewall_rule','net.dnat','net.snat'].includes(asset.kind))"
      :asset="asset"
      :edges="edges"
      :more="more"
      @jump="emit('jump', $event)"
      @load="emit('load', $event)"
      @graph="emit('graph')"
      @expand="emit('expand')"
    />
    <div
      v-if="relations && categories.length > 1"
      class="resource-groups"
      role="group"
      aria-label="关联配置"
    >
      <button
        v-for="g in categories"
        :key="g.label"
        :aria-pressed="activeGroup.label === g.label"
        @click="selectedGroup = g.label"
      >
        {{ g.label }}
      </button>
    </div>
    <div class="bar" v-if="morePaths.length">
      <small>分批展示</small>
      <button v-for="t in morePaths" @click="emit('load', t)">
        加载更多{{ t }} · {{ loaded(asset, t) }} / {{ asset.path_counts?.[t] }}
      </button>
    </div>
    <div v-if="more" class="note">当前展示已加载的关联。可在下方继续加载。</div>
    <div class="block" v-for="s in sections" :key="s.title">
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
                expanded.includes(s.title) ? undefined : 5,
              )"
            >
              <td v-for="(x, column) in r" :data-label="s.columns[column]">
                <button
                  v-if="x.id && x.id !== asset.id"
                  class="link"
                  @click="emit('jump', x.id)"
                >
                  {{ x.text }}
                </button>
                <span
                  v-else-if="
                    s.title === '连接端点' &&
                    ['域名', 'IP'].includes(s.columns[column]) &&
                    x.text !== '—'
                  "
                  class="connection"
                  >{{ x.text }}
                  <CopyButton :value="x.text" :label="s.columns[column]"
                /></span>
                <span
                  v-else
                  :class="{
                    good: ['健康', '允许', '运行中'].includes(x.text),
                    warning: ['异常', '拒绝'].includes(x.text),
                  }"
                  >{{ x.text }}</span><small v-if="x.sub">{{ x.sub }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <button
        class="link expand"
        v-if="s.rows.length > 5"
        :aria-expanded="expanded.includes(s.title)"
        @click="toggleTable(s.title)"
      >
        {{
          expanded.includes(s.title)
            ? "收起"
            : "展开剩余 " + (s.rows.length - 5) + " 项"
        }}
      </button>
    </div>
    <div
      class="block"
      v-if="relations && !relationsPending && !activeGroup.sections.length"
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
.spread,
.row {
  flex-wrap: wrap;
}
small,
p {
  color: var(--muted);
  font-size: 12px;
}
.tagbox,
.bar,
.links > div {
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
.bar {
  padding: 14px 22px;
}
.block {
  scroll-margin-top: 80px;
}
.block h3 {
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
@media (max-width: 710px) {
  .bar,
  .overview :deep(.pad) {
    padding: 14px;
  }
  .links {
    flex-direction: column;
    align-items: flex-start;
  }
}
.resource-tags {
  padding: 0 24px 17px;
  display: grid;
  grid-template-columns: 124px minmax(0, 1fr);
  align-items: baseline;
}
.resource-tags h2 {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #586c89;
  font-size: 13px;
  font-weight: 400;
}
.resource-tags svg {
  width: 16px;
  height: 16px;
  color: #6b80a1;
}
.resource-tags .tagbox button {
  color: #2853ac;
  background: #f0f5ff;
  border: 1px solid #dfe9ff;
  padding: 2px 9px;
  border-radius: 5px;
}
.resource-tags .tagbox button:hover:enabled {
  background: #e2edff;
  text-decoration: none;
}
.resource-groups {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  padding: 16px 24px;
  border-top: 1px solid var(--line);
  background: #f9fbfe;
}
.resource-groups button {
  padding: 7px 14px;
  font-size: 13px;
  font-weight: 500;
  color: #475d79;
  border-radius: 6px;
}
.resource-groups button:hover {
  background: #eaf1ff;
  text-decoration: none;
}
.resource-groups button[aria-pressed="true"] {
  color: white;
  background: #2c61dc;
}
.overview .block {
  padding: 18px 24px;
}
.overview .block + .block:not(.technical) {
  border: 0;
  padding-top: 5px;
}
.overview .block h3 {
  display: flex;
  align-items: center;
  gap: 4px;
}
.overview .block h3 small {
  padding: 1px 6px;
  border-radius: 4px;
  background: #eef3fb;
  color: #506485;
}
.overview .block .scroll {
  max-width: 100%;
  border: 1px solid var(--line);
  border-radius: 8px;
}
.overview .block table {
  white-space: normal;
}
.overview .block td {
  overflow-wrap: anywhere;
  min-width: 64px;
}
.overview .block td .link {
  white-space: normal;
  text-align: left;
  overflow-wrap: anywhere;
}
.connection {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  overflow-wrap: anywhere;
}
.good {
  color: #08765b;
}
.warning {
  color: #b3372c;
}
.overview tr:last-child td {
  border-bottom: 0;
}
.overview .technical {
  padding: 0 24px;
}
.overview .technical summary {
  border: 0;
  padding: 16px 0;
  color: #465974;
}
.overview .technical dl,
.overview .technical dl > div {
  min-width: 0;
}
.overview .technical dl > div {
  grid-template-columns: minmax(80px, 30%) minmax(0, 1fr);
}
.overview .technical input {
  margin-top: 0;
}
.overview .links button {
  max-width: 100%;
  text-align: left;
  overflow-wrap: anywhere;
  white-space: normal;
  flex-wrap: wrap;
}
@media (max-width: 710px) {
  .resource-tags {
    padding-inline: 14px;
    grid-template-columns: 1fr;
    gap: 6px;
  }
  .resource-groups {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 4px;
    padding: 12px;
  }
  .resource-groups:has(> button:last-child:nth-child(2)),
  .resource-groups:has(> button:last-child:nth-child(4)) {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .resource-groups button {
    padding: 8px 0;
    font-size: 12px;
  }
  .overview .block {
    padding: 14px;
  }
  .overview .technical {
    padding: 0 14px;
  }
  .overview .block table,
  .overview .block tbody,
  .overview .block tr {
    display: block;
    white-space: normal;
  }
  .overview .block thead {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .overview .block tr {
    padding: 9px 12px;
  }
  .overview .block tr + tr {
    border-top: 1px solid var(--line);
  }
  .overview .block td {
    display: grid;
    grid-template-columns: 88px minmax(0, 1fr);
    align-items: baseline;
    gap: 0 6px;
    border: none;
    padding: 5px 0;
    font-size: 13px;
  }
  .overview .block td::before {
    content: attr(data-label);
    color: var(--muted);
    font-size: 12px;
  }
  .overview .block td .link {
    font-size: 13px;
    white-space: normal;
    text-align: left;
    justify-content: flex-start;
    overflow-wrap: anywhere;
  }
  .overview .block td small {
    grid-column: 2;
  }
}
</style>
