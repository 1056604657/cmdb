<script setup lang="ts">
import { computed, ref } from "vue";
import {
  type Asset,
  type Scope,
  type Edge,
  tags,
  staleTags,
  remaining,
  loaded,
} from "./api";
import { details, ordered, raw, term } from "./detail";
import { kinds, labels } from "./labels";
import Icon from "./Icon.vue";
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
const identity = computed(() => {
  const { asset, scope } = p;
  const host = asset.kind === "compute.instance";
  const field = (key: string) =>
    asset.field_meta?.[key]?.retained ? "" : raw(asset.fields[key]);
  const info = [
    [host ? "实例 ID" : "资源 ID", asset.native_id],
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
    ["可用区", field("zone")],
  ];
  if (host) {
    info.push(
      ["主机名", field("hostname")],
      ["实例规格", field("sku")],
      ["系统架构", field("arch")],
      ["镜像 ID", field("image_ref")],
      ["主网卡 MAC", field("primary_mac")],
      ["计费方式", term(field("billing"))],
      ["到期时间", field("expires_at").replace("T", " ").replace(/Z$/, " UTC")],
      ["删除保护", field("deletion_protection")],
    );
  }
  return info.filter(
    ([label, value]) =>
      value &&
      !data.value.metrics.some(
        (m) =>
          m.sub === label || (m.sub === "云资源 ID" && label === "资源 ID"),
      ),
  );
});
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
    <div class="intro">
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
    <section class="pad" aria-label="资源标签">
      <h2>资源标签</h2>
      <div class="tagbox">
        <strong v-if="staleTags(asset) && asset.fields.tags">上次有效值</strong>
        <button
          v-for="t in tags(asset)"
          :key="t"
          :disabled="staleTags(asset)"
          title="在资产台账中筛选此标签"
          @click="emit('tag', t)"
        >
          {{ t }}
        </button>
        <small v-if="!tags(asset).length">{{
          asset.fields.tags ? "暂无标签" : "未获取云标签"
        }}</small>
      </div>
    </section>
    <div class="bar" v-if="data.sections.length">
      <button v-for="(s, i) in data.sections" @click="scroll(i)">
        {{ s.title }} <em>{{ s.rows.length }}</em>
      </button>
    </div>
    <div class="bar" v-if="remaining(asset).length">
      <small>分批展示</small>
      <button v-for="t in remaining(asset)" @click="emit('load', t)">
        加载更多{{ t }} · {{ loaded(asset, t) }} / {{ asset.path_counts?.[t] }}
      </button>
    </div>
    <div v-if="more" class="note">当前展示已加载的关联。可在下方继续加载。</div>
    <div class="block" :id="'section-' + i" v-for="(s, i) in data.sections">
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
              <td v-for="x in r">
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
    <div class="block" v-if="relations">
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
.intro,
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
  .intro,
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
</style>
