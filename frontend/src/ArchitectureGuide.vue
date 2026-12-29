<script setup lang="ts">
import { highlightKey } from "./highlight";
import { computed, ref, watch, provide } from "vue";
import { api, loadPaths, type Asset, type Step } from "./api";
import { kinds } from "./labels";
import Diagram from "./Diagram.vue";
import Branch from "./Branch.vue";
import Icon from "./Icon.vue";
type Item = Pick<
  Asset,
  "id" | "name" | "native_id" | "kind" | "product" | "missing" | "paused"
> & {
  cidr?: string;
  assignment?: { service: string };
  tags?: Record<string, string>;
};
const props = defineProps<{ nodes: Item[]; batch: number; scope: number }>();
const emit = defineEmits<{ preview: [string]; graph: [string] }>();
const topics = [
  {
    label: "请求转到哪里",
    icon: "graph",
    kind: "lb.instance",
    prefer: "负载转发",
    hint: "从负载均衡开始，查看监听端口、转发规则和实际配置的后端。",
  },
  {
    label: "服务器属于哪里",
    icon: "server",
    kind: "compute.instance",
    prefer: "网络归属",
    hint: "外框表示网络范围。切换下方关系，可核对集群、云盘、安全组与出入口。",
  },
  {
    label: "网关如何转换地址",
    icon: "cloud",
    kind: "net.nat",
    prefer: "地址转换",
    hint: "源转换用于出站，目标转换用于入站。地址相同只能提示可能关联的服务器。",
  },
  {
    label: "防火墙保护什么",
    icon: "shield",
    kind: "policy.firewall",
    prefer: "边界防护",
    hint: "查看已登记的防护对象或规则。配置本身不能证明防护已经生效。",
  },
  {
    label: "集群由哪些主机组成",
    icon: "stack",
    kind: "k8s.cluster",
    prefer: "容器归属",
    hint: "从集群查到节点池、容器节点与承载节点的云服务器。",
  },
  {
    label: "哪些主机会自动伸缩",
    icon: "server",
    kind: "compute.scaling",
    prefer: "伸缩成员",
    hint: "查看伸缩组管理的主机，以及关联的负载均衡。",
  },
  {
    label: "MongoDB 节点在哪里",
    icon: "disk",
    kind: "data.mongodb",
    prefer: "实例与节点",
    hint: "按实例查看节点角色、可用区和所在网络。",
  },

  {
    label: "文件存储接到哪里",
    icon: "disk",
    kind: "storage.fs",
    prefer: "文件挂载",
    hint: "从文件系统沿挂载点查看接入的子网和私有网络。",
  },
  {
    label: "函数使用哪些资源",
    icon: "disk",
    kind: "compute.function",
    prefer: "函数依赖",
    hint: "查看函数挂载的文件系统和收集运行日志的日志项目。",
  },
  {
    label: "日志存在哪里",
    icon: "disk",
    kind: "log.project",
    prefer: "日志归属",
    hint: "查看项目包含的日志集或主题，点击节点查看保留时间。",
  },
  {
    label: "消息队列如何配置",
    icon: "disk",
    kind: "mq.rabbit",
    prefer: "实例配置",
    hint: "查看 RabbitMQ 实例和参数，点击实例查看端点和存储。",
  },
];
const live = computed(() => props.nodes.filter((n) => !n.paused && !n.missing));
const index = computed(() => new Map(live.value.map((n) => [n.id, n])));
const groups = computed(() =>
  topics.map((t) => ({
    ...t,
    items: live.value
      .filter((n) => n.kind === t.kind)
      .sort((a, b) => a.name.localeCompare(b.name)),
  })),
);
const chosen = ref(""),
  query = ref(""),
  picked = ref("");
const topic = computed(
  () =>
    groups.value.find((g) => g.kind === chosen.value) ||
    groups.value.find((g) => g.items.length) ||
    groups.value[0],
);
const business = (n: Item) => n.assignment?.service || n.tags?.service || "";
const matches = computed(() =>
  topic.value.items.filter((n) =>
    [n.name, n.native_id, business(n)]
      .join(" ")
      .toLowerCase()
      .includes(query.value.trim().toLowerCase()),
  ),
);
const root = computed(
  () => matches.value.find((n) => n.id === picked.value) || matches.value[0],
);
const asset = ref<Asset>(),
  title = ref(""),
  busy = ref(false),
  error = ref(""),
  page = ref(0);
