<script setup lang="ts">
// Pick which files of one entry a shot uses. Done with an empty list means "not in this shot".
import { reactive } from "vue";
import AppDialog from "../components/AppDialog.vue";
import Glyph from "../components/Glyph.vue";
import { viewMaterial } from "./open";
import { t } from "../lib/i18n";
import { KIND } from "../lib/kinds";
import type { Entry, LibKind } from "../lib/types";

const props = defineProps<{ kind: LibKind; entry: Entry; chosen: string[] }>();
const emit = defineEmits<{ done: [ids?: string[]] }>();
const K = KIND[props.kind];
const picked = reactive(new Set(props.chosen));
const toggle = (id: string) => (picked.has(id) ? picked.delete(id) : picked.add(id));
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
        <div v-for="it in entry.items" :key="it.id" :class="['cell', 'choose', { picked: picked.has(it.id) }]" tabindex="0" role="checkbox"
          :aria-checked="picked.has(it.id) ? 'true' : 'false'" @click="toggle(it.id)" @keydown.enter.space.prevent="toggle(it.id)">
          <div class="frame">
            <img v-if="it.type === 'image'" :src="it.url" :alt="it.label || entry.name" />
            <div v-else class="audio-tile"><span>♪</span><audio :src="it.url" controls preload="metadata" @click.stop></audio></div>
            <button v-if="it.type === 'image'" class="zoom" type="button" :title="t('放大查看')" :aria-label="t('放大查看')"
              @click.stop="viewMaterial(it.label || entry.name, it.url, 'image')"><Glyph name="expand" /></button>
          </div>
          <span class="pick" aria-hidden="true"></span>
          <div class="cap"><span class="t">{{ it.label || (it.type === "image" ? K.imageLabel : K.audioLabel) }}</span></div>
        </div>
      </div>
      <p v-else class="empty-note">{{ t("这个{name}还没有文件，去「{name}」页面添加。", { name: K.name }) }}</p>
    </div>
  </AppDialog>
</template>
