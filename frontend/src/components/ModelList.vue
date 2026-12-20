<script setup lang="ts">
// The upscalers for one factor: the first that can do it is the recommended one.
import { computed } from "vue";
import { t } from "../lib/i18n";
import { unfit, type Upscaler, type UpscaleInfo } from "../lib/upscale";

const props = defineProps<{ info: UpscaleInfo; scale: number; selected?: string | null; job?: { width?: number; height?: number; kind?: string } | null }>();
const emit = defineEmits<{ pick: [u: Upscaler] }>();
const why = (u: Upscaler) => unfit(u, props.job ?? null, props.scale);
const first = computed(() => props.info.upscalers.find((u) => !why(u)));
</script>

<template>
  <button v-for="u in info.upscalers" :key="u.id" :class="['btn', { go: selected === u.id }]" type="button"
    :disabled="!!why(u)" style="justify-content: flex-start; height: auto; padding: 10px 12px" @click="emit('pick', u)">
    <div style="text-align: left">
      <b>{{ u.label + (u === first ? t("（推荐）") : "") }}</b>
      <div class="hint">{{ why(u) || u.text }}</div>
    </div>
  </button>
</template>
