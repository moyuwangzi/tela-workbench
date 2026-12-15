<script setup lang="ts">
// The tick box in a card's corner.
import { t } from "../lib/i18n";
defineProps<{ on: boolean; label: string }>();
const emit = defineEmits<{ toggle: [range: boolean] }>();
</script>

<template>
  <button class="pick" type="button" :aria-label="t('选择{v}', { v: label })" :aria-pressed="on ? 'true' : 'false'"
    :title="t('选择（Shift 连选）')" @click.stop="(e: MouseEvent) => emit('toggle', e.shiftKey)"></button>
</template>
