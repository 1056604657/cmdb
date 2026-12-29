<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { api, accountKey, mock, type Scope, type Me } from "./api";
import Icon from "./Icon.vue";
const props = defineProps<{ me: Me }>();
type Metadata = {
  Provider: string;
  Account: string;
  Revision: string;
  Products: string;
  UpdatedAt: string;
};
type Inventory = {
  enabled: boolean;
  demo: boolean;
  scopes: Scope[];
  records: Metadata[];
  homes?: { Scope: number }[];
};
const inventory = ref<Inventory>();
const error = ref(""),
  notice = ref(""),
  busy = ref(false);
const secure = window.isSecureContext;
const disabled = computed(
  () =>
    busy.value || !inventory.value?.enabled || inventory.value.demo || !secure,
);
const editing = ref(false);
const blank = (): Scope => ({
  id: 0,
  account: "",
  name: "",
  provider: "baidu",
  region: "",
  demo: false,
});
const form = ref(blank());
const access = ref(""),
  secret = ref(""),
  products = ref<string[]>([]);
const rows = computed(() => inventory.value?.scopes || []);
function record(s: Scope) {
  return inventory.value?.records.find(
    (x) => x.Provider === s.provider && x.Account === s.account,
  );
}
const prior = computed(() => record(form.value));
const vendor = (s: Scope) =>
  s.provider === "baidu" ? "百度智能云" : "火山引擎";
