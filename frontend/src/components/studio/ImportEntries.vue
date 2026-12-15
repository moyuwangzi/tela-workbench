<script setup lang="ts">
// 从资料库导入: tick entries of the library to bring into this film. Done with their ids, or "new".
import { computed, reactive } from "vue";
import AppDialog from "../AppDialog.vue";
import { t } from "../../lib/i18n";
import { KIND } from "../../lib/kinds";
import type { Entry, LibKind } from "../../lib/types";

const props = defineProps<{ kind: LibKind; entries: Entry[]; have: string[] }>();
const emit = defineEmits<{ done: [v?: string[] | "new"] }>();
const K = KIND[props.kind];
const inFilm = new Set(props.have);
const picked = reactive(new Set<string>());
const coverOf = (e: Entry) => e.items.find((it) => it.type === "image");
function toggle(e: Entry) {
  if (inFilm.has(e.id)) return;
  if (picked.has(e.id)) picked.delete(e.id); else picked.add(e.id);
}
const go = () => emit("done", props.entries.filter((e) => picked.has(e.id)).map((e) => e.id));
const n = computed(() => picked.size);
</script>

<template>
  <AppDialog :title="t('从资料库导入{name}', { name: K.name })" wide @close="emit('done')">
    <template #actions>
      <button class="btn" type="button" @click="emit('done', 'new')">{{ K.add }}</button>
      <button class="btn go" type="button" :disabled="!n" @click="go">{{ n ? t("导入 {n} 个", { n }) : t("导入") }}</button>
    </template>
    <div class="choose-box">
      <div v-if="entries.length" class="choose-grid">
        <div v-for="e in entries" :key="e.id" :class="['cell', 'choose', { picked: inFilm.has(e.id) || picked.has(e.id), locked: inFilm.has(e.id) }]"
          :tabindex="inFilm.has(e.id) ? -1 : 0" role="checkbox" :aria-checked="inFilm.has(e.id) || picked.has(e.id) ? 'true' : 'false'"
          :aria-disabled="inFilm.has(e.id) ? 'true' : 'false'" :title="inFilm.has(e.id) ? t('已经在本片里') : ''"
          @click="toggle(e)" @keydown.enter.space.prevent="toggle(e)">
          <div :class="['frame', { audio: !coverOf(e) }]"><img v-if="coverOf(e)" :src="coverOf(e)!.url" alt="" /><span v-else>♪</span></div>
          <span class="pick" aria-hidden="true"></span>
          <div class="cap"><span class="t">{{ e.name }}</span><span class="m">{{ inFilm.has(e.id) ? t("已在本片") : t("{n} 个文件", { n: e.items.length }) }}</span></div>
        </div>
      </div>
      <p v-else class="empty-note">{{ t("资料库里还没有{name}，点「新建{name}」。", { name: K.name }) }}</p>
    </div>
  </AppDialog>
</template>
