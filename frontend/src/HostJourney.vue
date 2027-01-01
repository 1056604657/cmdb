<script setup lang="ts">
import { computed, ref, watch } from "vue";
import type { Asset, Route, Step } from "./api";
import { useHighlight } from "./highlight";
import { networkModel } from "./network";
import { currentFields, networkAdvice } from "./networkAdvice";
import NetworkZone from "./NetworkZone.vue";
import { kinds } from "./labels";
import Icon from "./Icon.vue";

const props = defineProps<{
  asset: Asset;
  pending?: boolean;
  model: ReturnType<typeof networkModel>;
}>();
const emit = defineEmits<{ jump: [string] }>();
const highlight = useHighlight();
const paths = computed(() => props.asset.paths || []);
const roles: Record<string, string> = {
  "net.eip": "公网地址",
  "lb.instance": "负载均衡 LB",
  "lb.listener": "接收请求",
  "lb.rule": "匹配访问条件",
  "lb.group": "选择服务器组",
  "lb.ip_group": "选择 IP 组",
  "lb.member": "后端目标",
  "lb.ip_member": "后端地址",
  "net.route_table": "查路由表",
  "net.route": "按目标地址选路",
  "net.snat": "转换来源 SNAT",
  "net.dnat": "转换目标 DNAT",
  "net.nat": "地址转换网关 NAT",
  "net.vpn": "加密隧道 VPN",
};
const selected = ref({ in: "", out: "" });
const signature = (r: Route) => r.title + r.steps.map((s) => s.id).join("/");
const get = (r: Route, k: string) => r.steps.find((n) => n.kind === k);
function label(r: Route) {
  const name =
    get(r, "lb.instance")?.name ||
    get(r, "net.nat")?.name ||
    get(r, "net.eip")?.name ||
    get(r, "net.route_table")?.name;
  const n = get(r, "lb.listener") || get(r, "net.route");
  return [
    r.title,
    name,
    n?.note,
    get(r, "lb.rule")?.name ||
      get(r, "net.dnat")?.name ||
      get(r, "net.snat")?.name ||
      get(r, "lb.group")?.via,
  ]
    .filter(Boolean)
    .join(" · ");
}
const explanations: Record<string, string> = {
  负载转发: "负载均衡按条件选择后端",
  负载转发候选: "IP 组与本机地址匹配",
  公网绑定: "公网地址直接关联",
  "DNAT 候选": "公网请求转入内网",
  "SNAT 候选": "可能使用的出口地址",
  路由配置: "子网指定的下一站",
  路由候选: "来源网段匹配，路由表待确认",
};
function lane(key: "in" | "out", name: string, titles: string[]) {
  // A route whose next hop happens to be this server is not its own exit.
  const all = titles.flatMap((t) =>
    paths.value.filter(
      (r) =>
        r.title === t &&
        (key === "in" ? r.steps.at(-1) : r.steps[0])?.id === props.asset.id,
    ),
  );
  // Collapse only identical forwarding chains. Present the matching rules
  // as alternatives, never as sequential hops or additional servers.
  const branches = new Map<
    string,
    { r: Route; rules: Step[]; fallback: boolean; translations: Step[] }
  >();
  const gateways = new Map<string, Step[] | null>();
  for (const r of all) {
    if (selected.value[key] && signature(r) !== selected.value[key]) continue;
    // Only nest address translations under a unique matching route.
    // Both the interface and gateway IDs must agree. The SNAT rule
    // remains a candidate even when the route itself was confirmed.
    const gateway = get(r, "net.nat");
    const endpoint = get(r, "net.eni")?.id || props.asset.id;
    const outlet = gateway ? endpoint + "/" + gateway.id : "";
    const matches = gateways.get(outlet);
    const snat = get(r, "net.snat");
    if (snat && matches) {
      matches.push(snat);
      continue;
    }
    const id = signature({
      ...r,
      steps: r.steps.filter((n) => n.kind !== "lb.rule"),
    });
    const branch = branches.get(id) || {
      r,
      rules: [],
      fallback: false,
      translations: [],
    };
    if (outlet && r.title.startsWith("路由") && !branches.has(id))
      gateways.set(outlet, gateways.has(outlet) ? null : branch.translations);
    const rule = get(r, "lb.rule");
    if (rule) branch.rules.push(rule);
    if (r.steps.some((n) => n.via === "默认转发")) branch.fallback = true;
    branches.set(id, branch);
  }
  return { key, name, all, items: [...branches.values()] };
}
const lanes = computed(() => [
  lane("in", "请求从哪里来", [
    "负载转发",
    "公网绑定",
    "DNAT 候选",
    "负载转发候选",
  ]),
  lane("out", "本机如何访问外部", ["路由配置", "路由候选", "SNAT 候选"]),
]);
function hops(r: Route) {
  const steps = r.steps.filter(
    (n) =>
      n.id !== props.asset.id &&
      n.kind !== "lb.rule" &&
      (!["net.subnet", "net.eni", "net.vpc"].includes(n.kind) ||
        n.via === "下一跳"),
  );
  return r.title === "SNAT 候选" ? steps.reverse() : steps;
}
function info(n: Step, r?: Route) {
  const f = currentFields(props.asset, n.id);
  if (n.kind === "lb.member" || n.kind === "lb.ip_member") {
    const detail = n.note
      ?.replace(/^\s*·\s*/, "")
      .replace(/unhealthy/i, "异常")
      .replace(/healthy/i, "健康");
    const listener = r && get(r, "lb.listener");
    const port =
      listener && currentFields(props.asset, listener.id).backend_port;
    return !f.port && port
      ? ["端口 " + port, detail].filter(Boolean).join(" · ")
      : detail;
  }
  if (n.kind === "net.route" && f.destination)
    return (
      "发往 " +
      (f.destination === "0.0.0.0/0" ? "其他 IPv4 地址" : f.destination)
    );
  if (n.kind === "net.snat" && f.source)
    return f.source + " → " + (f.pool || "出口地址待确认");
  if (n.kind === "net.dnat" && f.public_ip && f.private_ip)
    return [
      f.protocol,
      f.public_ip + ":" + (f.public_port || "?"),
      "→",
      f.private_ip + ":" + (f.private_port || "?"),
    ].join(" ");
  return n.note !== n.name ? n.note : "";
}
const controls = computed(() =>
  props.model.protection.filter(
    (x) =>
      x.node.kind !== "policy.rule" &&
      (x.node.kind !== "policy.acl_rule" ||
        !props.model.protection.some((p) => p.node.kind === "policy.acl")),
  ),
);
const services = computed(() => {
  const rules = networkAdvice(props.asset).filter(
    (r) => r.service && r.securityGroup,
  );
  return ["in", "out"].map((dir, i) => {
    const list = rules.filter((r) => r.direction === dir);
    const summary = ["允许", "拒绝", "动作未明确"].flatMap((state) => {
      const ports = [
        ...new Set(list.filter((r) => r.state === state).map((r) => r.service)),
      ];
      return ports.length ? [state + " " + ports.join("、")] : [];
    });
    return {
      name: i ? "出站" : "入站",
      text: props.pending
        ? "规则详情尚未加载"
        : summary.join(" · ") || "未取得相关规则",
    };
  });
});
const related = computed(() => {
  const rows = new Map<
    string,
    { parent: Step; node: Step; description: string; possible: boolean }
  >();
  for (const r of paths.value) {
    let parent: Step | undefined, node: Step | undefined;
    let description = "";
    if (r.title === "周边网络") {
      parent = r.steps[1];
      node = r.steps.at(-1);
      if (parent?.kind === "lb.group") {
        if (
          paths.value.some(
            (p) =>
              p.title === "负载转发" && get(p, "lb.group")?.id === parent?.id,
          )
        )
          continue;
        description = "服务器组成员，尚未确认转发路径";
      } else if (node?.kind === "edge.waf")
        description = "网站防护 WAF，过滤恶意请求";
      else if (node?.kind === "net.cen")
        description = "云企业网 CEN，连接不同私有网络";
      else if (node?.kind === "net.peer") description = "与另一个私有网络互联";
      else if (node?.kind === "policy.firewall")
        description = "公网地址关联的防火墙";
      else description = "负载均衡入口的安全组";
    } else if (r.title.startsWith("网关防护")) {
      node = get(r, "policy.firewall");
      parent = get(r, "net.nat");
      description = "网关边界的防火墙";
    }
    if (!parent || !node) continue;
    const id = parent.id + "/" + node.id,
      possible = r.title.endsWith("候选");
    if (!rows.has(id) || !possible)
      rows.set(id, { node, parent, description, possible });
  }
  return [...rows.values()];
});
const grid = ref<HTMLElement>();
const lines = ref<{ key: string; d: string; candidate: boolean }[]>([]);
watch(
  [grid, lanes],
  ([root], _, cleanup) => {
    if (!root) return;
    const observer = new ResizeObserver(() => {
      const host = root.querySelector(".chosen")?.getBoundingClientRect();
      const box = root.getBoundingClientRect();
      const middle = root.querySelector(".center")?.getBoundingClientRect();
      if (!host || !middle || !box.width) {
        lines.value = [];
        return;
      }
      const zoom = root.offsetWidth / box.width;
      const y = (host.top + host.height / 2 - box.top) * zoom;
      lines.value = lanes.value.flatMap(({ key }) => {
        const left = key === "in";
        return [...root.querySelectorAll("." + key + " .branch")].map((el) => {
          const card = el.getBoundingClientRect(),
            cy = (card.top + card.height / 2 - box.top) * zoom;
          const start = ((left ? card.right : middle.right) - box.left) * zoom;
          const end = ((left ? middle.left : card.left) - box.left) * zoom - 3;
          const candidate = el.classList.contains("candidate");
          const targetY = y + (candidate ? 13 : -6);
          return {
            key,
            candidate,
            d:
              "M" +
              start +
              " " +
              (left ? cy : targetY) +
              " H" +
              (start + (candidate ? 24 : 12)) +
              " V" +
              (left ? targetY : cy) +
              " H" +
              end +
              " m-6 -5 l6 5 -6 5",
          };
        });
      });
    });
    root
      .querySelectorAll("section,.place,.branch")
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
      ><span>按编号查看入口、服务器和出口 · 虚线待核实 · 点击资源查看配置</span>
    </div>
    <div class="journey-grid" ref="grid">
      <svg class="connections" aria-hidden="true">
        <path
          v-for="(line, i) in lines"
          :key="i"
          :d="line.d"
          :stroke="
            line.candidate
              ? '#af7619'
              : line.key === 'in'
                ? '#2261c9'
                : '#047769'
          "
          :stroke-dasharray="line.candidate ? '5 3' : undefined"
        />
      </svg>
      <section v-for="lane in lanes" :key="lane.key" :class="lane.key">
        <h3>
          <i>{{ lane.key === "in" ? "01" : "03" }}</i>{{ lane.name }} ·
          {{ lane.all.length }} 条配置
        </h3>
        <select
          v-if="lane.all.length > 1"
          :aria-label="lane.key === 'in' ? '选择访问入口' : '选择访问出口'"
          v-model="selected[lane.key]"
        >
          <option value="">显示所有已加载路径</option>
          <option
            v-for="(r, i) in lane.all"
            :key="signature(r)"
            :value="signature(r)"
          >
            {{ i + 1 }} · {{ label(r) }}
          </option>
        </select>
        <div class="chain" v-if="lane.items.length">
          <div
            v-for="{ r, rules, fallback, translations } in lane.items"
            :key="signature(r)"
            class="branch"
            :class="{ candidate: r.title.endsWith('候选') }"
          >
            <strong>{{ explanations[r.title] }}</strong><small
              v-if="r.title.endsWith('候选')"
              class="uncertain"
              >待核实</small
            >
            <p v-if="get(r, 'net.eni') || get(r, 'net.subnet')" class="linkage">
              {{ lane.key === "in" ? "送往" : "从" }}
              {{ get(r, "net.eni")?.name || get(r, "net.subnet")?.name
              }}{{ lane.key === "out" ? " 发出" : "" }}
            </p>
            <template v-for="n in hops(r)" :key="n.id"
              ><button
                :data-node="n.id"
                :data-highlight="highlight(n.id)"
                @click="emit('jump', n.id)"
              >
                <small>{{ roles[n.kind] || kinds[n.kind] }}</small>
                <b>{{ n.name }}</b>
                <span v-if="info(n, r)">{{ info(n, r) }}</span>
                <span v-if="n.warning" class="uncertain">{{ n.warning }}</span>
                <span
                  v-if="
                    String(asset.profiles?.[n.id]?.fields.weight) === '0' ||
                    n.via?.endsWith('权重 0')
                  "
                  class="uncertain"
                  >权重为零，不能认定正在接收请求</span
                >
              </button>
              <div
                v-if="n.kind === 'net.nat' && translations.length"
                class="options translation"
              >
                <small>网关上的 SNAT 规则 · 出口待核实</small>
                <button
                  v-for="rule in translations"
                  :key="rule.id"
                  :data-node="rule.id"
                  :data-highlight="highlight(rule.id)"
                  @click="emit('jump', rule.id)"
                >
                  <b>{{ rule.name }}</b><span>{{ info(rule) }}</span>
                </button>
                <small
                  >本机地址在转换范围内，实际出口还取决于路由和规则优先级。</small
                >
              </div>
              <div
                v-if="n.kind === 'lb.listener' && (rules.length || fallback)"
                class="options"
              >
                <button
                  v-for="rule in rules"
                  :key="rule.id"
                  :data-node="rule.id"
                  :data-highlight="highlight(rule.id)"
                  @click="emit('jump', rule.id)"
                >
                  <small>匹配条件</small><b>{{ rule.name }}</b
                  ><span>{{ info(rule) }}</span>
                </button>
                <small v-if="fallback"
                  >{{
                    rules.length ? "或 " : ""
                  }}未匹配其他规则时默认转发</small
                >
              </div>
            </template>
          </div>
        </div>
        <p v-else>
          {{
            lane.key === "in"
              ? "已加载的配置中未找到指向本机的公网地址、负载均衡转发或 DNAT 入口。内网访问仍需查看安全组和子网规则。"
              : "已加载的配置中未找到本机的路由或出口地址转换，无法判断实际出口。"
          }}
        </p>
      </section>
      <section class="center">
        <h3><i>02</i>服务器在哪里</h3>
        <p>私有网络包含子网，服务器通过网卡接入。</p>
        <NetworkZone
          v-for="item in [...model.roots, ...model.unplaced]"
          :key="item.node.id"
          :item="item"
          :focus="asset.id"
          @jump="emit('jump', $event)"
        />
        <div class="protection">
          <strong><Icon name="shield" />访问限制</strong>
          <span>安全组约束机器或网卡，子网规则约束整个子网。</span>
          <button
            v-for="{ node, labels } in controls"
            :key="node.id"
            :data-highlight="highlight(node.id)"
            @click="emit('jump', node.id)"
          >
            {{ kinds[node.kind] }} · {{ node.name
            }}<small>{{ [...labels].join("、") }}</small>
          </button>
          <span v-for="s in services" :key="s.name"
            >{{ s.name }} · {{ s.text }}</span
          >
        </div>
      </section>
    </div>
    <div v-if="related.length" class="extras">
      <strong>关联防护与网络连接</strong>
      <span
        >这些配置与图中的资源有关，是否经过它们还取决于域名、路由和策略。</span
      >
      <div
        v-for="{ parent, node, description, possible } in related"
        :key="parent.id + node.id"
      >
        <button
          @click="emit('jump', parent.id)"
          :data-highlight="highlight(parent.id)"
        >
          {{ parent.name }}
        </button>
        <span>{{ description }}{{ possible ? "（网关路径待核实）" : "" }}</span>
        <button
          v-if="parent.id !== node.id"
          @click="emit('jump', node.id)"
          :data-highlight="highlight(node.id)"
        >
          {{ node.name }}
        </button>
      </div>
    </div>
    <p class="scope-note">
      仅展示当前账号、地域和批次的配置，无法从中判断服务是否正在运行。缺少独立接口时，主网卡和公网地址等信息可能只出现在服务器字段中。
    </p>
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
  gap: 12px;
  margin-top: 10px;
}
.branch,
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

.branch {
  border-left: 3px solid var(--tone);
  display: block;
  font-size: 13px;
  color: var(--tone);
}
.branch.candidate {
  border: 1.5px dashed #bb8328;
}
.branch > small {
  float: right;
}
.journey .linkage {
  font-size: 12px;
  margin: 4px 0;
}
.chain button {
  width: 100%;
  display: flex;
  justify-content: flex-start;
  flex-wrap: wrap;
  gap: 3px 7px;
  text-align: left;
  white-space: normal;
  padding: 6px 4px;
  color: #233b5d;
  background: transparent;
  line-height: 1.45;
  min-width: 0;
  height: auto;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.chain button:hover,
.extras button:hover,
.protection button:hover {
  background: #eaf2ff;
}
.chain small,
.chain span {
  color: var(--tone);
  font-size: 12px;
}
.chain button + button {
  border-top: 1px solid #edf1f7;
}
.chain button + button:before,
.options + button:before {
  content: "↓";
  color: var(--tone);
}
.options {
  padding: 3px 7px;
  border-left: 2px solid #b6cbf0;
  margin-left: 9px;
  background: #f6f9fe;
}
.options.translation {
  border: 1px dashed #bc8429;
  background: #fffaf1;
  margin: 4px 0;
  border-radius: 6px;
}
.translation small {
  color: #835311;
}
.options > small {
  display: block;
  padding: 4px;
}
.options button + button:before {
  content: "或";
}
.chain span {
  flex-basis: 100%;
}
.protection button {
  display: grid;
  gap: 1px;
  overflow-wrap: anywhere;
  min-width: 0;
}
.protection small {
  color: #516682;
}
.extras > div {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.6fr) minmax(0, 1fr);
  gap: 6px;
  align-items: center;
  border-top: 1px solid #dbe5f2;
  padding: 5px 0;
}
.extras button {
  min-width: 0;
}
.journey .scope-note {
  font-size: 12px;
}
@container (max-width:600px) {
  .extras > div {
    grid-template-columns: 1fr;
    gap: 0;
  }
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
