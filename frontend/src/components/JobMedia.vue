<script setup lang="ts">
// A take's picture: the image itself, or a video's poster (cover) / the video.
import { t } from "../lib/i18n";
import type { Job } from "../lib/types";
defineProps<{ job: Job; cover?: boolean }>();
</script>

<template>
  <img v-if="job.kind === 'image'" :src="job.url" :alt="job.title || t('图片')" loading="lazy" />
  <img v-else-if="cover" :src="job.poster_url || ''" :alt="job.title || t('视频')" loading="lazy" />
  <video v-else :src="job.url" :poster="job.poster_url || ''" controls preload="metadata" playsinline></video>
</template>
