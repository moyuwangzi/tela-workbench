<script setup lang="ts">
// One material, large. Given a list it pages through it (the arrows show on hover, ← / → work too); given
// pick, a box at the top right ticks the material shown, so a grid can be chosen from while looking.
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import Glyph from "../components/Glyph.vue";
import { t } from "../lib/i18n";
import type { ViewItem, ViewPick } from "./open";

const props = defineProps<{ title: string; url: string; kind: string; items?: ViewItem[]; index?: number;
  pick?: ViewPick }>();
const emit = defineEmits<{ done: [] }>();
const list = computed<ViewItem[]>(() => props.items?.length ? props.items : [{ title: props.title, url: props.url, kind: props.kind }]);
const at = ref(Math.min(Math.max(props.index || 0, 0), list.value.length - 1));
const cur = computed(() => list.value[at.value]);
const many = computed(() => list.value.length > 1);
const go = (d: number) => { at.value = (at.value + d + list.value.length) % list.value.length; };
function key(e: KeyboardEvent) {
  if (!many.value || e.altKey || e.ctrlKey || e.metaKey) return;
  if ((e.target as HTMLElement).closest("input, textarea, video, audio")) return;
  if (e.key === "ArrowLeft") { e.preventDefault(); go(-1); }
  if (e.key === "ArrowRight") { e.preventDefault(); go(1); }
}
onMounted(() => window.addEventListener("keydown", key));
onBeforeUnmount(() => window.removeEventListener("keydown", key));
</script>

<template>
  <AppDialog :title="cur.title + (many ? `  ${at + 1} / ${list.length}` : '')" wide @close="emit('done')">
    <template v-if="pick" #actions>
      <span class="hint">{{ t("← → 翻看") }}</span>
    </template>
    <div :class="['material-view', { gallery: many }]">
      <video v-if="cur.kind === 'video'" :key="cur.url" :src="cur.url" controls autoplay playsinline></video>
      <audio v-else-if="cur.kind === 'audio'" :key="cur.url" :src="cur.url" controls autoplay></audio>
      <img v-else :key="cur.url" :src="cur.url" :alt="cur.title" />
      <template v-if="many">
        <button class="pager prev" type="button" :title="t('上一个')" :aria-label="t('上一个')" @click="go(-1)"><Glyph name="chevron-left" /></button>
        <button class="pager next" type="button" :title="t('下一个')" :aria-label="t('下一个')" @click="go(1)"><Glyph name="chevron-right" /></button>
      </template>
      <button v-if="pick" :class="['view-pick', { on: pick.has(at) }]" type="button" role="checkbox" :aria-checked="pick.has(at) ? 'true' : 'false'"
        :title="pick.has(at) ? t('取消选择') : t('选用这一个')" :aria-label="pick.has(at) ? t('取消选择') : t('选用这一个')" @click="pick.toggle(at)">
        <span class="box" aria-hidden="true"></span>{{ pick.has(at) ? t("已选") : t("选用") }}</button>
    </div>
  </AppDialog>
</template>
