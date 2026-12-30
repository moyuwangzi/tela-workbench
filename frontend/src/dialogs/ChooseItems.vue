<script setup lang="ts">
// Pick which files of one entry a shot uses. Done with an empty list means "not in this shot".
import { reactive } from "vue";
import AppDialog from "../components/AppDialog.vue";
import { viewGallery } from "./open";
import { t } from "../lib/i18n";
import { KIND } from "../lib/kinds";
import type { Entry, LibKind } from "../lib/types";

const props = defineProps<{ kind: LibKind; entry: Entry; chosen: string[] }>();
const emit = defineEmits<{ done: [ids?: string[]] }>();
const K = KIND[props.kind];
const picked = reactive(new Set(props.chosen));
const toggle = (id: string) => (picked.has(id) ? picked.delete(id) : picked.add(id));
// a picture opens large, paging through the entry's pictures with a tick box at the top right; a sound ticks
const pics = props.entry.items.filter((it) => it.type === "image");
const label = (it: Entry["items"][number]): string => it.label || (it.type === "image" ? K.imageLabel : K.audioLabel) || "";
function open(it: Entry["items"][number]) {
  if (it.type !== "image") { toggle(it.id); return; }
  viewGallery(pics.map((p) => ({ title: `${props.entry.name} · ${label(p)}`, url: p.url, kind: "image" })), pics.indexOf(it),
    { has: (i) => picked.has(pics[i].id), toggle: (i) => toggle(pics[i].id) });
}
// keep the entry's own order
const ok = () => emit("done", props.entry.items.filter((it) => picked.has(it.id)).map((it) => it.id));
</script>

<template>
  <AppDialog :title="t('「{name}」这一镜用哪些', { name: entry.name })" wide @close="emit('done')">
    <template #actions>
      <span class="hint">{{ picked.size ? t("选了 {n} 个", { n: picked.size }) : t("一个都不选 = 这一镜不出现") }}</span>
      <button class="btn" type="button" @click="emit('done', [])">{{ t("不出场") }}</button>
      <button class="btn go" type="button" @click="ok">{{ t("确定") }}</button>
    </template>
    <div class="choose-box">
      <p v-if="entry.note" class="hint" style="margin: 0">{{ entry.note }}</p>
      <div v-if="entry.items.length" class="choose-grid">
        <div v-for="it in entry.items" :key="it.id" :class="['cell', 'choose', { picked: picked.has(it.id) }]" tabindex="0" role="button"
          :title="it.type === 'image' ? t('点击放大，可以左右翻看并选择') : ''" :aria-label="label(it)"
          @click="open(it)" @keydown.self.enter.prevent="open(it)" @keydown.self.space.prevent="toggle(it.id)">
          <div class="frame">
            <img v-if="it.type === 'image'" :src="it.url" :alt="label(it)" />
            <div v-else class="audio-tile"><span>♪</span><audio :src="it.url" controls preload="metadata" @click.stop></audio></div>
          </div>
          <button class="pick" type="button" role="checkbox" :aria-checked="picked.has(it.id) ? 'true' : 'false'"
            :title="picked.has(it.id) ? t('取消选择') : t('选用这一个')" :aria-label="t('选用「{v}」', { v: label(it) })" @click.stop="toggle(it.id)"></button>
          <div class="cap"><span class="t">{{ label(it) }}</span></div>
        </div>
      </div>
      <p v-else class="empty-note">{{ t("这个{name}还没有文件，去「{name}」页面添加。", { name: K.name }) }}</p>
    </div>
  </AppDialog>
</template>
