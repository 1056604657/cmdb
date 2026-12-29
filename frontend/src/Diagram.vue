<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from "vue";
const props = defineProps<{ title: string; tone?: string; fluid?: boolean }>();
const frame = ref<HTMLElement>(),
  paper = ref<HTMLElement>();
const full = ref(false),
  factor = ref(0),
  width = ref(0),
  height = ref(0),
  available = ref(0);
const mobile = computed(() => available.value <= 960);
const scale = computed(
  () =>
    factor.value ||
    (mobile.value || props.fluid || !available.value
      ? 1
      : Math.min(1, available.value / Math.max(width.value, 1))),
);
function measure() {
  if (!frame.value || !paper.value) return;
  available.value = frame.value.clientWidth;
  width.value = paper.value.offsetWidth;
  height.value = paper.value.offsetHeight;
}
function reset() {
  factor.value = 0;
  nextTick(() => {
    measure();
    frame.value?.scrollTo(0, 0);
  });
}
function zoom(change: number) {
  const el = frame.value;
  if (!el) return;
  const before = scale.value;
  factor.value = Math.max(0.15, Math.min(3, before * change));
  const ratio = scale.value / before;
  const x = (el.scrollLeft + el.clientWidth / 2) * ratio - el.clientWidth / 2;
  const y = (el.scrollTop + el.clientHeight / 2) * ratio - el.clientHeight / 2;
  nextTick(() => el.scrollTo(x, y));
}
let drag: { x: number; y: number; l: number; t: number } | undefined;
function start(e: PointerEvent) {
  if (
    e.button !== 0 ||
    e.pointerType !== "mouse" ||
    (e.target as Element).closest("button,summary,input,select")
  )
    return;
  const el = frame.value!;
  el.setPointerCapture(e.pointerId);
  drag = { x: e.clientX, y: e.clientY, l: el.scrollLeft, t: el.scrollTop };
}
function move(e: PointerEvent) {
  if (drag)
    frame.value?.scrollTo(
      drag.l + drag.x - e.clientX,
      drag.t + drag.y - e.clientY,
    );
}
function escape(e: KeyboardEvent) {
  if (e.key === "Escape") full.value = false;
}
let observer: ResizeObserver;
onMounted(() => {
  observer = new ResizeObserver(measure);
  observer.observe(frame.value!);
  observer.observe(paper.value!);
  measure();
  window.addEventListener("keydown", escape);
});
onUnmounted(() => {
  observer.disconnect();
  window.removeEventListener("keydown", escape);
});
watch(full, reset);
</script>
<template>
  <Teleport to="body" :disabled="!full">
    <div
      class="diagram"
      :class="{ expanded: full, fluid: props.fluid && !factor }"
      :style="full ? { '--tone': props.tone || '#2460bc', '--w': '140px' } : {}"
    >
      <div class="controls">
        <b v-if="full">{{ title }}</b><small>拖动画布</small>
        <button aria-label="缩小" @click="zoom(0.8)">−</button
        ><span>{{ Math.round(scale * 100) }}%</span
        ><button aria-label="放大" @click="zoom(1.25)">＋</button>
        <button @click="reset">适应宽度</button
        ><button @click="full = !full">{{ full ? "退出全屏" : "全屏" }}</button>
      </div>
      <div
        ref="frame"
        class="viewport"
        tabindex="0"
        :aria-label="title + '画布'"
        @pointerdown="start"
        @pointermove="move"
        @lostpointercapture="drag = undefined"
        @click="
          ($event.target as Element).closest(
            '.vertex,.point,[data-resource]',
          ) && (full = false)
        "
      >
        <div
          class="bounds"
          :style="{
            width: width * scale + 'px',
            height: height * scale + 'px',
          }"
        >
          <div
            ref="paper"
            class="paper"
            :style="{
              width: mobile || props.fluid ? available + 'px' : 'max-content',
              transform: 'scale(' + scale + ')',
            }"
          >
            <slot />
          </div>
        </div>
      </div></div
  ></Teleport>
</template>
<style scoped>
.diagram {
  min-width: 0;
  container-type: inline-size;
}
.expanded {
  position: fixed;
  inset: 0;
  padding: 16px;
  background: #f6faff;
  z-index: 1000;
  display: flex;
  flex-direction: column;
  overscroll-behavior: contain;
}
.controls {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #456;
  margin-bottom: 8px;
  justify-content: flex-end;
}
.controls b {
  margin-right: auto;
}
.controls button {
  background: white;
  border: 1px solid #c4d7ea;
  color: #164b87;
  padding: 6px 9px;
  border-radius: 6px;
}
.viewport {
  overflow: auto;
  cursor: grab;
  user-select: none;
  max-height: 65vh;
  overscroll-behavior-x: contain;
}
.fluid:not(.expanded) .viewport {
  max-height: none;
}
.expanded .viewport {
  max-height: none;
  flex: 1;
}
.viewport:active {
  cursor: grabbing;
}
.bounds {
  overflow: clip;
  position: relative;
  margin: auto;
}
.paper {
  position: absolute;
  top: 0;
  left: 0;
  transform-origin: top left;
  padding: 4px;
}
@container (max-width:960px) {
  .controls small {
    display: none;
  }
  .viewport {
    max-height: 68vh;
  }
  .controls button {
    min-height: 34px;
  }
}
</style>
