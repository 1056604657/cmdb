<script setup lang="ts">
import { computed, ref, onMounted } from "vue";
import { api, type Me } from "./api";
import SecurityReview from "./SecurityReview.vue";
import SecurityPlans from "./SecurityPlans.vue";
const planning = ref(false);
const props = defineProps<{ me: Me; host?: string; hostScope?: number }>();
const tab = ref(props.host ? "findings" : "hosts");
const listTabs = computed(() => [
  ...(!props.host ? [["hosts", "主机巡检"]] : []),
  ["findings", "CVE 安全更新"],
  ...(scopes.value.some(
    (s) =>
      (!props.hostScope || props.hostScope === s.id) &&
      props.me.permissions[s.id]?.includes("security.baseline.read"),
  )
    ? [["baselines", "Linux 安全基线"]]
    : []),
  ...(!props.host ? [["sources", "发行版公告"]] : []),
  ...(scopes.value.some((s) =>
    props.me.permissions[s.id]?.includes("security.fix.plan"),
  )
    ? [["fixes", "修复记录"]]
    : []),
]);
defineEmits(["start"]);
type Host = {
  ID: string;
  Scope: number;
  Generation: number;
  IP: string;
  Reason: string;
  Name: string;
  Native: string;
  OS: string;
  Version: string;
  Arch: string;
  Kernel: string;
  Total: number;
  ReceivedAt: string | null;
  State: string;
  UpdatedAt: string | null;
};
type Package = {
  module?: string;
  kernel_image?: boolean;
  name: string;
  version: string;
  arch: string;
  source_name?: string;
  source_version?: string;
  source_rpm?: string;
};
const scopes = computed(() =>
  props.me.scopes.filter((s) =>
    props.me.permissions[s.id]?.includes("security.read"),
  ),
);
const canStart = computed(() =>
  scopes.value.some((s) =>
    [
      "automation.read",
      "automation.playbook.run",
      "security.inspect.run",
    ].every((a) => props.me.permissions[s.id]?.includes(a)),
  ),
);
const account = (id: number) => {
  const s = scopes.value.find((s) => s.id === id);
  return s
    ? [
        s.provider === "baidu" ? "百度云" : "火山云",
        s.name || s.account,
        s.region,
      ].join(" · ")
    : "";
};
const hosts = ref<Host[]>([]),
  packages = ref<Package[]>([]),
  selected = ref<Host>(),
  scope = ref(""),
  search = ref(""),
  pkg = ref(""),
  hostPage = ref(1),
  page = ref(1),
  total = ref(0),
  busy = ref(false),
  error = ref("");
const states: Record<string, string> = {
  running: "采集中",
  queued: "排队中",
  failed: "采集失败",
  unknown: "结果未知",
  cancelled: "已取消",
  skipped: "已跳过",
  success: "已完成",
};
const date = (v: string | null) =>
  v ? new Date(v).toLocaleString("zh-CN") : "—";
