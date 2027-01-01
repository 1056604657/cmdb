<script setup lang="ts">
import { computed, ref } from "vue";
import { loaded, remaining, type Asset, type Edge } from "./api";
import { networkAdvice, networkKinds, adviceTitles } from "./networkAdvice";
const props = defineProps<{
  asset: Asset;
  edges: Edge[];
  preview?: boolean;
  more?: boolean;
}>();
const emit = defineEmits<{
  jump: [string];
  load: [string];
  graph: [];
  expand: [];
}>();
const host = computed(() => props.asset.kind === "compute.instance");
const explanation = computed(() => {
  const kind = props.asset.kind;
  if (
    kind.startsWith("policy.group") ||
    kind === "policy.enterprise" ||
    kind === "policy.rule"
  )
    return "安全组按规则筛选进出请求。来源指谁发起访问，目标端口指对方要使用的服务。";
  if (kind.startsWith("policy.acl") || kind === "net.subnet")
    return "子网规则筛选进出整个子网的请求，不能单凭它判断某台机器是否放行。";
  if (kind.startsWith("policy.firewall"))
    return "防火墙检查经过网络边界的流量。只有实际经过该边界的请求才受这些规则约束。";
  if (["net.nat", "net.snat", "net.dnat"].includes(kind))
    return "网关可以把发往公网地址的请求转到内网，也可以让内网机器共用一个出口地址。地址转换本身不授予访问权限。";
  if (kind.startsWith("lb."))
    return "负载均衡先在入口端口接收请求，再按条件分给后端。入口和服务器端口可以不同。";
  if (kind === "net.route" || kind === "net.route_table")
    return "路由表根据要访问的地址选择下一站。默认路由适用于没有更具体规则的目标，不能证明网络一定连通。";
  if (kind === "net.eni")
    return "网卡把服务器接入子网。绑定在这张网卡上的安全组只约束经过它的访问。";
  if (kind === "net.eip")
    return "弹性公网 IP 是云资源使用的公网地址。绑定地址不会自动放行访问。";
  return "";
});
const rows = computed(() => networkAdvice(props.asset, props.edges));
const filter = ref("");
const filters = computed(() => [...new Set(rows.value.map((r) => r.category))]);
const expanded = ref(new Set<string>());
const groups = computed(() =>
  [
    {
      key: "in",
      title: host.value ? "谁能访问这台服务器" : "外部发起的访问",
      tag: "入站",
    },
    {
      key: "out",
      title: host.value ? "这台服务器能访问哪里" : "向外发起的访问",
      tag: "出站",
    },
    { key: "unknown", title: "方向待核实", tag: "未明确" },
  ]
    .map((g) => {
      const items = rows.value.filter(
        (r) =>
          r.direction === g.key &&
          (!filter.value || filter.value === r.category),
      );
      const summary = ["允许", "拒绝", "动作未明确"].flatMap((state) => {
        const ports = [
          ...new Set(
            items
              .filter((r) => r.securityGroup && r.state === state)
              .map((r) => r.service),
          ),
        ];
        return ports.length ? [state + " · " + ports.join("、")] : [];
      });
      return { ...g, items, summary };
    })
    .filter(
      (g) =>
        g.items.length || (host.value && !filter.value && g.key !== "unknown"),
    ),
);
const morePaths = computed(() =>
  remaining(props.asset).filter((t) => adviceTitles.includes(t)),
);
const limit = computed(() => (props.preview ? 2 : 4));
</script>
<template>
  <section
    class="advice"
    v-if="
      networkKinds.includes(asset.kind) &&
      !asset.paused &&
      !asset.missing &&
      !asset.graph_pending &&
      (host || rows.length || explanation)
    "
    aria-label="网络访问说明"
  >
    <div class="heading">
      <strong>{{ host ? "网络访问说明" : "这些配置有什么作用" }}</strong><button
        v-if="host && !preview"
        @click="emit('graph')"
      >
        查看网络架构 →
      </button>
    </div>
    <p v-if="explanation">{{ explanation }}</p>
    <p v-if="host">
      入站看谁能连接本机的端口，出站看本机能连接对方的哪些端口。以下仅解释已采集配置，实际能否访问还取决于规则优先级、路由和服务是否正在监听。
    </p>
    <p v-if="asset.network_gaps?.length" class="warn">
      本批次以下产品采集失败，相关配置可能不全：{{
        asset.network_gaps.join("、")
      }}。请在采集记录核对。
    </p>
    <div class="pages" v-if="!preview && (morePaths.length || more)">
      <span>仅展示已加载的配置</span>
      <button v-for="t in morePaths" :key="t" @click="emit('load', t)">
        继续加载{{ t }}（{{ loaded(asset, t) }} / {{ asset.path_counts?.[t] }}）
      </button>
      <button v-if="more" @click="emit('expand')">继续加载直接关联</button>
    </div>
    <div
      v-if="!preview && filters.length > 1"
      class="filters"
      role="group"
      aria-label="按网络产品筛选"
    >
      <button
        v-for="key in ['', ...filters]"
        :key="key"
        :aria-pressed="filter === key"
        @click="filter = key"
      >
        {{ key || "全部配置" }}
      </button>
    </div>
    <div class="columns">
      <article v-for="g in groups" :key="g.key" :class="g.key">
        <h3>
          <span>{{ g.tag }}</span>{{ g.title }}
        </h3>
        <div v-if="g.summary.length" class="services">
          安全组规则<span v-for="line in g.summary" :key="line">{{
            line
          }}</span>
        </div>
        <p v-else-if="host && !filter && g.key !== 'unknown'" class="quiet">
          未取得该方向的安全组规则，无法判断是否放行。
        </p>
        <div
          v-for="(item, i) in g.items.slice(
            0,
            expanded.has(g.key) ? undefined : limit,
          )"
          :key="item.id + i"
          class="rule"
        >
          <div class="meta">
            <small
              :class="{
                pass: item.state === '允许',
                deny: item.state === '拒绝',
                unsure: [
                  '动作未明确',
                  '地址匹配',
                  '路由待核实',
                  '权重为零',
                ].includes(item.state),
              }"
              >{{ item.state }}</small
            >
            <button
              v-if="item.via && item.via.id !== asset.id"
              @click="emit('jump', item.via.id)"
            >
              {{ item.source }}</button><span v-else>{{ item.source }}</span>
            <span v-if="item.priority">优先级 {{ item.priority }}</span>
          </div>
          <div>
            {{ item.text
            }}<button
              class="origin"
              v-if="item.id !== asset.id"
              @click="emit('jump', item.id)"
            >
              查看配置</button
            ><button
              class="origin"
              v-if="item.target && item.target.id !== asset.id"
              @click="emit('jump', item.target.id)"
            >
              {{
                item.category === "路由"
                  ? "查看下一跳"
                  : item.state === "地址匹配"
                    ? "查看候选主机"
                    : "查看后端主机"
              }}
            </button>
          </div>
        </div>
        <button
          class="more"
          v-if="g.items.length > limit"
          @click="
            expanded.has(g.key) ? expanded.delete(g.key) : expanded.add(g.key)
          "
        >
          {{
            expanded.has(g.key)
              ? "收起"
              : "展开其余 " + (g.items.length - limit) + " 条"
          }}
        </button>
      </article>
    </div>
    <p v-if="rows.length && !host">
      单条配置只说明匹配条件和动作，实际访问还需核对其他规则和服务状态。
    </p>
  </section>
