<script setup lang="ts">
// A file tela rendered carries its settings: show them, and offer to start a new take from them.
import AppDialog from "../components/AppDialog.vue";
import { timecode } from "../lib/format";
import { createPath } from "../lib/createKind";
import { handoff } from "../lib/handoff";
import { t } from "../lib/i18n";
import type { TelaMeta } from "../lib/types";
import { router } from "../router";

const props = defineProps<{ meta: TelaMeta }>();
const emit = defineEmits<{ done: [] }>();
const m = props.meta;
const ok = !!(m.recipe && m.prompt);

const ASPECTS = [[9, 16], [16, 9], [1, 1], [3, 4], [4, 3], [21, 9], [2, 3], [3, 2], [4, 5], [5, 4]];
function nearestAspect(w: number | undefined, h: number | undefined, n: number): string { // video recipes offer only the first six
  if (!w || !h) return "auto";
  const r = Math.log(w / h);
  const [a, b] = ASPECTS.slice(0, n).reduce((best, x) =>
    (Math.abs(Math.log(x[0] / x[1]) - r) < Math.abs(Math.log(best[0] / best[1]) - r) ? x : best));
  return `${a}:${b}`;
}
function use() {
  emit("done");
  handoff.value = { type: "reuse", job: { recipe: m.recipe!, tela_request: { seed: m.seed ?? -1 },
    params: { prompt: m.prompt, negative: m.negative, steps: m.steps ?? "", cfg: m.cfg ?? "",
      seconds: m.seconds || 5, aspect: nearestAspect(m.width, m.height, m.seconds ? 6 : ASPECTS.length) } } };
  router.push(createPath(m.seconds ? "video" : "image"));
}
</script>

<template>
  <AppDialog :title="t('这个文件是 tela 生成的')" @close="emit('done')">
    <template #actions><button class="btn go" :disabled="!ok" @click="use">{{ t("用这组参数") }}</button></template>
    <p class="hint" style="margin-top: 0">{{ ok
      ? t("文件里记着生成它的全部参数。点「用这组参数」会把提示词、种子、步数、时长和画幅填进创作页，可以原样重做或者改着用。")
      : t("文件里记着处理参数，但不是一次生成（比如只做了放大），没有可以重做的提示词。") }}</p>
    <dl class="kv">
      <template v-if="m.version"><dt>{{ t("tela 版本") }}</dt><dd>{{ m.version }}</dd></template>
      <template v-if="m.model"><dt>{{ t("模型") }}</dt><dd style="word-break: break-all">{{ m.model.replace(/\.safetensors$/, "") }}</dd></template>
      <template v-if="m.loras.length"><dt>LoRA</dt><dd style="word-break: break-all"><div v-for="l in m.loras" :key="l">{{ l }}</div></dd></template>
      <template v-if="m.width"><dt>{{ t("尺寸") }}</dt><dd>{{ m.width }}×{{ m.height }}</dd></template>
      <template v-if="m.seconds"><dt>{{ t("时长") }}</dt><dd class="tc">{{ timecode(m.seconds) }}</dd></template>
      <template v-if="m.seed !== null"><dt>{{ t("种子") }}</dt><dd>{{ String(m.seed) }}</dd></template>
      <template v-if="m.steps"><dt>{{ t("步数") }}</dt><dd>{{ String(m.steps) }}</dd></template>
      <template v-if="m.cfg !== null"><dt>CFG</dt><dd>{{ String(m.cfg) }}</dd></template>
      <template v-if="m.options.length"><dt>{{ t("其他参数") }}</dt><dd style="word-break: break-all"><div v-for="o in m.options" :key="o" class="tc">{{ o }}</div></dd></template>
    </dl>
    <p v-if="m.inputs.length" class="warn">{{ t("原来用到的 {n} 个素材在渲染它的那台机器上（{v}），需要在创作页重新放进去。",
      { n: m.inputs.length, v: m.inputs.map((x) => x.split("/").pop()).join(t("、")) }) }}</p>
    <div v-if="m.prompt"><h3>{{ t("提示词") }}</h3><pre>{{ m.prompt }}</pre></div>
  </AppDialog>
</template>
