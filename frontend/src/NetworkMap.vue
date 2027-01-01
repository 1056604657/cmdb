<script setup lang="ts">
import { useHighlight } from "./highlight";
const highlight = useHighlight();
import HostJourney from "./HostJourney.vue";
import FlowBoard from "./FlowBoard.vue";
import { portReview } from "./portReview";
import { computed, ref } from "vue";
import type { Asset } from "./api";
import { networkModel, networkTitles } from "./network";
import NetworkZone from "./NetworkZone.vue";
import NetworkLinks from "./NetworkLinks.vue";
import Icon from "./Icon.vue";
import { kinds } from "./labels";
const p = defineProps<{ asset: Asset; pending?: boolean }>();
const emit = defineEmits<{ jump: [string]; load: [string] }>();
const model = computed(() => networkModel(p.asset.paths || [], p.asset));
const more = computed(() =>
  networkTitles.filter(
    (title) =>
      (p.asset.path_counts?.[title] || 0) >
      (p.asset.paths || []).filter((r) => r.title === title).length,
  ),
);
const host = computed(() => p.asset.kind === "compute.instance");
const showTechnical = ref(false);
const technical = computed(() => !host.value || showTechnical.value);
const checks = computed(() => portReview(p.asset));
const unfolded = ref(new Set<string>());
const expanded = ref(new Set<string>());
const groups = computed(() =>
  [
    {
      key: "guard",
      name: "网关与防火墙",
      icon: "shield",
      items: model.value.guards,
    },
    {
      key: "security",
      name: "安全组与子网 ACL",
      icon: "shield",
      items: model.value.protection,
    },
    {
      key: "exit",
      name: "路由与地址转换",
      icon: "arrow",
      items: model.value.routing,
    },
  ].filter((g) => g.items.length),
);
</script>
<template>
  <div class="architecture">
    <nav v-if="host" class="mode" aria-label="网络图视角">
      <button :aria-pressed="!technical" @click="showTechnical = false">
        访问路径
      </button>
      <button :aria-pressed="technical" @click="showTechnical = true">
        技术架构
      </button>
    </nav>
    <div
      v-if="
        host &&
        !asset.graph_pending &&
        asset.path_counts?.['周边网络'] === undefined
      "
      class="checks"
    >
      当前批次没有记录周边网络检查结果。重新采集这个账号和地域后可查看入口防护和跨网连接。
    </div>
    <div v-if="more.length || asset.network_gaps?.length" class="checks">
      <div v-if="asset.network_gaps?.length">
        本批次采集失败 · {{ asset.network_gaps.join("、") }}，相关路径可能不全。
      </div>
      <div v-if="more.length">
        还有路径未加载
        <button
          class="reveal"
          v-for="title in more"
          :key="title"
          @click="emit('load', title)"
        >
          加载更多{{ title }}（{{
            asset.paths?.filter((p) => p.title === title).length
          }}
          / {{ asset.path_counts?.[title] }}）
        </button>
      </div>
    </div>
    <HostJourney
      v-if="!technical"
      :key="asset.id"
      :asset="asset"
      :model="model"
      :pending="pending"
      @jump="emit('jump', $event)"
    />
    <div v-if="technical" class="guide">
      <b>网络架构</b> 边框表示包含关系 · 点击资源预览配置
      <span>虚线框为候选配置，实际流量待核实</span>
    </div>
    <FlowBoard
      v-if="technical"
      :paths="asset.paths || []"
      @jump="emit('jump', $event)"
    />
    <details v-if="!pending && checks.length" class="checks">
      <summary>
        端口核查 · {{ checks.length }} 项 ·
        {{ checks.find((x) => x.includes("未见同端口")) || checks[0] }}
      </summary>
      <p v-for="note in checks" :key="note">{{ note }}</p>
      <small
        >仅比对当前已加载的端口号码。目标网卡不明确时合并主机已关联的入站规则。需另核对协议、来源、动作、优先级和实际可达性。</small
      >
    </details>
    <div
      v-if="technical"
      class="layout"
      :class="{ wide: !model.routing.length }"
    >
      <NetworkLinks :paths="asset.paths || []" />
      <div class="zones">
        <NetworkZone
          v-for="item in [...model.roots, ...model.unplaced]"
          :key="item.node.id"
          :item="item"
          :focus="asset.id"
          @jump="emit('jump', $event)"
        />
      </div>
      <div
        v-for="group in groups"
        :key="group.key"
        :class="['panel', group.key, { unfolded: unfolded.has(group.key) }]"
      >
        <strong><Icon :name="group.icon" />{{ group.name }}</strong>
        <button
          v-if="group.key !== 'guard'"
          class="compact"
          :aria-expanded="unfolded.has(group.key)"
          @click="
            unfolded.has(group.key)
              ? unfolded.delete(group.key)
              : unfolded.add(group.key)
          "
        >
          {{ unfolded.has(group.key) ? "收起" : "查看" }}
          {{ group.items.length }} 项配置
        </button>
        <div class="cards">
          <button
            v-for="{ node, labels, candidate } in group.items.slice(
              0,
              expanded.has(group.key) ? undefined : 4,
            )"
            :key="node.id"
            :data-resource="node.id"
            :data-highlight="highlight(node.id)"
            :class="{ candidate }"
            @click="emit('jump', node.id)"
          >
            <span
              >{{ kinds[node.kind] }} <b>{{ node.name }}</b></span
            >
            <small v-for="label in labels">{{ label }}</small>
            <small v-if="node.note">{{ node.note }}</small>
            <small v-if="node.warning">△ {{ node.warning }}</small>
          </button>
        </div>
        <button
          class="reveal"
          v-if="group.items.length > 4"
          @click="
            expanded.has(group.key)
              ? expanded.delete(group.key)
              : expanded.add(group.key)
          "
        >
          {{
            expanded.has(group.key)
              ? "收起"
              : "展开其余 " + (group.items.length - 4) + " 项"
          }}
        </button>
      </div>
    </div>
    <div class="foot" v-if="technical">
      <span v-if="model.guards.length"
        >防护对象来自网关配置，候选表示当前主机与网关的关联尚未确认。</span
      >
      <span v-else
        >已加载的路径中没有关联的网关防火墙记录，无法判断是否启用。</span
      >
    </div>
  </div>
