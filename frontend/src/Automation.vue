<script setup lang="ts">
import {
  computed,
  defineAsyncComponent,
  onMounted,
  onUnmounted,
  ref,
  watch,
  nextTick,
} from "vue";
import { api, requestUUID, type Me } from "./api";
import Icon from "./Icon.vue";
const BashEditor = defineAsyncComponent(() => import("./BashEditor.vue"));
type Template = {
  id: string;
  title: string;
  path: string;
};
type Schedule = {
  ID: number;
  Packages: boolean;
  Daily: string;
  Commit: string;
  Targets: Host[];
  Next: string;
  Note: string;
  Stopped: boolean;
  Disk: number;
  Memory: number;
};
const props = defineProps<{ me: Me }>();
type Host = {
  ResourceID: string;
  Generation: number;
  Alias: string;
  Fingerprint: string;
  Tags: string;
  OS: string;
  IP: string;
  Scope: number;
  Name: string;
  Native: string;
  VPC: string;
  Blocked: string;
};
type View = {
  templates: Template[] | null;
  hosts: Host[];
  verified: boolean;
  commit: string;
  revision: string;
  online: boolean;
};
type Task = {
  Title: string;
  ScheduleID: number;
  Forks: number;
  HasOutput: boolean;
  ID: number;
  Target: Host;
  Batch: string;
  Operation: string;
  State: string;
  Message: string;
  Commit: string;
  Disk: number;
  Memory: number;
  CreatedAt: string;
  Summary?: {
    health: string;
    load_1_5_15: number[];
    os_id: string;
    os_version: string;
    uptime_seconds: number;
  };
};
const view = ref<View>(),
  chosen = ref<Host[]>([]),
  tasks = ref<Task[]>([]),
  q = ref(""),
  scope = ref(0),
  onlyChosen = ref(false),
  loading = ref(false),
  statusFilter = ref(""),
  keyHost = ref<Host>(),
  keyDialog = ref<HTMLDialogElement>(),
  op = ref("playbook"),
  disk = ref(85),
  memory = ref(90),
  busy = ref(false),
  error = ref(""),
  previewError = ref(""),
  page = ref("new"),
  history = computed(() => page.value === "history" || page.value === "alerts"),
  schedules = ref<Schedule[]>([]),
  notices = ref<Task[]>([]),
  outputDialog = ref<HTMLDialogElement>(),
  resultText = ref(""),
  outputName = ref(""),
  script = ref(""),
  params = ref(""),
  forks = ref(5),
  logText = ref(""),
  logBox = ref<HTMLElement>(),
  daily = ref(false),
  hour = ref("08:00"),
  template = ref(""),
  batch = ref(""),
  dialog = ref<HTMLDialogElement>();
const scopes = computed(() =>
  props.me.scopes.filter((s) =>
    props.me.permissions[s.id]?.includes("automation.read"),
  ),
);
const can = (id: number, role: string) =>
  props.me.permissions[id]?.includes("automation." + role);
const anyRole = (...roles: string[]) =>
  scopes.value.some((s) => roles.every((r) => can(s.id, r)));

const change = computed(() => ["playbook", "shell"].includes(op.value));
const collectPackages = ref(false),
  baseline = ref(false);
const authorized = (scope: number) =>
  ["security.read", "security.inspect.run"].every((a) =>
    props.me.permissions[scope]?.includes(a),
  );
const inventory = computed(
  () => op.value === "inspect" && collectPackages.value,
);
const recurring = computed(() => op.value === "inspect" && daily.value);
const selected = computed(() =>
  view.value?.templates?.find((t) => t.id === template.value),
);
const bytes = computed(() => new TextEncoder().encode(script.value).length);
const access = (op: string) =>
  op === "shell"
    ? "shell.run"
    : ["playbook", "custom"].includes(op)
      ? "custom.run"
      : "playbook.run";
const nameOf = (type: string) =>
  ({
    shell: "Bash 脚本",
    playbook: "GitLab Playbook",
    custom: "历史命令",
    ping: "SSH 接入检查",
    security_inspect: "软件包巡检",
    inspect: "Linux 系统巡检",
  })[type] || type;
