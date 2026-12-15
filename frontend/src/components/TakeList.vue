<script setup lang="ts">
// A list of takes (newest first). Cards are keyed by job, so a playing video survives every poll.
import TakeCard, { type TakeCtx } from "./TakeCard.vue";
import type { Job } from "../lib/types";
defineProps<{ jobs: Job[]; ctx?: TakeCtx; empty?: string; grid?: boolean; narrowEmpty?: boolean }>();
</script>

<template>
  <div class="takes" :style="grid ? { display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: '14px' } : undefined">
    <TakeCard v-for="j in jobs" :key="j.id" :job="j" :ctx="ctx || {}" />
    <p v-if="!jobs.length && empty" class="empty-note" :style="narrowEmpty ? undefined : { gridColumn: '1/-1' }">
      <template v-for="(line, i) in empty.split('\n')" :key="i"><br v-if="i" />{{ line }}</template>
    </p>
  </div>
</template>
