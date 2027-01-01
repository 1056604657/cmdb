<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from "vue";
import {
  api,
  remaining,
  displayTags,
  staleTags,
  type Asset,
  type Edge,
  type Profile,
} from "./api";
import { details } from "./detail";
import { kinds } from "./labels";
import NetworkAdvice from "./NetworkAdvice.vue";
import Icon from "./Icon.vue";
const p = defineProps<{ id: string; root: Asset }>();
const emit = defineEmits<{
  close: [];
  detail: [string];
  center: [string];
  pin: [];
}>();
const modal = ref<HTMLDialogElement>();
const asset = ref<Asset>();
const edges = ref<Edge[]>([]);
const more = ref(false);
const error = ref("");
const data = computed(
  () => asset.value && details(asset.value, edges.value, true),
);
onMounted(async () => {
  modal.value!.showModal();
  try {
    const a = await api<Asset>("resources/" + p.id);
    if (!a || a.id !== p.id || a.scope !== p.root.scope)
      throw Error("无权访问或资源已不存在");
    if (a.batch !== p.root.batch)
      throw Error("采集批次已变化，请刷新拓扑后重试");
    if (!modal.value?.open) return;
    const result = await api<{
      items: Edge[];
      profiles?: Record<string, Profile>;
      batch: number;
      more: boolean;
    }>("resources/" + p.id + "/relations?offset=0");
    if (result.batch !== a.batch)
      throw Error("采集批次已变化，请刷新拓扑后重试");
    a.profiles = { ...a.profiles, ...result.profiles };
    edges.value = result.items || [];
    more.value = result.more;
    asset.value = a;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "读取失败";
  }
});
onBeforeUnmount(() => modal.value?.close());
</script>
<template>
  <Teleport to="body">
    <dialog
      ref="modal"
      class="resource-preview"
      aria-labelledby="peek-title"
      @cancel.prevent="emit('close')"
      @click.self="emit('close')"
    >
      <div class="sheet">
        <div class="peek-heading">
          <div>
            <small
              ><Icon name="stack" />
              {{ asset ? kinds[asset.kind] || asset.product : "拓扑资源" }} ·
              资源预览</small
            >
            <h2 id="peek-title">{{ asset?.name || "资源详情" }}</h2>
            <span v-if="asset"
              >{{ asset.native_id }} · 批次 #{{ asset.batch }}</span
            >
          </div>
          <button aria-label="关闭资源预览" autofocus @click="emit('close')">
            ×
          </button>
        </div>
        <div class="content">
          <p role="alert" v-if="error">{{ error }}</p>
          <p role="status" v-else-if="!asset || !data">正在读取资源配置…</p>
          <template v-else>
            <p
              v-if="
                asset.paused ||
                asset.missing ||
                asset.graph_pending ||
                Object.values(asset.field_meta || {}).some((v) => v.retained)
              "
              class="warn"
            >
              部分数据待复核，请在完整详情查看采集状态。
            </p>
            <p
              v-if="asset.kind === 'net.nat' && asset.id !== root.id"
              class="warn"
            >
              以下规则属于网关
              {{ asset.name }}，可能涉及其他主机。图中高亮仅表示与
              {{ root.name }} 关联的已加载路径，候选路径不代表实际流量。
            </p>
            <NetworkAdvice
              preview
              :asset="asset"
              :edges="edges"
              @jump="emit('detail', $event)"
            />
            <div class="metrics">
              <div v-for="item in data.metrics">
                <small>{{ item.sub }}</small><b>{{ item.text }}</b>
              </div>
            </div>
            <div
              v-if="!staleTags(asset) && displayTags(asset).length"
              class="tags"
            >
              <span v-for="t in displayTags(asset)">{{ t }}</span>
            </div>
            <dl v-for="row in data.focus">
              <dt>{{ row.label }}</dt>
              <dd>
                {{
                  row.values
                    .map((v) => [v.text, v.sub].filter(Boolean).join(" · "))
                    .join(" / ")
                }}
              </dd>
            </dl>
            <p class="warn" v-if="more || remaining(asset).length">
              仅显示已加载的关系，完整详情中可继续加载。
            </p>
            <details
              v-for="(part, i) in data.sections"
              :key="part.title"
              :open="
                i === 0 ||
                ['SNAT 规则', 'DNAT 规则', '入站规则', '出站规则'].includes(
                  part.title,
                )
              "
            >
              <summary>{{ part.title }} · {{ part.rows.length }} 条</summary>
              <p v-if="part.note">{{ part.note }}</p>
              <div class="record" v-for="row in part.rows.slice(0, 5)">
                <dl v-for="(cell, k) in row">
                  <dt>{{ part.columns[k] }}</dt>
                  <dd>
                    {{ cell.text }} <span>{{ cell.sub }}</span>
                  </dd>
                </dl>
              </div>
              <p v-if="part.rows.length > 5">
                其余 {{ part.rows.length - 5 }} 条见完整详情
              </p>
            </details>
            <details v-if="edges.length" :open="!data.sections.length">
              <summary>
                直接关联 · {{ edges.length }}{{ more ? "＋" : "" }} 条
              </summary>
              <dl v-for="e in edges">
                <dt>{{ e.out ? "→" : "←" }} {{ e.relation }}</dt>
                <dd>
                  {{ e.name }} <span>{{ kinds[e.kind] }}</span>
                </dd>
              </dl>
            </details>
          </template>
        </div>
        <footer v-if="asset">
          <button @click="emit('detail', id)">完整详情</button>
          <button @click="emit('pin')">只看高亮</button>
          <button
            class="center"
            v-if="id !== root.id"
            @click="emit('center', id)"
          >
            以此资源为中心
          </button>
        </footer>
      </div>
    </dialog>
  </Teleport>
