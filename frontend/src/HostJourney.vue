<script setup lang="ts">
import { computed, ref, shallowReactive, watch, onUnmounted } from "vue";
import { api, type Asset, type Step, type Route } from "./api";
import { useHighlight } from "./highlight";
import { networkModel } from "./network";
import NetworkZone from "./NetworkZone.vue";
import { kinds } from "./labels";
import Icon from "./Icon.vue";

const props = defineProps<{
  asset: Asset;
  model: ReturnType<typeof networkModel>;
}>();
const emit = defineEmits<{ jump: [string] }>();
const highlight = useHighlight();
const incoming = ref(0),
  outgoing = ref(0);
const paths = computed(() => props.asset.paths || []);
const contains = (r: Route, id: string) => r.steps.some((n) => n.id === id);
const find = (r: Route | undefined, kind: string) =>
  r?.steps.find((n) => n.kind === kind);
const collect = (titles: string[]) =>
  titles.flatMap((t) =>
    paths.value.filter((r) => r.title === t && contains(r, props.asset.id)),
  );
const entries = computed(() => collect(["负载转发", "公网绑定", "DNAT 候选"]));
const exits = computed(() => collect(["路由配置", "路由候选", "SNAT 候选"]));
const entry = computed(() => entries.value[incoming.value]);
const exit = computed(() => exits.value[outgoing.value]);
const roles: Record<string, string> = {
  "net.eip": "公网地址 · 外部访问的入口",
  "lb.instance": "负载均衡 LB · 分配请求",
  "lb.listener": "监听器 · 接收指定端口的请求",
  "lb.rule": "转发规则 · 按访问条件分流",
  "lb.group": "服务器组 · 选择处理请求的机器",
  "lb.ip_group": "IP 组 · 选择目标地址",
  "lb.member": "后端目标 · 交给服务器处理",
  "lb.ip_member": "后端目标 · 交给指定地址",
  "net.route_table": "路由表 · 决定下一站",
  "net.route": "路由规则 · 匹配目的地址",
  "net.snat": "出站转换 SNAT · 替换来源地址",
  "net.dnat": "入站转换 DNAT · 改写目标地址",
  "net.nat": "地址转换网关 NAT",
  "net.vpn": "加密隧道 VPN · 连接远端网络",
};
function steps(r?: Route) {
  return (
    r?.steps.filter(
      (n) =>
        n.id !== props.asset.id &&
        ((n === r.steps.at(-1) && r.title.startsWith("路由")) ||
          !["net.subnet", "net.vpc", "net.eni"].includes(n.kind)),
    ) || []
  );
}
function label(r: Route) {
  const rule =
    find(r, "lb.rule") ||
    find(r, "net.route") ||
    find(r, "net.snat") ||
    find(r, "net.dnat");
  const target =
    find(r, "lb.member") ||
    find(r, "lb.ip_member") ||
    find(r, "net.nat") ||
    steps(r).at(-1);
  return (
    (r.title === "负载转发"
      ? find(r, "net.eip")
        ? "公网转发"
        : "负载转发"
      : r.title) +
    " · " +
    [rule?.note?.replace(/^转发 · /, "") || rule?.name, target?.name]
      .filter(Boolean)
      .join(" · ")
  );
}
const lanes = computed(() => [
  {
    key: "in",
    name: "请求从哪里来",
    list: entries.value,
    index: incoming.value,
    route: entry.value,
    explain:
      entry.value?.title === "公网绑定"
        ? "公网地址直接绑定，能否访问还要看安全规则。"
        : entry.value?.title === "DNAT 候选"
          ? "目标地址匹配这台机器，实际转发待核实。"
          : find(entry.value, "net.eip")
            ? "公网入口配置了到这台服务器的转发规则。"
            : "已配置转发，入口是否对公网开放待核实。",
  },
  {
    key: "out",
    name: "服务器如何主动访问外部",
    list: exits.value,
    index: outgoing.value,
    route: exit.value,
    explain:
      exit.value?.title === "SNAT 候选"
        ? "源网段匹配，可能借用网关的公网地址对外访问。"
        : exit.value?.title === "路由候选"
          ? "来源地址匹配，还需确认这台机器是否使用这张路由表。"
          : "按目的地址选择下一站，最终能否到达还需验证。",
  },
]);
function select(key: string, event: Event) {
  (key === "in" ? incoming : outgoing).value = Number(
    (event.target as HTMLSelectElement).value,
  );
}
const controls = computed(() =>
  props.model.protection.filter((x) =>
    [
      "policy.group",
      "policy.enterprise",
      "policy.acl",
      "policy.acl_rule",
    ].includes(x.node.kind),
  ),
);
const nat = computed(() => find(exit.value, "net.nat"));
const conversions = computed(() => {
  const gateway = nat.value;
  const nic = find(exit.value, "net.eni");
  if (!gateway || !nic || !exit.value.title.startsWith("路由")) return [];
  return exits.value
    .filter(
      (r) =>
        r.title === "SNAT 候选" &&
        contains(r, gateway.id) &&
        contains(r, nic.id),
    )
    .flatMap((r) => r.steps.filter((s) => s.kind === "net.snat"));
});
const guards = computed(() => {
  const id = nat.value?.id;
  if (!id) return [];
  const matched = paths.value.filter(
    (r) => r.title.startsWith("网关防护") && contains(r, id),
  );
  return [
    ...new Map(
      matched.flatMap((r) =>
        r.steps
          .filter(
            (n) => n.kind === "policy.firewall" || n.kind === "policy.boundary",
          )
          .map((n) => [n.id, n] as const),
      ),
    ).values(),
  ];
});
// The host paths stop at the load balancer and VPC. Look up just these
// parents, never assume an account-wide firewall or interconnect applies.
const lb = computed(() => find(entry.value, "lb.instance"));
const parents = computed(() =>
  [lb.value, ...props.model.roots.map((x) => x.node)].filter(
    (x): x is Step => !!x,
  ),
);
const context = shallowReactive(new Map<string, Asset | null>());
const unavailable = shallowReactive(new Set<string>());
const abort = new AbortController();
onUnmounted(() => abort.abort());
watch(
  parents,
  (nodes) => {
    for (const n of nodes) {
      if (context.has(n.id)) continue;
      context.set(n.id, null);
      api<Asset>(
        "resources/" + n.id + "?view=overview",
        "GET",
        undefined,
        abort.signal,
      )
        .then((a) => {
          if (
            a?.id === n.id &&
            a.batch === props.asset.batch &&
            a.scope === props.asset.scope &&
            !a.paused &&
            !a.missing &&
            !a.graph_pending
          )
            context.set(n.id, a);
          else unavailable.add(n.id);
        })
        .catch(() => {
          if (!abort.signal.aborted) unavailable.add(n.id);
        });
    }
  },
  { immediate: true },
);
const adjacent = computed(() =>
  parents.value.flatMap((parent) => {
    const web = parent.kind === "lb.instance";
    const type = web ? "边缘服务" : "专线互联";
    const list = context.get(parent.id)?.paths || [];
    return list
      .filter((r) => r.title === type && contains(r, parent.id))
      .flatMap((r) =>
        r.steps
          .filter((s) =>
            web
              ? s.kind === "edge.waf"
              : ["net.cen", "net.peer"].includes(s.kind),
          )
          .map((node) => ({ node, parent, web })),
      );
  }),
);

