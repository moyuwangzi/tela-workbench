<script setup lang="ts">
// AI 思考强度: the stops are the levels of the AI in use (asked from the server), with its own default first.
import { computed, ref, useId } from "vue";
import { effortInfo, effortName, nearest, type EffortInfo } from "../lib/advanced";
import { errText } from "../lib/api";
import { t, tr } from "../lib/i18n";

const props = defineProps<{ modelValue: string | undefined }>();
const emit = defineEmits<{ "update:modelValue": [v: string] }>();
const id = useId();
const info = ref<EffortInfo | null>(null);
const failed = ref("");
effortInfo().then((i) => { info.value = i; }, (e) => { failed.value = errText(e); });

const e = computed(() => info.value?.effort);
const stops = computed(() => ["", ...(e.value?.levels || [])]);
const level = computed(() => (props.modelValue ? nearest(e.value?.levels || [], props.modelValue) : ""));
const at = computed(() => Math.max(0, stops.value.indexOf(level.value)));
const nameOf = (l: string) => (l ? effortName(l, e.value?.switch) : t("默认"));
const now = computed(() => (level.value ? nameOf(level.value)
  : e.value?.default ? t("默认（{v}）", { v: effortName(e.value.default, e.value.switch) }) : t("默认")));
const ai = computed(() => [info.value?.name, info.value?.model.split("/").pop()].filter(Boolean).join(" · "));
</script>

<template>
  <div class="field effort">
    <div class="slider-head"><label :for="id">{{ t("AI 思考强度（写提示词时）") }}</label><b v-if="e?.levels.length">{{ now }}</b></div>
    <span v-if="failed" class="hint">{{ failed }}</span>
    <span v-else-if="!e" class="hint">{{ t("正在查询这个 AI 支持的档位…") }}</span>
    <span v-else-if="!e.levels.length" class="hint">{{ ai }}{{ t("：") }}{{ tr(e.why) }}</span>
    <template v-else>
      <input :id="id" type="range" min="0" :max="stops.length - 1" step="1" :value="at" :aria-valuetext="now"
        @input="emit('update:modelValue', stops[Number(($event.target as HTMLInputElement).value)])" />
      <div class="stops"><button v-for="(l, i) in stops" :key="l" type="button" :class="{ on: i === at }" @click="emit('update:modelValue', l)">{{ nameOf(l) }}</button></div>
      <span class="hint">{{ ai }}{{ t("：") }}{{ e.asked ? t("档位由接口返回。") : t("接口没说支持哪些档位，这是通用的几档，不一定都起作用。") }}{{ t("越高写得越慢、用的 token 越多。") }}</span>
    </template>
  </div>
</template>
