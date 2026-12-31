<script setup lang="ts">
defineProps<{
  body: {
    Script?: string;
    Commands?: string[][];
    FileHash?: string;
    Path?: string;
    Params?: Record<string, string>;
  };
  hash: string;
  commit?: string;
}>();
</script>
<template>
  <section class="body">
    <p v-if="body.Path">
      <b>{{ body.Path }}</b
      ><br />Git 提交 {{ commit }}<br />文件 SHA-256 {{ body.FileHash }}
    </p>
    <div v-for="(v, k) in body.Params" :key="k">{{ k }} = {{ v }}</div>
    <b>{{
      body.Script ? "完整 Bash 脚本" : "执行步骤 · 每个引号内为一个独立参数"
    }}</b>
    <pre v-if="body.Script">{{ body.Script }}</pre>
    <pre v-for="(argv, i) in body.Commands" :key="i"
      >{{ i + 1 }}. {{ argv.map((arg) => JSON.stringify(arg)).join(" ") }}</pre>
    <small>计划 SHA-256 · {{ hash }}</small>
  </section>
</template>
<style scoped>
.body {
  font-size: 13px;
  overflow-wrap: anywhere;
  line-height: 1.55;
}
p {
  font-size: 12px;
}
pre {
  background: #142439;
  color: #f0f7ff;
  padding: 14px;
  border-radius: 8px;
  white-space: pre-wrap;
  overflow: auto;
  max-height: 42vh;
  line-height: 1.6;
  margin: 8px 0;
}
small {
  font-size: 12px;
  color: var(--muted);
}
</style>
