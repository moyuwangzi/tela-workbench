<script setup lang="ts">
import AppDialog from "../components/AppDialog.vue";
defineProps<{ title: string; url: string; kind: string }>();
const emit = defineEmits<{ done: [] }>();
</script>

<template>
  <AppDialog :title="title" wide @close="emit('done')">
    <div class="material-view">
      <video v-if="kind === 'video'" :src="url" controls autoplay playsinline></video>
      <audio v-else-if="kind === 'audio'" :src="url" controls autoplay></audio>
      <img v-else :src="url" :alt="title" />
    </div>
  </AppDialog>
</template>
