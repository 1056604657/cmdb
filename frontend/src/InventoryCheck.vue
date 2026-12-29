<script setup lang="ts">
import { computed, ref } from "vue";
import { kinds } from "./labels";
type Row = {
  kind: string;
  native_id: string;
  missing: number;
  paused: boolean;
};
const props = defineProps<{ nodes: Row[]; batch: number }>();
const kind = ref("compute.instance"),
  input = ref(""),
  empty = ref(false);
const result = computed(() => {
  const rows = props.nodes.filter((n) => n.kind === kind.value);
  const actual = new Set(
    rows.filter((n) => !n.missing && !n.paused).map((n) => n.native_id),
  );
  const pending = new Set(
    rows.filter((n) => n.paused || n.missing).map((n) => n.native_id),
  );
  const ambiguous = new Set<string>(),
    seen = new Set<string>();
  for (const n of rows) {
    if (seen.has(n.native_id)) ambiguous.add(n.native_id);
    seen.add(n.native_id);
  }
  const expected = new Set(
    input.value
      .split(/\r?\n/)
      .map((x) => x.trim())
      .filter(Boolean),
  );
  return {
    expected: expected.size,
    actual: actual.size,
    pending: rows.filter((n) => n.missing || n.paused).length,
    uncertain: [...expected].filter(
      (id) => pending.has(id) && !ambiguous.has(id),
    ),
    ambiguous: [...ambiguous],
    absent: [...expected].filter((id) => !seen.has(id)),
    extra: [...actual].filter((id) => !expected.has(id) && !ambiguous.has(id)),
  };
});
</script>
<template>
  <details>
    <summary>独立清单对账 · 按云端资源 ID 核对</summary>
    <p>
      请从同一账号、地域、产品导出
      ID，每行一个。仅在当前浏览器比较，不上传、不保存。请选择 ID
      在地域内唯一的资源。
    </p>
    <select
      aria-label="对账资源类型"
      v-model="kind"
      @change="
        input = '';
        empty = false;
      "
    >
      <option
        v-for="key in [
          'compute.instance',
          'net.vpc',
          'net.subnet',
          'net.eni',
          'net.eip',
          'net.nat',
          'net.vpn',
          'policy.group',
          'storage.bucket',
          'tls.certificate',
          'edge.cdn',
          'edge.waf',
          'net.circuit',
          'net.dc_gateway',
          'net.cen',
          'log.project',
          'compute.function',
          'mq.rabbit',
          'mq.kafka',
          'compute.scaling',
          'data.mongodb',
          'storage.disk',
          'storage.snapshot',
          'lb.instance',
          'k8s.cluster',
          'data.database',
          'data.cache',
        ]"
        :value="key"
      >
        {{ kinds[key] }}
      </option>
    </select>
    <textarea
      v-model="input"
      aria-label="云端清单"
      rows="4"
      placeholder="粘贴资源 ID，每行一个"
      @input="empty = false"
    />
    <label v-if="!result.expected"
      ><input type="checkbox" v-model="empty" /> 已独立确认云端清单为空</label
    >
    <p v-if="!batch">暂无可对账的成功批次</p>
    <template v-else-if="result.expected || empty">
      <p>
        独立清单 {{ result.expected }} 项 · 批次 #{{ batch }} 当前记录
        {{ result.actual }} 项 · 未更新或待复核 {{ result.pending }} 条
      </p>
      <div
        v-for="[title, list] in [
          ['云端存在但本批次未确认', result.uncertain],
          ['同一 ID 多条记录，需按产品或父资源核查', result.ambiguous],
          ['仅云端', result.absent],
          ['仅本批次', result.extra],
        ] as const"
      >
        <b>{{ title }} {{ list.length }} 项</b>
        <pre v-if="list.length">{{ list.join("\n") }}</pre>
      </div>
    </template>
  </details>
</template>
<style scoped>
textarea {
  display: block;
  width: 100%;
  margin: 12px 0;
  padding: 10px;
  background: var(--panel);
  color: inherit;
  border: 1px solid currentColor;
  border-radius: 6px;
}
pre {
  max-height: 180px;
  overflow: auto;
}
</style>
