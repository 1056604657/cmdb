<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import Diagram from "./Diagram.vue";
import FlowBoard from "./FlowBoard.vue";
import { type Route, api, statusText, type Me, type Scope } from "./api";
import { kinds, labels } from "./labels";
import AccountSelect from "./AccountSelect.vue";
import { accountKey } from "./api";
import InventoryCheck from "./InventoryCheck.vue";
import ArchitectureGuide from "./ArchitectureGuide.vue";
import Icon from "./Icon.vue";
type Node = {
  flows?: Route[];
  flow_more?: boolean;
  id: string;
  native_id: string;
  name: string;
  kind: string;
  product: string;
  state?: string;
  tags?: Record<string, string>;
  refs?: Record<string, string[]>;
  address: string | string[];
  cidr?: string;
  missing: number;
  paused: boolean;
  observed_batch?: number;
  issues?: string[];
  assignment?: { service: string; team: string; owner: string };
};
type Stats = {
  pages: number;
  records: number;
  status: string;
  regions?: string[];
};
type Op = {
  label: string;
  id: string;
  product: string;
  operation: string;
  url?: string;
  home?: boolean;
  stats?: Stats;
  attempt?: Stats;
};
type Atlas = {
  scope: number;
  nodes: Node[];
  batch: number;
  after?: string;
  coverage?: {
    published?: string;
    published_failures?: string[];
    operations: Op[];
    status: string;
    error: string;
    last: number;
  };
};
const props = defineProps<{ me: Me }>();
const emit = defineEmits<{ preview: [string]; graph: [string]; runs: [] }>();
const account = ref(""),
  selected = ref(0),
  tab = ref("全局架构"),
  maps = ref<Atlas[]>([]),
  errors = ref<string[]>([]),
  loading = ref(true),
  tagKey = ref("service"),
  business = ref(""),
  onlyGaps = ref(false);
const scopes = props.me.scopes.filter((s) =>
  props.me.permissions[s.id]?.includes("relation.read"),
);
function at(id: number) {
  return scopes.find((s) => s.id === id)!;
}
async function load(s: Scope) {
  const root = "scopes/" + s.id + "/atlas";
  try {
    const data = await api<Atlas>(root);
    const nodes = [...data.nodes];
    let next = data.after;
    while (next) {
      const part = await api<Atlas>(
        root + "?after=" + encodeURIComponent(next),
      );
      if (data.batch !== part.batch || next === part.after)
        throw Error("采集批次变化，请刷新");
      nodes.push(...part.nodes);
      next = part.after;
    }
    nodes.sort((x, y) => x.name.localeCompare(y.name));
    maps.value.push({ ...data, nodes });
  } catch (e) {
    errors.value.push(s.name + " · " + String(e));
  }
}
onMounted(async () => {
  for (const s of scopes) await load(s);
  loading.value = false;
});
const regions = computed(() =>
  scopes.filter((s) => !account.value || accountKey(s) === account.value),
);
const visible = computed(() =>
  maps.value.filter(
    (m) =>
      regions.value.some((s) => s.id === m.scope) &&
      (!selected.value || m.scope === selected.value),
  ),
);
const current = (n: Node) => !n.missing && !n.paused;
const all = computed(() =>
  visible.value.flatMap((m) => m.nodes.filter(current)),
);
const keys = computed(() =>
  Array.from(
    new Set([
      "service",
      ...all.value.flatMap((n) => Object.keys(n.tags || {})),
    ]),
  ),
);
const service = (n: Node) =>
  (tagKey.value === "service" && n.assignment?.service) ||
  n.tags?.[tagKey.value] ||
  "";
const services = computed(() =>
  Array.from(
    new Set(
      all.value
        .filter((n) => !n.missing && !n.paused)
        .map(service)
        .filter(Boolean),
    ),
  ).sort(),
);
const addr = (n: Node) =>
  Array.isArray(n.address) ? n.address.join(" · ") : n.address;
