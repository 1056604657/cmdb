<script setup lang="ts">
import { onMounted, onUnmounted, ref } from "vue";
import { basicSetup, EditorView } from "codemirror";
import { StreamLanguage } from "@codemirror/language";
import { shell } from "@codemirror/legacy-modes/mode/shell";
import { keymap } from "@codemirror/view";
import { indentWithTab } from "@codemirror/commands";

const model = defineModel<string>({ required: true });
const parent = ref<HTMLElement>(),
  box = ref<HTMLElement>();
const cursor = ref("1 行 1 列"),
  expanded = ref(false);
let editor: EditorView | undefined;
onMounted(() => {
  editor = new EditorView({
    doc: model.value,
    parent: parent.value,
    extensions: [
      basicSetup,
      StreamLanguage.define(shell),
      keymap.of([indentWithTab]),
      EditorView.lineWrapping,
      EditorView.contentAttributes.of({
        "aria-label": "Bash 脚本",
        spellcheck: "false",
        autocorrect: "off",
        autocapitalize: "off",
      }),
      EditorView.updateListener.of(({ state, docChanged }) => {
        if (docChanged) model.value = state.doc.toString();
        const pos = state.selection.main.head,
          line = state.doc.lineAt(pos);
        cursor.value = line.number + " 行 " + (pos - line.from + 1) + " 列";
      }),
    ],
  });
});
onUnmounted(() => editor?.destroy());
function resize() {
  if (expanded.value) document.exitFullscreen();
  else box.value?.requestFullscreen?.();
}
</script>
<template>
  <div
    ref="box"
    class="editor"
    @fullscreenchange="
      expanded = !!$event.target && !!box?.matches(':fullscreen')
    "
  >
    <div class="top">
      <b>Bash</b
      ><button
        type="button"
        class="link"
        v-if="box?.requestFullscreen"
        @click="resize"
      >
        {{ expanded ? "退出全屏" : "全屏编辑" }}
      </button>
    </div>
    <div ref="parent" class="code"></div>
    <div class="bottom">
      <span>{{ cursor }}</span
      ><span>Ctrl + F 搜索</span>
    </div>
  </div>
</template>
<style scoped>
.editor {
  min-width: 0;
  background: #f6f8fc;
  border: 1px solid #d5dfed;
  border-radius: 10px;
  overflow: hidden;
}
.editor:fullscreen {
  height: 100vh;
  display: flex;
  flex-direction: column;
}
.editor:fullscreen .code {
  flex: 1;
  min-height: 0;
}
.editor:fullscreen :deep(.cm-editor) {
  height: 100%;
}
.top,
.bottom {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  padding: 8px 12px;
  color: #496080;
  align-items: center;
}
.code {
  background: white;
}
.code :deep(.cm-editor) {
  height: 240px;
  font-size: 13px;
}
.code :deep(.cm-content) {
  padding-block: 10px;
}
.code :deep(.cm-scroller) {
  overflow: auto;
  line-height: 1.75;
  font-family: ui-monospace, Menlo, Consolas, monospace;
}
.code :deep(.cm-gutters) {
  background: #f8fafc;
  color: #73859a;
  border: 0;
}
.code :deep(.cm-focused) {
  outline: 1px solid var(--blue);
  outline-offset: -1px;
}
.code :deep(.cm-panel input) {
  width: auto;
  max-width: 90%;
}
</style>
