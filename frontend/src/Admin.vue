<script setup lang="ts">
import { ref, onMounted, computed } from "vue";
import { api, mock, accountKey, type Scope } from "./api";
type Grant = {
  User: string;
  Role: string;
  Scope: number;
  Group: string;
  Deny: boolean;
  Expires: string | null;
};
type Config = {
  users: { ID: number; Name: string; Disabled: boolean; Admin: boolean }[];
  scopes: Scope[];
  actions: string[];
  policy: {
    Version: number;
    Roles: Record<string, string[]>;
    Grants: Grant[];
    Groups: Record<string, string[]>;
  };
};
import AccountSelect from "./AccountSelect.vue";
import { actionNames } from "./labels";
const emit = defineEmits<{ permissionsChanged: [] }>();
const data = ref<Config>(),
  tab = ref("用户管理"),
  msg = ref(""),
  saving = ref(false),
  loading = ref(true),
  loadError = ref("");
const original = ref(""),
  dirty = computed(
    () => !!data.value && JSON.stringify(data.value.policy) !== original.value,
  );
const name = ref(""),
  password = ref(""),
  roleName = ref(""),
  groupName = ref("");
const registration = ref({
  provider: "baidu",
  name: "",
  account: "",
  region: "",
});
function register() {
  const pending = registration.value;
  if (
    data.value?.scopes.some(
      (s) =>
        s.provider === pending.provider &&
        s.account === pending.account &&
        s.region === pending.region,
    )
  ) {
    msg.value = "该账号的地域已登记，请在下表核对范围 ID";
    return;
  }
  save("iam/scopes", "POST", pending);
}
const target = ref("用户"),
  subject = ref(""),
  role = ref(""),
  account = ref(""),
  region = ref(0),
  deny = ref(false),
  expires = ref("");