const vars = computed(() => {
  if (!params.value.trim()) return {};
  try {
    const v = JSON.parse(params.value);
    if (
      v &&
      typeof v === "object" &&
      !Array.isArray(v) &&
      new TextEncoder().encode(params.value).length <= 65536
    )
      return v;
  } catch {}
  return null;
});
watch([script, params, template, op], () => {
  previewError.value = "";
});
const account = (id: number) => {
  const s = scopes.value.find((x) => x.id === id);
  return s
    ? [
        s.provider === "baidu" ? "百度云" : "火山云",
        s.name || s.account,
        s.region,
      ].join(" · ")
    : "—";
};
const reason = (h: Host) =>
  inventory.value &&
  (!authorized(h.Scope) ||
    (baseline.value &&
      !props.me.permissions[h.Scope]?.includes("security.baseline.read")))
    ? "缺少安全巡检权限"
    : (!view.value?.online && h.Blocked === "待登记主机公钥"
        ? "执行器离线"
        : h.Blocked) ||
      (change.value
        ? !can(h.Scope, access(op.value)) || !can(h.Scope, "output.read")
          ? "缺少提交或输出权限"
          : ""
        : !can(h.Scope, "playbook.run") ||
            (recurring.value && !can(h.Scope, "schedule"))
          ? "无执行权限"
          : "");
const visible = computed(
  () =>
    view.value?.hosts.filter(
      (h) =>
        (!scope.value || h.Scope === scope.value) &&
        (!onlyChosen.value || chosen.value.includes(h)) &&
        [h.Name, h.Native, h.IP, h.VPC, h.Tags, h.OS]
          .join(" ")
          .toLowerCase()
          .includes(q.value.trim().toLowerCase()),
    ) || [],
);
const selectable = computed(() => visible.value.filter((h) => !reason(h)));
const additional = computed(() =>
  selectable.value.filter((h) => !chosen.value.includes(h)),
);
const hidden = computed(
  () => chosen.value.filter((h) => !visible.value.includes(h)).length,
);
const displayed = computed(() =>
  tasks.value.filter(
    (t) =>
      !statusFilter.value ||
      (statusFilter.value === "alert"
        ? t.Summary?.health === "warning"
        : t.State === statusFilter.value),
  ),
);
function showKey(h: Host) {
  keyHost.value = h;
  keyDialog.value?.showModal();
}
function selectAll() {
  if (additional.value.length + chosen.value.length <= 50)
    chosen.value.push(...additional.value);
}
const states: Record<string, string> = {
  skipped: "已跳过",

  rejected: "已拒绝",
  cancelled: "已取消",
  queued: "排队中",
  running: "执行中",
  failed: "执行失败",
  success: "成功",
  unknown: "待核实",
};

const valid = computed(
  () =>
    !busy.value &&
    !loading.value &&
    !!view.value?.online &&
    chosen.value.length > 0 &&
    chosen.value.length <= 50 &&
    chosen.value.every((h) => !reason(h)) &&
    Number.isInteger(forks.value) &&
    forks.value >= 1 &&
    forks.value <= 20 &&
    (op.value === "ping" ||
      (op.value === "inspect" &&
        view.value.verified &&
        (!daily.value || !!hour.value) &&
        [disk.value, memory.value].every(
          (v) => Number.isInteger(v) && v > 0 && v <= 100,
        )) ||
      (op.value === "playbook" && !!selected.value && !!vars.value) ||
      (op.value === "shell" && !!script.value.trim() && bytes.value <= 65536)),
);
const active = computed(() =>
  tasks.value.some((t) => ["running", "queued"].includes(t.State)),
);
const showLogs = computed(
  () =>
    batch.value &&
    tasks.value.length &&
    tasks.value.every(
      (t) =>
        can(t.Target.Scope, "output.read") &&
        can(t.Target.Scope, access(t.Operation)),
    ),
);
let timer: number,
  seq = 0,
  request = "";