const options = computed<Record<string, string>>(() => {
  const b = form.value.provider === "baidu";
  const choices: Record<string, string> = {
    rds: "RDS",
    redis: "Redis",
    dns: "DNS",
    vpn: "VPN",
    object: b ? "对象存储 BOS" : "对象存储 TOS",
    cert: "证书",
    cdn: "CDN",
    waf: "WAF 防护域名",
    firewall: "云防火墙",
    dedicated: "专线",
    interconnect: b ? "对等连接" : "云企业网",
    kafka: "Kafka",
  };
  if (!b) choices.postgres = "PostgreSQL";
  return choices;
});
const globalKeys = computed(() => [
  "dns",
  "object",
  "cdn",
  "cert",
  form.value.provider === "baidu" ? "firewall" : "interconnect",
]);
const same = computed(() =>
  rows.value.filter((r) => accountKey(r) === accountKey(form.value)),
);
const dnsRegion = computed(
  () =>
    same.value.find((s) =>
      inventory.value?.homes?.some((h) => h.Scope === s.id),
    )?.region,
);
const modal = ref<HTMLDialogElement>();
const mode = ref<"new" | "manage" | "region">("new");
async function refresh() {
  inventory.value = mock
    ? { demo: true, enabled: false, scopes: props.me.scopes, records: [] }
    : await api<Inventory>("iam/credentials");
}
onMounted(async () => {
  try {
    await refresh();
  } catch (e) {
    error.value = String(e);
  }
});
function open(s?: Scope, region = false) {
  error.value = notice.value = "";
  form.value = s ? { ...s } : blank();
  if (region) form.value.region = "";
  mode.value = region ? "region" : s ? "manage" : "new";
  products.value = prior.value?.Products.split(",").filter(Boolean) || [];
  access.value = secret.value = "";
  editing.value = true;
  modal.value?.showModal();
}
function close() {
  if (busy.value) return;
  access.value = secret.value = error.value = notice.value = "";
  editing.value = false;
  modal.value?.close();
}
async function submit(action: "test" | "save" | "remove" | "region") {
  if (disabled.value) return;
  const s = form.value;
  notice.value = error.value = "";
  if (mode.value === "new" && same.value.length) {
    error.value = "账号标识已登记，请从列表管理凭据或添加地域";
    return;
  }
  if (
    action === "save" &&
    prior.value &&
    !confirm(
      "确认轮换该账号所有地域的凭据和产品设置？请核对新密钥属于同一云账号。",
    )
  )
    return;
  if (
    action === "remove" &&
    !confirm(
      "确认移除该账号所有地域的托管凭据？请先关闭定时计划。资产和账号授权将保留。",
    )
  )
    return;
  busy.value = true;
  try {
    const account = {
      provider: s.provider,
      account: s.account,
      region: s.region,
      name: s.name,
    };
    if (action === "region") await api("iam/scopes", "POST", account);
    else {
      const res = await api<{ ok: boolean }>(
        "iam/credentials/" + action,
        "POST",
        {
          ...account,
          revision: prior.value?.Revision || "",
          access: action === "remove" ? "" : access.value,
          secret: action === "remove" ? "" : secret.value,
          products: products.value,
        },
      );
      if (action === "test") {
        if (res.ok)
          notice.value =
            "云服务器列表读取成功。其他产品权限请通过首次采集核对。";
        else
          error.value =
            "连接测试失败，请核对凭据、地域、云服务器读取权限和网络。";
        return;
      }
    }
    access.value = secret.value = "";
    editing.value = false;
    modal.value?.close();
    notice.value =
      action === "remove"
        ? "已移除托管凭据，保留账号和资产。"
        : "已保存。请到权限管理 → 账号授权分配运维角色，再到采集管理手动采集。";
    await refresh();
  } catch (e) {
    error.value =
      String(e) +
      (String(e).includes("冲突")
        ? "。请检查重复绑定、定时计划和进行中的任务，或刷新后重试。"
        : "");
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <section class="panel accounts">
    <div class="top">
      <div>
        <h2>云账号与凭据</h2>
        <p>每套 AK/SK 对应一个账号，多个地域共用凭据，访问权限按地域授予。</p>
      </div>
      <button class="primary" :disabled="!inventory" @click="open()">
        ＋ 新增云账号
      </button>
    </div>
    <div class="hint" v-if="inventory?.demo">
      演示环境仅供预览，无法录入或提交真实凭据。
    </div>
    <div class="hint" v-else-if="inventory && (!secure || !inventory.enabled)">
      {{
        !secure
          ? "请使用 HTTPS 或通过 SSH 隧道访问 localhost，再录入凭据。"
          : "凭据服务未启用，请检查部署主密钥。"
      }}
    </div>
    <p role="alert" v-if="!editing && error">{{ error }}</p>
    <p class="ok" v-if="!editing && notice">{{ notice }}</p>
    <div v-if="inventory && !rows.length" class="hint">
      尚未登记云账号，请先添加百度智能云或火山引擎账号。
    </div>
    <div v-for="s in rows" :key="s.id" class="item">
      <div>
        <b><Icon name="cloud" /> {{ s.name }}</b
        ><small>{{ vendor(s) }} · {{ s.account }}</small>
      </div>
      <div>
        <b>{{ s.region }}</b><small>范围 #{{ s.id }}</small>
      </div>
      <div>
        <span class="badge">{{
          s.demo ? "模拟账号" : record(s) ? "已加密保存" : "未托管"
        }}</span><small v-if="record(s)"
          >更新于 {{ new Date(record(s)!.UpdatedAt).toLocaleString() }}</small
        >
      </div>
      <div class="actions">
        <button class="btn" @click="open(s, true)">添加地域</button
        ><button class="btn" @click="open(s)">管理凭据</button>
      </div>
    </div>
    <dialog ref="modal" @cancel.prevent="close" aria-labelledby="account-title">
      <form
        v-if="editing"
        autocomplete="off"
        @submit.prevent="submit(mode === 'region' ? 'region' : 'save')"
        @input="notice = error = ''"
      >
        <div class="top">
          <h2 id="account-title">
            {{
              mode === "new"
                ? "新增云账号"
                : mode === "region"
                  ? "添加地域"
                  : "管理凭据"
            }}
          </h2>
          <button
            type="button"
            :disabled="busy"
            aria-label="关闭"
            @click="close"
          >
            ✕
          </button>
        </div>
        <p class="hint" v-if="inventory?.demo">
          仅展示表单，演示站不接收公司密钥。
        </p>
        <fieldset :disabled="busy">
          <div class="fields">
            <label
              >云厂商<select
                v-model="form.provider"
                :disabled="mode !== 'new'"
                @change="
                  products = [];
                  form.region = '';
                "
              >
                <option value="baidu">百度智能云</option>
                <option value="volcengine">火山引擎</option>
              </select></label
            >
            <label
              >账号标识<input
                v-model.trim="form.account"
                placeholder="prod-main"
                required
                :disabled="mode !== 'new'"
                pattern="[A-Za-z0-9_.\-]{1,64}"
            /></label>
            <label
              >显示名称<input
                v-model.trim="form.name"
                placeholder="生产环境"
                required
                maxlength="80"
                :disabled="mode !== 'new'"
            /></label>
            <label
              >地域<input
                v-model.trim="form.region"
                :placeholder="form.provider === 'baidu' ? 'bj' : 'cn-beijing'"
                pattern="[a-z0-9\-]{1,40}"
                required
                :disabled="mode === 'manage'"
            /></label>
          </div>
          <p v-if="mode === 'region'">
            新增地域沿用当前账号的凭据设置，需单独授权。
          </p>
          <template v-else>
            <b>凭据来源</b>
            <div class="modes">
              <label
                ><input type="radio" checked disabled /> 手动输入 AK/SK</label
              ><label title="暂未接入"
                ><input type="radio" disabled /> Key Vault · 暂未开放</label
              >
            </div>
            <p>请使用只读凭据，保存后不回显。账号标识请使用别名，勿填密钥。</p>
            <p class="hint" v-if="mode === 'manage'">
              更改影响该账号的全部地域。{{
                prior
                  ? "留空可测试已保存凭据，更新时需重新输入两项。"
                  : "从命令行迁移时请先停止旧 Worker，使用原 AK。"
              }}
            </p>
            <label
              >Access Key（AK）<input
                v-model="access"
                type="password"
                autocomplete="new-password"
                :disabled="disabled"
                required
                minlength="6"
                maxlength="128"
                placeholder="请输入 Access Key"
            /></label>
            <label
              >Secret Key（SK）<input
                v-model="secret"
                type="password"
                autocomplete="new-password"
                :disabled="disabled"
                required
                minlength="8"
                maxlength="512"
                placeholder="请输入 Secret Key"
            /></label>
            <b>附加采集产品</b>
            <p>默认采集计算、网络、存储和容器等基础资源。</p>
            <p v-if="products.some((x) => globalKeys.includes(x))" class="hint">
              账号级产品只在
              {{ dnsRegion || form.region || "首次启用的地域" }}
              采集，遵循该地域授权。
            </p>
            <div class="modes">
              <label v-for="(label, x) in options"
                ><input type="checkbox" v-model="products" :value="x" />{{
                  label + (globalKeys.includes(x) ? " · 账号级" : "")
                }}</label
              >
            </div>
          </template>
        </fieldset>
        <p class="ok" v-if="notice" role="status">{{ notice }}</p>
        <p role="alert" v-if="error">{{ error }}</p>
        <div class="actions">
          <button
            v-if="prior && mode === 'manage'"
            class="remove"
            type="button"
            :disabled="disabled"
            @click="submit('remove')"
          >
            移除凭据</button
          ><button
            v-if="mode !== 'region'"
            type="button"
            class="btn"
            :disabled="
              disabled ||
              !form.region ||
              !form.account ||
              (!prior && (!access || !secret))
            "
            @click="submit('test')"
          >
            测试连接</button
          ><button class="primary" :disabled="disabled">
            {{
              busy
                ? "处理中…"
                : mode === "region"
                  ? "登记地域"
                  : prior
                    ? "更新凭据"
                    : "保存并接入"
            }}
          </button>
        </div>
      </form>
    </dialog>
  </section>
</template>
<style scoped>
.accounts {
  padding: 22px;
  overflow-wrap: anywhere;
}
.top,
.actions,
.modes,
.item b {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.top {
  justify-content: space-between;
  margin-bottom: 16px;
}
p,
small {
  display: block;
  font-size: 13px;
  color: #526780;
  margin: 5px 0;
}
.item {
  display: grid;
  grid-template-columns: 1.2fr 1fr 1fr auto;
  align-items: center;
  gap: 14px;
  border-top: 1px solid var(--line);
  padding: 18px 0;
}
.badge,
.ok,
.hint {
  background: #ecf4ff;
  color: #21529b;
  padding: 10px 12px;
  border-radius: 8px;
  font-size: 13px;
  margin: 10px 0;
}
.badge {
  display: inline-block;
  padding: 3px 9px;
  margin: 0;
}
.ok {
  color: #146657;
  background: #eaf8f4;
}
dialog {
  border: 0;
  width: min(570px, 94vw);
  max-height: 92dvh;
  color: var(--fg);
  border-radius: 15px;
  padding: 22px;
}
dialog::backdrop {
  background: #12254266;
}
fieldset {
  border: 0;
  min-width: 0;
  padding: 0;
  margin: 0;
}
.fields {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 14px;
}
label {
  display: grid;
  gap: 6px;
  font-size: 13px;
  margin-bottom: 14px;
  min-width: 0;
}
label input,
label select {
  width: 100%;
  min-width: 0;
}
.modes label {
  display: flex;
  align-items: center;
  margin: 8px 0;
}
.modes input {
  width: 16px;
  height: 16px;
}
.modes label:has(input[type="radio"]:disabled:not(:checked)) {
  color: var(--muted);
}
.actions {
  justify-content: flex-end;
  margin-top: 12px;
}
.remove,
[role="alert"] {
  color: #a33729;
  margin-right: auto;
}
@media (max-width: 800px) {
  .item {
    grid-template-columns: 1fr 1fr;
  }
  .actions {
    grid-column: 1/-1;
  }
  .accounts,
  dialog {
    padding: 14px;
  }
}
</style>
