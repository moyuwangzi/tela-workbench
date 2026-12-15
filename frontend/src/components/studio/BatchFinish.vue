<script setup lang="ts">
// The options of a batch: how strong the 二采, which factor and upscaler. Done with them, or nothing.
import { onMounted, ref } from "vue";
import AppDialog from "../AppDialog.vue";
import ModelList from "../ModelList.vue";
import ScaleRow from "../ScaleRow.vue";
import { t } from "../../lib/i18n";
import { savedScale, upscaleInfo, type UpscaleInfo } from "../../lib/upscale";

const props = defineProps<{ op: "refine" | "upscale" | "both"; n: number }>();
const emit = defineEmits<{ done: [opts?: { strength: string; model: string | null; scale: number }] }>();
const TITLE = { refine: t("批量二采"), upscale: t("批量放大"), both: t("批量二采 + 放大") };
const STRENGTHS: [string, string, string][] = [
  ["light", t("轻"), t("只补细节和清晰度，几乎不改画面")],
  ["medium", t("中（推荐）"), t("细节更多，脸和材质会更精致")],
  ["strong", t("重"), t("允许小幅改动，适合原片有瑕疵时")],
];
const strength = ref("medium");
const model = ref<string | null>(null);
const scale = ref(savedScale());
const info = ref<UpscaleInfo | null>(null);
// shots differ in size: the factor row shows no sizes; one that would pass 4K is lowered for that shot
function pickModel() {
  if (!info.value) return;
  const cur = info.value.upscalers.find((u) => u.id === model.value);
  if (!cur || !cur.scales.includes(scale.value)) model.value = (info.value.upscalers.find((u) => u.scales.includes(scale.value)) || { id: null }).id;
}
onMounted(async () => {
  if (props.op === "refine") return;
  try {
    info.value = await upscaleInfo();
    if (!info.value.scales.includes(scale.value)) scale.value = 2;
    pickModel();
  } catch { /* keep the default */ }
});
const setScale = (v: number) => { scale.value = v; pickModel(); };
</script>

<template>
  <AppDialog :title="TITLE[op]" max-width="460px" @close="emit('done')">
    <template #actions>
      <button class="btn go" type="button" @click="emit('done', { strength, model, scale })">{{ t("开始（{n} 个）", { n }) }}</button>
    </template>
    <div style="display: flex; flex-direction: column; gap: 8px">
      <p class="hint" style="margin: 0">{{ t("对 {n} 个镜头各自选用的那条做处理。任务排进队列，显卡一次只做一个；", { n })
        + t("做好后自动换成新的那条（不满意可以在候选里选回原来的）。") }}</p>
      <template v-if="op !== 'upscale'">
        <b>{{ t("二采力度") }}</b>
        <button v-for="[k, name, text] in STRENGTHS" :key="k" :class="['btn', { go: strength === k }]" type="button"
          style="justify-content: flex-start; height: auto; padding: 10px 12px" @click="strength = k">
          <div style="text-align: left"><b>{{ name }}</b><div class="hint">{{ text }}</div></div></button>
      </template>
      <template v-if="op !== 'refine'">
        <b>{{ t("放大倍数") }}</b>
        <ScaleRow v-if="info" :info="info" :job="null" :model-value="scale" @update:model-value="setScale" />
        <p class="hint" style="margin: 0">{{ t("哪个镜头放大后会超过 4K，就自动改成不超过 4K 的最大倍数。") }}</p>
        <b>{{ t("放大模型") }}</b>
        <ModelList v-if="info" :info="info" :scale="scale" :selected="model" @pick="(u) => (model = u.id)" />
        <p v-else class="hint">{{ t("读取放大模型…") }}</p>
      </template>
    </div>
  </AppDialog>
</template>
