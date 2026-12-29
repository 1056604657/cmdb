<script setup lang="ts">
import { computed, ref } from "vue";
import type { Route, Step } from "./api";
import { kinds } from "./labels";
import { useHighlight } from "./highlight";
const props = defineProps<{ paths: Route[]; account?: boolean }>();
const emit = defineEmits<{ jump: [string] }>();
const highlight = useHighlight();
const expanded = ref(new Set<string>());
const opened = ref(new Set<string>());
function summary(r: Route) {
  const start = r.steps[0],
    end = r.steps[r.steps.length - 1];
  return (
    (r.title.endsWith("候选") ? "待核实 · " : "") +
    (start.kind === "net.eip" ? start.note || start.name : start.name) +
    " → " +
    end.name
  );
}
const focus = ref("");
const groups = computed(() => {
  const groups = new Map<string, Route[]>();
  const forwarding = new Set(
    props.paths
      .filter((p) => p.title === "负载转发")
      .map((p) => p.steps[0]?.id),
  );
  for (const p of props.paths) {
    if (p.title === "公网绑定" && forwarding.has(p.steps[0]?.id)) continue;
    const name = (
      {
        公网绑定: "公网绑定",
        负载转发: "负载转发",
        "DNAT 候选": "入站转换",
        路由配置: "出站路由",
        路由候选: "出站路由",
        "SNAT 候选": "出站转换",
        边界防护: "防火墙关联",
        地址转换: "网关规则",
      } as Record<string, string>
    )[p.title];
    if (!name || p.steps.length < 2) continue;
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name)!.push(p);
  }
  return [
    "公网绑定",
    "负载转发",
    "入站转换",
    "出站路由",
    "出站转换",
    "防火墙关联",
    "网关规则",
  ].flatMap((name) => {
    const rows = groups.get(name);
    if (!rows) return [];
    const ordered = focus.value
      ? rows.slice().sort((a, b) => Number(has(b)) - Number(has(a)))
      : rows;
    return [{ name, rows: ordered, total: rows.length }];
  });
});
const has = (p: Route) => p.steps.some((s) => s.id === focus.value);
function select(n: Step) {
  if (props.account) focus.value = n.id;
  emit("jump", n.id);
}
const shared = computed(() => {
  const byNat = new Map<string, { gateway: Step; hosts: Map<string, Step> }>();
  for (const p of props.paths) {
    if (!["路由配置", "路由候选", "SNAT 候选"].includes(p.title)) continue;
    const gateway = p.steps.find((n) => n.kind === "net.nat"),
      host = p.steps.find((n) => n.kind === "compute.instance");
    if (!host || !gateway) continue;
    if (!byNat.has(gateway.id))
      byNat.set(gateway.id, { gateway, hosts: new Map() });
    byNat.get(gateway.id)!.hosts.set(host.id, host);
  }
  return [...byNat.values()].filter((g) => g.hosts.size > 1);
});
</script>
<template>
  <div class="flowboard" v-if="groups.length">
    <div class="legend">
      <b>{{ account ? "地域网络全景" : "入口与出口" }}</b><span
        >→ 配置方向　┄ 候选关联　· 防护关系不代表流量经过</span
      ><button v-if="focus" @click="focus = ''">清除高亮 ×</button>
    </div>
    <div
      v-for="g in groups"
      :key="g.name"
      class="lane"
      :class="{ open: opened.has(g.name) }"
    >
      <button
        class="brief"
        :aria-expanded="opened.has(g.name)"
        @click="opened.has(g.name) ? opened.delete(g.name) : opened.add(g.name)"
      >
        <b>{{ g.name }} · {{ g.total }} 条</b
        ><span>{{ opened.has(g.name) ? "收起 −" : "展开 ＋" }}</span
        ><small>{{ summary(g.rows[0]) }}</small>
      </button>
      <div class="head">
        <strong>{{ g.name }}</strong><span>{{ g.total }} 条</span>
        <button
          v-if="g.total > 1"
          @click="
            expanded.has(g.name)
              ? expanded.delete(g.name)
              : expanded.add(g.name)
          "
        >
          {{
            expanded.has(g.name) ? "收起" : "展开其余 " + (g.total - 1) + " 条"
          }}
        </button>
      </div>
      <div
        class="flow"
        v-for="(r, i) in g.rows.slice(0, expanded.has(g.name) ? undefined : 1)"
        :key="i"
        :class="{ dim: focus && !has(r), possible: r.title.endsWith('候选') }"
      >
        <small v-if="r.title.endsWith('候选')" class="candidate">待核实</small>
        <template v-for="(s, j) in r.steps" :key="s.id + j">
          <span v-if="j" class="arrow" :class="{ dashed: s.inferred }"
            >{{ s.via }}<i
          /></span>
          <button
            class="point"
            :data-highlight="highlight(s.id)"
            :class="{ picked: s.id === focus }"
            @click="select(s)"
          >
            <small>{{ kinds[s.kind] || s.kind }}</small><b>{{ s.name }}</b
            ><span v-if="s.note">{{ s.note }}</span
            ><em v-if="s.warning">△ {{ s.warning }}</em>
          </button>
        </template>
      </div>
    </div>
    <template v-if="account"
      ><details v-for="{ gateway, hosts } in shared" :key="gateway.id">
        <summary>
          共用出口核查 · {{ gateway.name }} · 已加载
          {{ hosts.size }} 台关联主机（含候选）
        </summary>
        <button
          v-for="host in hosts.values()"
          :key="host.id"
          @click="select(host)"
        >
          {{ host.name }}
        </button>
      </details></template
    >
  </div>
