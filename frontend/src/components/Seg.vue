<script setup lang="ts" generic="V extends string | number">
// A segmented control: one of a few options, each with an optional small second line.
defineProps<{ options: [V, string, string?][]; modelValue: V; label?: string; disabledFor?: (v: V) => boolean }>();
const emit = defineEmits<{ "update:modelValue": [v: V] }>();
</script>

<template>
  <div class="seg" role="group" :aria-label="label">
    <button v-for="[v, text, small] in options" :key="String(v)" type="button" :class="{ on: String(v) === String(modelValue) }"
      :aria-pressed="String(v) === String(modelValue)" :disabled="disabledFor?.(v)" @click="emit('update:modelValue', v)">
      {{ text }}<small v-if="small">{{ small }}</small>
    </button>
  </div>
</template>
