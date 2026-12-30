<script setup lang="ts">
import { onUnmounted, ref } from "vue";
import Icon from "./Icon.vue";
defineProps<{ value: string; label: string }>();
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
  <button
    type="button"
    class="copy"
    :aria-label="'复制' + label"
    :title="'复制' + label"
    @click="copy(value, label)"
  >
    <Icon name="copy" />
  </button>
  <Teleport to="body"
    ><div v-if="feedback" role="status" class="notice">
      {{ feedback }}
    </div></Teleport
  >
</template>
<style scoped>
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
</style>
