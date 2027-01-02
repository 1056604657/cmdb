<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, watch } from "vue";
import { api, requestUUID, type Me } from "./api";
const props = defineProps<{ me: Me; account: (id: number) => string }>();
defineEmits(["close"]);
type Filter = {
  Scope: number;
  TagKey: string;
  TagValue: string;
  Daily: string;
};
type Plan = Filter & {
  ID: number;
  Stopped: boolean;
  Next: string;
  Note: string;
};
type Run = Filter & {
  ID: number;
  Slot: string;
  Batches: number;
  Total: number;
  Success: number;
  Pending: number;
  Running: number;
  Failed: number;
  Skipped: number;
  Note: string;
};
type Host = { Name: string; Native: string; IP: string; Blocked: string };
type Preview = { hosts: Host[]; preview: string; commit: string };
type Result = Host & { State: string; Message: string; Batch: string };
const permitted = computed(() =>
  props.me.scopes.filter(
    (s) =>
      !s.demo &&
      [
        "security.read",
        "security.inspect.run",
        "automation.read",
        "automation.playbook.run",
      ].every((a) => props.me.permissions[s.id]?.includes(a)),
  ),
);
const baseline = ref(false);
const scope = ref(permitted.value[0]?.id),
  key = ref(""),
  value = ref(""),
  daily = ref(false),
  hour = ref("02:00"),
  include = ref(false);
const maySchedule = computed(() =>
  props.me.permissions[scope.value]?.includes("automation.schedule"),
);
const filter = computed(() => ({
  Scope: scope.value,
  Baseline: baseline.value,
  TagKey: key.value.trim(),
  TagValue: value.value,
  Daily: daily.value ? hour.value : "",
}));
const preview = ref<Preview>(),
  plans = ref<Plan[]>([]),
  runs = ref<Run[]>([]),
  busy = ref(false),
  notice = ref(""),
  error = ref(""),
  refreshError = ref(false);
const eligible = computed(
  () => preview.value?.hosts.filter((h) => !h.Blocked).length || 0,
);
const selected = ref(0),
  items = ref<Result[]>([]),
  page = ref(1),
  total = ref(0);
const state: Record<string, string> = {
  queued: "排队",
  running: "采集中",
  success: "完成",
  skipped: "跳过",
  failed: "失败",
  unknown: "中断待核实",
  cancelled: "已取消",
  rejected: "已拒绝",
};
const date = (v: string) =>
  new Date(v).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" });
const tag = (p: Filter) =>
  p.TagKey ? p.TagKey + " = " + p.TagValue : "全部标签";
watch(scope, () => {
  baseline.value = false;
  if (!maySchedule.value) daily.value = false;
});
watch(filter, () => {
  preview.value = undefined;
  include.value = false;
  notice.value = "";
  error.value = "";
});
let serial = 0,
  request = "";
