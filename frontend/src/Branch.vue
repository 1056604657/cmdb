<script setup lang="ts">
import { useHighlight } from "./highlight";
const highlight = useHighlight();
import { computed, ref } from "vue";
import type { Step } from "./api";
import { kinds } from "./labels";
import Icon from "./Icon.vue";
const p = defineProps<{ routes: Step[][]; focus: string }>();
const emit = defineEmits<{ jump: [string] }>();
const closed = ref(new Set<string>());
const limit = ref(6);
const branches = computed(() => {
  const groups = new Map<string, { node: Step; children: Step[][] }>();
  for (const [node, ...tail] of p.routes) {
    const key = node.id + "|" + node.via;
    let entry = groups.get(key);
    if (!entry) {
      entry = { node, children: [] };
      groups.set(key, entry);
    }
    if (tail.length) entry.children.push(tail);
  }
  return Array.from(groups.values());
});
const icons: Record<string, string> = {
  compute: "server",
  policy: "shield",
  storage: "disk",
  lb: "graph",
  net: "cloud",
  k8s: "stack",
};
</script>
<template>
  <div class="fork">
    <div
      v-for="{ node, children } in branches.slice(0, limit)"
      :key="node.id + node.via"
      class="limb"
    >
      <div v-if="node.via" class="via" :class="{ inferred: node.inferred }">
        <span>{{ node.via }}</span><i />
      </div>
      <div class="unit">
        <button
          class="vertex"
          :data-highlight="highlight(node.id)"
          :class="{ focus: focus === node.id, warned: node.warning }"
          @click="emit('jump', node.id)"
        >
          <span
            ><Icon :name="icons[node.kind.split('.')[0]] || 'box'" />{{
              kinds[node.kind] || node.kind
            }}</span
          >
          <strong>{{ node.name }}</strong>
          <small v-if="node.note">{{ node.note }}</small>
          <em v-if="node.warning">△ {{ node.warning }}</em>
        </button>
        <button
          class="collapse"
          v-if="children.length > 1"
          :aria-expanded="!closed.has(node.id)"
          @click="
            closed.has(node.id) ? closed.delete(node.id) : closed.add(node.id)
          "
        >
          {{ closed.has(node.id) ? "展开" : "收起" }} · {{ children.length }}
        </button>
      </div>
      <Branch
        v-if="children.length && !closed.has(node.id)"
        :routes="children"
        :focus="focus"
        @jump="emit('jump', $event)"
      />
    </div>
    <button
      v-if="branches.length > limit"
      class="more-branches"
      @click="limit += 12"
    >
      展开同级资源 · 还有 {{ branches.length - limit }} 项
    </button>
  </div>
</template>
<style scoped>
.more-branches {
  color: #1758ac;
  background: #edf5ff;
  padding: 8px;
  border-radius: 8px;
  font-size: 12px;
}
.vertex[data-highlight="muted"] {
  opacity: 0.4;
}
.vertex[data-highlight="linked"] {
  border-color: #137bbc;
}
.vertex[data-highlight="selected"] {
  outline: 3px solid #008d83;
}
.fork {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
}
.limb {
  display: flex;
  align-items: center;
  position: relative;
  padding: 6px 0;
}
.vertex {
  display: block;
  width: var(--w);
  border: 1px solid #c8d6e6;
  border-radius: 9px;
  box-shadow: 0 3px 5px #15365c09;
  background: white;
  padding: 12px 6px;
  text-align: center;
  overflow-wrap: anywhere;
  font-size: 13px;
  line-height: 1.45;
}
.vertex span {
  display: flex;
  justify-content: center;
  align-items: center;
  color: var(--tone);
  font-size: 12px;
  gap: 3px;
}
.vertex svg {
  width: 15px;
  height: 15px;
}
.vertex strong {
  display: block;
  margin-top: 6px;
}
.vertex small {
  font-size: 12px;
  margin-top: 5px;
  color: #526888;
  display: block;
}
.vertex.focus {
  background: #2156bd;
  color: white;
  border-color: #1749ac;
}
.focus span,
.focus small {
  color: #ecf7ff;
}
.vertex:hover:not(.focus) {
  color: var(--fg);
  outline: 2px solid #699ae4;
  outline-offset: 2px;
}
.via {
  width: 68px;
  position: relative;
  color: #405976;
  font-size: 12px;
}
.via span {
  position: absolute;
  bottom: 4px;
  left: 0;
  width: 100%;
  text-align: center;
}
.via i {
  display: block;
  height: 1.5px;
  background: var(--tone);
}
.via i:after {
  content: "";
  position: absolute;
  right: 0;
  top: -3.5px;
  border: 4px solid transparent;
  border-left: 6px solid var(--tone);
  border-right: 0;
}
.fork .fork > .limb:not(:only-child):before {
  content: "";
  position: absolute;
  left: 10px;
  top: 0;
  bottom: 0;
  width: 1.5px;
  background: var(--tone);
}
.fork .fork > .limb:first-child:before {
  top: 50%;
}
.fork .fork > .limb:last-child:before {
  bottom: 50%;
}
.fork .fork > .limb:not(:only-child) > .via i {
  margin-left: 10px;
}
.fork .fork > .limb:not(:only-child) > .via span {
  left: 6px;
}
.unit:has(+ .fork > .limb:nth-child(2)) {
  position: relative;
}
.unit:has(+ .fork > .limb:nth-child(2)):after {
  content: "";
  position: absolute;
  left: 100%;
  top: 50%;
  height: 1.5px;
  width: 12px;
  background: var(--tone);
}
.unit {
  text-align: center;
  flex-shrink: 0;
}
.collapse {
  display: block;
  margin: 5px auto 0;
  font-size: 11px;
  color: #4b6388;
}
.via.inferred i {
  height: 0;
  border-top: 2px dashed var(--tone);
  background: none;
}
.warned {
  border-color: #c44c29;
}
.vertex em {
  display: block;
  color: #9a3d20;
  background: #fff0e6;
  border-radius: 4px;
  font-size: 11px;
  font-style: normal;
  padding: 3px;
  margin-top: 5px;
}
@container (max-width: 960px) {
  .fork,
  .limb {
    display: block;
    width: 100%;
    padding: 0;
  }
  .unit {
    width: 100%;
  }
  .vertex {
    width: 100%;
    text-align: left;
    padding: 9px 14px;
  }
  .vertex span {
    justify-content: flex-start;
  }
  .vertex strong,
  .vertex small {
    margin-top: 2px;
  }
  .fork .fork {
    padding-left: 10px;
  }
  .fork .fork > .limb:not(:only-child):before,
  .unit:after {
    display: none;
  }
  .via {
    width: 100%;
    height: 36px;
    display: flex;
    align-items: center;
  }
  .via span,
  .fork .fork > .limb:not(:only-child) > .via span {
    bottom: 8px;
    text-align: left;
    left: 22px;
    width: auto;
  }
  .via i {
    width: 36px;
    position: absolute;
    transform: rotate(90deg);
    left: -8px;
    margin: 0 !important;
  }
}
</style>
