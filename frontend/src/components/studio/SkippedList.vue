<script setup lang="ts">
import AppDialog from "../AppDialog.vue";
import { t } from "../../lib/i18n";
defineProps<{ reasons: string[] }>();
const emit = defineEmits<{ done: [] }>();
</script>

<template>
  <AppDialog :title="t('这些镜头跳过了')" @close="emit('done')"><ul><li v-for="(r, i) in reasons" :key="i">{{ r }}</li></ul></AppDialog>
</template>