</template>
<style scoped>
.filters {
  display: flex;
  gap: 5px;
  flex-wrap: wrap;
  margin-top: 10px;
}
.filters button {
  padding: 4px 10px;
  background: #f3f6fa;
  color: #526680;
  border-radius: 6px;
}
.filters button[aria-pressed="true"] {
  background: #e5efff;
  color: #174f9f;
  font-weight: 600;
}
.advice {
  padding: 18px 22px;
  border-top: 1px solid var(--line);
  font-size: 14px;
  line-height: 1.65;
  overflow-wrap: anywhere;
  container-type: inline-size;
}
.heading,
.meta,
.pages,
h3 {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 10px;
}
.heading {
  justify-content: space-between;
  font-size: 16px;
}
p,
.meta,
.pages {
  color: var(--muted);
  font-size: 13px;
  margin: 5px 0;
}
button {
  font: inherit;
  padding: 0;
  text-align: left;
  white-space: normal;
  overflow-wrap: anywhere;
  color: #1757ad;
  font-size: 13px;
  min-width: 0;
}
button:hover {
  text-decoration: underline;
}
.columns {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr));
  gap: 14px;
}
article {
  margin-top: 10px;
  border: 1px solid var(--line);
  border-radius: 10px;
  overflow: hidden;
  --ink: #245cb1;
  --bg: #edf4ff;
}
.out {
  --ink: #096857;
  --bg: #e7f6f1;
}
.unknown {
  --ink: #835107;
  --bg: #fff5de;
}
h3 {
  margin: 0;
  padding: 12px 14px;
  background: var(--bg);
  color: var(--ink);
  font-size: 14px;
}
h3 span,
small {
  border-radius: 5px;
  padding: 1px 6px;
  font-size: 12px;
  white-space: nowrap;
}
h3 span {
  background: var(--ink);
  color: white;
}
.rule,
.quiet,
.services {
  padding: 10px 14px;
  margin: 0;
}
.rule {
  border-top: 1px solid var(--line);
  font-size: 14px;
}
.services {
  color: var(--ink);
  font-weight: 600;
  font-size: 13px;
}
.services span {
  display: block;
  font-weight: 500;
}
small {
  background: var(--bg);
  color: var(--ink);
}
.pass {
  background: #def5eb;
  color: #086453;
}
.deny {
  background: #fff0eb;
  color: #a13721;
}
.unsure,
.warn,
.pages {
  background: #fff6e5;
  color: #835107;
}
.pages,
.warn {
  padding: 8px 12px;
  border-radius: 6px;
}
.more {
  margin: 0 14px 12px;
}
.origin {
  margin-left: 6px;
}
.meta {
  margin: 0 0 5px;
  font-size: 12px;
}
@media (max-width: 710px) {
  .advice {
    padding: 14px;
  }
  .rule {
    font-size: 13px;
  }
}
</style>
