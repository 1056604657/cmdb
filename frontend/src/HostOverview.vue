<script setup lang="ts">
import { computed, onUnmounted, ref } from "vue";
import { type Asset, type Scope } from "./api";
import { type Cell, raw, term } from "./detail";
import Icon from "./Icon.vue";

const props = defineProps<{
  asset: Asset;
  scope?: Scope;
  metrics: { sub: string; text: string }[];
  focus: { label: string; values: Cell[] }[];
}>();
const emit = defineEmits<{ jump: [string] }>();
const current = (k: string) =>
  props.asset.field_meta?.[k]?.retained ? "" : raw(props.asset.fields[k]);

const timeFormat = new Intl.DateTimeFormat("zh-CN", {
  timeZone: "Asia/Shanghai",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
function date(k: string) {
  const v = current(k);
  // Don't assume a timezone for provider values without one.
  return /(?:Z|[+-]\d\d:?\d\d)$/i.test(v) && Number.isFinite(Date.parse(v))
    ? timeFormat.format(new Date(v)).replaceAll("/", "-") + " (UTC+8)"
    : v;
}

type Fact = { label: string; value?: string; copy?: boolean; id?: string };
const groups = computed<{ name: string; icon: string; rows: Fact[] }[]>(() => {
  const { scope, asset } = props;
  const provider =
    scope?.provider === "baidu"
      ? "百度智能云"
      : scope?.provider === "volcengine"
        ? "火山引擎"
        : scope?.provider;
  const imageId = current("image_ref");
  const image = Object.values(asset.profiles || {}).find(
    (x) => x.kind === "image.machine" && x.native_id === imageId,
  );
  return [
    {
      name: "实例信息",
      icon: "cloud",
      rows: [
        { label: "实例 ID", value: asset.native_id, copy: true },
        { label: "云账号", value: scope?.name || scope?.account },
        {
          label: "云厂商",
          value: [provider, asset.product].filter(Boolean).join(" · "),
        },
        { label: "地域", value: scope?.region },
        { label: "可用区", value: current("zone") },
      ],
    },
    {
      name: "系统配置",
      icon: "cpu",
      rows: [
        { label: "主机名", value: current("hostname") },
        { label: "实例规格", value: current("sku") },
        { label: "系统架构", value: current("arch") },
        { label: "镜像 ID", value: imageId, id: image?.id },
        ...(current("primary_mac")
          ? [{ label: "主网卡 MAC", value: current("primary_mac") }]
          : []),
      ],
    },
    {
      name: "计费与生命周期",
      icon: "calendar",
      rows: [
        { label: "计费方式", value: term(current("billing")) },
        { label: "创建时间", value: date("created_at") },
        { label: "到期时间", value: date("expires_at") },
        { label: "删除保护", value: current("deletion_protection") },
      ],
    },
  ];
});

const typeLabels: Record<string, string> = {
  "net.vpc": "VPC",
  "net.subnet": "子网",
  "k8s.cluster": "集群",
  "k8s.pool": "节点池",
  "k8s.node": "节点",
};
const paths = computed(() => {
  const rows = props.focus.map((line) => ({
    label: line.label,
    values: line.values.map((v) => ({
      ...v,
      type: v.id ? typeLabels[props.asset.profiles?.[v.id]?.kind || ""] : "",
    })),
  }));
  // A configured ID remains useful even without permission to open a linked resource.
  const network = rows.find((x) => x.label === "网络归属");
  const refs = [
    { type: "VPC", text: current("vpc_ref") },
    { type: "子网", text: current("subnet_ref") },
  ];
  if (!network && refs.some((x) => x.text)) {
    rows.unshift({ label: "网络归属", values: refs.filter((x) => x.text) });
  } else if (network) {
    for (const ref of refs) {
      if (!ref.text || network.values.some((v) => v.type === ref.type))
        continue;
      if (ref.type === "VPC") network.values.unshift(ref);
      else network.values.push(ref);
    }
  }
  return rows;
});
const feedback = ref("");
let timer: number | undefined;
async function copy(value: string, label: string) {
  try {
    if (navigator.clipboard) await navigator.clipboard.writeText(value);
    else {
      const field = document.createElement("textarea");
      field.value = value;
      field.style.cssText = "position:fixed;left:-10000px;top:0";
      const before = document.activeElement;
      document.body.append(field);
      try {
        field.select();
        if (!document.execCommand("copy")) throw Error();
      } finally {
        field.remove();
        if (before instanceof HTMLElement)
          before.focus({ preventScroll: true });
      }
    }
    feedback.value = label + "已复制";
  } catch {
    feedback.value = "复制失败，请手动选择文本复制";
  }
  window.clearTimeout(timer);
  timer = window.setTimeout(() => (feedback.value = ""), 1800);
}
onUnmounted(() => window.clearTimeout(timer));
</script>

<template>
  <section class="intro host-summary" aria-label="云服务器概览">
    <dl class="metrics">
      <div v-for="m in metrics" :key="m.sub">
        <dt>{{ m.sub }}</dt>
        <dd
          :class="{
            state: m.sub === '实例状态',
            running: m.sub === '实例状态' && m.text === '运行中',
          }"
        >
          <span>{{ m.text }}</span>
          <button
            v-if="m.sub === '私网地址' && current('private_ip')"
            aria-label="复制私网地址"
            title="复制私网地址"
            class="copy"
            @click="copy(m.text, m.sub)"
          >
            <Icon name="copy" />
          </button>
        </dd>
      </div>
    </dl>
    <div class="facts">
      <section v-for="group in groups" :key="group.name">
        <h2><Icon :name="group.icon" />{{ group.name }}</h2>
        <dl class="identity" :aria-label="group.name">
          <div v-for="item in group.rows" :key="item.label">
            <dt>{{ item.label }}</dt>
            <dd>
              <button
                v-if="item.value && item.id"
                class="jump"
                @click="emit('jump', item.id)"
              >
                {{ item.value }}
              </button>
              <span v-else :class="{ identifier: item.copy }">{{
                item.value || "—"
              }}</span>
              <button
                v-if="item.value && item.copy"
                class="copy"
                :aria-label="'复制' + item.label"
                :title="'复制' + item.label"
                @click="copy(item.value, item.label)"
              >
                <Icon name="copy" />
              </button>
            </dd>
          </div>
        </dl>
      </section>
    </div>
    <div class="assignment">
      <div class="path" v-for="(row, i) in paths" :key="i">
        <span class="caption"
          ><Icon :name="row.label === '集群与节点' ? 'stack' : 'graph'" />{{
            row.label
          }}</span
        >
        <div class="nodes">
          <span class="node" v-for="(v, j) in row.values" :key="j">
            <Icon
              v-if="j && v.type && row.values[j - 1].type !== v.type"
              name="right"
            />
            <small v-if="v.type">{{ v.type }}</small>
            <button v-if="v.id" class="jump" @click="emit('jump', v.id)">
              {{ v.text }}
            </button>
            <span v-else>{{ v.text }}</span>
            <small v-if="v.sub">{{ v.sub }}</small>
          </span>
        </div>
      </div>
    </div>
    <div v-if="feedback" role="status" class="notice">{{ feedback }}</div>
  </section>
</template>

<style scoped>
.host-summary {
  padding: 20px 24px 0;
  container-type: inline-size;
}
.metrics,
.identity {
  display: grid;
  grid-template-columns: 1fr;
  gap: 0;
}
.metrics > div,
.identity > div {
  border: 0;
  gap: 0;
  padding: 0;
  min-width: 0;
}
.metrics {
  grid-template-columns: 0.85fr 1.1fr 1.12fr 1.28fr;
  padding: 17px 0;
  background: linear-gradient(104deg, #eff5ff, #f6f9ff);
  border: 1px solid #e4edfc;
  border-radius: 10px;
}
.metrics > div {
  display: block;
  padding: 0 22px;
}
.metrics > div + div {
  border-left: 1px solid #d8e4f6;
}
dt,
.caption {
  font-size: 13px;
  color: #586c89;
}
dd {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 14px;
  line-height: 1.55;
}
.metrics dd {
  font-size: 18px;
  font-weight: 650;
  margin-top: 3px;
  letter-spacing: -0.01em;
  line-height: 1.45;
}
.state {
  gap: 10px;
}
.state:before {
  content: "";
  width: 8px;
  height: 8px;
  flex-shrink: 0;
  border-radius: 50%;
  background: #8693a7;
  box-shadow: 0 0 0 4px #dfe6f2;
  margin-left: 4px;
}
.running {
  color: #08765b;
}
.running:before {
  background: #0baa7c;
  box-shadow: 0 0 0 4px #ccf1e6;
}
.identifier {
  word-break: break-all;
}
.copy {
  color: #7085a6;
  flex-shrink: 0;
  width: 24px;
  height: 24px;
  border-radius: 5px;
}
.copy:hover {
  background: #e2ecfe;
  color: #194cc6;
}
.copy svg {
  width: 15px;
  height: 15px;
}
.facts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin: 24px 0;
}
.facts section {
  padding: 0 24px;
  border-left: 1px solid var(--line);
  min-width: 0;
}
.facts section:first-child {
  padding-left: 0;
  border-left: 0;
}
.facts section:last-child {
  padding-right: 0;
}
h2,
.caption {
  display: flex;
  align-items: center;
  gap: 8px;
}
h2 {
  font-size: 15px;
  margin-bottom: 13px;
}
h2 svg {
  color: #376ad7;
}
.identity {
  row-gap: 10px;
}
.identity > div {
  grid-template-columns: 88px minmax(0, 1fr);
  align-items: baseline;
}
.jump {
  display: inline;
  color: #1b58ce;
  text-align: left;
  overflow-wrap: anywhere;
  white-space: normal;
}
.jump:hover {
  text-decoration: underline;
}
.assignment {
  display: grid;
  gap: 12px;
  padding: 17px 0 12px;
  border-top: 1px solid var(--line);
}
.assignment:empty {
  padding: 17px 0 0;
}
.path {
  display: grid;
  grid-template-columns: 124px minmax(0, 1fr);
  align-items: baseline;
}
.nodes,
.node {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  min-width: 0;
}
.node svg {
  width: 14px;
  height: 14px;
  color: #93a4bf;
}
.caption svg {
  width: 16px;
  height: 16px;
  color: #6b80a1;
}
.notice {
  position: fixed;
  bottom: 40px;
  left: 50%;
  transform: translateX(-50%);
  background: var(--nav);
  color: white;
  z-index: 10;
  padding: 10px 18px;
  border-radius: 8px;
}
@container (max-width:980px) {
  .identity > div {
    grid-template-columns: 76px minmax(0, 1fr);
  }
  .metrics > div,
  .facts section {
    padding: 0 14px;
  }
  .metrics dd {
    font-size: 16px;
  }
  .identity dd {
    font-size: 13px;
  }
}
@container (max-width:800px) {
  .facts {
    grid-template-columns: 1fr 1fr;
    row-gap: 20px;
  }
  .facts section:nth-child(2) {
    padding-right: 0;
  }
  .facts section:last-child {
    grid-column: 1/-1;
    border-left: 0;
    padding: 16px 0 0;
    border-top: 1px solid var(--line);
  }
  .facts section:last-child dl {
    grid-template-columns: 1fr 1fr;
    column-gap: 28px;
  }
  .metrics {
    grid-template-columns: 1fr 1fr;
    row-gap: 14px;
  }
  .metrics > div:nth-child(3) {
    border: 0;
  }
}
@container (max-width:575px) {
  .metrics {
    padding: 14px 0;
    row-gap: 16px;
    grid-template-columns: 0.93fr 1.07fr;
  }
  .metrics > div {
    padding: 0 10px;
  }
  .metrics dd {
    font-size: 14px;
    min-height: 24px;
    gap: 4px;
  }
  .metrics dt {
    font-size: 12px;
  }
  .facts {
    grid-template-columns: 1fr;
    gap: 16px;
    margin: 17px 0;
  }
  .facts section,
  .facts section:last-child {
    padding: 14px 0 0;
    border: 0;
    border-top: 1px solid var(--line);
  }
  .facts section:first-child {
    padding-top: 0;
    border: 0;
  }
  .facts section:last-child dl {
    grid-template-columns: 1fr;
  }
  .identity > div {
    grid-template-columns: 96px minmax(0, 1fr);
  }
  .identity {
    row-gap: 8px;
  }
  h2 {
    margin-bottom: 10px;
  }
  .path {
    grid-template-columns: 1fr;
    gap: 6px;
  }
  .nodes {
    align-items: flex-start;
    flex-direction: column;
  }
  .node svg {
    display: none;
  }
}
@container (max-width: 300px) {
  .metrics {
    grid-template-columns: 1fr;
    row-gap: 10px;
  }
  .metrics > div + div {
    border-left: none;
  }
  .metrics > div {
    display: grid;
    grid-template-columns: 84px minmax(0, 1fr);
    align-items: baseline;
  }
  .metrics dd {
    margin: 0;
  }
  .identity > div {
    grid-template-columns: 84px minmax(0, 1fr);
  }
}
@media (max-width: 710px) {
  .host-summary {
    padding: 14px 14px 0;
  }
}
</style>
