<script setup lang="ts">
// A number with a slider and a box. Empty = the default, which the slider then stands on; 「恢复默认」 empties it.
import { computed, useId } from "vue";
import { t } from "../lib/i18n";

const props = defineProps<{ label: string; modelValue: number | string | undefined; def: number; min: number; max: number; step: number; hint?: string }>();
const emit = defineEmits<{ "update:modelValue": [v: number | ""] }>();
const id = useId();
const isSet = computed(() => props.modelValue !== "" && props.modelValue !== undefined && props.modelValue !== null);
const shown = computed(() => (isSet.value ? Number(props.modelValue) : props.def));
function type(e: Event) {
  const el = e.target as HTMLInputElement;
  if (el.value === "") { emit("update:modelValue", ""); return; }
  const v = Math.min(props.max, Math.max(props.min, Number(el.value)));
  if (Number.isFinite(v)) { emit("update:modelValue", v); el.value = String(v); }
}
</script>

<template>
  <div class="field slider-field">
    <div class="slider-head"><label :for="id">{{ label }}</label>
      <button v-if="isSet" class="btn small ghost" type="button" @click="emit('update:modelValue', '')">{{ t("恢复默认") }}</button>
      <span v-else class="hint">{{ t("默认") }}</span></div>
    <div class="slider-row">
      <input :id="id" type="range" :min="min" :max="max" :step="step" :value="shown" :class="{ unset: !isSet }"
        @input="emit('update:modelValue', Number(($event.target as HTMLInputElement).value))" />
      <input type="number" :min="min" :max="max" :step="step" :value="isSet ? modelValue : ''" :placeholder="String(def)" :aria-label="label" @change="type" />
    </div>
    <span v-if="hint" class="hint">{{ hint }}</span>
  </div>
</template>