</template>
<style scoped>
.mode {
  display: flex;
  gap: 4px;
  width: fit-content;
  padding: 3px;
  background: #e6eef9;
  border-radius: 8px;
}
.mode button {
  padding: 7px 16px;
  color: #455d81;
  font-size: 13px;
  border-radius: 6px;
}
.mode button[aria-pressed="true"] {
  background: white;
  color: #2055ba;
  box-shadow: 0 1px 4px #1e426c20;
}
.checks {
  margin-top: 10px;
  background: #fff8e9;
  border: 1px solid #ecd9b0;
  color: #794a0d;
  padding: 12px;
  font-size: 13px;
  border-radius: 8px;
}
.checks summary {
  cursor: pointer;
}
.reveal {
  margin-top: 10px;
  color: #1959aa;
}
.architecture {
  overflow-wrap: anywhere;
  border: 1px solid #d8e3ef;
  border-radius: 12px;
  background:
    radial-gradient(#dae6f3 0.8px, transparent 0.8px) 0 0/16px 16px,
    #f8fbff;
  padding: 18px;
}
.guide,
.foot {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  font-size: 12px;
  color: #506782;
}
.guide b {
  color: var(--fg);
  font-size: 16px;
}
.guide span {
  margin-left: auto;
  color: #915207;
}
.foot {
  margin-top: 14px;
}
.foot button {
  color: #2055ba;
  text-decoration: underline;
}
.layout {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
  gap: 14px;
  column-gap: 60px;
  margin-top: 14px;
  align-items: start;
}
.zones {
  display: grid;
  gap: 10px;
  align-self: center;
  min-width: 0;
}
.panel {
  border: 1px solid #d0dceb;
  border-radius: 10px;
  padding: 12px;
  background: #f1f5fa;
  min-width: 0;
}
.guard {
  grid-column: 1/-1;
  grid-row: 1;
  color: #21579b;
}
.security {
  grid-column: 1/-1;
  color: #6944a2;
  background: #f6f3fd;
  border-color: #ded4f1;
}
.exit {
  grid-column: 2;
  grid-row: 1 / span 2;
  color: #245279;
}
.layout:has(.guard) .exit {
  grid-row: 2 / span 2;
}
.layout:has(.exit) .security {
  grid-column: 1;
}
.layout.wide {
  grid-template-columns: minmax(0, 1fr);
}
strong {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 14px;
}
.cards {
  display: grid;
  gap: 8px;
  margin-top: 9px;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 195px), 1fr));
}
.exit .cards {
  grid-template-columns: 1fr;
}
.cards button {
  background: white;
  border: 1px solid #cbd8e8;
  border-radius: 7px;
  padding: 10px 12px;
  flex-direction: column;
  gap: 4px;
  text-align: left;
  align-items: flex-start;
  justify-content: flex-start;
  font-size: 12px;
}
.cards button.candidate {
  border: 1px dashed #c78a34;
  background: #fffaf0;
  color: #865005;
}
.cards button:hover {
  outline: 2px solid #5199ef;
}
.cards b {
  color: var(--fg);
  margin-left: 4px;
  font-size: 14px;
}
.cards small {
  font-size: 12px;
  color: #465a74;
}
.compact {
  display: none;
}
@container (max-width:760px) {
  .panel .compact {
    display: block;
    color: #1959aa;
    padding: 8px 0;
  }
  .panel:not(.unfolded).security .cards,
  .panel:not(.unfolded).exit .cards button:not(:first-child),
  .panel:not(.unfolded) .reveal {
    display: none;
  }

  .architecture {
    padding: 10px;
  }
  .layout {
    display: flex;
    flex-direction: column;
    align-items: stretch;
  }
  .zones {
    align-self: stretch;
  }
  .guard {
    order: 0;
  }
  .guide span {
    margin: 0;
  }
  .guide {
    gap: 4px;
  }
  .guide b {
    width: 100%;
  }
}
</style>
