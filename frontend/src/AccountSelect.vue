<script setup lang="ts">
import { accounts, accountKey, type Scope } from "./api";
defineProps<{ scopes: Scope[] }>();
const value = defineModel<string>({ required: true });
</script>
<template>
  <select aria-label="云账号" v-model="value">
    <slot><option value="">全部云账号</option></slot>
    <option
      v-for="s in accounts(scopes)"
      :key="accountKey(s)"
      :value="accountKey(s)"
    >
      {{ s.provider === "baidu" ? "百度云" : "火山云" }} · {{ s.name }} ({{
        s.account
      }})
    </option>
  </select>
</template>
