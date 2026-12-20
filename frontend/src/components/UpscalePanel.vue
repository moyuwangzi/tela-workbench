<script setup lang="ts">
// Factor row + the upscalers that can do it, for one take.
import { ref } from "vue";
import ModelList from "./ModelList.vue";
import ScaleRow from "./ScaleRow.vue";
import { t } from "../lib/i18n";
import { pickScale, type Upscaler, type UpscaleInfo } from "../lib/upscale";

const props = defineProps<{ info: UpscaleInfo; job: { width?: number; height?: number; kind?: string } | null; selected?: string | null }>();
const emit = defineEmits<{ model: [u: Upscaler, scale: number] }>();
const scale = ref(pickScale(props.info, props.job));
</script>

<template>
  <div class="upscale-panel">
    <p v-if="scale == null" class="hint">{{ t("已经够大了，不需要再放大") }}</p>
    <template v-else>
      <ScaleRow v-model="scale" :info="info" :job="job" />
      <div v-if="info.upscalers.length" class="upscale-models">
        <ModelList :info="info" :scale="scale" :selected="selected" :job="job" @pick="(u) => emit('model', u, scale!)" />
      </div>
      <p v-else class="hint">{{ t("没有放大模型") }}</p>
    </template>
  </div>
</template>
