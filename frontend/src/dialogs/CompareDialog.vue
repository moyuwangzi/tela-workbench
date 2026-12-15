<script setup lang="ts">
// Wipe comparison: the original left of the divider, the refined (or edited) one right of it.
import { ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import { t } from "../lib/i18n";

type Sized = { url?: string; width?: number; height?: number; kind?: string };
const props = defineProps<{ before: Sized; after: Sized; mode: "refine" | "edit" }>();
const emit = defineEmits<{ done: [] }>();
const edit = props.mode === "edit";
const isVid = props.after.kind !== "image";
const pct = ref(50);
const stage = ref<HTMLElement>();
const a = ref<HTMLVideoElement>(), b = ref<HTMLVideoElement>();
const playing = ref(false);

function move(e: PointerEvent) {
  if (e.buttons !== 1 && e.pointerType !== "mouse") return;
  const r = stage.value!.getBoundingClientRect();
  pct.value = Math.max(0, Math.min(100, ((e.clientX - r.left) / r.width) * 100));
}
function toggle() {
  if (!a.value || !b.value) return;
  if (b.value.paused) { a.value.currentTime = b.value.currentTime; a.value.play(); b.value.play(); playing.value = true; }
  else { a.value.pause(); b.value.pause(); playing.value = false; }
}
function sync() {
  if (a.value && b.value && Math.abs(a.value.currentTime - b.value.currentTime) > 0.08) a.value.currentTime = b.value.currentTime;
}
</script>

<template>
  <AppDialog :title="t('前后对比')" max-width="min(1100px, 94vw)" @close="emit('done')">
    <div ref="stage" class="wipe" :style="{ aspectRatio: `${after.width}/${after.height}` }" @pointermove="move">
      <video v-if="isVid" ref="a" :src="before.url" muted playsinline loop preload="auto"></video>
      <img v-else :src="before.url" alt="" />
      <div class="wipe-top" :style="{ clipPath: `inset(0 0 0 ${pct}%)` }">
        <video v-if="isVid" ref="b" :src="after.url" muted playsinline loop preload="auto" @timeupdate="sync"></video>
        <img v-else :src="after.url" alt="" />
      </div>
      <div class="wipe-line" :style="{ left: `${pct}%` }"></div>
      <span class="wipe-tag" style="left: 10px">{{ edit ? t("原图 {width}×{height}", { width: before.width!, height: before.height! })
        : t("原版 {width}×{height}", { width: before.width!, height: before.height! }) }}</span>
      <span class="wipe-tag" style="right: 10px">{{ edit ? t("改后 {width}×{height}", { width: after.width!, height: after.height! })
        : t("新版 {width}×{height}", { width: after.width!, height: after.height! }) }}</span>
    </div>
    <div style="display: flex; gap: 12px; align-items: center">
      <button v-if="isVid" class="btn small" @click="toggle">{{ playing ? t("暂停") : t("播放") }}</button>
      <input v-model.number="pct" type="range" min="0" max="100" :aria-label="t('分割线位置')" style="width: 100%; accent-color: var(--marker)" />
    </div>
    <p class="hint" style="margin: 0">{{ edit ? t("鼠标在画面上移动就能挪分割线。左边是原图，右边是改后。")
      : t("鼠标在画面上移动就能挪分割线。左边是原版，右边是新版。") }}</p>
  </AppDialog>
</template>
