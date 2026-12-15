<script setup lang="ts">
// The upscalers for one factor: the first that can do it is the recommended one.
import { computed } from "vue";
import { t } from "../lib/i18n";
import { fmtScale, type Upscaler, type UpscaleInfo } from "../lib/upscale";

const props = defineProps<{ info: UpscaleInfo; scale: number; selected?: string | null }>();
const emit = defineEmits<{ pick: [u: Upscaler] }>();
const first = computed(() => props.info.upscalers.find((u) => u.scales.includes(props.scale)));
</script>

<template>
  <button v-for="u in info.upscalers" :key="u.id" :class="['btn', { go: selected === u.id }]" type="button"
    :disabled="!u.scales.includes(scale)" style="justify-content: flex-start; height: auto; padding: 10px 12px" @click="emit('pick', u)">
    <div style="text-align: left">
      <b>{{ u.label + (u === first ? t("（推荐）") : "") }}</b>
      <div class="hint">{{ u.scales.includes(scale) ? u.text : t("只能放大 {list}", { list: u.scales.map(fmtScale).join(" / ") }) }}</div>
    </div>
  </button>
</template>
