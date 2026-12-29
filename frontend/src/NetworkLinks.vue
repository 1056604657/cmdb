<script setup lang="ts">
import { useHighlight } from "./highlight";
const highlight = useHighlight();
import { ref, onMounted, onUnmounted, watch } from "vue";
import type { Route } from "./api";
const p = defineProps<{ paths: Route[] }>();
const svg = ref<SVGSVGElement>();
const lines = ref<
  {
    source: string;
    target: string;
    d: string;
    label: string;
    x: number;
    y: number;
    candidate: boolean;
  }[]
>([]);
let observer: ResizeObserver;
// Only connect adjacent, unobstructed cards. Dense layouts retain the named
// references instead of drawing through other resources.
function draw() {
  const root = svg.value!.parentElement!;
  const box = root.getBoundingClientRect();
  const scale = box.width / root.offsetWidth || 1;
  const cards = new Map(
    Array.from(
      root.querySelectorAll<HTMLElement>("[data-resource]"),
      (el) => [el.dataset.resource!, el.getBoundingClientRect()] as const,
    ),
  );
  const out: typeof lines.value = [];
  const used = new Set<string>();
  for (const { steps, title } of p.paths) {
    const nic = steps.find((n) => n.kind === "net.eni");
    if (!nic) continue;
    const host = steps.find((n) => n.kind === "compute.instance");
    const nat = steps.find((n) => n.kind === "net.nat");
    const mount = title === "网络归属";
    if (!mount && title !== "SNAT 候选" && title !== "DNAT 候选") continue;
    const from = mount ? host : nic,
      to = mount ? nic : nat;
    if (!from || !to || used.has(from.id) || used.has(to.id)) continue;
    const a = cards.get(from.id),
      b = cards.get(to.id);
    if (!a || !b || b.left - a.right < 48 * scale) continue;
    const ay = (a.top + a.bottom) / 2,
      by = (b.top + b.bottom) / 2;
    const x1 = (a.right - box.left) / scale,
      x2 = (b.left - box.left) / scale;
    const y1 = (ay - box.top) / scale,
      y2 = (by - box.top) / scale;
    const mid = (x1 + x2) / 2;
    if (
      [...cards.values()].some(
        (c) =>
          c !== a &&
          c !== b &&
          c.right > a.right &&
          c.left < b.left &&
          c.bottom > Math.min(ay, by) - 10 &&
          c.top < Math.max(ay, by) + 10,
      )
    )
      continue;
    out.push({
      source: from.id,
      target: to.id,
      d: "M" + x1 + " " + y1 + " H" + mid + " V" + y2 + " H" + x2,
      x: mid,
      y: (y1 + y2) / 2,
      label: mount ? "挂载" : "候选",
      candidate: !mount,
    });
    if (!mount) used.add(to.id);
    else used.add(from.id);
  }
  lines.value = out;
}
function observe() {
  observer.disconnect();
  const root = svg.value!.parentElement!;
  observer.observe(root);
  root
    .querySelectorAll("[data-resource]")
    .forEach((el) => observer.observe(el));
  draw();
}
onMounted(() => {
  observer = new ResizeObserver(draw);
  observe();
});
watch(() => p.paths, observe, { deep: true, flush: "post" });
onUnmounted(() => observer.disconnect());
</script>
<template>
  <svg ref="svg" aria-hidden="true">
    <g
      v-for="line in lines"
      :class="{ possible: line.candidate }"
      :data-highlight="
        highlight(line.source) &&
        (highlight(line.source) === 'muted' ||
        highlight(line.target) === 'muted'
          ? 'muted'
          : 'linked')
      "
    >
      <path :d="line.d" />
      <rect :x="line.x - 16" :y="line.y - 10" width="32" height="20" rx="4" />
      <text :x="line.x" :y="line.y + 4" text-anchor="middle">
        {{ line.label }}
      </text>
    </g>
  </svg>
</template>
<style scoped>
svg {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: 1;
}
g {
  color: #186a86;
}
path {
  fill: none;
  stroke: currentColor;
  stroke-width: 1.6;
}
.possible {
  color: #a26109;
}
.possible path {
  stroke-dasharray: 4 3;
}
rect {
  fill: white;
  stroke: currentColor;
  stroke-width: 0.6;
}
text {
  fill: currentColor;
  font-size: 11px;
}
@container (max-width:760px) {
  svg {
    display: none;
  }
}
</style>
