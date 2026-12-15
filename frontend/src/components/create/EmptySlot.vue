<script setup lang="ts">
// An empty slot: click, drop files on it, or 从已有选.
import { ref } from "vue";
import { t } from "../../lib/i18n";
import type { Slot } from "../../lib/types";

const ACCEPT: Record<string, string> = { image: "image/png,image/jpeg,image/webp", video: "video/*", audio: "audio/*" };
const props = defineProps<{ slot: Slot; have: number; uploading?: string }>();
const emit = defineEmits<{ files: [files: File[]]; pick: [] }>();
const input = ref<HTMLInputElement>();
const over = ref(false);

function changed() {
  emit("files", Array.from(input.value!.files || []).slice(0, props.slot.max - props.have));
  input.value!.value = "";
}
function dragover(e: DragEvent) {
  if (![...(e.dataTransfer?.types || [])].includes("Files")) return; // a card being reordered, not an upload
  e.preventDefault();
  over.value = true;
}
function drop(e: DragEvent) {
  e.preventDefault();
  over.value = false;
  const files = Array.from(e.dataTransfer?.files || []);
  if (files.length) emit("files", files.slice(0, props.slot.max - props.have));
}
</script>

<template>
  <div :class="['slot', { wide: slot.type !== 'image' }]">
    <div :class="['frame', { over }]" tabindex="0" role="button" :aria-label="t('添加{label}', { label: slot.label })"
      @click="input!.click()" @keydown.enter.space.prevent="input!.click()" @dragover="dragover" @dragleave="over = false" @drop="drop">
      <div v-if="uploading" class="plus">{{ uploading }}</div>
      <div v-else class="plus"><b>+</b>{{ slot.label + (slot.min ? "" : t("（可选）")) }}<br /><span>{{ slot.hint }}</span></div>
    </div>
    <input ref="input" type="file" :accept="ACCEPT[slot.type]" hidden :multiple="slot.max - have > 1" @change="changed" />
    <div class="meta"><button class="btn small ghost" :title="t('从上传过的素材或生成的作品里选')" @click="emit('pick')">{{ t("从已有选") }}</button></div>
  </div>
</template>
