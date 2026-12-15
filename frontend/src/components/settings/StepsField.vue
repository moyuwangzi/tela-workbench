<script lang="ts">
/** steps typed in: null = automatic, NaN = not a valid number */
export function readSteps(v: string | number): number | null {
  if (v === "" || v === null || v === undefined) return null;
  const n = Math.round(+v);
  return n >= 1 && n <= 100 ? n : NaN;
}
</script>

<script setup lang="ts">
// 采样步数: empty = what the model calls for. Not everyone runs the same checkpoints and LoRAs.
import { computed } from "vue";
import { t } from "../../lib/i18n";

const props = defineProps<{ cur: { default_steps?: number; default_sampling?: string; curve?: boolean }; same: boolean }>();
const model = defineModel<string | number>({ required: true });
const rec = computed(() => (props.same ? props.cur.default_steps : null));
const n = computed(() => readSteps(model.value));
const bad = computed(() => Number.isNaN(n.value));
const note = computed(() => {
  const tail = t(" 改步数不用重启引擎，下一条任务就生效。");
  const r = rec.value, v = n.value;
  if (bad.value) return t("填 1 到 100 之间的整数，留空 = 自动");
  if (v === null) return (r ? t("留空 = 按模型推荐：{default_sampling}。", { default_sampling: props.cur.default_sampling || "" }) : t("留空 = 保存后按模型和 LoRA 自动配好。"))
    + t("加速过的模型或 LoRA 一般 4–8 步，没加速的原生模型一般 20–30 步。");
  if (!r) return t("保存后这一栏固定用 {n} 步。", { n: v }) + tail;
  if (v === r) return t("和推荐的一样。") + tail;
  if (props.cur.curve) return t("推荐的是带专用曲线的 {rec} 步，改成 {n} 步后不再用那条曲线，画面可能变糊或变慢，先用草稿试。", { rec: r, n: v }) + tail;
  if (v < r) return t("比推荐的 {rec} 步少：更快，但细节可能变少、画面发糊。", { rec: r }) + tail;
  return t("比推荐的 {rec} 步多：更慢，加速模型多给步数不一定更好。", { rec: r }) + tail;
});
</script>

<template>
  <div class="field">
    <label>{{ t("采样步数") }}</label>
    <input v-model="model" class="steps-input" type="number" min="1" max="100" step="1" inputmode="numeric" :aria-label="t('采样步数')"
      style="width: 170px" :placeholder="rec ? t('自动（{rec} 步）', { rec }) : t('自动')" :aria-invalid="bad ? 'true' : 'false'" />
    <p :class="['hint', { warn: bad }]" style="margin: 0">{{ note }}</p>
  </div>
</template>
