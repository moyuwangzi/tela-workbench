<script setup lang="ts">
// 提示词怎么写: a recipe's prompt skeleton and tips.
import AppDialog from "../components/AppDialog.vue";
import { t } from "../lib/i18n";
defineProps<{ name: string; guide: { intro: string; skeleton: string; tips: string[] } }>();
const emit = defineEmits<{ done: [] }>();
</script>

<template>
  <AppDialog :title="t('{name}：提示词怎么写', { name })" max-width="760px" @close="emit('done')">
    <p style="margin: 0">{{ guide.intro }}</p>
    <pre style="white-space: pre-wrap; font: 12.5px/1.6 var(--mono); background: var(--well); padding: 12px; border-radius: 4px; margin: 0">{{ guide.skeleton }}</pre>
    <ul style="margin: 0; padding-left: 20px; display: flex; flex-direction: column; gap: 6px"><li v-for="tip in guide.tips" :key="tip">{{ tip }}</li></ul>
  </AppDialog>
</template>
