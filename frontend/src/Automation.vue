<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue";
import { api, type Me } from "./api";
import Icon from "./Icon.vue";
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
  hosts: Host[];
  verified: boolean;
  commit: string;
  revision: string;
  online: boolean;
};
type Task = {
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
  history = ref(false),
  batch = ref(""),
  dialog = ref<HTMLDialogElement>();
const scopes = computed(() =>
  props.me.scopes.filter((s) =>
    props.me.permissions[s.id]?.includes("automation.read"),
  ),
);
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
  (!props.me.permissions[h.Scope]?.includes("automation.playbook.run")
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
    (op.value === "ping" ||
      (view.value.verified &&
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
    if (history.value) {
      const data = await api<{ items: Task[] }>(
        "automation/jobs" +
          (batch.value ? "?batch=" + encodeURIComponent(batch.value) : ""),
      );
      if (key !== seq) return;
      tasks.value = data.items || [];
      if (tasks.value.some((t) => ["queued", "running"].includes(t.State)))
        timer = window.setTimeout(load, 2500);
    } else {
      const data = await api<View>("automation");
      if (key !== seq) return;
      view.value = data;
      onlyChosen.value = false;
      chosen.value = [];
      if (!data.verified) op.value = "ping";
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
function tab(show: boolean, id = "") {
  history.value = show;
  batch.value = id;
  statusFilter.value = "";
  tasks.value = [];
  load();
}
onMounted(load);
onUnmounted(() => {
  seq++;
  clearTimeout(timer);
});
function preview() {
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
    const data = await api<{ batch: string }>("automation/jobs", "POST", {
      Request: request,
      Operation: op.value,
      Revision: view.value?.revision,
      Hosts: chosen.value,
      Disk: op.value === "ping" ? 85 : disk.value,
      Memory: op.value === "ping" ? 90 : memory.value,
    });
    chosen.value = [];
    tab(true, data.batch);
  } catch (e) {
    error.value = String(e) + "。请查看执行记录，确认未提交后再刷新选机。";
  } finally {
    dialog.value?.close();
    busy.value = false;
  }
}
</script>
<template>
  <div class="auto">
    <div class="bar">
      <div class="row">
        <button :class="history ? 'btn' : 'primary'" @click="tab(false)">
          新建任务</button
        ><button
          :class="history && !batch ? 'primary' : 'btn'"
          @click="tab(true)"
        >
          我的执行记录
        </button>
      </div>
      <button class="btn" :disabled="loading" @click="load">
        <Icon name="reload" />刷新{{ history ? "" : "并清空选择" }}
      </button>
    </div>
    <p v-if="error" class="danger" role="alert">{{ error }}</p>
    <section v-if="history" class="panel pad">
      <h2>
        {{
          batch ? "本次执行 · " + batch.slice(0, 8) : "最近 200 条主机执行记录"
        }}
      </h2>
      <div class="filters results">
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
                    t.Operation === "ping" ? "SSH 接入检查" : "Linux 系统巡检"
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
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <div v-else-if="view" class="grid">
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
                        !!reason(h) ||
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
        </select>
        <p class="sub">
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
              v-model.number="memory" /></label
        ></template>
        <p v-else>使用 ansible 普通用户验证 SSH 登录和 Python 环境。</p>
        <small>私网 · TCP 22 · 严格校验主机公钥 · 不提权</small>
        <button class="primary" :disabled="!valid" @click="preview">
          预览执行计划 · {{ chosen.length }} 台
        </button>
      </section>
    </div>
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
      <h2>
        确认{{ op === "ping" ? " SSH 接入检查" : " Linux 系统巡检" }} ·
        {{ chosen.length }} 台
      </h2>
      <p>用户 ansible · 每个执行器最多同时处理 4 台</p>
      <p v-if="op === 'inspect'">
        根分区 ≥ {{ disk }}% · 内存 ≥ {{ memory }}%<small>{{
          view?.commit
        }}</small>
      </p>
      <div class="scroll">
        <p v-for="h in chosen" :key="h.ResourceID">
          {{ h.Name }} · {{ h.IP
          }}<small>{{ account(h.Scope) }} · {{ h.Native }} · {{ h.VPC }}</small
          ><small>{{ h.Fingerprint }}</small>
        </p>
      </div>
      <div class="bar">
        <button class="btn" :disabled="busy" @click="dialog?.close()">
          返回修改</button
        ><button class="primary" :disabled="busy" @click="submit">
          确认执行
        </button>
      </div>
    </dialog>
  </div>
</template>
<style scoped>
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
