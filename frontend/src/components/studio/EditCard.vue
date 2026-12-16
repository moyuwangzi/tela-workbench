<script setup lang="ts">
// Editing one of the film's own cards (配乐、画风参考、音效参考): name, use, the note the prompt gets.
// The card is part of the film document, which saves itself.
import AppDialog from "../AppDialog.vue";
import { ROLE } from "../../composables/studio";
import { vZoom } from "../../directives/zoom";
import { srcUrl } from "../../lib/format";
import { t } from "../../lib/i18n";
import type { Card } from "../../lib/types";

const props = defineProps<{ card: Card; roles: string[] }>();
const emit = defineEmits<{ done: [] }>();
const url = props.card.url || srcUrl(props.card.src);
</script>

<template>
  <AppDialog :title="t('编辑')" @close="emit('done')">
    <template #actions><button class="btn go" type="button" @click="emit('done')">{{ t("完成") }}</button></template>
    <div class="entry-edit" style="min-width: min(460px, 86vw)">
      <div v-if="card.type === 'image'" v-zoom="{ title: card.name, url, kind: 'image' }" class="frame" style="max-height: 46vh"><img :src="url" :alt="card.name" /></div>
      <audio v-else :src="url" controls preload="metadata" style="width: 100%"></audio>
      <div class="row">
        <div class="field" style="flex: 1"><label>{{ t("名字") }}</label><input v-model="card.name" maxlength="30" :aria-label="t('名字')" /></div>
        <div class="field"><label>{{ t("用途") }}</label>
          <select v-model="card.role" :aria-label="t('用途')"><option v-for="r in roles" :key="r" :value="r">{{ ROLE[r] }}</option></select></div>
      </div>
      <div class="field"><label>{{ t("说明（写提示词时用）") }}</label>
        <textarea v-model="card.note" rows="3" :placeholder="card.type === 'audio' ? t('什么风格的音乐 / 什么声音') : t('想要的画风：色彩、笔触、光影…')"></textarea></div>
    </div>
  </AppDialog>
</template>
