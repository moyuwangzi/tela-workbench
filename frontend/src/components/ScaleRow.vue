<script setup lang="ts">
// One row of upscale factors; with a take's size, each says the size it gives.
import { computed } from "vue";
import { t } from "../lib/i18n";
import { fitting, fmtScale, rememberScale, targetSize, type UpscaleInfo } from "../lib/upscale";

const props = defineProps<{ info: UpscaleInfo; job: { width?: number; height?: number; kind?: string } | null; modelValue: number }>();
const emit = defineEmits<{ "update:modelValue": [v: number] }>();
const ok = computed(() => fitting(props.info, props.job));
const limit = computed(() => (props.job && props.job.kind === "image" ? "8K" : "4K"));
const size = (s: number) => (props.job && props.job.width ? targetSize(props.job.width, props.job.height!, s).join("×") : "");
function pick(s: number) { rememberScale(s); emit("update:modelValue", s); }
</script>

<template>
  <div class="seg scale-seg" role="radiogroup" :aria-label="t('放大倍数')">
    <button v-for="s in info.scales" :key="s" type="button" role="radio" :class="{ on: s === modelValue }"
      :aria-checked="s === modelValue ? 'true' : 'false'" :disabled="!ok.includes(s)"
      :title="ok.includes(s) ? (size(s) ? t('放大到 {size}', { size: size(s) }) : '') : t('超过 {limit}', { limit })"
      @click="pick(s)"><b>{{ fmtScale(s) }}</b><small v-if="size(s)">{{ size(s) }}</small></button>
  </div>
</template>
