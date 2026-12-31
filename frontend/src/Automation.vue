<script setup lang="ts">
import {
  computed,
  defineAsyncComponent,
  onMounted,
  onUnmounted,
  ref,
  watch,
} from "vue";
import { api, type Me } from "./api";
import Icon from "./Icon.vue";
import ChangeContent from "./ChangeContent.vue";
const BashEditor = defineAsyncComponent(() => import("./BashEditor.vue"));
type Template = {
  id: string;
  title: string;
  parameters?: Record<string, string[]>;
};
type Content = {
  Script?: string;
  Commands?: string[][];
  Params?: Record<string, string>;
  FileHash?: string;
  Path?: string;
};
type Preview = {
  hash: string;
  content: Content;
  commit: string;
  error?: string;
};
type Plan = {
  Batch: string;
  Operation: string;
  Hash: string;
  Author: string;
  Title: string;
  CreatedAt: string;
  Commit: string;
  ReviewedBy: string;
};
type Detail = { plan: Plan; content: Content; tasks: Task[]; owner: boolean };
type Schedule = {
  ID: number;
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
  changes: boolean;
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
  op = ref("ping"),
  disk = ref(85),
  memory = ref(90),
  busy = ref(false),
  error = ref(""),
  previewError = ref(""),
  page = ref("new"),
  history = computed(() => page.value === "history" || page.value === "alerts"),
  previews = ref<Preview>(),
  approval = ref<Detail>(),
  reviews = ref<Plan[]>([]),
  schedules = ref<Schedule[]>([]),
  notices = ref<Task[]>([]),
  reviewDialog = ref<HTMLDialogElement>(),
  outputDialog = ref<HTMLDialogElement>(),
  resultText = ref(""),
  outputName = ref(""),
  script = ref(""),
  params = ref<Record<string, string>>({}),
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
const change = computed(() => op.value === "shell" || op.value === "custom");
const recurring = computed(() => op.value === "inspect" && daily.value);
const selected = computed(() =>
  view.value?.templates?.find((x) => x.id === template.value),
);
const bytes = computed(() => new TextEncoder().encode(script.value).length);
const canContinue = computed(
  () =>
    approval.value?.owner &&
    approval.value.tasks[0]?.State === "success" &&
    approval.value.tasks[1]?.State === "held",
);
const remaining = computed(
  () =>
    approval.value?.tasks.filter((t) =>
      ["held", "pending", "queued"].includes(t.State),
    ).length || 0,
);
const nameOf = (type: string) =>
  ({
    shell: "Bash 脚本",
    custom: "GitLab Playbook",
    ping: "SSH 接入检查",
    inspect: "Linux 系统巡检",
  })[type] || type;
watch(
  [op, script, template, params, chosen],
  () => {
    previewError.value = "";
  },
  { deep: true },
);
watch(selected, (p) => {
  params.value = Object.fromEntries(
    Object.entries(p?.parameters || {}).map(([k, v]) => [k, v[0]]),
  );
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
  (!view.value?.online && h.Blocked === "待登记主机公钥"
    ? "执行器离线"
    : h.Blocked) ||
  (change.value
    ? !can(h.Scope, op.value + ".run") || !can(h.Scope, "output.read")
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
  pending: "待审批",
  held: "等待继续",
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
    !loading.value &&
    view.value?.online &&
    chosen.value.length > 0 &&
    chosen.value.length <= 50 &&
    chosen.value.every((h) => !reason(h)) &&
    (op.value === "ping" ||
      (change.value &&
        view.value.changes &&
        (op.value === "shell"
          ? script.value.trim().length > 0 && bytes.value <= 65536
          : !!selected.value)) ||
      (op.value === "inspect" &&
        (!daily.value || !!hour.value) &&
        view.value.verified &&
        [disk.value, memory.value].every(
          (n) => Number.isInteger(n) && n > 0 && n <= 100,
        ))),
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
    if (page.value === "reviews") {
      const data = await api<{ items: Plan[] }>("automation/reviews");
      if (key === seq) reviews.value = data.items || [];
    } else if (page.value === "schedules") {
      const data = await api<{ items: Schedule[] }>("automation/schedules");
      if (key === seq) schedules.value = data.items || [];
    } else if (page.value === "alerts") {
      await loadNotices();
      if (key === seq) tasks.value = notices.value;
    } else if (history.value) {
      const data = await api<{ items: Task[] }>(
        "automation/jobs" +
          (batch.value ? "?batch=" + encodeURIComponent(batch.value) : ""),
      );
      if (key !== seq) return;
      tasks.value = data.items || [];
      if (
        batch.value &&
        approval.value?.owner &&
        approval.value.plan.Batch === batch.value &&
        tasks.value.length === approval.value.tasks.length
      ) {
        approval.value.tasks = [...tasks.value].sort((a, b) => a.ID - b.ID);
      }
      if (
        tasks.value.some(
          (t) =>
            ["failed", "unknown", "rejected"].includes(t.State) ||
            t.Summary?.health === "warning",
        )
      )
        loadNotices();
      if (
        tasks.value.some((t) =>
          ["pending", "held", "queued", "running"].includes(t.State),
        )
      )
        timer = window.setTimeout(load, 2500);
    } else {
      const data = await api<View>("automation");
      if (key !== seq) return;
      view.value = data;
      onlyChosen.value = false;
      chosen.value = [];
      if (
        (!data.verified && op.value === "inspect") ||
        (!data.changes && change.value)
      )
        op.value = "ping";
      if (!anyRole("playbook.run") && op.value === "ping" && data.changes) {
        if (anyRole("shell.run", "output.read")) op.value = "shell";
        else if (data.templates?.length && anyRole("custom.run", "output.read"))
          op.value = "custom";
      }
      if (!selected.value) template.value = data.templates?.[0]?.id || "";
    }
  } catch (e) {
    if (key === seq) {
      error.value = String(e);
      view.value = undefined;
      tasks.value = [];
    }
  } finally {
    if (key === seq) loading.value = false;
  }
}
function tab(show: boolean | string, id = "") {
  page.value = typeof show === "string" ? show : show ? "history" : "new";
  batch.value = id;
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
function payload() {
  return {
    Request: request,
    Operation: op.value,
    Revision: view.value?.revision,
    Hosts: chosen.value,
    Disk: op.value === "inspect" ? disk.value : 85,
    Memory: op.value === "inspect" ? memory.value : 90,
    ...(op.value === "shell" ? { Script: script.value } : {}),
    ...(op.value === "custom"
      ? { Template: template.value, Params: params.value }
      : {}),
    ...(recurring.value ? { Daily: hour.value } : {}),
  };
}
async function preview() {
  if (busy.value || !valid.value) return;
  previews.value = undefined;
  error.value = "";
  previewError.value = "";
  if (change.value) {
    busy.value = true;
    const plan = payload();
    const before = JSON.stringify(plan);
    try {
      const data = await api<Preview>("automation/preview", "POST", plan);
      if (data.error) {
        if (before === JSON.stringify(payload()))
          previewError.value = data.error;
        return;
      }
      if (before !== JSON.stringify(payload()) || page.value !== "new") return;
      previews.value = data;
    } catch (e) {
      error.value = String(e);
      return;
    } finally {
      busy.value = false;
    }
  }
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  request = Array.from(
    bytes,
    (n, i) =>
      ([4, 6, 8, 10].includes(i) ? "-" : "") + n.toString(16).padStart(2, "0"),
  ).join("");
  dialog.value?.showModal();
}
async function submit() {
  if (busy.value || !valid.value) return;
  busy.value = true;
  try {
    const data = await api<{ batch: string; scheduled?: boolean }>(
      "automation/jobs",
      "POST",
      {
        ...payload(),
        Hash: previews.value?.hash,
      },
    );
    chosen.value = [];
    if (op.value === "shell") script.value = "";
    previews.value = undefined;
    if (data.scheduled) tab("schedules");
    else tab(true, data.batch);
  } catch (e) {
    error.value = String(e) + "。请查看执行记录，确认未提交后再刷新选机。";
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
    reviewDialog.value?.close();
  } finally {
    busy.value = false;
  }
}
function openReview(id: string) {
  act(async () => {
    approval.value = await api<Detail>("automation/changes/" + id);
    reviewDialog.value?.showModal();
  });
}
function decide(action: string) {
  const plan = approval.value?.plan;
  if (!plan) return;
  act(async () => {
    await api("automation/changes/" + plan.Batch + "/" + action, "POST", {
      Hash: plan.Hash,
    });
    reviewDialog.value?.close();
    load();
  });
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
          v-if="anyRole('approve')"
          :class="page === 'reviews' ? 'primary' : 'btn'"
          @click="tab('reviews')"
        >
          待我审批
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
    <section v-if="page === 'reviews'" class="panel pad">
      <h2>待我审批</h2>
      <p class="sub">
        核对提交人、完整执行内容和目标顺序。通过后只启动首台，审批及执行窗口为提交后
        24 小时。
      </p>
      <p v-if="!reviews.length" class="empty">
        {{ loading ? "正在加载…" : "暂无待审批申请" }}
      </p>
      <div v-for="a in reviews" :key="a.Batch" class="item bar">
        <div>
          <b>{{ a.Title }}</b> · {{ a.Author
          }}<small
            >{{ new Date(a.CreatedAt).toLocaleString() }} ·
            {{ a.Batch.slice(0, 8) }} {{ a.Commit.slice(0, 12) }}</small
          >
        </div>
        <button class="btn" :disabled="busy" @click="openReview(a.Batch)">
          核对申请
        </button>
      </div>
    </section>
    <section v-else-if="page === 'schedules'" class="panel pad">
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
          <b>每天 {{ s.Daily }} · 北京时间</b> · {{ s.Targets.length }} 台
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
        <div
          v-if="batch && ['custom', 'shell'].includes(tasks[0]?.Operation)"
          class="bar tip"
        >
          <div>
            <b>{{ tasks[0].Title }}</b><small>{{
              tasks.some((t) => t.State === "pending")
                ? "等待其他授权人员审批。"
                : tasks.some((t) => t.State === "held")
                  ? "首台成功后，查看输出并确认是否执行余下主机。"
                  : "查看审批信息和本次执行内容。"
            }}</small>
          </div>
          <button class="btn" :disabled="busy" @click="openReview(batch)">
            查看申请与进度
          </button>
        </div>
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
                    can(t.Target.Scope, t.Operation + '.run')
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
          <option value="ping">SSH 接入检查</option>
          <option value="inspect" :disabled="!view.verified">
            Linux 系统巡检
          </option>
          <option
            v-if="anyRole('shell.run', 'output.read')"
            :disabled="!view.changes"
            value="shell"
          >
            Bash 脚本
          </option>
          <option
            v-if="anyRole('custom.run', 'output.read')"
            :disabled="!view.changes || !view.templates?.length"
            value="custom"
          >
            自定义 GitLab Playbook
          </option>
        </select>
        <p class="sub" v-if="!change">
          {{
            view.verified
              ? "GitLab 已核对 · " + view.commit.slice(0, 12)
              : "巡检不可用，请在 GitLab 接入中同步当前版本的巡检项目。"
          }}
        </p>
        <template v-if="op === 'inspect'"
          ><label
            >根分区告警阈值 %<input
              type="number"
              min="1"
              max="100"
              v-model.number="disk" /></label
          ><label
            >内存告警阈值 %<input
              type="number"
              min="1"
              max="100"
              v-model.number="memory"
          /></label>
          <label class="daily" v-if="anyRole('schedule', 'playbook.run')"
            ><input type="checkbox" v-model="daily" />每天执行</label
          >
          <label v-if="daily"
            >执行时间（北京时间）<input type="time" v-model="hour"
          /></label>
        </template>
        <template v-else-if="change">
          <template v-if="op === 'shell'">
            <BashEditor v-model="script" />
            <small :class="{ danger: bytes > 65536 }"
              >{{ bytes.toLocaleString() }} / 65,536 字节 ·
              请勿填写密码、密钥或令牌。</small
            >
          </template>
          <template v-else>
            <label
              >GitLab 模板<select v-model="template" aria-label="GitLab 模板">
                <option v-for="p in view.templates" :key="p.id" :value="p.id">
                  {{ p.title }}
                </option>
              </select></label
            >
            <small>提交 {{ view.commit.slice(0, 12) }}</small>
            <label v-for="(opts, k) in selected?.parameters" :key="k"
              >{{ k
              }}<select v-model="params[k]">
                <option v-for="v in opts" :key="v">{{ v }}</option>
              </select></label
            >
          </template>
          <div class="tip">
            <b>审批后首台试跑</b>
            <small v-if="chosen.length"
              >首台 · {{ chosen[0].Name }} · {{ chosen[0].IP }}</small
            >
            <small
              >请让另一位授权人员审批。首台成功后由你确认继续，后续逐台执行，失败即停止。</small
            >
          </div>
        </template>
        <p v-else>使用 ansible 普通用户验证 SSH 登录和 Python 环境。</p>
        <small>私网 · TCP 22 · 严格校验主机公钥 · 不提权</small>
        <small
          v-if="
            anyRole('custom.run', 'output.read') &&
            !view.templates?.length &&
            !change
          "
          >自定义模板尚未就绪，请在 GitLab 接入中同步受支持的命令模板。</small
        >
        <small
          v-if="
            !view.changes &&
            view.online &&
            (anyRole('shell.run') || anyRole('custom.run'))
          "
          >请升级执行器并核对自动化密钥。</small
        >
        <small v-if="chosen.some((h) => reason(h))" class="danger"
          >部分已选主机缺少权限，请移除后预览。</small
        >
        <p v-if="previewError" class="danger" role="alert">
          {{ previewError }}
        </p>
        <button class="primary" :disabled="!valid || busy" @click="preview">
          预览执行计划 · {{ chosen.length }} 台
        </button>
      </section>
    </div>
    <dialog ref="reviewDialog" @close="approval = undefined" class="wide">
      <template v-if="approval">
        <h2>{{ approval.plan.Title }} · {{ approval.tasks.length }} 台</h2>
        <p>
          发起人 {{ approval.plan.Author }} ·
          {{ new Date(approval.plan.CreatedAt).toLocaleString()
          }}<small>以普通用户 ansible 运行 · 提交后 24 小时内有效</small>
          <small v-if="approval.plan.ReviewedBy"
            >审批通过 · {{ approval.plan.ReviewedBy }}</small
          >
        </p>
        <ChangeContent
          :body="approval.content"
          :hash="approval.plan.Hash"
          :commit="approval.plan.Commit"
        />
        <div class="scroll">
          <p v-for="(t, i) in approval.tasks" :key="t.ID">
            <b
              >{{ i === 0 ? "首台试跑" : i + 1 }} · {{ t.Target.Name }} ·
              {{ t.Target.IP }}</b
            >
            · {{ states[t.State] }}
            <small
              >{{ account(t.Target.Scope) }} · {{ t.Target.Native }} ·
              {{ t.Target.VPC }} · {{ t.Target.Tags }}</small
            >
            <small>{{ t.Target.Fingerprint }}</small>
            <button
              v-if="approval.owner && t.HasOutput"
              class="link"
              @click="output(t)"
            >
              查看输出
            </button>
          </p>
        </div>
        <div class="bar">
          <button class="btn" @click="reviewDialog?.close()">关闭</button>
          <template v-if="!approval.owner">
            <button
              :disabled="busy"
              class="btn danger"
              @click="decide('reject')"
            >
              拒绝申请
            </button>
            <button :disabled="busy" class="primary" @click="decide('approve')">
              批准并试跑首台
            </button>
          </template>
          <template v-else-if="remaining">
            <button
              :disabled="busy"
              class="btn danger"
              @click="decide('cancel')"
            >
              取消未执行目标
            </button>
            <button
              v-if="canContinue"
              :disabled="busy"
              class="primary"
              @click="decide('continue')"
            >
              继续执行余下 {{ remaining }} 台
            </button>
          </template>
        </div>
      </template>
    </dialog>
    <dialog ref="outputDialog" @close="resultText = ''">
      <h2>{{ outputName }} · 命令输出</h2>
      <p class="sub">
        标准输出与错误输出合并，最多保留前 8 KiB。请留意可能包含的业务数据。
      </p>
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
    <dialog
      @close="previews = undefined"
      ref="dialog"
      @cancel="busy && $event.preventDefault()"
    >
      <h2>确认 {{ nameOf(op) }} · {{ chosen.length }} 台</h2>
      <p>
        用户 ansible ·
        {{
          change
            ? "需他人审批，首台验证后逐台运行"
            : "每个执行器最多同时处理 4 台"
        }}
      </p>
      <p v-if="recurring" class="tip">
        每天 {{ hour }}（北京时间）按当前清单巡检，创建后不会立即执行。
      </p>
      <ChangeContent
        v-if="change && previews"
        :body="previews.content"
        :hash="previews.hash"
        :commit="previews.commit"
      />
      <p v-if="op === 'inspect'">
        根分区 ≥ {{ disk }}% · 内存 ≥ {{ memory }}%<small>{{
          view?.commit
        }}</small>
      </p>
      <div class="scroll">
        <p v-for="(h, i) in chosen" :key="h.ResourceID">
          <b v-if="change && !i">首台 · </b> {{ h.Name }} · {{ h.IP
          }}<small>{{ account(h.Scope) }} · {{ h.Native }} · {{ h.VPC }}</small
          ><small>{{ h.Fingerprint }}</small>
        </p>
      </div>
      <div class="bar">
        <button class="btn" :disabled="busy" @click="dialog?.close()">
          返回修改</button
        ><button class="primary" :disabled="busy" @click="submit">
          {{ change ? "提交审批" : recurring ? "创建定时巡检" : "确认执行" }}
        </button>
      </div>
    </dialog>
  </div>
</template>
<style scoped>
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
.wide {
  width: min(720px, 94vw);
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