const titles = computed(() =>
  Array.from(new Set((asset.value?.paths || []).map((p) => p.title))).sort(
    (a, b) => Number(a.endsWith("候选")) - Number(b.endsWith("候选")),
  ),
);
const rows = computed(() =>
  (asset.value?.paths || []).filter((p) => p.title === title.value),
);
const total = computed(
  () => asset.value?.path_counts?.[title.value] ?? rows.value.length,
);
const chunk = 6;
const visible = computed(() =>
  rows.value
    .slice(page.value * chunk, (page.value + 1) * chunk)
    .map((p) => p.steps),
);
const selectedNode = ref("");
const peers = computed(
  () =>
    new Set(
      visible.value
        .filter((row) => row.some((n) => n.id === selectedNode.value))
        .flat()
        .map((n) => n.id),
    ),
);
provide(highlightKey, (id) =>
  !selectedNode.value
    ? undefined
    : id === selectedNode.value
      ? "selected"
      : peers.value.has(id)
        ? "linked"
        : "muted",
);
watch(visible, () => (selectedNode.value = ""));
const inferred = computed(
  () =>
    title.value.endsWith("候选") ||
    visible.value.some((p) => p.some((s) => s.inferred)),
);
const valid = computed(() =>
  (title.value === "网络归属"
    ? rows.value.map((r) => r.steps)
    : visible.value
  ).every(
    (p) =>
      p.length &&
      p.some((s) => s.id === root.value?.id) &&
      p.every((s) => index.value.has(s.id)),
  ),
);
let generation = 0;
watch(
  [root, () => props.batch],
  ([n], _, cleanup) => {
    const ticket = ++generation;
    asset.value = undefined;
    title.value = "";
    page.value = 0;
    error.value = "";
    busy.value = !!n;
    if (!n) return;
    const timer = setTimeout(async () => {
      try {
        const result = await api<Asset>("resources/" + n.id);
        if (ticket !== generation) return;
        if (
          result.id !== n.id ||
          result.scope !== props.scope ||
          result.batch !== props.batch ||
          result.paused ||
          result.missing
        )
          throw Error("资产批次已变更，请刷新账号全景。");
        if (result.graph_pending)
          throw Error("请先重新采集此地域，再查看架构。");
        asset.value = result;
        title.value = titles.value.includes(topic.value.prefer)
          ? topic.value.prefer
          : titles.value[0] || "";
      } catch (e) {
        if (ticket === generation) error.value = String(e);
      } finally {
        if (ticket === generation) busy.value = false;
      }
    }, 180);
    cleanup(() => clearTimeout(timer));
  },
  { immediate: true },
);
async function next() {
  const a = asset.value,
    key = title.value;
  if (!a || busy.value) return;
  const ticket = generation;
  busy.value = true;
  error.value = "";
  try {
    if (key === "网络归属") {
      await loadPaths(a, key);
      return;
    }
    if ((page.value + 1) * chunk >= rows.value.length) await loadPaths(a, key);
    if (generation === ticket && key === title.value) page.value++;
  } catch (e) {
    if (generation === ticket) error.value = String(e);
  } finally {
    if (generation === ticket) busy.value = false;
  }
}
// Merge direct host membership and NIC membership only inside the same subnet.
const networks = computed(() => {
  const groups = new Map<string, Map<string, Map<string, Step>>>();
  for (const path of rows.value) {
    const v = path.steps.find((s) => s.kind === "net.vpc"),
      sub = path.steps.find((s) => s.kind === "net.subnet");
    if (!v || !sub || !index.value.has(v.id) || !index.value.has(sub.id))
      continue;
    if (!groups.has(v.id)) groups.set(v.id, new Map());
    const nets = groups.get(v.id)!;
    if (!nets.has(sub.id)) nets.set(sub.id, new Map());
    for (const s of path.steps)
      if (s.kind === "net.eni" && index.value.has(s.id))
        nets.get(sub.id)!.set(s.id, s);
  }
  return groups;
});
const explanation: Record<string, string> = {
  伸缩成员:
    "伸缩组按容量策略增减成员。成员记录与实际云服务器分别展示，可点击查看缩容保护和主机配置。",
  伸缩接入:
    "伸缩组关联的负载均衡。具体哪些主机正在接收请求，还需要核对转发规则和健康检查。",
  实例与节点:
    "查看数据库包含的节点。点击节点可查看已采到的角色、可用区和组件信息。",
  负载转发:
    "按箭头从监听端口读到后端。服务器组和 IP 组决定请求可以发往哪些目标。",
  监听规则: "监听器按条件匹配请求，未画出转发目标的规则需要检查其动作。",
  后端健康: "负载均衡通过健康检查判断后端能否继续接收请求。",
  容器归属: "节点池管理一组节点，节点运行在具体的云服务器上。",
  边界防护: "展示防火墙关联的资源和规则，实际放行情况还需核对策略。",
  网络归属: "由外到内依次是私有网络、子网，以及接入子网的主机和网卡。",
  公网绑定: "公网地址绑定到图中的资源，是否允许访问还取决于安全策略。",
  安全策略:
    "安全组限制服务器或网卡允许收发的流量，请结合方向、协议和端口阅读。",
  子网策略: "子网访问控制规则会影响该子网进出的流量。",
  存储依赖: "查看服务器挂载的云盘及其快照。",
  路由配置: "不同目的网段可以有不同的下一跳，箭头表示配置中的去向。",
  "SNAT 候选": "主机地址落在源转换规则的网段内，还需核对路由和规则优先级。",
  "DNAT 候选": "目标地址与网卡地址匹配，仍需核对转发端口和安全策略。",
  路由候选: "根据源网段匹配到的可能路由，尚未证实实际出站路径。",
  解析候选: "域名记录的值与资源地址一致，尚未确认资源绑定。",
};
const inventory = computed(() => {
  const sets = new Map<string, Set<string>>();
  for (const step of visible.value.flat()) {
    if (!sets.has(step.kind)) sets.set(step.kind, new Set());
    sets.get(step.kind)!.add(step.id);
  }
  return [...sets]
    .map(([k, ids]) => (kinds[k] || k) + " " + ids.size)
    .join(" · ");
});
</script>
<template>
  <div class="guide">
    <div class="questions">
      <button
        v-for="g in groups"
        :key="g.kind"
        :disabled="!g.items.length"
        :aria-pressed="topic.kind === g.kind"
        @click="
          chosen = g.kind;
          query = '';
          picked = '';
        "
      >
        <Icon :name="g.icon" />{{ g.label }}<b>{{ g.items.length }}</b>
      </button>
    </div>
    <p>
      按本地域最近发布的清单展示，排除未更新和待复核的资产。0
      表示本批次没有可展示的对象，采集是否成功请查采集记录。
    </p>
    <template v-if="live.length && topic.items.length">
      <div class="filter">
        <input
          aria-label="查找导览资源"
          placeholder="搜索名称、资源 ID 或业务"
          v-model="query"
          @input="picked = ''"
        />
        <select
          aria-label="导览资源"
          :value="root?.id"
          @change="picked = ($event.target as HTMLSelectElement).value"
        >
          <option v-for="n in matches" :key="n.id" :value="n.id">
            {{ n.name || n.native_id }} · {{ business(n) || n.product }} ·
            {{ n.native_id }}
          </option>
        </select>
        <button v-if="root" class="link" @click="emit('graph', root.id)">
          完整拓扑 ›
        </button>
      </div>
      <p v-if="!root">未找到匹配资源。</p>
      <template v-else>
        <p v-if="!asset || !titles.length">{{ topic.hint }}</p>
        <p role="alert" v-if="error">{{ error }}</p>
        <p role="status" v-if="busy">正在读取关系…</p>
        <template v-if="asset">
          <div class="tabs">
            <button
              v-for="t in titles"
              :key="t"
              :aria-pressed="t === title"
              :disabled="busy"
              @click="
                title = t;
                page = 0;
                error = '';
              "
            >
              {{ t }} · {{ asset.path_counts?.[t] }}
            </button>
          </div>
          <p v-if="!titles.length">
            尚无可绘制的路径。<button
              class="link"
              @click="emit('preview', root.id)"
            >
              查看资源详情
            </button>
          </p>
          <template v-else>
            <p v-if="!titles.includes(topic.prefer)" class="notice">
              暂无{{ topic.prefer }}路径，下方展示该资源的其他关系。
            </p>
            <p>
              {{
                explanation[title] || (title === topic.prefer ? topic.hint : "")
              }}
            </p>
            <div class="readout" v-if="title !== '网络归属' && valid">
              本页资源 · {{ inventory }}
            </div>
            <p v-if="inferred" class="notice">
              候选关系 · 虚线表示按地址或网段匹配，仍需核实。
            </p>
            <p
              v-if="(title === '网络归属' && !networks.size) || !valid"
              role="alert"
            >
              路径信息不完整，请核查采集结果。
            </p>
            <template v-else-if="title === '网络归属'">
              <div class="boundary" v-for="[id, subs] in networks" :key="id">
                <button @click="emit('preview', id)">
                  私有网络 · {{ index.get(id)?.name }}　{{
                    index.get(id)?.cidr
                  }}
                </button>
                <div
                  class="boundary subnet-box"
                  v-for="[sid, nics] in subs"
                  :key="sid"
                >
                  <button @click="emit('preview', sid)">
                    子网 · {{ index.get(sid)?.name }}　{{
                      index.get(sid)?.cidr
                    }}
                  </button>
                  <div class="devices">
                    <button class="host" @click="emit('preview', root.id)">
                      {{ root.product }} · {{ root.name }}
                    </button>
                    <button
                      v-for="[nid, nic] in nics"
                      :key="nid"
                      @click="emit('preview', nid)"
                    >
                      接入网卡 · {{ nic.name }}
                    </button>
                  </div>
                </div>
              </div>
            </template>
            <div
              v-else
              class="canvas"
              :key="root.id + title + page"
              :class="{ candidate: inferred }"
            >
              <button
                v-if="selectedNode"
                class="link"
                @click="selectedNode = ''"
              >
                清除高亮 ×
              </button>
              <Diagram :title="title"
                ><Branch
                  :routes="visible"
                  :focus="root.id"
                  @jump="
                    selectedNode = $event;
                    emit('preview', $event);
                  "
              /></Diagram>
            </div>
            <div class="paging">
              <small>点击资源查看详情。配置关系不保证流量实际可达。</small>
              <template v-if="title === '网络归属'">
                <span>已读取 {{ rows.length }} / {{ total }} 条路径</span>
                <button
                  v-if="rows.length < total"
                  class="btn"
                  :disabled="busy"
                  @click="next"
                >
                  更多网卡
                </button>
              </template>
              <template v-else-if="total > chunk">
                <button class="btn" :disabled="!page || busy" @click="page--">
                  上一页
                </button>
                <span
                  >{{ page * chunk + 1 }}–{{ page * chunk + visible.length }} /
                  {{ total }} 条路径</span
                >
                <button
                  class="btn"
                  :disabled="(page + 1) * chunk >= total || busy"
                  @click="next"
                >
                  下一页
                </button>
              </template>
            </div>
          </template>
        </template>
      </template>
    </template>
  </div>