async function load() {
  const key = ++seq;
  clearTimeout(timer);
  loading.value = true;
  error.value = "";

  try {
    if (page.value === "schedules") {
      const data = await api<{ items: Schedule[] }>("automation/schedules");
      if (key === seq) schedules.value = data.items || [];
    } else if (page.value === "alerts") {
      await loadNotices();
    } else if (history.value) {
      const data = await api<{ items: Task[] }>(
        "automation/jobs" +
          (batch.value ? "?batch=" + encodeURIComponent(batch.value) : ""),
      );
      if (key !== seq) return;
      tasks.value = data.items || [];
      if (showLogs.value) {
        try {
          const res = await api<{ log: string }>(
            "automation/jobs/" + batch.value + "/log",
          );
          if (key !== seq) return;
          const box = logBox.value;
          const bottom =
            !box || box.scrollHeight - box.scrollTop - box.clientHeight < 48;
          logText.value = res.log;
          if (bottom)
            nextTick(() => {
              if (logBox.value)
                logBox.value.scrollTop = logBox.value.scrollHeight;
            });
        } catch {
          if (key === seq)
            logText.value = "日志不可用，请核对权限或联系管理员。";
        }
      }
      if (key === seq && active.value)
        timer = window.setTimeout(load, batch.value ? 1400 : 3000);
      else if (key === seq) loadNotices();
    } else {
      const data = await api<View>("automation");
      if (key !== seq) return;
      view.value = data;
      onlyChosen.value = false;
      chosen.value = [];
      if (!selected.value) template.value = data.templates?.[0]?.id || "";
      if (
        (op.value === "playbook" && !template.value) ||
        (op.value === "inspect" && !data.verified)
      ) {
        op.value = anyRole("playbook.run")
          ? data.verified
            ? "inspect"
            : "ping"
          : anyRole("shell.run", "output.read")
            ? "shell"
            : "playbook";
      }
    }
  } catch (e) {
    if (key === seq) {
      error.value = String(e);
      tasks.value = [];
      logText.value = "";
    }
  } finally {
    if (key === seq) loading.value = false;
  }
}
function tab(show: boolean | string, id = "") {
  page.value = typeof show === "string" ? show : show ? "history" : "new";
  batch.value = id;
  logText.value = "";
  statusFilter.value = "";
  tasks.value = [];
  load();
}
let noticeTimer: number;
async function loadNotices() {
  try {
    notices.value =
      (await api<{ items: Task[] }>("automation/alerts")).items || [];
    if (page.value === "alerts") tasks.value = notices.value;
  } catch (e) {
    if (page.value === "alerts") error.value = String(e);
  }
}
onMounted(() => {
  load();
  loadNotices();
  noticeTimer = window.setInterval(loadNotices, 30000);
});
onUnmounted(() => {
  clearInterval(noticeTimer);
  seq++;
  clearTimeout(timer);
});

function preview() {
  if (!valid.value) return;
  previewError.value = "";
  request = requestUUID();
  dialog.value?.showModal();
}

