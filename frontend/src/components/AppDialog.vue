<script setup lang="ts">
// The frame of every dialog: title, the dialog's own buttons, 关闭. A click on the dimmed area outside
// closes it, as do Esc and 关闭; each emits "close" (the dialog component then emits "done"). guard, when
// given, is asked first: it answers whether the dialog may close (unsaved work).
import { onMounted, ref } from "vue";
import { t } from "../lib/i18n";

const props = defineProps<{ title: string; wide?: boolean; maxWidth?: string; guard?: () => boolean | Promise<boolean> }>();
const emit = defineEmits<{ close: [] }>();
const el = ref<HTMLDialogElement>();

onMounted(() => el.value?.showModal());
let free = false, asking = false;
async function close() {
  if (asking) return;
  if (props.guard && !free) {
    asking = true;
    try { free = await props.guard(); } finally { asking = false; }
    if (!free) return;
  }
  el.value?.close();
}
function cancel(e: Event) { // Esc (a file input's own cancel bubbles up here too)
  if (e.target === el.value && props.guard && !free) { e.preventDefault(); close(); }
}
function closed(e: Event) {
  if (e.target !== el.value) return;
  if (!props.guard || free) { emit("close"); return; }
  el.value!.showModal(); // a second Esc in a row closes a dialog without asking the page
  close();
}
let downOutside = false; // selecting text and letting go outside is not a click outside
function down(e: PointerEvent) { downOutside = e.target === el.value; }
function outside(e: MouseEvent) {
  if (e.target !== el.value || !downOutside) return;
  const r = el.value!.getBoundingClientRect();
  if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) close();
}
</script>

<template>
  <dialog ref="el" :class="{ 'wide-dialog': wide }" :style="maxWidth ? { maxWidth } : undefined"
    @close="closed" @cancel="cancel" @pointerdown="down" @click="outside">
    <div class="dlg-head">
      <h2>{{ title }}</h2>
      <slot name="actions" />
      <button class="btn ghost" type="button" :aria-label="t('关闭')" @click="close">{{ t("关闭") }}</button>
    </div>
    <div class="dlg-body"><slot /></div>
  </dialog>
</template>
