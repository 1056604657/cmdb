<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from "vue";
import { api, type Me } from "./api";
const props = defineProps<{
  me: Me;
  account: (id: number) => string;
  mode: string;
  host?: string;
}>();
const emit = defineEmits(["plans"]);
type Summary = {
  Hosts: number;
  Inventoried: number;
  Assessed: number;
  Impacted: number;
  Pending: number;
  Unsupported: number;
  Stale: number;
};
type Finding = {
  ID: number;
  Scope: number;
  Name: string;
  Host: string;
  Native: string;
  Installed: string;
  Arch: string;
  Fixed: string;
  Severity: string;
  Channel: string;
  Notice: string;
  CVEs: string[];
  OS: string;
  Version: string;
  Stale: boolean;
};
type Feed = {
  Key: string;
  State: string;
  Skipped: number;
  Rules: number;
  Message: string;
  Published: string;
  Revision: string;
};
type Baseline = {
  ResourceID: string;
  Scope: number;
  Host: string;
  Native: string;
  OS: string;
  Passed: number;
  Failed: number;
  Unknown: number;
  Results: Record<string, string>;
  CheckedAt: string;
};
type Change = {
  Name: string;
  Arch: string;
  Current: string;
  Required: string;
  Candidate: string;
  Repo: string;
  SHA256: string;
  CVEs: string[];
};
type Target = {
  Name: string;
  IP: string;
  VPC: string;
  Scope: number;
  Native: string;
  Alias: string;
  Fingerprint: string;
};
type FixHost = {
  Target: Target;
  Account: string;
  Provider: string;
  Region: string;
  Kernel: string;
  OS: string;
  Version: string;
  Changes: Change[];
};
type Plan = {
  ID: string;
  Hash: string;
  Hosts: FixHost[];
  Expires: string;
  CreatedAt: string;
  State: string;
  Message: string;
  Operator: string;
  Stop: boolean;
  Index: number;
  Commit: string;
};
const titles: Record<string, string> = {
  findings: "CVE 安全更新",
  baselines: "Linux 安全基线",
  sources: "发行版公告",
  fixes: "修复记录",
};
const rules: Record<string, string[]> = {
  "SSH-01": [
    "禁止 root 直接登录",
    "核对 SSH 全局设置和 Match 例外，先验证普通运维账号。",
  ],
  "SSH-02": ["关闭 SSH 口令认证", "验证密钥登录后再调整全局口令认证设置。"],
  "ACC-01": ["本地 UID 0 唯一", "人工核对是否仅 root 使用 UID 0。"],
  "ACC-02": [
    "可登录账号无空口令",
    "普通巡检不读取口令数据库，请由管理员在本机核实。",
  ],
  "FILE-01": [
    "账号文件权限",
    "核实 passwd 和 group 归 root 所有，组和其他用户不可写。",
  ],
  "FILE-02": [
    "口令文件权限",
    "核实 shadow 的所有者、组和权限位，遵循发行版默认策略。",
  ],
  "MAC-01": ["SELinux 强制模式", "确认应用兼容后再启用 enforcing。"],
  "MAC-02": ["AppArmor 已加载策略", "检查内核支持和已加载的策略。"],
  "FW-01": [
    "主机防火墙服务",
    "核对 firewalld 或 UFW 状态。其他防火墙需人工核实，未判断规则是否充分。",
  ],
  "TIME-01": ["系统时钟已同步", "检查 NTP 或 chrony 的同步状态。"],
  "AUDIT-01": ["本地审计已启用", "按公司要求检查 auditd 服务和内核审计状态。"],
};
const status: Record<string, string> = {
  pass: "通过",
  fail: "需检查",
  unknown: "待核实",
  na: "不适用",
  queued: "等待同步",
  syncing: "同步中",
  failed: "同步失败",
  ready: "可用",
  checking: "排队预检",
  preparing: "只读预检",
  approved: "已确认",
  requested: "复核权限",
  signed: "已签发",
  running: "执行中",
  verifying: "复检中",
  verified: "复检完成",
  blocked: "已阻断",
  stopped: "已停止",
  expired: "已过期",
};
const levels: Record<string, string> = {
  critical: "严重",
  important: "重要",
  high: "高危",
  medium: "中危",
  moderate: "中等",
  low: "低危",
  negligible: "较低",
};
const date = (v: string) =>
  v && Date.parse(v) > 0 ? new Date(v).toLocaleString("zh-CN") : "尚未成功";