let seq = 0;
async function load(n = 1) {
  const id = ++seq;
  busy.value = true;
  error.value = "";
  page.value = n;
  const h = selected.value;
  const params = new URLSearchParams({
    page: String(n),
    q: h ? pkg.value : search.value,
    scope: scope.value,
  });
  if (h?.Generation != null) params.set("generation", String(h.Generation));
  try {
    const res = await api<{ items: (Host | Package)[]; total: number }>(
      "security/hosts" +
        (h ? "/" + encodeURIComponent(h.ID) + "/packages" : "") +
        "?" +
        params,
    );
    if (id !== seq) return;
    total.value = res.total;
    if (h) packages.value = (res.items || []) as Package[];
    else {
      hosts.value = (res.items || []) as Host[];
      hostPage.value = n;
    }
  } catch {
    if (id === seq)
      error.value = h
        ? "清单不可用，请返回主机列表核对资产和权限。"
        : "读取失败，请检查当前账号授权或重试。";
  } finally {
    if (id === seq) busy.value = false;
  }
}
function open(h?: Host) {
  selected.value = h;
  pkg.value = "";
  load(h ? 1 : hostPage.value);
}
onMounted(() => {
  if (!props.host) load();
});
</script>
<template>
  <div v-if="!planning" class="tabs row">
    <button
      type="button"
      v-for="item in listTabs"
      :key="item[0]"
      :class="{ active: tab === item[0] }"
      :aria-pressed="tab === item[0]"
      @click="tab = item[0]"
    >
      {{ item[1] }}
    </button>
  </div>
  <SecurityReview
    v-if="tab !== 'hosts'"
    :key="tab"
    :host="host"
    :me="me"
    :account="account"
    :mode="tab"
    @plans="tab = 'fixes'"
  />
  <SecurityPlans
    v-else-if="planning"
    :me="me"
    :account="account"
    @close="
      planning = false;
      load(hostPage);
    "
  />
  <section v-else class="panel pad">
    <div class="row">
      <button v-if="selected" @click="open()">← 返回主机</button>
      <h2>{{ selected ? selected.Name + " · 已安装软件包" : "主机巡检" }}</h2>
      <button
        v-if="canStart && !selected"
        class="primary"
        @click="planning = true"
      >
        按账号巡检与计划
      </button>
      <button v-if="canStart && !selected" @click="$emit('start')">
        手选主机
      </button>
    </div>
    <p v-if="!selected">
      清单取自最近一次成功巡检。采集失败不会清空已有数据。<span v-if="canStart"
        >在批量执行中选择 Linux 系统巡检，勾选采集已安装软件包。</span
      >
    </p>
    <p v-else>
      {{ account(selected.Scope) }} · {{ selected.Native }} · {{ selected.OS }}
      {{ selected.Version }}
    </p>
    <form class="row" @submit.prevent="load()">
      <select v-if="!selected" v-model="scope" @change="load()">
        <option value="">全部账号和地域</option>
        <option v-for="s in scopes" :key="s.id" :value="String(s.id)">
          {{ account(s.id) }}
        </option>
      </select>
      <input v-if="selected" v-model="pkg" placeholder="搜索软件包名称" />
      <input v-else v-model="search" placeholder="搜索主机名、实例 ID 或 IP" />
      <button>查询</button
      ><button type="button" @click="load(page)">刷新</button>
    </form>
    <p v-if="busy">正在读取…</p>
    <p v-else-if="error" role="alert">{{ error }}</p>
    <p v-else-if="!total">
      {{ selected ? "未找到匹配的软件包" : "当前范围没有匹配的云服务器" }}
    </p>
    <template v-else>
      <div class="scroll">
        <table v-if="!selected">
          <thead>
            <tr>
              <th>云服务器 / 账号</th>
              <th>操作系统 / 内核</th>
              <th>最近任务</th>
              <th>上次成功入库</th>
              <th>已安装软件包</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="h in hosts" :key="h.ID">
              <td>
                <b>{{ h.Name || h.Native }}</b><small
                  >{{ h.Native }} {{ h.IP }}</small
                ><small>{{ account(h.Scope) }}</small>
              </td>
              <td>
                {{ h.OS || "尚无报告" }} {{ h.Version }} {{ h.Arch
                }}<small>{{ h.Kernel }}</small>
              </td>
              <td>
                {{ states[h.State] || "未巡检"
                }}<small v-if="h.State">{{ date(h.UpdatedAt) }}</small
                ><small v-if="h.Reason">{{ h.Reason }}</small>
              </td>
              <td>
                {{ date(h.ReceivedAt)
                }}<small
                  v-if="
                    h.ReceivedAt &&
                    Date.now() - Date.parse(h.ReceivedAt) > 36 * 3600000
                  "
                  >超过 36 小时未更新</small
                >
              </td>
              <td>
                <button
                  v-if="
                    h.Total &&
                    me.permissions[h.Scope]?.includes('security.packages.read')
                  "
                  @click="open(h)"
                >
                  {{ h.Total }} 个 · 查看</button
                ><span v-else>{{
                  h.Total ? h.Total + " 个 · 无明细权限" : "—"
                }}</span>
              </td>
            </tr>
          </tbody>
        </table>
        <table v-else>
          <thead>
            <tr>
              <th>软件包名称</th>
              <th>安装版本</th>
              <th>架构</th>
              <th>源包</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="p in packages"
              :key="JSON.stringify([p.name, p.version, p.arch])"
            >
              <td>
                {{ p.name
                }}<small v-if="p.kernel_image">当前内核镜像所属包</small>
              </td>
              <td>{{ p.version }}</td>
              <td>{{ p.arch }}</td>
              <td>
                {{ p.source_rpm || p.source_name || "未知" }}
                {{ p.source_version
                }}<small v-if="p.module">模块流 {{ p.module }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="row">
        共 {{ total }} 项 · 第 {{ page }} 页<button
          :disabled="page <= 1"
          @click="load(page - 1)"
        >
          上一页</button
        ><button :disabled="page * 25 >= total" @click="load(page + 1)">
          下一页
        </button>
      </div>
    </template>
  </section>
</template>
<style scoped>
.scroll {
  overflow: auto;
  margin: 16px 0;
}
small {
  display: block;
  margin-top: 4px;
  opacity: 0.8;
}
td,
th {
  text-align: left;
  white-space: nowrap;
  padding: 12px;
}
table {
  width: 100%;
}
.row {
  flex-wrap: wrap;
  gap: 12px;
}
</style>