// Link the final inbound step and the first outbound step to the host row.
// Card heights vary with names, warnings, and the selected path.
const grid = ref<HTMLElement>();
const lines = ref<{ key: string; d: string; candidate: boolean }[]>([]);
watch(
  [grid, lanes],
  ([root], _, cleanup) => {
    if (!root) return;
    const observer = new ResizeObserver(() => {
      const host = root.querySelector(".chosen")?.getBoundingClientRect();
      const box = root.getBoundingClientRect();
      const middle = root.querySelector(".center")!.getBoundingClientRect();
      if (!host) {
        lines.value = [];
        return;
      }
      const y = host.top + host.height / 2 - box.top;
      lines.value = lanes.value.flatMap((lane) => {
        const left = lane.key === "in";
        const card = root
          .querySelector(
            left
              ? ".in .chain button:last-child"
              : ".out .chain button:first-child",
          )
          ?.getBoundingClientRect();
        if (!card) return [];
        const cy = card.top + card.height / 2 - box.top;
        const start = (left ? card.right : middle.right) - box.left;
        const end = (left ? middle.left : card.left) - box.left - 3;
        const ty = left ? y : cy;
        return [
          {
            key: lane.key,
            candidate: lane.route.title.endsWith("候选"),
            d: `M${start} ${left ? cy : y} H${start + 19} V${ty} H${end} m-6 -5 l6 5 -6 5`,
          },
        ];
      });
    });
    root
      .querySelectorAll("section,.place,.chain button")
      .forEach((el) => observer.observe(el));
    cleanup(() => observer.disconnect());
  },
  { flush: "post" },
);
</script>
<template>
  <div class="journey">
    <div class="lead">
      <b>这台服务器的网络路径</b
      ><span
        >分别展示来访请求和服务器主动发起的访问。虚线表示待核实，点击资源可查看详情。</span
      >
    </div>
    <div class="journey-grid" ref="grid">
      <svg class="connections" aria-hidden="true">
        <path
          v-for="line in lines"
          :key="line.key"
          :d="line.d"
          :stroke="line.key === 'in' ? '#2261c9' : '#047769'"
          :stroke-dasharray="line.candidate ? '5 3' : undefined"
        />
      </svg>
      <section v-for="lane in lanes" :key="lane.key" :class="lane.key">
        <h3>
          <i>{{ lane.key === "in" ? "01" : "03" }}</i>{{ lane.name }}
        </h3>
        <template v-if="lane.route">
          <select
            v-if="lane.list.length > 1"
            :aria-label="lane.key === 'in' ? '选择访问入口' : '选择访问出口'"
            :value="lane.index"
            @change="select(lane.key, $event)"
          >
            <option v-for="(r, i) in lane.list" :key="i" :value="i">
              {{ i + 1 }} / {{ lane.list.length }}　{{ label(r) }}
            </option>
          </select>
          <p :class="{ uncertain: lane.route.title.endsWith('候选') }">
            {{ lane.explain }}
          </p>
          <div
            class="chain"
            :class="{ candidate: lane.route.title.endsWith('候选') }"
          >
            <button
              v-for="n in steps(lane.route)"
              :data-node="n.id"
              :key="n.id"
              :data-highlight="highlight(n.id)"
              @click="emit('jump', n.id)"
            >
              <small>{{ roles[n.kind] || kinds[n.kind] || n.kind }}</small>
              <b>{{ n.name }}</b><span v-if="n.note && n.note !== n.name">{{
                n.note
              }}</span
              ><span class="uncertain" v-if="n.warning">{{ n.warning }}</span>
              <span
                v-if="
                  asset.profiles?.[n.id]?.fields.weight === 0 ||
                  asset.profiles?.[n.id]?.fields.weight === '0'
                "
                class="uncertain"
                >权重为零，不能据此认定正在接收请求</span
              >
            </button>
          </div>
          <div
            class="protection"
            v-if="lane.key === 'out' && conversions.length"
          >
            <strong>对外可能使用哪个地址</strong>
            网卡与网关的地址转换规则匹配，实际出口待核实。
            <button
              v-for="n in conversions"
              :key="n.id"
              :data-highlight="highlight(n.id)"
              @click="emit('jump', n.id)"
            >
              {{ n.note || n.name }}
            </button>
          </div>
          <div class="protection" v-if="lane.key === 'out' && guards.length">
            <strong>网关防火墙</strong>控制网关边界的访问，是否经过待核实
            <button
              v-for="n in guards"
              :key="n.id"
              :data-highlight="highlight(n.id)"
              @click="emit('jump', n.id)"
            >
              {{ n.name }}
            </button>
          </div>
        </template>
        <p v-else>
          已加载的配置中未找到{{
            lane.key === "in"
              ? "访问入口，仍可能存在其他访问方式。"
              : "出站路径，无法判断能否访问外网。"
          }}
        </p>
      </section>
      <section class="center">
        <h3><i>02</i>哪台机器处理请求</h3>
        <p>外框是私有网络，子网是其中划分的地址范围。</p>
        <NetworkZone
          v-for="item in [...model.roots, ...model.unplaced]"
          :key="item.node.id"
          :item="item"
          :focus="asset.id"
          @jump="emit('jump', $event)"
        />
        <div class="protection" v-if="controls.length">
          <strong><Icon name="shield" />谁能进出</strong>
          <p>
            安全组限制服务器或网卡的访问，网络 ACL
            管理子网边界。两层规则都要核对。
          </p>
          <button
            v-for="{ node: n } in controls"
            :key="n.id"
            :data-highlight="highlight(n.id)"
            @click="emit('jump', n.id)"
          >
            {{ kinds[n.kind] }} · {{ n.name }}
          </button>
        </div>
        <p v-else>未取得访问规则，不能确认哪些请求会被允许。</p>
      </section>
    </div>
    <div class="extras" v-if="adjacent.length">
      <div v-for="{ node, parent, web } in adjacent" :key="parent.id + node.id">
        <strong>{{
          web
            ? "网站防护 WAF"
            : node.kind === "net.cen"
              ? "跨网络连接 CEN"
              : "网络对等连接"
        }}</strong>
        <button
          :data-highlight="highlight(node.id)"
          @click="emit('jump', node.id)"
        >
          {{ node.name }}
        </button>
        {{
          web
            ? "关联负载均衡 " +
              parent.name +
              "，用于过滤网站攻击。需核实访问域名是否经过它。"
            : "连接私有网络 " +
              parent.name +
              "，可用于内网互联。访问其他网络还需要路由和授权。"
        }}
      </div>
    </div>
    <p v-if="parents.some((n) => unavailable.has(n.id))" class="uncertain">
      部分关联配置未能加载，网站防护或跨网络连接可能显示不全。
    </p>
    <details class="terms">
      <summary>看懂图中的网络产品与限制</summary>
      <p>
        LB 把请求分给后端机器。NAT 在内外地址之间做转换。CEN
        让不同私有网络互联。WAF
        检查网站请求，防火墙管理网络边界，安全组规定哪些访问可以进出机器。
      </p>
      <p>
        图中只展示当前账号、地域和采集批次中已加载的关联。未显示的防护或互联可能尚未采集或无权查看。配置不能证明实际访问成功。
      </p>
    </details>
  </div>
