<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { api, mock } from "./api";
import Icon from "./Icon.vue";

const defaults = {
  url: "",
  project: "",
  branch: "main",
  directory: "",
  ca: "",
};
type Catalog = {
  commit: string;
  synced_at: string | null;
  playbooks:
    | {
        id: string;
        title: string;
        path: string;
        bundle?: string;
        program?: unknown;
      }[]
    | null;
};
type Source = typeof defaults & Catalog & { revision: string };
type State = { enabled: boolean; demo: boolean; source: Source | null };
type Action = "test" | "save" | "sync" | "remove";
const state = ref<State>();
const source = computed(() => state.value?.source);
const form = ref({ ...defaults });
const token = ref("");
const http = computed(() => /^http:\/\//i.test(form.value.url));
const allowHTTP = ref(false);
const needsConfirmation = computed(() => http.value && !allowHTTP.value);
// Consent and any unsaved token apply only to this destination.
watch(
  () => form.value.url.replace(/\/+$/, ""),
  () => {
    allowHTTP.value = false;
    token.value = "";
  },
  { flush: "sync" },
);
const busy = ref("");
const error = ref("");
const notice = ref("");
const preview = ref<Catalog>();
const catalog = computed(() => preview.value || source.value);
const blocked = computed(() => {
  if (state.value?.demo)
    return "演示环境已禁用 GitLab 接入，请勿填写真实凭据。";
  if (state.value && !state.value.enabled)
    return "请在服务端关闭 DEMO 并配置 CMDB_CREDENTIAL_KEY。";
  if (!window.isSecureContext)
    return "请通过 HTTPS 访问 CMDB，或使用 SSH 隧道访问本机 localhost 后再填写令牌。";
  return "";
});
const locked = computed(() => !!busy.value || !state.value || !!blocked.value);
const changed = computed(
  () =>
    !!token.value ||
    (Object.keys(defaults) as (keyof typeof defaults)[]).some(
      (key) => form.value[key] !== (source.value || defaults)[key],
    ),
);
const needsToken = computed(
  () =>
    !source.value ||
    ["url", "project", "ca"].some(
      (key) =>
        form.value[key as keyof typeof defaults] !==
        source.value?.[key as keyof typeof defaults],
    ),
);
function clearFeedback() {
  preview.value = undefined;
  error.value = notice.value = "";
}
watch([form, token, allowHTTP], clearFeedback, { deep: true, flush: "sync" });
async function load() {
  state.value = mock
    ? { enabled: false, demo: true, source: null }
    : await api<State>("iam/gitlab");
  const { url, project, branch, directory, ca } = source.value || defaults;
  form.value = { url, project, branch, directory, ca };
  token.value = "";
}
async function refresh() {
  if (
    busy.value ||
    (changed.value && !confirm("放弃尚未保存的配置并重新读取？"))
  )
    return;
  busy.value = "load";
  clearFeedback();
  try {
    await load();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = "";
  }
}
onMounted(refresh);
async function submit(action: Action) {
  if (locked.value || (action !== "remove" && needsConfirmation.value)) return;
  if (
    action === "remove" &&
    !confirm(
      "移除 CMDB 中的接入配置、加密令牌及已同步目录？GitLab 项目和令牌不受影响。",
    )
  )
    return;
  clearFeedback();
  const editing = action === "test" || action === "save";
  if (editing && needsToken.value && !token.value) {
    error.value = "首次配置或更换服务地址、项目、CA 时，请输入只读令牌。";
    return;
  }
  busy.value = action;
  try {
    const result = await api<{
      ok: boolean;
      message?: string;
      catalog?: Catalog;
    }>("iam/gitlab/" + action, "POST", {
      revision: source.value?.revision || "",
      ...(editing
        ? {
            ...form.value,
            ca: http.value ? "" : form.value.ca,
            token: token.value,
          }
        : {}),
      ...(action !== "remove" && http.value
        ? { allow_http: allowHTTP.value }
        : {}),
    });
    if (!result.ok) {
      error.value = result.message || "操作失败，请重试。";
      return;
    }
    if (action === "test") {
      preview.value = result.catalog;
      notice.value = "连接成功，已核对目录和文件。测试结果仅供预览。";
      return;
    }
    token.value = "";
    try {
      await load();
    } catch {
      state.value = undefined;
      error.value = "操作已完成，重新读取配置失败，请刷新。";
      return;
    }
    notice.value = {
      save: "配置已保存，请同步目录以获取 Playbook。",
      sync: "目录已同步。",
      remove: "已移除接入配置。",
    }[action];
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = "";
  }
}
</script>
<template>
  <div class="git-settings">
    <section class="panel box">
      <div class="top">
        <h2>Ansible 代码仓库</h2>
        <button :disabled="!!busy" @click="refresh">
          <Icon name="reload" />重新读取
        </button>
      </div>
      <p class="hint">由 CMDB 后端通过内网读取 GitLab，浏览器无需直连仓库。</p>
      <p v-if="blocked" class="warning">{{ blocked }}</p>
      <fieldset :disabled="locked">
        <label
          >GitLab 服务地址
          <input
            type="url"
            v-model.trim="form.url"
            spellcheck="false"
            placeholder="https://gitlab.example.internal:8443"
          />
          <small
            >支持域名、IP、端口和部署子路径，不含项目路径。推荐使用
            HTTPS，内网测试可填写 http:// 地址。</small
          >
        </label>
        <div v-if="http" class="warning http-warning">
          <label
            ><input
              type="checkbox"
              v-model="allowHTTP"
              aria-describedby="http-risk"
            />允许内网 HTTP 测试</label
          >
          <p id="http-risk">
            令牌和仓库内容将明文传输。请仅在可信内网使用短期只读测试令牌，正式环境请改用
            HTTPS。
          </p>
        </div>
        <label
          >项目路径或数字 ID
          <input
            v-model.trim="form.project"
            placeholder="ops/cmdb-ansible"
            spellcheck="false"
          />
        </label>
        <div class="pair">
          <label
            >分支<input v-model.trim="form.branch" spellcheck="false"
          /></label>
          <label
            >仓库子目录（可选）<input
              v-model.trim="form.directory"
              placeholder="留空使用仓库根目录"
              spellcheck="false"
          /></label>
        </div>
        <label
          >项目访问令牌
          <input
            v-model="token"
            type="password"
            autocomplete="new-password"
            :placeholder="
              needsToken ? '输入 GitLab 只读令牌' : '已加密保存，留空沿用原令牌'
            "
          />
          <small
            >建议使用 Reporter 角色，仅授予 read_repository。更换地址、项目或 CA
            需要重新输入。</small
          >
        </label>
        <details v-if="!http">
          <summary>
            自定义 CA 证书（可选）{{ form.ca ? " · 已填写" : "" }}
          </summary>
          <label
            ><small
              >公司内部 CA 签发的证书请在这里粘贴 CA
              公共证书，禁止粘贴私钥。</small
            >
            <textarea
              v-model.trim="form.ca"
              :disabled="locked"
              rows="5"
              spellcheck="false"
              aria-label="CA 公共证书"
              placeholder="-----BEGIN CERTIFICATE-----"
            ></textarea>
          </label>
        </details>
        <div class="actions">
          <button
            class="btn"
            :disabled="needsConfirmation"
            @click="submit('test')"
          >
            {{ busy === "test" ? "正在核对…" : "测试连接" }}
          </button>
          <button
            class="primary"
            :disabled="!changed || needsConfirmation"
            @click="submit('save')"
          >
            {{ busy === "save" ? "保存中…" : "保存配置" }}
          </button>
          <button class="danger" v-if="source" @click="submit('remove')">
            移除配置
          </button>
        </div>
      </fieldset>
      <p v-if="error" class="warning" role="alert">{{ error }}</p>
      <p v-if="notice" class="success" role="status">{{ notice }}</p>
    </section>
    <section class="panel box">
      <div class="top">
        <h2>Playbook 目录</h2>
        <button
          class="btn"
          :disabled="locked || !source || changed || needsConfirmation"
          @click="submit('sync')"
        >
          <Icon name="reload" />{{ busy === "sync" ? "同步中…" : "同步目录" }}
        </button>
      </div>
      <p class="hint" v-if="!state && busy">正在读取配置…</p>
      <p class="hint" v-else-if="!source || changed">
        保存配置后可以同步目录。同步只读取清单和文件，不会在服务器上执行任务。
      </p>
      <p class="hint" v-else>同步失败时保留上次成功的目录。</p>
      <div class="snapshot">
        <strong>{{
          preview
            ? "测试预览 · 未同步"
            : source?.synced_at
              ? "上次同步成功"
              : source
                ? "已配置 · 待同步"
                : "尚未接入"
        }}</strong>
        <template v-if="preview || source">
          <p>{{ (preview ? form : source)?.project }}</p>
          <p>
            <Icon name="branch" /> {{ (preview ? form : source)?.branch }}
            <code :title="catalog?.commit" v-if="catalog?.commit"
              >@ {{ catalog.commit.slice(0, 12) }}</code
            >
          </p>
          <small v-if="catalog?.synced_at"
            >{{ new Date(catalog.synced_at).toLocaleString() }} ·
            {{ catalog.playbooks?.length }} 个 Playbook</small
          >
        </template>
      </div>
      <div v-for="item of catalog?.playbooks" :key="item.id" class="entry">
        <strong>{{ item.title }}</strong><small>{{ item.path }}</small>
        <small v-if="item.id === 'system-inspection'">{{
          item.bundle
            ? "已核对巡检脚本和配套模块"
            : "尚未通过版本核对，请同步与当前 CMDB 一致的巡检文件。"
        }}</small><small v-else-if="item.program"
          >支持自定义命令 · 每次执行前需审批</small
        ><small v-else>仅同步目录 · 暂不支持此模板格式</small>
      </div>
      <div class="guide">
        <h3>目录位置</h3>
        <code>{{ form.directory ? form.directory + "/" : "" }}catalog.yml</code>
        <p class="hint">
          若将 ansible 文件夹单独推送到 GitLab，子目录留空。若保留 CMDB
          完整目录结构，填写 automation/ansible。
        </p>
      </div>
    </section>
  </div>
</template>
<style scoped>
.git-settings {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
  gap: 20px;
  align-items: start;
  overflow-wrap: anywhere;
}
.box {
  padding: 24px;
  min-width: 0;
}
.top,
.actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.top {
  justify-content: space-between;
  min-height: 37px;
}
.top button {
  font-size: 13px;
  color: var(--blue);
}
.hint,
small {
  color: var(--muted);
  font-size: 13px;
  font-weight: 400;
}
.hint {
  margin-top: 6px;
}
fieldset {
  min-width: 0;
  border: none;
  padding: 0;
  margin: 22px 0 0;
  display: grid;
  gap: 17px;
  grid-template-columns: minmax(0, 1fr);
}
label,
.entry {
  display: grid;
  gap: 6px;
  font-weight: 500;
  min-width: 0;
}
.pair {
  display: grid;
  gap: 14px;
  grid-template-columns: 1fr 1.5fr;
}
input,
textarea {
  width: 100%;
  min-width: 0;
}
textarea {
  border-radius: 7px;
  border: 1px solid var(--line);
  padding: 10px;
  resize: vertical;
}
fieldset:disabled {
  opacity: 0.65;
}
details label {
  margin-top: 10px;
}
.actions,
.entry,
.guide {
  padding-top: 18px;
  border-top: 1px solid var(--line);
}
.actions .danger {
  margin-left: auto;
}
.snapshot,
.warning,
.success {
  padding: 14px 16px;
  margin-top: 16px;
  border-radius: 8px;
  background: #f2f6ff;
  color: #28539f;
}
.snapshot p,
.snapshot small,
.guide code {
  display: block;
  margin-top: 7px;
}
.entry,
.guide {
  margin-top: 18px;
}
.warning {
  background: #fff4e9;
  color: #943808;
}
.http-warning {
  margin-top: 0;
  font-size: 13px;
}
.http-warning label {
  display: flex;
  align-items: center;
  cursor: pointer;
  font-weight: 600;
}
.http-warning input {
  width: 16px;
  height: 16px;
  margin: 0;
}
.http-warning p {
  margin-top: 6px;
}
.success {
  background: #ecfaf5;
  color: #09624b;
}
@media (max-width: 1050px) {
  .git-settings {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 540px) {
  .box {
    padding: 16px;
  }
  .pair {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