const scopes = computed(() =>
  props.me.scopes.filter(
    (s) =>
      !s.demo &&
      props.me.permissions[s.id]?.includes("security.read") &&
      (props.mode !== "baselines" ||
        props.me.permissions[s.id]?.includes("security.baseline.read")),
  ),
);
const has = (scope: number, action: string) =>
  props.me.permissions[scope]?.includes(action);
const canPlan = (scope: number) =>
  [
    "security.fix.plan",
    "security.packages.read",
    "security.inspect.run",
    "automation.read",
    "automation.playbook.run",
  ].every((a) => has(scope, a));
const scope = ref(""),
  term = ref(""),
  level = ref(""),
  error = ref(""),
  note = ref(""),
  page = ref(1),
  total = ref(0),
  checked = ref<number[]>([]),
  working = ref(false),
  loading = ref(false);
const summary = ref<Summary>(),
  findings = ref<Finding[]>([]),
  baselines = ref<Baseline[]>([]),
  feeds = ref<Feed[]>([]),
  plans = ref<Plan[]>([]),
  enabled = ref(false);
const approve = ref<Plan>(),
  password = ref(""),
  ack = ref(false),
  modal = ref<HTMLDialogElement>(),
  now = ref(Date.now());
const chosen = computed(() =>
  findings.value.filter((f) => checked.value.includes(f.ID)),
);
const hosts = computed(
  () => new Set(chosen.value.map((f) => f.Scope + "|" + f.Native)).size,
);
const noticeLink = (f: Finding) =>
  f.OS === "rocky"
    ? "https://errata.rockylinux.org/" + f.Notice
    : "https://ubuntu.com/security/notices/" + f.Notice;
