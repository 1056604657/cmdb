<script setup lang="ts">
import { onMounted, ref } from "vue";
import { api, mock, type Asset } from "./api";
const props = defineProps<{ asset: Asset; write: boolean }>();
type Assignment = {
  service: string;
  team: string;
  owner: string;
  actor: string;
  version: number;
};
const value = ref<Assignment>(),
  draft = ref<Assignment>(),
  busy = ref(false),
  error = ref("");
const path = "resources/" + props.asset.id + "/assignment";
const tag = (key: string) =>
  (props.asset.fields.tags as Record<string, string> | undefined)?.[key];
async function request(save = false) {
  busy.value = true;
  error.value = "";
  try {
    value.value = await api<Assignment>(
      path,
      save ? "PUT" : "GET",
      save ? draft.value : undefined,
    );
    draft.value = undefined;
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
onMounted(() => request());
</script>
<template>
  <div class="pad">
    <div class="spread">
      <h2>业务归属</h2>
      <button
        v-if="write && !mock && !asset.missing && value && !draft"
        class="link"
        @click="draft = { ...value }"
      >
        编辑归属
      </button>
    </div>
    <form class="fields" v-if="draft" @submit.prevent="request(true)">
      <label>业务<input v-model.trim="draft.service" maxlength="60" /></label>
      <label>团队<input v-model.trim="draft.team" maxlength="60" /></label>
      <label>负责人<input v-model.trim="draft.owner" maxlength="60" /></label>
      <button class="primary" :disabled="busy">保存归属</button>
      <button
        type="button"
        class="btn"
        :disabled="busy"
        @click="draft = undefined"
      >
        取消
      </button>
    </form>
    <div v-else-if="value" class="fields">
      <div
        v-for="(label, key) in {
          service: '业务',
          team: '团队',
          owner: '负责人',
        }"
      >
        <small>{{ label }}</small
        ><b>{{ value[key] || tag(key) || "未登记" }}</b>
        <span>{{ value[key] ? "人工登记" : tag(key) ? "云标签" : "" }}</span>
      </div>
    </div>
    <small v-if="draft"
      >只更新 CMDB。留空后回退到同名云标签，不修改云端资源。</small
    >
    <p v-if="error" class="danger">
      {{ error }} <button class="link" @click="request()">重新加载</button>
    </p>
  </div>
</template>
<style scoped>
.fields {
  display: flex;
  gap: 20px;
  align-items: flex-end;
  flex-wrap: wrap;
  margin-top: 12px;
}
.fields > div {
  min-width: 150px;
  overflow-wrap: anywhere;
}
.fields span {
  margin-left: 6px;
  color: #177b73;
  font-size: 12px;
}
.fields input {
  display: block;
  padding: 0 10px;
  width: 170px;
}
</style>