async function submit() {
  if (!valid.value) return;
  busy.value = true;
  try {
    const data = await api<{ scheduled?: boolean; batch: string }>(
      inventory.value
        ? recurring.value
          ? "security/schedules"
          : "security/scans"
        : "automation/jobs",
      "POST",
      {
        Request: request,
        Operation: op.value,
        Hosts: chosen.value,
        Forks: forks.value,
        ...(op.value === "inspect"
          ? {
              Revision: view.value?.revision,
              Disk: disk.value,
              Memory: memory.value,
              Baseline: inventory.value && baseline.value,
              Daily: recurring.value ? hour.value : "",
            }
          : {}),
        ...(op.value === "playbook"
          ? {
              Revision: view.value?.revision,
              Template: template.value,
              Params: vars.value,
            }
          : {}),
        ...(op.value === "shell" ? { Script: script.value } : {}),
      },
    );
    if (op.value === "shell") script.value = "";
    if (op.value === "playbook") params.value = "";
    chosen.value = [];
    if (data.scheduled) tab("schedules");
    else tab(true, data.batch);
  } catch (e) {
    previewError.value = String(e);
  } finally {
    dialog.value?.close();
    busy.value = false;
  }
}
async function act(f: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await f();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
function output(t: Task) {
  act(async () => {
    resultText.value = (
      await api<{ output: string }>("automation/output/" + t.ID)
    ).output;
    outputName.value = t.Target.Name;
    outputDialog.value?.showModal();
  });
}
function stopSchedule(s: Schedule) {
  if (
    !s.Stopped &&
    !window.confirm("停止此计划和尚未开始的巡检？正在执行的主机不会中断。")
  )
    return;
  act(async () => {
    await api("automation/schedules/" + s.ID + "/stop", "POST", {});
    load();
  });
}
function markRead() {
  act(async () => {
    await api("automation/alerts/read", "POST", {
      IDs: tasks.value.map((t) => t.ID),
    });
    load();
  });
}
</script>
<template>
  <div class="auto">
    <div class="bar">
      <div class="row auto-tabs">
        <button :class="page !== 'new' ? 'btn' : 'primary'" @click="tab(false)">
          新建任务</button
        ><button
          :class="page === 'history' && !batch ? 'primary' : 'btn'"
          @click="tab(true)"
        >
          我的执行记录
        </button>
        <button
          v-if="anyRole('schedule', 'playbook.run')"
          :class="page === 'schedules' ? 'primary' : 'btn'"
          @click="tab('schedules')"
        >
          定时巡检
        </button>
        <button
          :class="page === 'alerts' ? 'primary' : 'btn'"
          @click="tab('alerts')"
        >
          提醒
          <b class="badge" v-if="notices.length">{{
            notices.length === 100 ? "100+" : notices.length
          }}</b>
        </button>
      </div>
      <button class="btn" :disabled="loading" @click="load">
        <Icon name="reload" />刷新{{ page !== "new" ? "" : "并清空选择" }}
      </button>
    </div>
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <section v-if="page === 'schedules'" class="panel pad">
      <h2>我的定时巡检</h2>
      <p class="sub">
        在新建任务中选择 Linux
        系统巡检，勾选每天执行。计划固定服务器和版本，结果按主机保存在执行记录。
      </p>
      <p v-if="!schedules.length" class="empty">
        {{ loading ? "正在加载…" : "暂无定时巡检" }}
      </p>
      <div v-for="s in schedules" :key="s.ID" class="item bar">
        <div>
          <b
            >{{ s.Packages ? "软件包巡检 · " : "" }}每天 {{ s.Daily }} ·
            北京时间</b
          >
          · {{ s.Targets.length }} 台
          <small
            >根分区 ≥ {{ s.Disk }}% · 内存 ≥ {{ s.Memory }}% · Git
            {{ s.Commit.slice(0, 12) }}</small
          >
          <p v-if="s.Stopped" class="danger">{{ s.Note }}</p>
          <small v-else
            >下次执行
            {{
              new Date(s.Next).toLocaleString("zh-CN", {
                timeZone: "Asia/Shanghai",
              })
            }}</small
          >
          <details>
            <summary>目标清单</summary>
            <p v-for="t in s.Targets" :key="t.ResourceID">
              {{ t.Name }} · {{ t.IP }} · {{ account(t.Scope) }}
            </p>
          </details>
        </div>
        <button class="btn" :disabled="busy" @click="stopSchedule(s)">
          {{ s.Stopped ? "移除提示" : "停止计划" }}
        </button>
      </div>
    </section>
    <section v-else-if="history" class="panel pad">
      <div class="bar" v-if="page === 'alerts'">
        <h2>未读提醒 · 最近 100 条</h2>
        <button class="btn" :disabled="!tasks.length || busy" @click="markRead">
          当前页全部已读
        </button>
      </div>
      <template v-else>
        <h2>
          {{
            batch
              ? "本次执行 · " + batch.slice(0, 8)
              : "最近 200 条主机执行记录"
          }}
        </h2>

        <section class="live" v-if="showLogs">
          <div class="log-bar">
            <b><i :class="{ running: active }"></i>Ansible 日志</b
            ><span
              >{{ active ? "执行中" : "已结束" }} · 并发
              {{ tasks[0]?.Forks || 1 }} · {{ tasks.length }} 台</span
            >
          </div>
          <pre ref="logBox" class="output" aria-label="Ansible 执行日志">{{
            logText || (active ? "等待执行器返回日志…" : "此批次没有日志")
          }}</pre>
        </section>
      </template>
      <div class="filters results" v-if="page !== 'alerts'">
        <button
          class="count"
          :class="{ active: !statusFilter }"
          @click="statusFilter = ''"
        >
          全部 {{ tasks.length }}
        </button>
        <button
          class="count"
          v-for="(label, k) in states"
          v-show="
            tasks.some((t) => t.State === k) ||
            statusFilter === k ||
            ['queued', 'running', 'success', 'failed', 'unknown'].includes(k)
          "
          :key="k"
          :class="{ active: statusFilter === k }"
          @click="statusFilter = k"
        >
          {{ label }} {{ tasks.filter((t) => t.State === k).length }}
        </button>
        <button
          class="count"
          :class="{ active: statusFilter === 'alert' }"
          @click="statusFilter = 'alert'"
        >
          巡检告警
          {{ tasks.filter((t) => t.Summary?.health === "warning").length }}
        </button>
      </div>
      <p v-if="!displayed.length" class="empty">
        {{ loading ? "正在读取记录…" : "暂无符合条件的执行记录" }}
      </p>
      <div class="scroll" v-else>
        <table>
          <thead>
            <tr>
              <th>任务 / 时间</th>
              <th>目标主机</th>
              <th>状态</th>
              <th>执行结果</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="t in displayed" :key="t.ID">
              <td>
                <button class="link" @click="tab(true, t.Batch)">
                  {{
                    (t.ScheduleID ? "定时 · " : "") +
                    (t.Title || nameOf(t.Operation))
                  }}
                  · {{ t.Batch.slice(0, 8) }}</button
                ><small
                  >{{ new Date(t.CreatedAt).toLocaleString() }}
                  {{ t.Commit.slice(0, 10) }}</small
                >
              </td>
              <td>
                {{ t.Target.Name }} · {{ t.Target.IP
                }}<small>{{ account(t.Target.Scope) }}</small>
              </td>
              <td :class="{ danger: ['failed', 'unknown'].includes(t.State) }">
                <span :class="['chip', t.State]">{{ states[t.State] }}</span>
              </td>
              <td>
                <b v-if="t.Summary?.health === 'warning'" class="danger"
                  >巡检告警 · </b
                >{{ t.Message || "等待执行结果"
                }}<small v-if="t.Summary"
                  >{{ t.Summary.os_id }} {{ t.Summary.os_version }} · 负载
                  {{ t.Summary.load_1_5_15?.join(" / ") }} · 已运行
                  {{ Math.floor(t.Summary.uptime_seconds / 3600) }} 小时 ·
                  告警阈值 {{ t.Disk }}% / {{ t.Memory }}%</small
                >
                <button
                  v-if="
                    t.HasOutput &&
                    can(t.Target.Scope, 'output.read') &&
                    can(t.Target.Scope, access(t.Operation))
                  "
                  class="link"
                  @click="output(t)"
                >
                  查看输出
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <div v-else-if="view" class="grid" :class="{ editing: change }">
      <section class="panel pad">
        <div class="bar">
          <h2>选择云服务器</h2>
          <div class="row">
            <button class="link" @click="onlyChosen = !onlyChosen">
              {{ onlyChosen ? "显示全部" : "只看已选" }} · {{ chosen.length }}
            </button>
            <button
              class="link"
              :disabled="!chosen.length"
              @click="
                chosen = [];
                onlyChosen = false;
              "
            >
              清空
            </button>
          </div>
        </div>
        <div class="bar criteria">
          <select aria-label="账号及地域" v-model="scope">
            <option :value="0">全部授权账号</option>
            <option v-for="s in scopes" :key="s.id" :value="s.id">
              {{ account(s.id) }}
            </option></select
          ><input
            v-model="q"
            type="search"
            placeholder="名称、私网 IP、标签、实例 ID 或 VPC"
            aria-label="搜索主机"
          />
        </div>
        <div class="bar">
          <span class="sub"
            >匹配 {{ visible.length }} 台 · 已选 {{ chosen.length }} / 50 台
            <b v-if="hidden">（筛选外 {{ hidden }} 台）</b></span
          >
          <button
            class="link"
            :disabled="
              !additional.length || additional.length + chosen.length > 50
            "
            @click="selectAll"
          >
            全选可执行主机 · {{ selectable.length }}
          </button>
        </div>
        <p v-if="additional.length + chosen.length > 50" class="sub">
          单批最多 50 台，请缩小筛选范围或逐台勾选。
        </p>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>云服务器 / 私网 IP</th>
                <th>账号 / VPC</th>
                <th>选机状态</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="h in visible"
                :key="h.ResourceID"
                :class="{ picked: chosen.includes(h) }"
              >
                <td>
                  <label
                    ><input
                      type="checkbox"
                      v-model="chosen"
                      :value="h"
                      :disabled="
                        (!!reason(h) && !chosen.includes(h)) ||
                        (chosen.length >= 50 && !chosen.includes(h))
                      "
                    />
                    {{ h.Name || h.Native }}</label
                  ><small>{{ h.IP }} · {{ h.Native }}</small>
                  <small>{{ h.OS }}</small>
                </td>
                <td>
                  {{ account(h.Scope) }}<small>{{ h.VPC || "—" }}</small>
                  <small class="tags" :title="h.Tags">{{ h.Tags }}</small>
                </td>
                <td>
                  <span :class="['chip', reason(h) ? 'blocked' : 'success']">{{
                    reason(h) || "可选择"
                  }}</span>
                  <button class="keylink" @click="showKey(h)">
                    主机公钥 <Icon name="right" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="!visible.length">当前范围内没有匹配的云服务器。</p>
      </section>
      <section class="panel pad settings">
        <h2>执行内容</h2>
        <p :class="{ danger: !view.online }">
          {{
            view.online
              ? "执行器在线"
              : "执行器离线，请启动 automation-worker 后刷新"
          }}
        </p>

        <select v-model="op" aria-label="任务类型">
          <option value="playbook" v-if="anyRole('custom.run', 'output.read')">
            GitLab Playbook
          </option>
          <option value="shell" v-if="anyRole('shell.run', 'output.read')">
            Bash 脚本
          </option>
          <option
            value="inspect"
            v-if="anyRole('playbook.run')"
            :disabled="!view.verified"
          >
            Linux 系统巡检
          </option>
          <option value="ping" v-if="anyRole('playbook.run')">
            SSH 接入检查
          </option>
        </select>
        <template v-if="op === 'playbook'">
          <label
            >Playbook 文件<select v-model="template" aria-label="Playbook 文件">
              <option v-for="p in view.templates" :key="p.id" :value="p.id">
                {{ p.title }}
              </option>
            </select></label
          >
          <small v-if="selected"
            >{{ selected.path }} · Git {{ view.commit.slice(0, 12) }}</small
          >
          <p v-else class="sub">
            尚无可执行文件。请在系统管理的 GitLab 接入中同步项目。
          </p>
          <label
            >额外变量 <span class="sub">· 可选 JSON 对象</span>
            <textarea
              spellcheck="false"
              aria-label="额外变量"
              v-model="params"
              placeholder='{"env":"test","port":8080}'
              rows="5"
            ></textarea>
          </label>
          <small v-if="!vars" class="danger"
            >请输入 64 KiB 以内的 JSON 对象。</small
          >
        </template>
        <template v-else-if="op === 'shell'">
          <BashEditor v-model="script" />
          <small :class="{ danger: bytes > 65536 }"
            >{{ bytes.toLocaleString() }} / 65,536 字节 · 目标机需安装
            Bash</small
          >
        </template>
        <template v-else-if="op === 'inspect'">
          <label v-if="scopes.some((s) => authorized(s.id))"
            ><input type="checkbox" v-model="collectPackages" />
            采集已安装软件包到安全中心</label
          >
          <label
            v-if="
              collectPackages &&
              scopes.some((s) =>
                props.me.permissions[s.id]?.includes('security.baseline.read'),
              )
            "
            ><input type="checkbox" v-model="baseline" /> 同时检查 Linux
            安全基线</label
          >
          <small>GitLab 已核对 · {{ view.commit.slice(0, 12) }}</small>
          <label
            >根分区告警阈值 %<input
              type="number"
              min="1"
              max="100"
              v-model.number="disk"
          /></label>
          <label
            >内存告警阈值 %<input
              type="number"
              min="1"
              max="100"
              v-model.number="memory"
          /></label>
          <label v-if="anyRole('schedule', 'playbook.run')" class="daily"
            ><input type="checkbox" v-model="daily" />每天执行</label
          >
          <label v-if="daily"
            >执行时间（北京时间）<input type="time" v-model="hour"
          /></label>
        </template>
        <p v-else class="sub">验证 SSH 登录和远端 Python 环境。</p>
        <label class="forks"
          >并发数 <span class="sub">1 – 20</span
          ><input
            aria-label="并发数"
            type="number"
            min="1"
            max="20"
            v-model.number="forks"
        /></label>
        <small>ansible 用户 · 私网 SSH · 请勿在脚本或变量中填写密钥</small>
        <p v-if="chosen.some((h) => reason(h))" class="danger">
          请移除当前任务无权操作的已选主机。
        </p>
        <p v-if="previewError" class="danger" role="alert">
          {{ previewError }}
        </p>
        <button class="primary" :disabled="!valid" @click="preview">
          {{ recurring ? "设置巡检" : "执行" }} · {{ chosen.length }} 台
        </button>
      </section>
    </div>
    <dialog ref="outputDialog" @close="resultText = ''">
      <h2>{{ outputName }} · 命令输出</h2>
      <p class="sub">最多保留前 8192 个字符。请留意可能包含的业务数据。</p>
      <pre class="output">{{ resultText || "无输出" }}</pre>
      <button class="btn" @click="outputDialog?.close()">关闭</button>
    </dialog>
    <dialog ref="keyDialog" aria-label="主机公钥">
      <template v-if="keyHost"
        ><h2>{{ keyHost.Name }} · 主机公钥</h2>
        <p>{{ account(keyHost.Scope) }} · {{ keyHost.IP }}</p>
        <p>
          登记别名<code>{{ keyHost.Alias }}</code>
        </p>
        <p>
          已登记指纹<code>{{ keyHost.Fingerprint || "尚未获取" }}</code>
        </p>
        <p class="sub">
          从可信控制台核实 SSH
          主机公钥后，将别名、公钥类型和公钥正文按空格分隔写入执行器的
          known_hosts，每台主机一行。等待约 8 秒后刷新选机列表。
        </p></template
      >
      <button class="btn" @click="keyDialog?.close()">关闭</button>
    </dialog>
    <dialog ref="dialog" @cancel="busy && $event.preventDefault()">
      <h2>确认 {{ nameOf(op) }} · {{ chosen.length }} 台</h2>

      <p>
        ansible 用户 · 并发 {{ forks }} ·
        {{ recurring ? "每天 " + hour + "（北京时间）" : "确认后立即排队" }}
      </p>
      <p v-if="inventory">
        读取这些主机的已安装软件包和版本{{
          baseline ? "，同时检查 Linux 安全基线" : ""
        }}，保存到安全中心。不会升级软件或重启。
      </p>
      <p v-if="op === 'inspect'">根分区 ≥ {{ disk }}% · 内存 ≥ {{ memory }}%</p>
      <p v-if="op === 'playbook'">
        {{ selected?.path }}<small>Git {{ view?.commit }}</small>
      </p>
      <pre
        class="output"
        v-if="op === 'shell' || (op === 'playbook' && params.trim())"
        >{{ op === "shell" ? script : JSON.stringify(vars, null, 2) }}</pre>
      <div class="scroll">
        <p v-for="h in chosen" :key="h.ResourceID">
          <b>{{ h.Name }}</b> · {{ h.IP
          }}<small>{{ account(h.Scope) }} · {{ h.Native }} · {{ h.VPC }}</small>
        </p>
      </div>
      <div class="bar">
        <button class="btn" :disabled="busy" @click="dialog?.close()">
          返回修改</button
        ><button class="primary" :disabled="busy" @click="submit">
          {{ recurring ? "创建定时巡检" : "确认执行" }}
        </button>
      </div>
    </dialog>
  </div>
</template>
<style scoped>
.live {
  margin: 18px 0;
  background: #16253c;
  border-radius: 10px;
  overflow: hidden;
  color: #ecf4ff;
}
.live .log-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 15px;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 13px;
  border-bottom: 1px solid #ffffff25;
}
.live i {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #aebfd8;
  margin-right: 8px;
}
.live i.running {
  background: #52dcb1;
}
.live .output {
  background: transparent;
  min-height: 110px;
  max-height: 300px;
  margin: 0;
  font:
    12px/1.7 ui-monospace,
    monospace;
}
.forks {
  display: flex;
  align-items: center;
  gap: 10px;
}
.settings .forks input {
  width: 88px;
  margin-left: auto;
}
.settings textarea {
  margin-top: 7px;
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 12px;
  font: 13px/1.6 monospace;
  resize: vertical;
  width: 100%;
  display: block;
}
.settings small {
  overflow-wrap: anywhere;
}
.auto-tabs {
  flex-wrap: wrap;
}
.badge {
  color: #af371f;
  background: #ffede7;
  padding: 2px 6px;
  border-radius: 12px;
}
.item {
  border-top: 1px solid var(--line);
  padding: 16px 0 0;
  margin-top: 16px;
  overflow-wrap: anywhere;
}
.tip {
  padding: 14px;
  background: #eff5ff;
  line-height: 1.55;
  border-radius: 8px;
  font-size: 13px;
}
.settings {
  grid-template-columns: minmax(0, 1fr);
}
.settings .daily {
  display: flex;
  align-items: center;
  gap: 8px;
}
.settings .daily input {
  width: 16px;
}
.auto td .link {
  display: block;
  text-align: left;
  margin-top: 3px;
}
.output {
  border-radius: 8px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 58vh;
  overflow: auto;
  background: #18283d;
  color: #eef6ff;
  padding: 14px;
  margin: 12px 0;
  line-height: 1.6;
}
@media (min-width: 1101px) {
  .grid.editing {
    grid-template-columns: minmax(0, 1.35fr) minmax(360px, 1fr);
  }
}
.bar,
.grid {
  display: flex;
  gap: 14px;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  margin-bottom: 16px;
}
.grid {
  display: grid;
  align-items: start;
  grid-template-columns: minmax(0, 1fr) 310px;
}
.grid .panel {
  margin: 0;
  min-width: 0;
}
.settings {
  display: grid;
  gap: 16px;
}
.settings input,
.settings select {
  width: 100%;
}
input[type="checkbox"] {
  width: 16px;
  height: 16px;
  vertical-align: middle;
}
.scroll {
  overflow: auto;
  max-height: 60vh;
}
small,
details {
  display: block;
  color: var(--muted);
  font-size: 12px;
  margin-top: 4px;
}
dialog {
  width: min(580px, 94vw);
  border: 0;
  border-radius: 14px;
  padding: 24px;
  color: var(--fg);
  overflow-wrap: anywhere;
}
dialog::backdrop {
  background: #10244966;
}
dialog p {
  margin: 14px 0;
}
dialog .bar {
  margin: 20px 0 0;
}
.auto select,
.auto input {
  max-width: 100%;
}
.bar h2 {
  margin-bottom: 0;
}
.criteria input {
  flex: 1;
  min-width: 225px;
}
.picked {
  background: #f1f6ff;
}
td label {
  display: flex;
  align-items: center;
  gap: 8px;
  font-weight: 600;
  cursor: pointer;
}
td small {
  font-size: 12px;
}
.tags {
  max-width: 240px;
  text-overflow: ellipsis;
  overflow: hidden;
}
.chip,
.count {
  display: inline-flex;
  font-size: 12px;
  background: #edf3ff;
  color: #2e59b2;
  padding: 3px 9px;
  border-radius: 6px;
  align-items: center;
}
.chip.success {
  color: #087353;
  background: #e6f7f1;
}
.chip.failed,
.chip.unknown {
  color: #a6361f;
  background: #fff0eb;
}
.chip.blocked,
.count {
  color: #5d708c;
  background: #f1f4f9;
}
.count {
  font-size: 13px;
  padding: 7px 12px;
}
.count.active {
  color: var(--blue);
  background: #e8efff;
}
.results {
  margin: 14px 0;
  flex-wrap: wrap;
}
.keylink {
  font-size: 12px;
  color: var(--muted);
  gap: 0;
  display: flex;
  margin-top: 6px;
}
.keylink:hover {
  color: var(--blue);
}
.keylink svg {
  width: 13px;
  height: 13px;
}
code {
  display: block;
  padding: 8px;
  background: #f0f4fc;
  border-radius: 5px;
  margin-top: 5px;
  user-select: all;
}
table th {
  position: sticky;
  top: 0;
  z-index: 1;
}
@media (max-width: 1100px) {
  .grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 620px) {
  .auto .pad {
    padding: 14px;
  }
  .auto .bar {
    gap: 9px;
  }
  .criteria input {
    min-width: 100%;
  }
  .auto table,
  .auto tbody,
  .auto tr,
  .auto td {
    display: block;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .auto th {
    display: none;
  }
  .auto td {
    border: 0;
    padding: 5px 8px;
  }
  .auto tr {
    border-top: 1px solid var(--line);
    padding: 10px 0;
  }
  .auto td .keylink {
    display: inline-flex;
    margin: 0 0 0 14px;
  }
  .auto .scroll {
    max-height: 52vh;
  }
  .auto .settings {
    gap: 10px;
  }
  .auto .settings h2 {
    margin-bottom: 0;
  }
}
</style>