</template>
<style scoped>
.journey {
  container-type: inline-size;
}
.lead,
.journey h3,
.protection strong {
  display: flex;
  gap: 8px;
  align-items: center;
}
.lead {
  justify-content: space-between;
  flex-wrap: wrap;
  margin: 12px 0 16px;
}
.lead span,
.journey p,
.chain small,
.terms,
.extras,
.protection {
  font-size: 13px;
  color: #516682;
  line-height: 1.6;
}
.journey-grid {
  display: grid;
  grid-template-columns: 1fr 1.12fr 1fr;
  gap: 38px;
  align-items: start;
}
section {
  position: relative;
  min-width: 0;
  --tone: #2261c9;
}
.center {
  grid-column: 2;
  grid-row: 1;
  --tone: #5349ab;
}
.out {
  grid-column: 3;
  --tone: #047769;
}
.journey h3 {
  font-size: 15px;
  margin-bottom: 10px;
}
i {
  font-size: 12px;
  background: var(--tone);
  font-style: normal;
  color: white;
  padding: 4px 6px;
  border-radius: 6px;
}
.journey p {
  margin: 8px 0 12px;
}
.journey select {
  width: 100%;
  max-width: 100%;
  font-size: 13px;
  padding: 0 6px;
  color: var(--tone);
  background: white;
}
.chain {
  display: grid;
  gap: 19px;
}
.chain button,
.protection,
.extras {
  border: 1px solid #d8e2ef;
  background: white;
  display: grid;
  text-align: left;
  justify-content: stretch;
  gap: 3px;
  padding: 11px 14px;
  border-radius: 9px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.chain button {
  border-left: 3px solid var(--tone);
  font-size: 14px;
  position: relative;
}
.chain button:hover {
  background: #eef5ff;
}
.chain small,
.chain span {
  color: var(--tone);
  font-size: 12px;
}
.chain button + button:before {
  content: "↓";
  position: absolute;
  top: -21px;
  left: 49%;
  color: var(--tone);
  font-size: 16px;
}
.candidate button {
  border: 1.5px dashed #bb8328;
}
.journey .uncertain {
  color: #945600;
}
.journey-grid {
  position: relative;
}
.connections {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  stroke-width: 2;
  fill: none;
  stroke-linejoin: round;
}
.protection,
.extras {
  margin-top: 12px;
  background: #f4f8fe;
  font-size: 13px;
}
.protection strong,
.extras strong {
  color: #304b6c;
}
.protection button,
.extras button {
  color: #1856be;
  justify-content: flex-start;
  white-space: normal;
  overflow-wrap: anywhere;
  text-align: left;
}
.extras button {
  margin: 0 7px;
}
.terms {
  margin-top: 13px;
}
.terms summary {
  padding: 6px 0;
  border: 0;
}
@container (max-width:820px) {
  .journey-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 24px;
  }
  .in,
  .out,
  .center {
    grid-column: 1;
    grid-row: auto;
  }
  .center {
    grid-row: 2;
  }
  .connections {
    display: none;
  }
  .in:has(.chain):after,
  .out:has(.chain):before {
    position: absolute;
    color: var(--tone);
    font-size: 22px;
    content: "↓";
    left: 48%;
    right: auto;
    top: auto;
  }
  .in:has(.chain):after {
    bottom: -27px;
  }
  .out:has(.chain):before {
    top: -27px;
  }
}
</style>