</template>
<style scoped>
.readout {
  font-size: 13px;
  line-height: 1.8;
  color: #24559f;
  font-weight: 600;
}

.guide {
  padding: 20px;
  container-type: inline-size;
  min-width: 0;
}
.questions,
.filter,
.paging,
.tabs,
.devices {
  display: flex;
  gap: 9px;
  flex-wrap: wrap;
  align-items: center;
}
.questions button,
.tabs button,
.devices button {
  padding: 9px 12px;
  border: 1px solid var(--line);
  border-radius: 8px;
  display: flex;
  gap: 7px;
  align-items: center;
  overflow-wrap: anywhere;
}
.questions b {
  margin-left: auto;
}
.questions svg {
  width: 17px;
}
button[aria-pressed="true"],
.devices .host {
  background: #2259be;
  color: white;
  border-color: #2259be;
}
.filter select,
.filter input {
  min-width: 0;
  max-width: 100%;
  flex: 1 1 200px;
}
.filter select {
  flex-grow: 2;
}
p,
.paging {
  color: var(--muted);
  font-size: 13px;
}
.tabs button {
  font-size: 13px;
  padding: 6px 9px;
}
.canvas,
.boundary {
  margin-top: 15px;
  border-radius: 10px;
  padding: 15px;
  border: 1px solid #cbdcf1;
  background: #f3f7fe;
}
.canvas {
  --w: 134px;
  --tone: #316ab4;
  overflow: auto;
}
.candidate {
  --tone: #a86711;
}
.notice,
[role="alert"] {
  color: #a45912;
}
.boundary > button {
  color: #214f95;
  overflow-wrap: anywhere;
  text-align: left;
}
.subnet-box {
  border: 1px dashed #70aeaa;
  background: #f5fffc;
}
.devices {
  margin-top: 12px;
}
.paging {
  margin-top: 12px;
}
.paging small {
  margin-right: auto;
  font-size: 13px;
}
@container (max-width:620px) {
  .questions button {
    width: 100%;
  }
  .canvas,
  .boundary {
    padding: 9px;
  }
  .canvas {
    max-height: none;
  }
  .filter select {
    flex-basis: 100%;
  }
}
</style>
