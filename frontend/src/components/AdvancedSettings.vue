<script setup lang="ts">
// 高级设置, on the create pages and in the storyboard's shot drawer. It never writes into `adv`: every change is
// a patch for the owner to apply (a shot keeps nothing until something is set). The slot adds a page's own fields.
import { computed, reactive, ref, watch } from "vue";
import EffortSlider from "./EffortSlider.vue";
import Seg from "./Seg.vue";
import SliderField from "./SliderField.vue";
import { changed, tuningOf, type Adv, type Tuning } from "../lib/advanced";
import { t, tr } from "../lib/i18n";

const props = defineProps<{ adv: Adv; recipe: string; dials?: string[] }>();
const emit = defineEmits<{ patch: [p: Adv] }>();
const set = (p: Adv) => emit("patch", p);

const open = ref(false);
const info = ref<Tuning | null>(null);
watch(() => [props.recipe, open.value] as const, async ([r, on]) => { // asked when it is opened: the settings may have changed
  if (!on) return;
  try { const v = await tuningOf(r); if (r === props.recipe) info.value = v; } catch { /* the fields keep the usual defaults */ }
}, { immediate: true });
const n = computed(() => changed(props.adv));

const SAMPLERS: Record<string, [string, string]> = {
  euler: ["Euler", t("最稳，多数模型的默认")],
  lcm: ["LCM", t("给 Pika 这类蒸馏 LoRA 用，每步重新加噪")],
  res_multistep: ["RES Multistep", t("参考前一步，同样步数细节更多")],
  dpmpp_2m: ["DPM++ 2M", t("参考前一步，收敛快")],
  dpmpp_2m_sde: ["DPM++ 2M SDE", t("带随机噪点，质感更丰富，也更不稳定")],
  er_sde: ["ER-SDE", t("带随机噪点，变化更大")],
  res_2s: ["RES 2S", t("每步算两次，质量高，时间加倍")],
};
const sampler = computed(() => props.adv.sampler || "");
const samplerHint = computed(() => (sampler.value ? SAMPLERS[sampler.value]?.[1]
  : info.value?.sampler ? t("模型推荐：{v}", { v: SAMPLERS[info.value.sampler]?.[0] || info.value.sampler }) : ""));
const onOff = (on: boolean) => [["", t("跟随设置"), on ? t("开") : t("关")], ["on", t("开")], ["off", t("关")]] as [string, string, string?][];
const sparkOn = computed(() => (props.adv.spark ? props.adv.spark === "on" : !!info.value?.speed.spark));

// dials: the strength typed is kept while a dial is off
const strengths = reactive<Record<string, number>>({});
const dialOn = (name: string) => (props.adv.dials || []).find((d) => d.name === name);
function toggleDial(name: string, on: boolean) {
  const rest = (props.adv.dials || []).filter((d) => d.name !== name);
  set({ dials: on ? [...rest, { name, strength: strengths[name] ?? 1 }] : rest });
}
function setDial(name: string, v: number) {
  strengths[name] = v || 0;
  if (dialOn(name)) set({ dials: props.adv.dials!.map((d) => (d.name === name ? { name, strength: v || 0 } : d)) });
}
function reset() {
  set({ seed: "", steps: "", cfg: "", negative: "", guidance: false, slg: false, dials: [], sampler: "", shift: "", spark: "",
    spark_keep: "", ref_cache: "", effort: "" });
}
</script>

