<script setup lang="ts">
import { ref, onMounted } from "vue";
import { api, type Scope } from "./api";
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
const data = ref<Config>(),
  msg = ref(""),
  name = ref(""),
  password = ref(""),
  role = ref(""),
  user = ref(""),
  scope = ref(0),
  deny = ref(false);
async function load() {
  data.value = await api<Config>("iam");
  data.value.policy.Grants ??= [];
}
async function save(path: string, method: string, body: unknown) {
  try {
    await api(path, method, body);
    password.value = "";
    await load();
    msg.value = "修改已保存";
  } catch (e) {
    msg.value = String(e);
  }
}
function addRole() {
  if (
    data.value &&
    role.value.trim() &&
    !(role.value in data.value.policy.Roles)
  )
    data.value.policy.Roles[role.value] = [];
}
function addGrant() {
  if (user.value && scope.value && data.value?.policy.Roles[role.value])
    data.value.policy.Grants.push({
      User: user.value,
      Role: role.value,
      Scope: scope.value,
      Group: "",
      Deny: deny.value,
      Expires: null,
    });
}
onMounted(() => load().catch((e) => (msg.value = String(e))));
</script>
<template>
  <div class="panel">
    <p class="note" v-if="msg">{{ msg }}</p>
    <template v-if="data">
      <div class="pad">
        <h2>用户</h2>
        <form
          class="row"
          @submit.prevent="
            save('iam/users', 'POST', { Name: name, Password: password })
          "
        >
          <input placeholder="登录名" required v-model="name" /><input
            type="password"
            required
            minlength="12"
            autocomplete="new-password"
            placeholder="至少 12 位密码"
            v-model="password"
          /><button class="primary">创建用户</button>
        </form>
        <div class="chips">
          <span v-for="u in data.users"
            >{{ u.Name }}　<button
              v-if="!u.Admin"
              @click="
                save('iam/users/' + u.ID, 'PATCH', { Disabled: !u.Disabled })
              "
            >
              {{ u.Disabled ? "启用" : "停用" }}
            </button></span
          >
        </div>
      </div>
      <div class="pad">
        <h2>角色与动作</h2>
        <div class="row">
          <input v-model="role" placeholder="新角色名称" /><button
            class="btn"
            @click="addRole"
          >
            添加角色
          </button>
        </div>
        <div v-for="(a, k) in data.policy.Roles" class="chips">
          <strong>{{ k }}</strong
          ><label v-for="x in data.actions"
            ><input
              type="checkbox"
              :value="x"
              v-model="data.policy.Roles[k]"
            />{{ x }}</label
          >
        </div>
      </div>
      <div class="pad">
        <h2>账号范围授权</h2>
        <div class="row">
          <select v-model="user">
            <option value="">选择用户</option>
            <option v-for="u in data.users">{{ u.Name }}</option></select
          ><select v-model="role">
            <option value="">选择角色</option>
            <option v-for="(_, r) in data.policy.Roles">{{ r }}</option></select
          ><select v-model="scope">
            <option :value="0">选择范围</option>
            <option v-for="s in data.scopes" :value="s.id">
              {{ s.name }} · {{ s.region }}
            </option></select
          ><label><input type="checkbox" v-model="deny" />拒绝</label
          ><button class="btn" @click="addGrant">添加授权</button>
        </div>
        <div v-for="(g, i) in data.policy.Grants" class="spread pad">
          {{ g.User || g.Group }} · {{ g.Role }} ·
          {{ data.scopes.find((s) => s.id === g.Scope)?.name }} ·
          {{ g.Deny ? "拒绝" : "允许"
          }}<button class="link" @click="data.policy.Grants.splice(i, 1)">
            移除
          </button>
        </div>
        <button class="primary" @click="save('iam/policy', 'PUT', data.policy)">
          保存角色与授权
        </button>
      </div></template
    >
  </div>
</template>
