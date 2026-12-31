<script setup lang="ts">
// What AI 拆分镜 came up with: replace the shots, or add them after the ones there.
import AppDialog from "../AppDialog.vue";
import { LINK_NAME } from "../../composables/studio";
import { timecode } from "../../lib/format";
import { t } from "../../lib/i18n";
import type { Shot } from "../../lib/types";

// dialogs live outside the studio's component tree: who appears comes in as a function
defineProps<{ shots: Shot[]; logline?: string; panels?: number; existing: number; who: (x: Shot) => string }>();
const emit = defineEmits<{ done: [mode?: "append" | "replace"] }>();
</script>

<template>
  <AppDialog :title="t('AI 拆出了 {n} 个镜头', { n: shots.length })" @close="emit('done')">
    <template #actions>
      <button v-if="existing" class="btn" @click="emit('done', 'append')">{{ t("加到后面") }}</button>
      <button class="btn go" @click="emit('done', 'replace')">{{ existing ? t("替换现有镜头") : t("用这套分镜") }}</button>
    </template>
    <p v-if="panels && panels !== shots.length" class="hint warn">{{ t("草稿有 {n} 格，AI 拆成了 {m} 个镜头，对照一下哪格对不上，或者再拆一次。", { n: panels, m: shots.length }) }}</p>
    <p v-if="logline" class="logline">{{ logline }}</p>
    <ol style="margin: 0; padding-left: 22px; display: flex; flex-direction: column; gap: 10px">
      <li v-for="(x, i) in shots" :key="x.id">
        <b>{{ `${x.title || t("镜头")}  ` }}</b><span class="tc hint">{{ timecode(x.seconds) }}</span>
        <span v-if="i && x.link !== 'cut'" class="tag" style="margin-left: 8px">{{ LINK_NAME[x.link] }}</span>
        <div>{{ x.text }}</div>
        <div v-if="x.dialogue" class="hint">{{ t("台词：") + x.dialogue }}</div>
        <div v-if="x.cards.length || (x.refs || []).length" class="hint">{{ t("出场：") + who(x) }}</div>
      </li>
    </ol>
  </AppDialog>
</template>