async function refresh() {
  const seq = ++serial;
  try {
    const res = await api<{ plans: Plan[]; runs: Run[] }>("security/plans");
    if (seq !== serial) return;
    plans.value = res.plans || [];
    runs.value = res.runs || [];
    if (selected.value) {
      const details = await api<{ items: Result[]; total: number }>(
        "security/runs/" + selected.value + "?page=" + page.value,
      );
      if (seq !== serial) return;
      items.value = details.items || [];
      total.value = details.total;
    }
    refreshError.value = false;
  } catch {
    if (seq === serial) refreshError.value = true;
  }
}
function show(id: number, n = 1) {
  selected.value = id;
  page.value = n;
  items.value = [];
  total.value = 0;
  refresh();
}
let timer: number;
onMounted(() => {
  refresh();
  timer = window.setInterval(() => {
    if (!document.hidden) refresh();
  }, 10000);
});
onUnmounted(() => {
  clearInterval(timer);
  serial++;
});
async function submit() {
  if (busy.value) return;
  busy.value = true;
  notice.value = "";
  error.value = "";
  const current = preview.value;
  try {
    if (!current) {
      request = requestUUID();
      preview.value = await api<Preview>(
        "security/plans/preview",
        "POST",
        filter.value,
      );
      return;
    }
    await api("security/plans", "POST", {
      ...filter.value,
      Preview: current.preview,
      Request: request,
      IncludeFuture: include.value,
    });
    notice.value = daily.value
      ? "已创建每日只读巡检计划"
      : "已提交巡检，进度每 10 秒刷新";
    preview.value = undefined;
    include.value = false;
    await refresh();
  } catch {
    error.value = current
      ? "未确认提交结果，请先刷新执行记录。如目标或版本已改变，请重新预览。"
      : "预览失败，请核对授权、GitLab 巡检版本和自动化执行器状态。";
  } finally {
    busy.value = false;
  }
}
async function stop(p: Plan) {
  if (!window.confirm("停止此计划并取消排队任务？正在执行的主机会继续完成。"))
    return;
  try {
    await api("security/plans/" + p.ID + "/stop", "POST", {});
    await refresh();
  } catch {
    error.value = "停止失败，请刷新后重试";
  }
}
</script>
<template>
  <section class="panel pad">
    <div class="row">
      <button @click="$emit('close')">← 主机清单</button>
      <h2>按账号巡检</h2>
      <button @click="refresh">刷新</button>
    </div>
    <p>
      仅读取系统信息和已安装软件包。按 50 台一批顺序执行，每批最多同时连接 5
      台。所有时间均为北京时间。
    </p>
    <form @submit.prevent="submit">
      <fieldset class="row" :disabled="busy">
        <label
          >账号与地域<select required v-model="scope">
            <option v-for="s in permitted" :key="s.id" :value="s.id">
              {{ account(s.id) }}
            </option>
          </select></label
        >
        <label
          >标签键<input
            v-model="key"
            placeholder="留空匹配全部"
            maxlength="256"
        /></label>
        <label
          >标签值<input v-model="value" placeholder="精确匹配" maxlength="512"
        /></label>
        <label
          >执行方式<select v-model="daily">
            <option :value="false">立即巡检</option>
            <option :value="true" :disabled="!maySchedule">每天巡检</option>
          </select></label
        >
        <label v-if="daily"
          >时间<input v-model="hour" type="time" required
        /></label>
        <label v-if="me.permissions[scope]?.includes('security.baseline.read')"
          ><span
            ><input v-model="baseline" type="checkbox" /> 同时检查 Linux
            安全基线</span
          ></label
        >
      </fieldset>
      <template v-if="preview">
        <p>
          匹配 {{ preview.hosts.length }} 台，可执行 {{ eligible }} 台，跳过
          {{ preview.hosts.length - eligible }} 台 · GitLab
          {{ preview.commit.slice(0, 12) }}
        </p>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>服务器</th>
                <th>实例 ID</th>
                <th>私网地址</th>
                <th>核对结果</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="h in preview.hosts" :key="h.Native">
                <td>{{ h.Name }}</td>
                <td>{{ h.Native }}</td>
                <td>{{ h.IP }}</td>
                <td>{{ h.Blocked || "可执行" }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="daily">
          <label
            ><input type="checkbox" v-model="include" :disabled="busy" />
            每天按此范围重新选机，包含后续新增且匹配的服务器。</label
          >
        </p>
        <button
          type="button"
          @click="
            preview = undefined;
            include = false;
          "
          :disabled="busy"
        >
          重新选择
        </button>
      </template>
      <button
        class="primary"
        :disabled="
          busy ||
          !scope ||
          (!key.trim() && !!value) ||
          (!!preview && (!eligible || (daily && !include)))
        "
      >
        {{
          busy
            ? "处理中…"
            : !preview
              ? "预览服务器"
              : daily
                ? "确认创建每日计划"
                : "确认开始只读巡检"
        }}
      </button>
    </form>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="error || refreshError" role="alert">
      {{ error || "执行记录刷新失败，请检查授权和网络。" }}
    </p>
    <h3>我的动态计划</h3>
    <p v-if="!plans.length">暂无动态计划。手选主机的固定计划在自动化中管理。</p>
    <div v-for="p in plans" :key="p.ID" class="row">
      {{ account(p.Scope) }} · {{ tag(p) }} · 每天 {{ p.Daily }} ·
      {{ p.Stopped ? "已停止" : "下次 " + date(p.Next) }} {{ p.Note
      }}<button @click="stop(p)">{{ p.Stopped ? "移除" : "停止计划" }}</button>
    </div>
    <h3>最近 30 次执行</h3>
    <p v-if="!runs.length">暂无执行记录</p>
    <div v-else class="scroll">
      <table>
        <thead>
          <tr>
            <th>巡检范围</th>
            <th>执行时间</th>
            <th>进度</th>
            <th>结果</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in runs" :key="r.ID">
            <td>{{ account(r.Scope) }}<br />{{ tag(r) }}</td>
            <td>{{ date(r.Slot) }}<br />{{ r.Daily ? "每日" : "手动" }}</td>
            <td>
              {{ r.Total }} 台 · {{ r.Batches }} 批<br />排队 {{ r.Pending }} ·
              执行中 {{ r.Running }}
            </td>
            <td>
              {{
                r.Note ||
                "成功 " +
                  r.Success +
                  " · 失败 " +
                  r.Failed +
                  " · 跳过 " +
                  r.Skipped
              }}
            </td>
            <td>
              <button
                v-if="r.Total"
                @click="show(selected === r.ID ? 0 : r.ID)"
              >
                {{ selected === r.ID ? "收起" : "逐机结果" }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <template v-if="selected">
      <h3>逐机结果 · #{{ selected }}</h3>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th>主机</th>
              <th>地址</th>
              <th>批次</th>
              <th>状态</th>
              <th>说明</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="i in items" :key="i.Native">
              <td>{{ i.Name || i.Native }}</td>
              <td>{{ i.IP }}</td>
              <td>{{ i.Batch.slice(0, 8) }}</td>
              <td>{{ state[i.State] || i.State }}</td>
              <td>{{ i.Message }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="row">
        第 {{ page }} 页 · 共 {{ total }} 台<button
          :disabled="page <= 1"
          @click="show(selected, page - 1)"
        >
          上一页</button
        ><button
          :disabled="page * 25 >= total"
          @click="show(selected, page + 1)"
        >
          下一页
        </button>
      </div>
    </template>
  </section>
</template>
<style scoped>
fieldset {
  border: 0;
  padding: 0;
  margin: 16px 0;
  align-items: end;
}
fieldset label {
  display: grid;
  gap: 6px;
  max-width: 100%;
}
select {
  max-width: 100%;
}
.row {
  flex-wrap: wrap;
  gap: 12px;
}
.scroll {
  overflow: auto;
  max-height: 330px;
  margin: 12px 0;
}
td,
th {
  text-align: left;
  white-space: nowrap;
  padding: 10px;
}
table {
  width: 100%;
}
h3 {
  margin-top: 28px;
}
</style>
