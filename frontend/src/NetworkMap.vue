<script setup lang="ts">
import { useHighlight } from "./highlight";
const highlight = useHighlight();
import { computed } from "vue";
import type { Asset } from "./api";
import { networkModel, networkTitles } from "./network";
import NetworkZone from "./NetworkZone.vue";
import NetworkLinks from "./NetworkLinks.vue";
import Icon from "./Icon.vue";
import { kinds } from "./labels";
const p = defineProps<{ asset: Asset }>();
const emit = defineEmits<{ jump: [string]; load: [string] }>();
const model = computed(() => networkModel(p.asset.paths || []));
const more = computed(() =>
  networkTitles.filter(
    (title) =>
      (p.asset.path_counts?.[title] || 0) >
      (p.asset.paths || []).filter((r) => r.title === title).length,
  ),
);
const groups = computed(() =>
  [
    {
      key: "entry",
      name: "公网绑定与转发",
      icon: "graph",
      items: model.value.ingress,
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
    <div class="guide">
      <b>网络架构</b> 边框表示包含关系 · 点击资源预览配置
      <span>虚线框为候选配置，实际流量待核实</span>
    </div>
    <div class="layout" :class="{ wide: !model.routing.length }">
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
        :class="['panel', group.key]"
      >
        <strong><Icon :name="group.icon" />{{ group.name }}</strong>
        <div class="cards">
          <button
            v-for="{ node, labels, candidate } in group.items"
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
      </div>
    </div>
    <div class="foot">
      独立云防火墙尚未采集，无法判断是否启用。<button
        v-for="title in more"
        @click="emit('load', title)"
      >
        加载更多{{ title }}
      </button>
    </div>
  </div>
</template>
<style scoped>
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
.entry {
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
.layout:has(.entry) .exit {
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
@container (max-width:760px) {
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
  .entry {
    order: -1;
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