const cloud = (id: number) =>
  at(id).provider === "baidu" ? "百度智能云" : "火山引擎";
const vendor = (id: number) =>
  cloud(id) + " · " + at(id).name + " / " + at(id).region;
const issue = (s: string) =>
  s.replace(
    /^(缺少|沿用) (.+)$/,
    (_, prefix, k: string) =>
      prefix +
      " " +
      k
        .split("|")
        .map((x) => labels[x] || x)
        .join(" 或 "),
  );
function groups(nodes: Node[]) {
  const data = new Map<string, Node[]>();
  for (const n of nodes) {
    const k = kinds[n.kind] || n.kind;
    if (!data.has(k)) data.set(k, []);
    data.get(k)!.push(n);
  }
  return [...data].sort((a, b) => b[1].length - a[1].length);
}
function groupsByProduct(nodes: Node[]) {
  const counts = new Map<string, { observed: number; pending: number }>();
  for (const n of nodes) {
    const row = counts.get(n.product) || { observed: 0, pending: 0 };
    if (n.paused || n.missing) row.pending++;
    else row.observed++;
    counts.set(n.product, row);
  }
  return [...counts].sort(([a], [b]) => a.localeCompare(b));
}
function checkProducts(m: Atlas) {
  const groups = new Map<string, Op[]>();
  for (const o of m.coverage?.operations || []) {
    if (o.id.endsWith("regions")) continue;
    const group = o.product.toUpperCase();
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group)!.push(o);
  }
  return [...groups].map(([name, ops]) => {
    const errors = ops.filter(
      (o) => o.attempt?.status && o.attempt.status !== "ok",
    );
    const called = ops.filter((o) => o.attempt);
    const status = ops.every((o) => o.home)
      ? "由账号归属地域采集"
      : errors.length
        ? errors
            .map((o) => o.label + " · " + failure(o.attempt?.status))
            .join("、")
        : !m.coverage?.last
          ? "未执行"
          : !["complete", "partial"].includes(m.coverage.status)
            ? "未发布"
            : !called.length
              ? "未调用"
              : called.length < ops.length
                ? "部分接口未调用"
                : "接口已调用";
    return {
      name,
      status,
      calls: called.length,
      total: ops.length,
      failed: errors.length,
    };
  });
}
function failure(s?: string) {
  return (
    (
      {
        denied: "认证或授权失败",
        partial: "采集不完整",
        unconfirmed: "删除待确认",
        throttled: "限流重试已耗尽",
        failed: "请求失败",
      } as Record<string, string>
    )[s || ""] || "未知"
  );
}
function regionStatus(m: Atlas) {
  const stat = m.coverage?.operations.find((o) =>
    o.id.endsWith("regions"),
  )?.attempt;
  if (!stat?.regions?.length)
    return "地域发现未完成 · " + failure(stat?.status);
  const configured = scopes
    .filter((s) => accountKey(s) === accountKey(at(m.scope)))
    .map((s) => s.region);
  const remaining = stat.regions.filter((r) => !configured.includes(r));
  return (
    "计算服务可用地域 " +
    stat.regions.length +
    " 个 · 未配置或当前不可见 " +
    (remaining.join("、") || "无")
  );
}
function build(m: Atlas) {
  const fresh = m.nodes.filter(current);
  const stale = m.nodes.filter((n) => !current(n));
  const idx = new Map(fresh.map((n) => [n.id, n]));
  const incoming = new Map<string, Map<string, Node[]>>();
  for (const n of fresh)
    for (const [rel, targets] of Object.entries(n.refs || {}))
      for (const t of targets) {
        if (!incoming.has(t)) incoming.set(t, new Map());
        const byRel = incoming.get(t)!;
        if (!byRel.has(rel)) byRel.set(rel, []);
        byRel.get(rel)!.push(n);
      }
  const children = (id: string, rel: string) =>
    incoming.get(id)?.get(rel) || [];
  const flows = fresh.flatMap((n) =>
    (n.flows || []).filter((r) =>
      r.steps.every(
        (step) =>
          idx.get(step.id)?.observed_batch === m.batch && idx.has(step.id),
      ),
    ),
  );
  const clusters = new Map<string, string[]>();
  for (const node of fresh.filter((n) => n.kind === "k8s.node")) {
    for (const host of node.refs?.["运行于"] || []) {
      const names = (node.refs?.["所属集群"] || [])
        .map((id) => idx.get(id)?.name)
        .filter((x): x is string => !!x);
      clusters.set(
        host,
        Array.from(new Set([...(clusters.get(host) || []), ...names])),
      );
    }
  }
  const networks = m.nodes
    .filter((n) => n.kind === "net.vpc" && !n.missing && !n.paused)
    .map((vpc) => {
      const assigned = children(vpc.id, "所属网络");
      const subs = assigned
        .filter((x) => x.kind === "net.subnet")
        .map((sub) => {
          const inside = children(sub.id, "所属子网");
          return {
            sub,
            hosts: inside.filter((x) => x.kind === "compute.instance"),
            other: inside.filter((x) => x.kind !== "compute.instance"),
          };
        });
      return {
        vpc,
        subs,
        services: assigned.filter(
          (n) =>
            !["compute.instance", "net.eni", "net.subnet"].includes(n.kind),
        ),
      };
    });
  const roots = m.nodes.filter(
    (n) =>
      !n.missing &&
      !n.paused &&
      service(n) === (business.value || services.value[0]) &&
      service(n),
  );
  const related = roots.map((root) => {
    const buckets = new Map<string, Node[]>();
    function add(label: string, n?: Node) {
      if (!n || n.id === root.id) return;
      if (!buckets.has(label)) buckets.set(label, []);
      if (!buckets.get(label)!.some((x) => x.id === n.id))
        buckets.get(label)!.push(n);
    }
    for (const [rel, ids] of Object.entries(root.refs || {}))
      for (const id of ids) add(rel, idx.get(id));
    for (const [rel, nodes] of incoming.get(root.id) || [])
      for (const n of nodes) {
        if (rel === "挂载主机") {
          add(n.kind === "storage.disk" ? "挂载云盘" : "挂载网卡", n);
          for (const g of n.refs?.["绑定安全组"] || [])
            add("网卡安全组", idx.get(g));
        } else if (rel === "运行于") {
          add("集群节点", n);
          for (const id of n.refs?.["所属集群"] || [])
            add("节点所属集群", idx.get(id));
        } else add("反向 · " + rel, n);
      }
    return { root, buckets: [...buckets] };
  });
  return {
    m,
    flows,
    clusters,
    moreFlows: fresh.filter((n) => n.flow_more),
    stale,
    observed: fresh.length,
    paused: stale.filter((n) => n.paused).length,
    networks,
    related,
    products: groupsByProduct(m.nodes),
    inventory: groups(m.nodes),
    isolated: m.nodes.filter(
      (n) =>
        !n.missing &&
        !n.paused &&
        !incoming.has(n.id) &&
        !Object.values(n.refs || {}).some((ids) => ids.length),
    ),
    issues: m.nodes.filter((n) => n.issues?.length),
  };
}
const opened = ref(new Set<string>());
const diagrams = computed(() => visible.value.map(build));
const stats = computed(() => [
  ["范围", visible.value.length],
  ["发布清单资产", all.value.length],
  [
    "发布清单云服务器",
    all.value.filter((r) => r.kind === "compute.instance").length,
  ],
  ["业务 / 标签值", services.value.length],
]);
</script>
<template>
  <div class="atlas">
    <div class="panel toolbar">
      <div class="controls">
        <button
          v-for="t in ['全局架构', '架构导览', '业务视图', '采集核查']"
          v-show="t !== '采集核查' || maps.some((m) => m.coverage)"
          :class="{ chosen: tab === t }"
          @click="tab = t"
        >
          {{ t }}
        </button>
        <AccountSelect
          :scopes="scopes"
          v-model="account"
          @update:model-value="
            selected = 0;
            business = '';
          "
        />
        <select
          aria-label="架构范围"
          v-model="selected"
          @change="business = ''"
        >
          <option :value="0">全部地域</option>
          <option v-for="s in regions" :value="s.id">
            {{ account ? s.region : vendor(s.id) }}
          </option>
        </select>
      </div>
      <div class="totals">
        <div v-for="stat in stats">
          <small>{{ stat[0] }}</small><b>{{ stat[1] }}</b>
        </div>
      </div>
    </div>
    <p v-if="loading">正在读取授权范围…</p>
    <p v-for="msg in errors" class="danger">{{ msg }}</p>
    <div class="panel pad" v-if="tab === '业务视图'">
      <div class="controls">
        <b>分组依据</b
        ><select
          aria-label="业务标签键"
          v-model="tagKey"
          @change="business = ''"
        >
          <option v-for="k in keys">{{ k }}</option>
        </select>
        <select
          aria-label="业务名称"
          :value="business || services[0]"
          @change="business = ($event.target as HTMLSelectElement).value"
        >
          <option v-for="s in services">{{ s }}</option>
        </select>
      </div>
      <p>
        service 优先采用人工登记的业务。关联资源仅作上下文展示，不继承业务标签。
      </p>
    </div>
    <div class="controls pad panel" v-if="tab === '采集核查'">
      <label><input type="checkbox" v-model="onlyGaps" /> 仅看未调用接口</label
      ><button class="btn" @click="emit('runs')">前往采集管理</button>
    </div>
    <div
      class="panel account"
      v-for="{
        m,
        flows,
        clusters,
        moreFlows,
        stale,
        observed,
        paused,
        networks,
        related,
        inventory,
        issues,
        isolated,
        products,
      } in diagrams"
      :key="m.scope"
    >
      <div class="heading-row">
        <Icon name="cloud" />
        <div>
          <strong>{{ vendor(m.scope) }}</strong><small
            >{{ at(m.scope).account }} ·
            {{ at(m.scope).demo ? "合成数据" : "云端采集" }} ·
            {{ m.batch ? "批次 #" + m.batch : "暂无成功批次" }}</small
          >
        </div>
        <span
          >已采到 {{ observed }} 项 · 未更新 {{ paused }} 项 · 待复核
          {{ stale.length - paused }} 项</span
        >
      </div>
      <div
        class="freshness"
        v-if="
          stale.length ||
          m.coverage?.published_failures?.length ||
          (m.coverage?.last && m.coverage.last !== m.batch)
        "
      >
        <p v-if="m.coverage?.last && m.coverage.last !== m.batch">
          最近任务 #{{ m.coverage.last }}
          {{ statusText(m.coverage.status) }}，{{
            m.batch ? "当前展示已发布批次 #" + m.batch : "尚无已发布清单"
          }}。
        </p>
        <details v-if="m.coverage?.published_failures?.length">
          <summary>
            批次 #{{ m.batch }} ·
            {{ m.coverage.published_failures.length }} 项未更新
          </summary>
          {{
            m.coverage.published_failures.join("、")
          }}。这些产品的关系可能未更新，不能据此判断资源已删除。
        </details>
        <details v-if="stale.length">
          <summary>未计入架构的历史记录 · {{ stale.length }} 项</summary>
          <div class="retained">
            <button
              v-for="n in stale"
              :key="n.id"
              class="finding"
              @click="emit('preview', n.id)"
            >
              {{ n.paused ? "未更新" : "待复核" }} · {{ n.product }} ·
              {{ n.name || n.native_id }}
              <small v-if="n.observed_batch"
                >上次采到 #{{ n.observed_batch }}</small
              >
            </button>
          </div>
        </details>
        <button
          v-if="m.coverage && tab !== '采集核查'"
          class="link"
          @click="tab = '采集核查'"
        >
          查看采集核查 ›
        </button>
      </div>
      <ArchitectureGuide
        v-if="tab === '架构导览'"
        :nodes="m.nodes"
        :batch="m.batch"
        :scope="m.scope"
        @preview="emit('preview', $event)"
        @graph="emit('graph', $event)"
      />
      <template v-if="tab === '全局架构'">
        <div class="overview-board">
          <Diagram v-if="flows.length" title="地域网络全景" fluid
            ><FlowBoard :paths="flows" account @jump="emit('preview', $event)"
          /></Diagram>
          <p v-else>
            本批次未发现可绘制的入口、网关或防护路径。请核对采集范围。
          </p>
          <div v-if="moreFlows.length">
            以下资源仅展示每类前 12 条路径，打开拓扑可继续加载
            <button
              class="link"
              v-for="anchor in moreFlows"
              :key="anchor.id"
              @click="emit('graph', anchor.id)"
            >
              {{ anchor.name }} ›
            </button>
          </div>
          <details v-if="isolated.length || issues.length">
            <summary>
              暂无直接关联 {{ isolated.length }} 项{{
                m.coverage ? " · 采集质量待核查 " + issues.length + " 项" : ""
              }}
            </summary>
            <div class="pills">
              <button v-for="n in isolated" @click="emit('preview', n.id)">
                {{ n.product }} · {{ n.name }}
              </button>
            </div>
            <button class="link" v-if="m.coverage" @click="tab = '采集核查'">
              查看采集核查 ›
            </button>
          </details>
        </div>
        <div v-if="!networks.length" class="pad">
          当前范围没有已确认的 VPC。
        </div>
        <section
          class="vpc"
          v-for="{ vpc, subs, services: shared } in networks"
        >
          <div class="caption">
            <button @click="emit('preview', vpc.id)">
              <Icon name="graph" /> VPC · {{ vpc.name }}</button
            ><span>{{ vpc.cidr }}</span
            ><button class="link" @click="emit('graph', vpc.id)">
              关系拓扑 ›
            </button>
          </div>
          <div class="subnet" v-for="{ sub, hosts, other } in subs">
            <div class="caption">
              <button @click="emit('preview', sub.id)">
                子网 · {{ sub.name }}</button
              ><span>{{ sub.cidr }}</span
              ><span>{{ hosts.length }} 台服务器</span>
            </div>
            <div class="hosts">
              <button
                class="machine"
                v-for="n in hosts.slice(0, opened.has(sub.id) ? undefined : 6)"
                @click="emit('preview', n.id)"
              >
                <span
                  ><Icon name="server" />{{ n.product }}
                  <i
                    :class="{
                      off: !['running', 'active'].includes(
                        n.state?.toLowerCase() || '',
                      ),
                    }"
                  />{{ n.state || "未知" }}</span
                ><b>{{ n.name }}</b
                ><small>{{ addr(n) }}</small
                ><em v-if="service(n)">{{ service(n) }}</em>
              </button>
            </div>
            <button
              class="link"
              v-if="hosts.length > 6"
              @click="
                opened.has(sub.id) ? opened.delete(sub.id) : opened.add(sub.id)
              "
            >
              {{
                opened.has(sub.id)
                  ? "收起主机"
                  : "展开其余 " + (hosts.length - 6) + " 台主机"
              }}
            </button>
            <div
              class="pills"
              v-if="
                other.some(
                  (n) =>
                    n.kind.startsWith('data.') ||
                    n.kind === 'storage.mount' ||
                    n.kind.startsWith('mq.'),
                )
              "
            >
              <button
                v-for="n in other.filter(
                  (n) =>
                    n.kind.startsWith('data.') ||
                    n.kind === 'storage.mount' ||
                    n.kind.startsWith('mq.'),
                )"
                :key="n.id"
                @click="emit('preview', n.id)"
              >
                {{ kinds[n.kind] }} · {{ n.name }}
              </button>
            </div>
            <details v-if="other.length">
              <summary>网卡及其他直接归属 · {{ other.length }}</summary>
              <div class="pills">
                <button v-for="n in other" @click="emit('preview', n.id)">
                  {{ n.product }} · {{ n.name }}
                </button>
              </div>
            </details>
          </div>
          <small>直接归属该 VPC 的其他资源</small>
          <div class="pills">
            <button v-for="n in shared" @click="emit('preview', n.id)">
              {{ kinds[n.kind] }} · {{ n.name }}
            </button>
          </div>
        </section>
        <details class="index">
          <summary>全部产品与子资源 · {{ inventory.length }} 种类型</summary>
          <details v-for="[kind, items] in inventory">
            <summary>{{ kind }} · {{ items.length }}</summary>
            <div class="pills">
              <button v-for="n in items" @click="emit('preview', n.id)">
                {{ n.name
                }}{{
                  n.paused ? " · 本次未更新" : n.missing ? " · 待复核" : ""
                }}
              </button>
            </div>
          </details>
        </details>
      </template>
      <template v-if="tab === '业务视图'">
        <p class="pad" v-if="!related.length">此范围无匹配资产</p>
        <div class="business" v-for="{ root, buckets } in related">
          <div class="anchor">
            <small
              >{{
                root.assignment?.service && tagKey === "service"
                  ? "人工登记"
                  : "标签匹配"
              }}
              · {{ root.product }}</small
            ><button @click="emit('preview', root.id)">{{ root.name }}</button
            ><small
              >{{ addr(root) }} {{ root.assignment?.team }}
              {{ root.assignment?.owner }}</small
            ><button class="link" @click="emit('graph', root.id)">
              查看完整拓扑 ›
            </button>
          </div>
          <div class="branches">
            <div v-for="[rel, items] in buckets">
              <label>{{ rel }}</label>
              <div class="pills">
                <button v-for="n in items" @click="emit('preview', n.id)">
                  {{ n.name }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </template>
      <template v-if="tab === '采集核查'">
        <div v-if="m.coverage" class="pad">
          <strong
            >最近任务 #{{ m.coverage.last }} ·
            {{ statusText(m.coverage.status) || "尚未执行" }}
            {{
              m.coverage.status === "partial" ? "" : m.coverage.error
            }}</strong
          >
          <p>
            最近发布时间
            {{
              m.coverage.published
                ? new Date(m.coverage.published).toLocaleString()
                : "暂无"
            }}
            · 发布批次调用
            {{ m.coverage.operations.filter((o) => o.stats).length }} /
            {{ m.coverage.operations.length }}
            项已接入接口。未调用可能因没有上游对象。实际账号资源总数仍需独立清单核对。
          </p>
          <details open>
            <summary>最近任务 · 产品与地域覆盖</summary>
            <p>{{ regionStatus(m) }}。可用地域不代表该账号拥有资源。</p>
            <div class="coverage-grid">
              <div v-for="row in checkProducts(m)" :key="row.name">
                <strong
                  >{{ row.name }} · {{ row.calls }} / {{ row.total }}</strong
                >
                <small :class="{ failed: row.failed }">{{ row.status }}</small>
              </div>
            </div>
            <p>
              账号级产品仅在归属地域采集。对象存储统计存储桶，不枚举文件。接口调用数不代表资源总数。
            </p>
          </details>
          <details v-if="m.batch">
            <summary>已入库产品 · 批次 #{{ m.batch }} · 含规则和子资源</summary>
            <div class="coverage-grid">
              <div v-for="[name, count] in products">
                <strong>{{ name }}</strong><small
                  >采到 {{ count.observed }} · 未更新或待复核
                  {{ count.pending }}</small
                >
              </div>
            </div>
          </details>
          <InventoryCheck
            :nodes="m.nodes"
            :batch="m.batch"
            :key="m.scope + '-' + m.batch"
          />
          <details open>
            <summary>需要核查的资产 · {{ issues.length }}</summary>
            <button
              class="finding"
              v-for="n in issues"
              @click="emit('preview', n.id)"
            >
              {{ n.name }} · {{ n.issues?.map(issue).join("、") }}
            </button>
            <p
              v-if="
                m.batch &&
                !issues.length &&
                !m.coverage.published_failures?.length
              "
            >
              本批次未发现缺少关键字段、未解析引用、沿用旧值或待复核的记录。
            </p>
          </details>
          <details open>
            <summary>暂无直接关联的资源 · {{ isolated.length }}</summary>
            <p>
              本批次无法按 ID 确认直接关系。部分产品只返回内嵌字段或地址，空闲云盘和未绑定的公网 IP 也可能没有关联。这不代表资源缺失。
            </p>
            <button
              class="finding"
              v-for="n in isolated"
              @click="emit('preview', n.id)"
            >
              {{ kinds[n.kind] || n.kind }} · {{ n.name }} ·
              {{ n.state || "状态未知" }}
            </button>
          </details>
          <details open>
            <summary>采集接口明细 · 最近发布批次</summary>
            <div
              class="op"
              v-for="o in m.coverage.operations.filter(
                (x) => !onlyGaps || !x.stats,
              )"
            >
              <div>
                <b>{{ o.product }} · {{ o.label }}</b
                ><small>{{ o.operation }}</small>
              </div>
              <span>{{
                o.stats
                  ? o.stats.pages + " 页 · " + o.stats.records + " 条"
                  : o.home
                    ? "由归属地域采集"
                    : "未调用"
              }}</span><a
                v-if="o.url"
                :href="o.url"
                target="_blank"
                rel="noreferrer"
                >文档 ↗</a
              >
            </div>
          </details>
        </div>
        <p v-else class="pad">此范围未授予采集查看权限</p>
      </template>
    </div>
  </div>
