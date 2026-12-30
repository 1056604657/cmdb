<script setup lang="ts">
import { computed } from "vue";
import { type Asset, type Scope } from "./api";
import { clean, type details } from "./detail";
import { overview } from "./overview";
import { kinds } from "./labels";
import Icon from "./Icon.vue";
import CopyButton from "./CopyButton.vue";

const props = defineProps<{
  asset: Asset;
  scope?: Scope;
  data: ReturnType<typeof details>;
  relations: boolean;
  pending: boolean;
}>();
const emit = defineEmits<{ jump: [string] }>();
const current = (k: string) => clean(props.asset, k);
const summary = computed(() =>
  overview(
    props.asset,
    props.scope,
    props.data,
    props.relations,
    props.pending,
  ),
);
const host = computed(() => props.asset.kind === "compute.instance");

const typeLabels: Record<string, string> = {
  "net.vpc": "VPC",
  "net.nat": "NAT",
  "lb.group": "服务器组",
  "lb.ip_group": "IP 组",
  "net.vpn": "VPN",
  "net.dc_gateway": "专线网关",
  "policy.enterprise": "企业安全组",
  "policy.group": "安全组",
  "policy.boundary": "边界实例",
  "policy.firewall": "防火墙",
  "net.subnet": "子网",
  "k8s.cluster": "集群",
  "k8s.pool": "节点池",
  "k8s.node": "节点",
};
const paths = computed(() => {
  const rows = summary.value.focus.map((line) => ({
    label: line.label,
    values: line.values.map((v) => ({
      ...v,
      type: v.id ? typeLabels[props.asset.profiles?.[v.id]?.kind || ""] : "",
    })),
  }));
  // A configured ID remains useful even without permission to open a linked resource.
  if (
    [
      "net.subnet",
      "net.nat",
      "lb.instance",
      "policy.group",
      "policy.acl",
      "policy.enterprise",
    ].includes(props.asset.kind)
  )
    return rows;
  const network = rows.find((x) => x.label === "网络归属");
  const refs = [
    ["net.vpc", "vpc_ref"],
    ["net.subnet", "subnet_ref"],
  ].map(([kind, key]) => {
    const value = current(key);
    const target = props.data.direct.find(
      (x) => x.kind === kind && x.native_id === value,
    );
    return {
      type: typeLabels[kind],
      text: target?.name || value,
      id: target?.id,
    };
  });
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
</script>

<template>
  <section
    class="intro resource-summary"
    :class="{ 'host-summary': host }"
    :aria-label="(kinds[asset.kind] || asset.product) + '概览'"
  >
    <dl class="metrics" :class="'items-' + summary.metrics.length">
      <div v-for="m in summary.metrics" :key="m.sub">
        <dt>{{ m.sub }}</dt>
        <dd
          :class="{
            state: m.sub.endsWith('状态'),
            running:
              m.sub.endsWith('状态') &&
              [
                '运行中',
                '活跃',
                '正常',
                '可用',
                '使用中',
                '健康',
                '已绑定',
              ].includes(m.text),
          }"
        >
          <span>{{ m.text }}</span>
          <CopyButton v-if="m.copy" :value="m.text" :label="m.sub" />
        </dd>
      </div>
    </dl>
    <div class="facts" :class="'groups-' + summary.groups.length">
      <section v-for="group in summary.groups" :key="group.name">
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
              <CopyButton
                v-if="item.value && item.copy"
                :value="item.value"
                :label="item.label"
              />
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
        <div
          class="nodes"
          :class="{ inline: ['备份策略', '已加载节点'].includes(row.label) }"
        >
          <span class="node" v-for="(v, j) in row.values" :key="j">
            <Icon
              v-if="
                j &&
                ['网络归属', '集群与节点'].includes(row.label) &&
                v.type &&
                row.values[j - 1].type !== v.type
              "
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
  </section>
</template>

<style scoped>
.resource-summary {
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
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding: 17px 0;
  background: linear-gradient(104deg, #eff5ff, #f6f9ff);
  border: 1px solid #e4edfc;
  border-radius: 10px;
}
@container (min-width:801px) {
  .host-summary .metrics {
    grid-template-columns: 0.85fr 1.1fr 1.12fr 1.28fr;
  }
  .items-3 {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
.items-2 {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.metrics.items-1 {
  grid-template-columns: minmax(0, 1fr);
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
.identity dd,
.nodes,
.node,
.metrics dd > span {
  min-width: 0;
  overflow-wrap: anywhere;
}
.identifier {
  word-break: break-all;
}
.facts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  margin: 24px 0;
}
.groups-2 {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.groups-1 {
  grid-template-columns: minmax(0, 1fr);
}
.groups-1 .identity {
  grid-template-columns: repeat(3, minmax(0, 1fr));
  column-gap: 24px;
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
.node + .node:not(:has(svg)) {
  margin-left: 6px;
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
  .groups-1 section {
    grid-column: 1/-1;
  }
  .facts section:nth-child(2) {
    padding-right: 0;
  }
  .groups-3 section:last-child {
    grid-column: 1/-1;
    border-left: 0;
    padding: 16px 0 0;
    border-top: 1px solid var(--line);
  }
  .groups-1 .identity,
  .groups-3 section:last-child dl {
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
  .items-3 > div:first-child {
    grid-column: 1/-1;
  }
  .items-3 > div:nth-child(2) {
    border: 0;
  }
  .items-3 > div:nth-child(3) {
    border-left: 1px solid #d8e4f6;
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
  .groups-1 .identity,
  .groups-3 section:last-child dl {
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
  .nodes.inline {
    flex-direction: row;
  }
  .node + .node:not(:has(svg)) {
    margin-left: 0;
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
  .metrics > div + div,
  .items-3 > div:nth-child(3) {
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
  .resource-summary {
    padding: 14px 14px 0;
  }
}
</style>
