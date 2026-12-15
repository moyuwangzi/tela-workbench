<script setup lang="ts">
// The round × in a card's top-right corner (red on hover).
import Glyph from "./Glyph.vue";
import { t } from "../lib/i18n";
defineProps<{ label: string }>();
const emit = defineEmits<{ remove: [] }>();
</script>

<template>
  <button class="remove" type="button" :title="t('移除')" :aria-label="t('移除{label}', { label })"
    @click.stop="emit('remove')"><Glyph name="x" /></button>
</template>
