<script setup lang="ts">
import { useHighlight } from "./highlight";
const highlight = useHighlight();
import type { Placement } from "./network";
import { kinds } from "./labels";
import Icon from "./Icon.vue";
defineProps<{ item: Placement; focus: string }>();
const emit = defineEmits<{ jump: [string] }>();
</script>
<template>
  <div
    class="place"
    :class="item.node.kind.split('.')[1]"
    :data-zone="item.node.kind"
  >
    <button
      :class="{ chosen: item.node.id === focus }"
      @click="emit('jump', item.node.id)"
      :data-resource="item.node.id"
      :data-highlight="highlight(item.node.id)"
    >
      <Icon
        :name="
          item.node.kind === 'net.vpc'
            ? 'cloud'
            : item.node.kind === 'net.subnet'
              ? 'graph'
              : item.node.kind === 'net.eni'
                ? 'stack'
                : 'server'
        "
      />
      <span
        >{{
          item.primary
            ? "主网卡"
            : item.node.kind === "net.vpc"
              ? "VPC"
              : kinds[item.node.kind]
        }}
        <b>{{ item.node.name }}</b></span
      >
      <small v-if="item.node.note">{{ item.node.note }}</small>
      <small v-for="link in item.links">{{ link }}</small>
      <small v-if="item.node.warning">△ {{ item.node.warning }}</small>
    </button>
    <div v-if="item.children.length" class="inside">
      <NetworkZone
        v-for="child in item.children"
        :key="child.node.id"
        :item="child"
        :focus="focus"
        @jump="emit('jump', $event)"
      />
    </div>
  </div>
</template>
<style scoped>
.place {
  border: 1px solid #c5d4e8;
  background: white;
  border-radius: 10px;
  min-width: 0;
}
.vpc,
.subnet {
  grid-column: 1/-1;
  padding: 14px;
  background: #edf4ff;
  border: 1.5px solid #7ca5e4;
  color: #21579b;
}
.subnet {
  background: #e6f8f6;
  border-color: #59b6ad;
  color: #096a65;
}
.inside {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 165px), 1fr));
  gap: 10px;
  margin-top: 12px;
}
button {
  width: 100%;
  height: 100%;
  padding: 15px 10px;
  flex-direction: column;
  gap: 4px;
  border-radius: 8px;
  font-size: 12px;
  color: #395575;
}
button.chosen {
  background: #2055ba;
  color: white;
}
button:hover {
  outline: 2px solid #5199ef;
}
.vpc > button,
.subnet > button {
  height: auto;
  padding: 2px;
  flex-direction: row;
  justify-content: flex-start;
  flex-wrap: wrap;
  color: inherit;
  gap: 7px;
  text-align: left;
}
svg {
  width: 20px;
  height: 20px;
}
b {
  display: block;
  font-size: 15px;
}
.vpc > button b,
.subnet > button b {
  display: inline;
  margin-left: 4px;
}
small {
  font-size: 12px;
  color: inherit;
}
@container (max-width:550px) {
  .vpc,
  .subnet {
    padding: 9px;
  }
}
@container (min-width:900px) {
  .subnet > .inside:has(> .instance:first-child + .eni:last-child) {
    column-gap: 52px;
  }
}
</style>
