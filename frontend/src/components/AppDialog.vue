<script setup lang="ts">
// The frame of every dialog: title, the dialog's own buttons, 关闭. A click on the dimmed area outside
// closes it, as do Esc and 关闭; each emits "close" (the dialog component then emits "done").
import { onMounted, ref } from "vue";
import { t } from "../lib/i18n";

defineProps<{ title: string; wide?: boolean; maxWidth?: string }>();
const emit = defineEmits<{ close: [] }>();
const el = ref<HTMLDialogElement>();

onMounted(() => el.value?.showModal());
function outside(e: MouseEvent) {
  if (e.target !== el.value) return;
  const r = el.value!.getBoundingClientRect();
  if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) el.value!.close();
}
</script>

<template>
  <dialog ref="el" :class="{ 'wide-dialog': wide }" :style="maxWidth ? { maxWidth } : undefined"
    @close="emit('close')" @click="outside">
    <div class="dlg-head">
      <h2>{{ title }}</h2>
      <slot name="actions" />
      <button class="btn ghost" type="button" :aria-label="t('关闭')" @click="el?.close()">{{ t("关闭") }}</button>
    </div>
    <div class="dlg-body"><slot /></div>
  </dialog>
</template>