</template>
<style scoped>
:global(body:has(dialog.resource-preview[open])) {
  overflow: hidden;
}
dialog {
  border: 0;
  padding: 0;
  margin: 0 0 0 auto;
  width: min(430px, 100vw);
  height: 100dvh;
  max-height: none;
  max-width: none;
  color: var(--fg);
  box-shadow: -10px 0 50px #13294a24;
}
dialog::backdrop {
  background: #0e234721;
}
.sheet {
  height: 100%;
  display: flex;
  flex-direction: column;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.peek-heading,
footer {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 18px 20px;
  border-bottom: 1px solid var(--line);
}
.peek-heading {
  max-height: 30%;
  overflow: auto;
  flex: none;
}
.peek-heading small {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #2258ac;
}
.peek-heading button {
  font-size: 23px;
  line-height: 1;
  background: #eff4fa;
  border-radius: 50%;
  width: 34px;
  height: 34px;
  flex: none;
}
h2 {
  margin: 6px 0 2px;
  font-size: 20px;
}
small,
span,
dt,
p {
  font-size: 12px;
  color: #526780;
}
.content {
  overflow: auto;
  overscroll-behavior: contain;
  padding: 18px 20px;
  flex: 1;
}
.metrics {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 14px;
}
.metrics div {
  padding: 10px;
  background: #f1f6fd;
  border-radius: 8px;
}
.metrics b {
  display: block;
  font-size: 14px;
  margin: 3px 0;
}
.tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 12px;
}
.tags span {
  background: #e4f6f3;
  color: #16645d;
  padding: 3px 6px;
  border-radius: 4px;
}
dl {
  display: grid;
  grid-template-columns: 29% 1fr;
  gap: 8px;
  margin: 5px 0;
}
dd {
  margin: 0;
}
details {
  border-top: 1px solid var(--line);
  margin-top: 12px;
}
summary {
  font-weight: 600;
  padding: 12px 0 4px;
  color: #244f8a;
}
.record {
  padding: 6px 0;
  border-bottom: 1px dashed var(--line);
}
.warn,
[role="alert"] {
  background: #fff5dc;
  color: #865005;
  padding: 10px;
  border-radius: 6px;
}
footer {
  border-top: 1px solid var(--line);
  padding: 14px 14px calc(14px + env(safe-area-inset-bottom));
  flex-wrap: wrap;
}
footer button {
  min-height: 40px;
  border: 1px solid #cbd8ed;
  border-radius: 7px;
  padding: 6px 10px;
  flex: auto;
}
.center {
  background: #2157be;
  color: white;
  border-color: #2157be;
}
@media (max-width: 760px) {
  dialog {
    margin: auto 0 0;
    width: 100%;
    height: 76dvh;
    border-radius: 18px 18px 0 0;
  }
  .peek-heading,
  .content {
    padding: 14px;
  }
  footer button {
    padding: 6px;
    font-size: 12px;
  }
}
</style>