let seq = 0;
async function load(n = 1, quiet = false) {
  const id = ++seq;
  if (!quiet) {
    checked.value = [];
    loading.value = true;
    page.value = n;
    error.value = "";
  }
  const query = new URLSearchParams({
    page: String(n),
    q: term.value,
    scope: scope.value,
    severity: level.value,
    host: props.host || "",
  });
  try {
    if (props.mode === "fixes") {
      const r = await api<{ items: Plan[]; enabled: boolean }>(
        "security/fixes",
      );
      if (seq !== id) return;
      plans.value = r.items || [];
      enabled.value = r.enabled;
    } else if (props.mode === "sources") {
      const r = await api<{ items: Feed[] }>("security/sources");
      if (seq === id) feeds.value = r.items || [];
    } else {
      const [r, s] = await Promise.all([
        api<{ items: (Finding | Baseline)[]; total: number }>(
          "security/" + props.mode + "?" + query,
        ),
        props.mode === "findings"
          ? api<Summary>("security/summary?scope=" + scope.value)
          : null,
      ]);
      if (seq !== id) return;
      total.value = r.total;
      if (s) {
        summary.value = s;
        findings.value = (r.items || []) as Finding[];
      } else baselines.value = (r.items || []) as Baseline[];
    }
  } catch {
    if (seq === id) error.value = "数据暂不可用，请检查权限后刷新。";
  } finally {
    if (seq === id) loading.value = false;
  }
}
async function send(path: string, body: unknown) {
  if (working.value) return;
  working.value = true;
  error.value = "";
  note.value = "";
  try {
    await api("security/" + path, "POST", body);
    if (path === "fixes") {
      emit("plans");
      return;
    }
    note.value =
      path === "sources" ? "已加入同步队列" : "已提交，请查看最新状态";
    await load();
  } catch {
    error.value =
      "请求未确认成功，请刷新记录，核对权限、登录身份、巡检和公告时效。不要重复提交。";
  } finally {
    working.value = false;
  }
}
function review(p: Plan) {
  approve.value = p;
  ack.value = false;
  password.value = "";
  modal.value?.showModal();
}
function confirmPlan() {
  const p = approve.value;
  if (
    !p ||
    !ack.value ||
    !password.value ||
    Date.parse(p.Expires) <= Date.now()
  )
    return;
  const body = { Hash: p.Hash, Checked: true, Password: password.value };
  modal.value?.close();
  password.value = "";
  approve.value = undefined;
  send("fixes/" + p.ID + "/confirm", body);
}
function precheck() {
  if (
    !chosen.value.length ||
    !window.confirm(
      "将只读检查以下主机的仓库、依赖和版本，不会安装软件。\n" +
        chosen.value
          .map(
            (f) =>
              props.account(f.Scope) +
              " · " +
              f.Host +
              " / " +
              f.Native +
              " · " +
              f.Name +
              " " +
              f.Arch,
          )
          .join("\n"),
    )
  )
    return;
  send("fixes", { Findings: checked.value });
}
let timer: number, poll: number;
watch([term, level, scope], () => {
  checked.value = [];
});
onMounted(() => {
  load();
  timer = window.setInterval(() => (now.value = Date.now()), 1000);
  poll = window.setInterval(() => {
    if (
      ["fixes", "sources"].includes(props.mode) &&
      !document.hidden &&
      !loading.value &&
      !working.value &&
      !modal.value?.open
    )
      load(1, true);
  }, 5000);
});
onUnmounted(() => {
  clearInterval(timer);
  clearInterval(poll);
  seq++;
});
</script>
<template>
  <section class="panel pad review">
    <div class="row">
      <h2>{{ titles[mode] }}</h2>
      <button @click="load(page)">刷新</button>
    </div>
    <form
      v-if="['findings', 'baselines'].includes(mode)"
      class="row"
      @submit.prevent="load()"
    >
      <select v-if="!host" v-model="scope" @change="load()">
        <option value="">全部账号和地域</option>
        <option v-for="s in scopes" :value="String(s.id)" :key="s.id">
          {{ account(s.id) }}
        </option>
      </select>
      <input
        v-model="term"
        :placeholder="
          mode === 'findings'
            ? '主机、IP、包、CVE、公告'
            : '主机、实例 ID 或 IP'
        "
      />
      <select v-if="mode === 'findings'" v-model="level" @change="load()">
        <option value="">全部严重度</option>
        <option v-for="(v, k) in levels" :key="k" :value="k">
          {{ v }}
        </option></select
      ><button>查询</button>
    </form>
    <p role="alert" v-if="error">{{ error }}</p>
    <p v-if="note">{{ note }}</p>
    <p v-if="loading">正在读取…</p>
    <template v-else-if="mode === 'findings'">
      <div v-if="summary && !host" class="metrics">
        <div>
          云服务器<b>{{ summary.Hosts }}</b>
        </div>
        <div>
          已采包<b>{{ summary.Inventoried }}</b>
        </div>
        <div>
          已比对公告<b>{{ summary.Assessed }}</b>
        </div>
        <div>
          有更新建议<b>{{ summary.Impacted }}</b>
        </div>
      </div>
      <p v-if="summary && !host">
        当前范围内待比对 {{ summary.Pending }} 台 · 尚未支持
        {{ summary.Unsupported }} 台 · 清单或公告失效 {{ summary.Stale }} 台
      </p>
      <p>
        按发行版已发布的安全公告比对包版本。列出的 CVE
        属于该公告，需核实安装来源、模块和订阅。未覆盖的内核条件和未发布补丁的漏洞不会列出。
      </p>
      <div class="row" v-if="scopes.some((s) => canPlan(s.id))">
        <button
          class="primary"
          :disabled="working || !checked.length"
          @click="precheck"
        >
          检查可用更新 · {{ hosts }} 台</button
        >仅预检，升级需运维另行确认
      </div>
      <div v-if="total" class="scroll">
        <table>
          <thead>
            <tr>
              <th>选择</th>
              <th>服务器</th>
              <th>公告及关联 CVE</th>
              <th>软件包</th>
              <th>安装版本 → 公告修复版本</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="f in findings" :key="f.ID">
              <td>
                <input
                  type="checkbox"
                  :aria-label="'预检 ' + f.Host + ' ' + f.Name"
                  v-model="checked"
                  :value="f.ID"
                  :disabled="working || f.Stale || !canPlan(f.Scope)"
                />
              </td>
              <td>
                <strong>{{ f.Host || f.Native }}</strong
                ><small>{{ f.Native }} · {{ f.OS }} {{ f.Version }}</small
                ><small>{{ account(f.Scope) }}</small
                ><small v-if="f.Stale" class="risk">数据待刷新，禁止修复</small>
              </td>
              <td>
                <b class="risk">{{
                  levels[f.Severity] || f.Severity || "未评级"
                }}</b>
                <a :href="noticeLink(f)" target="_blank" rel="noreferrer">{{
                  f.Notice
                }}</a>
                <details>
                  <summary>{{ f.CVEs[0] }} · {{ f.CVEs.length }} 项</summary>
                  <div v-for="id in f.CVEs" :key="id">{{ id }}</div>
                </details>
              </td>
              <td>
                {{ f.Name }}<small>{{ f.Arch }} · {{ f.Channel }}</small>
              </td>
              <td>
                {{ f.Installed }}<small>→ {{ f.Fixed }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!error">
        当前条件下未找到可列出的安全更新。请核对已采包主机数与公告状态，不能据此判断没有漏洞。
      </p>
    </template>
    <template v-else-if="mode === 'baselines'">
      <p>
        检查结果来自最近一次勾选基线的巡检。只读检查不会更改系统配置。待核实表示权限或证据不足。
      </p>
      <p v-if="!total">暂无报告，请在巡检时勾选 Linux 安全基线。</p>
      <details v-for="b in baselines" :key="b.ResourceID" class="box">
        <summary>
          {{ b.Host || b.Native }} · {{ account(b.Scope) }} · 通过
          {{ b.Passed }} · 需检查 {{ b.Failed }} · 待核实 {{ b.Unknown }} ·
          {{ date(b.CheckedAt) }}
          {{ now - Date.parse(b.CheckedAt) > 36 * 3600000 ? "（已过期）" : "" }}
        </summary>
        <div class="check" v-for="(s, k) in b.Results" :key="k">
          <b :class="{ risk: s === 'fail' }">{{ status[s] }}</b
          ><strong>{{ rules[k]?.[0] }}</strong
          ><span>{{ rules[k]?.[1] }}</span>
        </div>
      </details>
    </template>
    <template v-else-if="mode === 'sources'">
      <p>
        由 managed-worker 在首次采包后同步，每 24
        小时刷新。只下载公共元数据，不向公网提交主机清单。
      </p>
      <p v-if="!feeds.length">等待受支持系统的首次巡检和公告同步。</p>
      <div v-for="f in feeds" :key="f.Key" class="box">
        <div class="row">
          <b>{{ f.Key }}</b
          >{{ status[f.State] }}
          {{
            now - Date.parse(f.Published) > 48 * 3600000
              ? " · 尚无有效版本"
              : ""
          }}<button
            v-if="
              me.admin && scopes.some((s) => has(s.id, 'security.feed.manage'))
            "
            :disabled="working || f.State === 'syncing'"
            @click="send('sources', { Key: f.Key })"
          >
            重新同步
          </button>
        </div>
        <p>
          最近成功 {{ date(f.Published) }} · 规则 {{ f.Rules }} · 跳过的记录
          {{ f.Skipped }} · {{ f.Revision?.slice(0, 12) }}
        </p>
        {{ f.Message }}
      </div>
    </template>
    <template v-else>
      <p v-if="!enabled">本部署未配置专用签发密钥，禁止执行升级。</p>
      <p v-if="!plans.length">
        暂无修复记录。请在 CVE 安全更新中选择主机和软件包，先检查可用更新。
      </p>
      <article v-for="p in plans" :key="p.ID" class="box">
        <div class="row">
          <strong>{{
            p.State === "ready" ? "等待最终确认" : status[p.State] || p.State
          }}</strong
          >{{ p.Operator }} · {{ date(p.CreatedAt) }} · 已复检 {{ p.Index }} /
          {{ p.Hosts.length }} 台
        </div>
        <p>{{ p.Message }}</p>
        <details>
          <summary>查看方案 {{ p.ID }}</summary>
          <div v-for="h in p.Hosts" :key="h.Target.Alias">
            <b
              >{{ account(h.Target.Scope) }} · {{ h.Target.Name }} ·
              {{ h.Target.IP }}</b
            >
            <div v-for="x in h.Changes" :key="x.Name + x.Arch">
              {{ x.Name }} {{ x.Arch }} · {{ x.Current }} →
              {{ x.Candidate || "待预检" }} · {{ x.Repo }}
            </div>
          </div>
        </details>
        <div class="row">
          <button
            v-if="p.State === 'ready'"
            :disabled="
              !enabled ||
              working ||
              now >= Date.parse(p.Expires) ||
              !p.Hosts.every((h) => has(h.Target.Scope, 'security.fix.confirm'))
            "
            @click="review(p)"
          >
            核对并确认
          </button>
          <button
            v-if="
              !p.Stop &&
              [
                'checking',
                'preparing',
                'ready',
                'approved',
                'requested',
                'signed',
                'running',
                'verifying',
              ].includes(p.State)
            "
            :disabled="working"
            @click="send('fixes/' + p.ID + '/stop', {})"
          >
            停止后续操作
          </button>
        </div>
      </article>
    </template>
    <div v-if="['findings', 'baselines'].includes(mode) && total" class="row">
      第 {{ page }} 页 · 共 {{ total }} 条<button
        :disabled="page <= 1"
        @click="load(page - 1)"
      >
        上一页</button
      ><button :disabled="page * 25 >= total" @click="load(page + 1)">
        下一页
      </button>
    </div>
    <dialog
      ref="modal"
      @close="
        password = '';
        ack = false;
      "
    >
      <template v-if="approve">
        <h2>运维最终确认</h2>
        <p>
          方案 {{ approve.ID }} · {{ approve.Operator }} ·
          {{ date(approve.Expires) }} 前有效
        </p>
        <p class="risk">
          确认后立即按以下顺序逐台升级，遇错停止。只允许清单内的升级，不新增、删除包或重启主机。安装脚本可能重启服务或中断业务，执行后可能需人工重启。
        </p>
        <div v-for="(h, i) in approve.Hosts" :key="h.Target.Alias" class="box">
          <strong
            >{{ i + 1 }}. {{ account(h.Target.Scope) }} · {{ h.Account }} ·
            {{ h.Target.Name }}</strong
          >
          <p>
            {{ h.Target.Native }} · {{ h.Target.IP }} · VPC
            {{ h.Target.VPC || "待核对" }} · {{ h.OS }} {{ h.Version }} ·
            {{ h.Kernel }}
          </p>
          <div v-for="x in h.Changes" :key="x.Name + x.Arch">
            <b>升级 {{ x.Name }} / {{ x.Arch }}</b> {{ x.Current }} →
            {{ x.Candidate
            }}<small
              >来源 {{ x.Repo }} · 要求至少 {{ x.Required }} ·
              {{ x.CVEs.join("、") }}</small
            ><small>SHA256 {{ x.SHA256 }}</small>
          </div>
        </div>
        <p>巡检版本 {{ approve.Commit }} · 方案摘要 {{ approve.Hash }}</p>
        <label
          ><input type="checkbox" v-model="ack" />
          我已逐台核对目标和包版本，并确认当前处于维护窗口</label
        >
        <p>
          <label
            >当前运维账号密码
            <input
              type="password"
              v-model="password"
              autocomplete="current-password"
          /></label>
        </p>
        <div class="row">
          <button @click="modal?.close()">取消</button
          ><button
            class="primary"
            :disabled="
              working || !password || !ack || now >= Date.parse(approve.Expires)
            "
            @click="confirmPlan"
          >
            确认在 {{ approve.Hosts.length }} 台服务器上执行
            {{ approve.Hosts.reduce((n, h) => n + h.Changes.length, 0) }} 项变更
          </button>
        </div>
      </template>
    </dialog>
  </section>
</template>
<style scoped>
.review {
  min-width: 0;
  overflow-wrap: anywhere;
}
.row {
  flex-wrap: wrap;
  gap: 12px;
  margin: 12px 0;
}
h2 {
  margin: 0 auto 0 0;
}
.metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(135px, 1fr));
  gap: 12px;
  margin: 18px 0;
}
.metrics div,
.box {
  padding: 16px;
  border: 1px solid #899bb044;
  border-radius: 10px;
  margin: 10px 0;
}
.metrics b {
  display: block;
  font-size: 26px;
  margin-top: 6px;
}
.scroll {
  overflow: auto;
}
table {
  width: 100%;
  text-align: left;
}
td,
th {
  padding: 12px;
  min-width: 140px;
}
td:first-child,
th:first-child {
  min-width: 52px;
}
small {
  display: block;
  margin-top: 5px;
  opacity: 0.85;
}
.risk {
  color: #ce6426;
}
summary {
  cursor: pointer;
}
.check {
  display: grid;
  grid-template-columns: 80px 1fr 2fr;
  gap: 10px;
  padding: 12px 0;
  border-top: 1px solid #899bb044;
}
dialog {
  width: min(780px, 94vw);
  max-height: 87vh;
  overflow: auto;
  overflow-wrap: anywhere;
  border: 1px solid #899bb055;
  border-radius: 14px;
  padding: 24px;
  background: var(--panel, white);
  color: inherit;
}
dialog::backdrop {
  background: #09172988;
}
input,
select {
  max-width: 100%;
}
@media (max-width: 600px) {
  .check {
    grid-template-columns: 70px 1fr;
  }
  .check span {
    grid-column: 1/-1;
  }
}
</style>