const allAccounts = computed(() => account.value === "*");
const scopes = computed(() => {
  const registered = data.value?.scopes ?? [];
  return allAccounts.value
    ? registered
    : registered.filter((s) => accountKey(s) === account.value);
});
function label(id: number) {
  const s = data.value?.scopes.find((s) => s.id === id);
  return s
    ? [
        s.provider === "baidu" ? "百度云" : "火山云",
        s.name,
        s.account,
        s.region,
      ].join(" · ")
    : "#" + id;
}
async function load() {
  const d = await api<Config>("iam");
  if (!d?.policy || !Array.isArray(d.actions))
    throw new Error("接口未返回完整的权限配置");
  d.policy.Grants ??= [];
  d.policy.Groups ??= {};
  d.policy.Roles ??= {};
  d.users ??= [];
  d.scopes ??= [];
  data.value = d;
  original.value = JSON.stringify(d.policy);
}
async function save(path: string, method: string, body: unknown) {
  if (mock || saving.value) return;
  if (dirty.value && path !== "iam/policy") {
    msg.value = "请先保存角色与授权，避免丢失修改";
    return;
  }
  saving.value = true;
  try {
    await api(path, method, body);
    name.value = password.value = "";
    await load();
    if (path === "iam/policy") emit("permissionsChanged");
    msg.value = "修改已保存";
    if (path === "iam/scopes") {
      const r = registration.value;
      const s = data.value?.scopes.find(
        (s) =>
          s.provider === r.provider &&
          s.account === r.account &&
          s.region === r.region,
      );
      if (s) msg.value = "已登记范围 #" + s.id + "，请在账号授权中分配角色";
      registration.value.region = "";
    }
  } catch (e) {
    msg.value = String(e);
  } finally {
    saving.value = false;
  }
}
function add(group: boolean) {
  const d = data.value;
  if (!d) return;
  const value = (group ? groupName : roleName).value.trim(),
    set = group ? d.policy.Groups : d.policy.Roles;
  if (!value || value in set) {
    msg.value = "请填写未使用的名称";
    return;
  }
  set[value] = [];
  if (group) groupName.value = "";
  else roleName.value = "";
  msg.value = "";
}
function grant() {
  const d = data.value;
  if (!d || !subject.value || !d.policy.Roles[role.value] || !account.value) {
    msg.value = "请选择授权对象、角色和云账号";
    return;
  }
  const until = expires.value ? new Date(expires.value) : null;
  if (until && !(until.getTime() > Date.now())) {
    msg.value = "截止时间必须晚于当前时间";
    return;
  }
  const selected = scopes.value.filter(
    (s) => allAccounts.value || !region.value || region.value === s.id,
  );
  if (!selected.length) {
    msg.value = "没有可授权的地域，请检查云账号登记";
    return;
  }
  let changed = 0;
  for (const s of selected) {
    const g: Grant = {
      User: target.value === "用户" ? subject.value : "",
      Group: target.value === "用户组" ? subject.value : "",
      Scope: s.id,
      Role: role.value,
      Deny: deny.value,
      Expires: until?.toISOString() ?? null,
    };
    if (
      d.policy.Grants.some(
        (x) =>
          x.User === g.User &&
          x.Group === g.Group &&
          x.Scope === g.Scope &&
          x.Role === g.Role &&
          x.Deny === g.Deny,
      )
    )
      continue;
    d.policy.Grants.push(g);
    changed++;
  }
  const skipped = selected.length - changed;
  msg.value = changed
    ? `新增 ${changed} 条授权${skipped ? "，跳过已有 " + skipped + " 条" : ""}，保存后生效`
    : "授权已存在，修改期限请先移除原授权";
}
async function loadPage() {
  loading.value = true;
  loadError.value = "";
  try {
    await load();
  } catch (e) {
    loadError.value = "权限管理加载失败 · " + String(e);
  } finally {
    loading.value = false;
  }
}
onMounted(loadPage);
</script>
<template>
  <section class="panel iam">
    <div class="tabs">
      <button
        type="button"
        v-for="x in [
          '用户管理',
          '用户组',
          '角色权限',
          '云账号登记',
          '账号授权',
        ]"
        :key="x"
        :class="{ active: x === tab }"
        :aria-pressed="x === tab"
        @click="
          tab = x;
          msg = '';
        "
      >
        {{ x }}
      </button>
    </div>
    <p class="note" v-if="mock">
      管理员演示 · 仅供查看，用户和授权均为模拟数据
    </p>
    <p class="note" role="status" v-if="msg">{{ msg }}</p>
    <p v-if="loading" class="pad" role="status">正在加载权限管理…</p>
    <div v-else-if="loadError" class="pad">
      <p role="alert">{{ loadError }}</p>
      <button type="button" class="btn" @click="loadPage">重新加载</button>
    </div>
    <template v-else-if="data">
      <div v-if="!mock" class="spread pad">
        <span>{{
          dirty
            ? "有未保存的角色或授权修改"
            : "当前策略版本 " + data.policy.Version
        }}</span>
        <button
          class="primary"
          :disabled="!dirty || saving"
          @click="save('iam/policy', 'PUT', data.policy)"
        >
          保存角色与授权
        </button>
      </div>
      <fieldset :disabled="!!mock || saving">
        <div v-if="tab === '用户管理'" class="pad">
          <h2>平台用户 · {{ data.users.length }}</h2>
          <p>
            管理员可以管理所有用户、角色和账号授权。资产访问范围由角色授权决定。
          </p>
          <form
            class="row"
            v-if="!mock"
            @submit.prevent="
              save('iam/users', 'POST', { Name: name, Password: password })
            "
          >
            <input placeholder="登录名" required v-model.trim="name" /><input
              type="password"
              required
              minlength="12"
              autocomplete="new-password"
              placeholder="至少 12 位密码"
              v-model="password"
            />
            <button class="primary">创建用户</button>
          </form>
          <div v-for="u in data.users" class="entry spread">
            <strong>{{ u.Name }}</strong>
            <span>{{ u.Admin ? "平台管理员" : "普通用户" }}</span>
            <span>{{ u.Disabled ? "已停用" : "正常" }}</span>
            <button
              v-if="!u.Admin"
              class="link"
              @click="
                save('iam/users/' + u.ID, 'PATCH', { Disabled: !u.Disabled })
              "
            >
              {{ u.Disabled ? "启用" : "停用" }}
            </button>
            <small v-else>受保护</small>
          </div>
        </div>
        <div v-if="tab === '用户组'" class="pad">
          <h2>组成员</h2>
          <p>组内用户继承该组的账号授权。</p>
          <form class="row" v-if="!mock" @submit.prevent="add(true)">
            <input
              v-model="groupName"
              placeholder="用户组名称"
              required
            /><button class="btn">创建用户组</button>
          </form>
          <p v-if="!Object.keys(data.policy.Groups).length">暂无用户组</p>
          <div v-for="(_, k) in data.policy.Groups" class="entry">
            <div class="spread">
              <strong>{{ k }}</strong><button
                class="link"
                :disabled="data.policy.Grants.some((g) => g.Group === k)"
                @click="delete data.policy.Groups[k]"
              >
                删除用户组
              </button>
            </div>
            <div class="options">
              <label v-for="u in data.users"
                ><input
                  type="checkbox"
                  :value="u.Name"
                  v-model="data.policy.Groups[k]"
                />{{ u.Name }}</label
              >
            </div>
          </div>
        </div>
        <div v-if="tab === '角色权限'" class="pad">
          <h2>角色与功能权限</h2>
          <p>
            查看资产是其他资产权限的前提。已绑定的角色需先移除授权才能删除。
          </p>
          <form v-if="!mock" class="row" @submit.prevent="add(false)">
            <input
              v-model="roleName"
              placeholder="新角色名称"
              required
            /><button class="btn">添加角色</button>
          </form>
          <div v-for="(a, k) in data.policy.Roles" class="entry">
            <div class="spread">
              <strong
                >{{ k }} · {{ a.length }} / {{ data.actions.length }}</strong
              >
              <button
                v-if="!mock"
                class="link"
                :disabled="data.policy.Grants.some((g) => g.Role === k)"
                @click="delete data.policy.Roles[k]"
              >
                删除角色
              </button>
            </div>
            <div class="options">
              <label v-for="x in data.actions"
                ><input
                  type="checkbox"
                  :value="x"
                  v-model="data.policy.Roles[k]"
                /><span
                  >{{ actionNames[x] || x }}<small>{{ x }}</small></span
                ></label
              >
            </div>
          </div>
        </div>
        <div v-if="tab === '云账号登记'" class="pad">
          <h2>云账号与采集范围</h2>
          <p>
            每个账号使用一个固定标识，每个地域单独登记。凭据请在「云账号管理」或公司
            Worker 配置，请勿在这里填写 AK 或 SK。
          </p>
          <form v-if="!mock" class="row" @submit.prevent="register">
            <select v-model="registration.provider" aria-label="云厂商">
              <option value="baidu">百度云</option>
              <option value="volcengine">火山引擎</option>
            </select>
            <input
              v-model.trim="registration.account"
              placeholder="账号标识，如 prod-main"
              pattern="[A-Za-z0-9_.\-]{1,64}"
              required
            />
            <input
              v-model.trim="registration.name"
              placeholder="账号显示名称"
              maxlength="80"
              required
            />
            <input
              v-model.trim="registration.region"
              :placeholder="
                registration.provider === 'baidu'
                  ? '地域，如 bj'
                  : '地域，如 cn-beijing'
              "
              pattern="[a-z0-9\-]{1,40}"
              required
            />
            <button class="primary">登记地域</button>
          </form>
          <table>
            <thead>
              <tr>
                <th>范围 ID</th>
                <th>账号名称</th>
                <th>WORKER_SCOPE</th>
                <th>类型</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="s in data.scopes" :key="s.id">
                <td>{{ s.id }}</td>
                <td>{{ s.name }}</td>
                <td>
                  <code>{{ accountKey(s) }}/{{ s.region }}</code>
                </td>
                <td>{{ s.demo ? "演示" : "云账号" }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="tab === '账号授权'" class="pad">
          <h2>云账号与地域授权</h2>
          <p>
            拒绝优先于允许。全选只包含当前已登记的账号和地域，后续新增的账号和地域需要另行授权。
          </p>
          <form v-if="!mock" class="row" @submit.prevent="grant">
            <select
              aria-label="对象类型"
              v-model="target"
              @change="subject = ''"
            >
              <option>用户</option>
              <option>用户组</option>
            </select>
            <select aria-label="授权对象" v-model="subject" required>
              <option value="">选择{{ target }}</option>
              <option
                v-for="u in target === '用户'
                  ? data.users.map((u) => u.Name)
                  : Object.keys(data.policy.Groups)"
              >
                {{ u }}
              </option>
            </select>
            <select aria-label="角色" v-model="role" required>
              <option value="">选择角色</option>
              <option v-for="(_, k) in data.policy.Roles">{{ k }}</option>
            </select>
            <AccountSelect
              v-model="account"
              :scopes="data.scopes"
              @update:model-value="region = 0"
              required
            >
              <option value="">选择云账号</option>
              <option value="*" :disabled="!data.scopes.length">
                全部云账号
              </option>
            </AccountSelect>
            <select
              v-model="region"
              aria-label="授权地域"
              :disabled="!account || allAccounts"
            >
              <option :value="0">全部已登记地域</option>
              <option v-for="s in allAccounts ? [] : scopes" :value="s.id">
                {{ s.region }}
              </option>
            </select>
            <label
              >截止时间（可选）<input type="datetime-local" v-model="expires"
            /></label>
            <label><input type="checkbox" v-model="deny" />拒绝</label
            ><button class="btn" :disabled="!account || !scopes.length">
              {{
                allAccounts
                  ? "添加授权（" + scopes.length + " 个地域范围）"
                  : "添加授权"
              }}
            </button>
          </form>
          <p v-if="!data.scopes.length">
            暂无云账号范围，请先在「云账号登记」中登记账号和地域。
          </p>
          <p v-else-if="!data.policy.Grants.length">
            暂无授权。选择用户或用户组、角色和云账号后，可添加授权。
          </p>
          <div class="entry spread" v-for="(g, i) in data.policy.Grants">
            <strong>{{ g.User || "组 · " + g.Group }}</strong><span>{{
              g.Role
            }}</span
            ><span>{{ label(g.Scope) }}</span>
            <span
              >{{ g.Deny ? "拒绝" : "允许" }} ·
              {{
                g.Expires ? new Date(g.Expires).toLocaleString() : "长期"
              }}</span
            >
            <button
              v-if="!mock"
              class="link"
              @click="data.policy.Grants.splice(i, 1)"
            >
              移除
            </button>
          </div>
        </div>
      </fieldset>
    </template>
  </section>
</template>
<style scoped>
fieldset {
  border: 0;
  min-width: 0;
  margin: 0;
  padding: 0;
}
.entry {
  border-top: 1px solid #e5eaf3;
  margin-top: 18px;
  padding: 18px 0 6px;
}
.options {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(205px, 1fr));
  gap: 12px;
  margin-top: 16px;
}
label {
  display: flex;
  align-items: center;
  gap: 9px;
  flex-wrap: wrap;
}
.options label {
  padding: 12px;
  background: #f6f9ff;
  border-radius: 8px;
}
small,
p {
  color: #586d88;
}
small {
  display: block;
  margin-top: 4px;
}
.tabs,
.spread {
  flex-wrap: wrap;
}
.iam {
  overflow-wrap: anywhere;
}
input {
  max-width: 100%;
}
</style>