<template>
  <details class="adv" :open="open" @toggle="open = ($event.target as HTMLDetailsElement).open">
    <summary>{{ t("高级设置") }}<span v-if="n" class="adv-count">{{ t("改了 {n} 项", { n }) }}</span></summary>
    <div v-if="open" class="adv-body">
      <EffortSlider :model-value="adv.effort" @update:model-value="(v) => set({ effort: v })" />

      <div class="adv-grid">
        <SliderField :label="t('步数')" :model-value="adv.steps" :def="info?.slot_steps || info?.steps || 8" :min="1" :max="60" :step="1"
          :hint="info ? t('现在的模型：{v}', { v: tr(info.label) }) : ''" @update:model-value="(v) => set({ steps: v })" />
        <SliderField v-if="info?.cfg !== false" label="CFG" :model-value="adv.cfg" :def="1" :min="1" :max="15" :step="0.1"
          :hint="t('大于 1 更贴提示词，时间加倍；加速模型保持 1')" @update:model-value="(v) => set({ cfg: v })" />
        <SliderField v-if="info?.tunable" :label="t('时间偏移（shift）')" :model-value="adv.shift" :def="info.shift" :min="1" :max="20" :step="0.5"
          :hint="t('大：多花步数定构图和动作；小：多花步数画细节')" @update:model-value="(v) => set({ shift: v })" />
        <div v-if="info?.tunable" class="field"><label>{{ t("采样器") }}</label>
          <select :value="sampler" :aria-label="t('采样器')" @change="set({ sampler: ($event.target as HTMLSelectElement).value })">
            <option value="">{{ t("默认") }}</option>
            <option v-for="s in info.samplers" :key="s" :value="s">{{ SAMPLERS[s]?.[0] || s }}</option>
          </select>
          <span v-if="samplerHint" class="hint">{{ samplerHint }}</span></div>
        <div class="field"><label>{{ t("种子") }}</label>
          <input type="number" min="0" :value="adv.seed ?? ''" :placeholder="t('留空 = 随机')" :aria-label="t('种子')" @input="set({ seed: ($event.target as HTMLInputElement).value === '' ? '' : Math.max(0, Math.floor(+($event.target as HTMLInputElement).value)) })" />
          <span class="hint">{{ t("固定种子再改别的参数，才好比较") }}</span></div>
        <slot />
      </div>

      <div v-if="info?.spark || info?.ref_cache" class="adv-grid">
        <div v-if="info.spark" class="field"><label>{{ t("稀疏注意力（Spark）") }}</label>
          <span v-if="info.spark_always" class="hint">{{ t("这个功能总是开着") }}</span>
          <template v-else>
            <Seg :model-value="adv.spark || ''" :label="t('稀疏注意力（Spark）')" :options="onOff(info.speed.spark)" @update:model-value="(v) => set({ spark: v })" />
            <span class="hint">{{ t("跳过不重要的注意力计算，视频越长、尺寸越大越省时间；画面会和不开时不同") }}</span></template></div>
        <SliderField v-if="info.spark && (sparkOn || info.spark_always)" :label="t('Spark 保留比例')" :model-value="adv.spark_keep" :def="0.2" :min="0.05" :max="0.8" :step="0.05"
          :hint="t('越小越快，太小会丢细节')" @update:model-value="(v) => set({ spark_keep: v })" />
        <div v-if="info.ref_cache" class="field"><label>{{ t("参考图缓存") }}</label>
          <Seg :model-value="adv.ref_cache || ''" :label="t('参考图缓存')" :options="onOff(info.speed.ref_cache)" @update:model-value="(v) => set({ ref_cache: v })" />
          <span class="hint">{{ t("参考图只在第一步算一次，后面重复用；参考图多时更快") }}</span></div>
      </div>

      <p v-if="info?.cfg === false" class="hint" style="margin: 0">{{ t("Ideogram 4.6 不用 CFG，也没有负面提示词：在提示词里只写想要的内容。") }}</p>
      <div v-else class="field"><label>{{ t("不想要的内容（负面提示词，可选）") }}</label>
        <input :value="adv.negative || ''" :aria-label="t('不想要的内容（负面提示词，可选）')" maxlength="2000" @input="set({ negative: ($event.target as HTMLInputElement).value })" />
        <span class="hint">{{ t("只在 CFG 大于 1 时生效") }}</span></div>
      <div v-if="info?.guidance" class="field">
        <label>{{ t("引导增强（只在 CFG 大于 1 时生效，适合不带加速 LoRA 的原生模型）") }}</label>
        <div class="checks">
          <label class="check" :title="t('减少 CFG 调高后的过饱和、发灰和崩坏（zero-star + tcfg）')"><input type="checkbox" :checked="!!adv.guidance" @change="set({ guidance: ($event.target as HTMLInputElement).checked })" />{{ t("稳住画面") }}</label>
          <label v-if="info.slg" class="check" :title="t('跳过几层再对比一次，人体和物体结构更稳（SLG）')"><input type="checkbox" :checked="!!adv.slg" @change="set({ slg: ($event.target as HTMLInputElement).checked })" />{{ t("结构更稳") }}</label>
        </div>
      </div>
      <div v-if="dials?.length" class="field">
        <label>{{ t("旋钮（dials/ 里的方向向量，勾上就用，数字是力度）") }}</label>
        <div class="checks">
          <label v-for="name in dials" :key="name" class="check">
            <input type="checkbox" :checked="!!dialOn(name)" @change="(e) => toggleDial(name, (e.target as HTMLInputElement).checked)" />{{ name }}
            <input class="dial-strength" type="number" step="0.1" min="-3" max="3" :value="dialOn(name)?.strength ?? strengths[name] ?? 1"
              :aria-label="t('{name} 的力度', { name })" @input="(e) => setDial(name, +(e.target as HTMLInputElement).value)" />
          </label>
        </div>
      </div>
      <div class="btn-row"><button v-if="n" class="btn small" type="button" @click="reset">{{ t("全部恢复默认") }}</button><slot name="actions" /></div>
    </div>
  </details>
</template>