</template>
<style scoped>
.overview-board {
  padding: 0 16px 14px;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.overview-board details {
  margin-top: 10px;
}
.overview-board summary {
  cursor: pointer;
}
.freshness {
  padding: 12px 20px;
  background: #fff7e6;
  color: #794614;
  border-left: 3px solid #db9426;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.atlas .freshness p {
  color: inherit;
  margin: 3px 0 7px;
}
.freshness summary {
  cursor: pointer;
}
.retained {
  max-height: 260px;
  overflow: auto;
  background: white;
}
.freshness .link {
  margin-top: 6px;
}

.atlas {
  display: grid;
  gap: 16px;
  min-width: 0;
}
.controls,
.caption,
.heading-row,
.pills,
.machine span,
.op {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.toolbar {
  padding: 16px 22px;
}
.controls button {
  padding: 8px 14px;
  border-radius: 7px;
  color: #52647d;
}
.controls button.chosen {
  background: #e9f1ff;
  color: #2056c2;
  font-weight: 600;
}
.toolbar select,
.heading-row > span,
.caption > :last-child {
  margin-left: auto;
}
.totals {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  border-top: 1px solid var(--line);
  margin-top: 14px;
  padding-top: 12px;
}
.totals b {
  font-size: 23px;
}
.heading-row {
  padding: 17px 22px;
  border-bottom: 1px solid var(--line);
}
.heading-row svg {
  color: #276bea;
  width: 26px;
  height: 26px;
}
.heading-row strong {
  font-size: 16px;
}
.heading-row span,
.caption span {
  font-size: 13px;
  color: #536781;
}
.vpc {
  margin: 18px;
  border: 1px solid #bdd2f3;
  background: #f3f8ff;
  border-radius: 12px;
  padding: 16px;
}
.caption button:first-child {
  font-weight: 600;
  color: #1f529f;
}
.subnet {
  padding: 14px;
  border: 1px dashed #74bcb2;
  background: #edf9f6;
  border-radius: 10px;
  margin: 15px 0;
}
.subnet .caption button:first-child {
  color: #086957;
}
.hosts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
  margin: 14px 0;
}
.machine {
  background: white;
  border: 1px solid #d7e7e9;
  box-shadow: 0 2px 5px #1d6b7410;
  border-radius: 8px;
  text-align: left;
  padding: 12px;
  display: block;
  overflow-wrap: anywhere;
}
.machine span {
  font-size: 11px;
  color: #47718b;
  gap: 5px;
}
.machine b {
  display: block;
  font-size: 13px;
  margin: 10px 0 3px;
}
.machine i {
  width: 6px;
  height: 6px;
  background: #1ea680;
  border-radius: 50%;
}
.machine i.off {
  background: #a2afc0;
}
.machine em {
  display: inline-block;
  margin-top: 10px;
  font-style: normal;
  font-size: 11px;
  background: #edf3ff;
  color: #2454a4;
  padding: 2px 6px;
  border-radius: 4px;
}
.pills {
  gap: 7px;
  margin-top: 8px;
}
.pills button {
  padding: 5px 9px;
  background: white;
  border: 1px solid #d5e0ed;
  border-radius: 6px;
  color: #334f74;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.pills button:hover,
.machine:hover {
  border-color: var(--blue);
  color: var(--blue);
}
.index details {
  padding: 0 18px 10px;
}
.business {
  display: grid;
  grid-template-columns: 27% 1fr;
  align-items: center;
  padding: 24px;
}
.anchor {
  padding: 18px;
  border-radius: 12px;
  background: #edf4ff;
  border: 1px solid #b7cdf4;
  overflow-wrap: anywhere;
}
.anchor button {
  margin: 8px 0;
  font-weight: 600;
}
.branches {
  border-left: 2px solid #bbceeb;
  margin-left: 16px;
  padding-left: 18px;
}
.branches > div {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 6px;
}
.branches label {
  color: #577499;
  font-size: 12px;
  min-width: 114px;
}
.branches label:before {
  content: "— ";
  color: #6b8dbd;
}
.op,
.finding {
  justify-content: space-between;
  border-bottom: 1px solid var(--line);
  padding: 10px 0;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.op div {
  flex: 1;
  min-width: 0;
}
.op span {
  color: #157260;
}
.atlas p {
  font-size: 13px;
  color: var(--muted);
}
.atlas p.danger,
.finding {
  color: #ac520b;
}
.controls input {
  width: auto;
  height: auto;
}
@media (max-width: 710px) {
  .totals {
    grid-template-columns: 1fr 1fr;
  }
  .business {
    grid-template-columns: 1fr;
    padding: 12px;
  }
  .vpc {
    margin: 8px;
    padding: 9px;
  }
  .subnet {
    padding: 10px;
  }
  .controls {
    gap: 4px;
  }
  .toolbar select {
    margin: 8px 0 0;
  }
  .branches {
    margin: 12px 0 0;
  }
  .account {
    min-width: 0;
  }
}
</style>

<style scoped>
.overview-board {
  padding: 0 16px 14px;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.overview-board details {
  margin-top: 10px;
}
.overview-board summary {
  cursor: pointer;
}
.coverage-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(158px, 1fr));
  gap: 10px;
}
.coverage-grid div {
  border: 1px solid var(--border, #8996a74d);
  border-radius: 8px;
  padding: 12px;
}
.coverage-grid small {
  display: block;
  margin-top: 4px;
}
.failed {
  color: #d65539;
}
</style>