</template>
<style scoped>
.flowboard {
  container-type: inline-size;
  background: #f7faff;
  border: 1px solid #d7e4f5;
  border-radius: 12px;
  padding: 12px;
  color: #1d385f;
  min-width: 0;
  margin-top: 12px;
}
.legend,
.head {
  display: flex;
  gap: 9px;
  align-items: center;
  flex-wrap: wrap;
  font-size: 12px;
  color: #536984;
}
.legend b {
  font-size: 15px;
  color: #193a63;
}
.head strong {
  font-size: 13px;
  color: #175c81;
}
.lane,
details {
  border-top: 1px solid #d9e4ef;
  margin-top: 9px;
  padding-top: 9px;
}
.head button,
.legend button,
details button {
  margin-left: auto;
  color: #145ab8;
  padding: 4px;
}
.flow {
  display: flex;
  align-items: center;
  margin-top: 7px;
  gap: 3px;
  position: relative;
}
.point {
  min-width: 0;
  flex: 1;
  max-width: 220px;
  align-self: stretch;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: flex-start;
  text-align: left;
  gap: 3px;
  background: white;
  padding: 8px;
  border: 1px solid #bed4ec;
  border-radius: 8px;
  overflow-wrap: anywhere;
  font-size: 12px;
  line-height: 1.4;
  white-space: normal;
}
.point small,
.point span {
  font-size: 11px;
  color: #446184;
}
.point b {
  color: #173e65;
}
.point:hover,
.picked {
  outline: 2px solid #2882d4;
}
.dim {
  opacity: 0.48;
}
.arrow {
  font-size: 11px;
  color: #256996;
  flex: 0 0 45px;
  text-align: center;
}
.arrow i {
  display: block;
  border-top: 1px solid;
  position: relative;
  margin: 4px 0 12px;
}
.arrow i:after {
  content: "";
  position: absolute;
  right: 0;
  top: -4px;
  border-left: 6px solid;
  border-block: 3px solid transparent;
}
.dashed i {
  border-top-style: dashed;
}
.dashed,
.candidate,
em {
  color: #985000;
}
.candidate {
  font-size: 11px;
  writing-mode: vertical-rl;
  letter-spacing: 2px;
}
.possible .point {
  border-color: #deb874;
}
details {
  font-size: 13px;
}
summary {
  cursor: pointer;
}
.brief {
  display: none;
}
@container (max-width:955px) {
  .brief {
    display: grid;
    grid-template-columns: 1fr auto;
    align-items: center;
    gap: 4px;
    padding: 3px 0;
    color: #15588d;
    width: 100%;
    font-size: 13px;
    text-align: left;
  }
  .brief small {
    grid-column: 1/-1;
    color: #435d78;
    font-size: 12px;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .lane:not(.open) .flow,
  .lane:not(.open) .head,
  .head strong,
  .head span {
    display: none;
  }

  .flow {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0;
  }
  .point {
    max-width: none;
    width: 100%;
    display: grid;
    grid-template-columns: 85px minmax(0, 1fr);
    padding: 6px 9px;
    align-items: center;
  }
  .point span,
  .point em {
    grid-column: 2;
  }
  .candidate {
    writing-mode: horizontal-tb;
  }
  .arrow {
    text-align: left;
    padding-left: 39px;
    line-height: 23px;
    position: relative;
  }
  .arrow i {
    position: absolute;
    left: 10px;
    top: 11px;
    width: 20px;
    transform: rotate(90deg);
    margin: 0;
  }
}
</style>
