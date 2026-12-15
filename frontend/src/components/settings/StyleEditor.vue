<script lang="ts">
export interface StyleRow { file: string; strength: number }
</script>

<script setup lang="ts">
// Stacked LoRAs: any number of rows, each with its own strength and a remove button.
import Glyph from "../Glyph.vue";
import { t } from "../../lib/i18n";
import { toast } from "../../lib/toast";

const props = defineProps<{ rows: StyleRow[]; fits: string[]; usedElsewhere: string[]; noteFor: (file: string) => string }>();
const clamp = (v: number) => Math.min(1.5, Math.max(0, v));
const optionsFor = (file: string) => (props.fits.includes(file) ? props.fits : [file, ...props.fits]);
function add() {
  const used = new Set([...props.usedElsewhere, ...props.rows.map((r) => r.file)]);
  const next = props.fits.find((c) => !used.has(c));
  if (!next) { toast(t("模型目录里没有别的能用在这一栏的 LoRA 了"), true); return; }
  props.rows.push({ file: next, strength: 1.0 });
}
</script>

<template>
  <div class="style-list">
    <p v-if="!rows.length" class="hint" style="margin: 0">{{ t("没有叠加。点下面的「+」加风格、角色或动作 LoRA，可以加多个。") }}</p>
    <div v-for="(r, i) in rows" :key="i" class="style-row">
      <div class="style-main">
        <select v-model="r.file"><option v-for="c in optionsFor(r.file)" :key="c" :value="c">{{ c }}</option></select>
        <input type="range" step="0.05" min="0" max="1.5" :value="clamp(r.strength)" @input="(e) => (r.strength = +(e.target as HTMLInputElement).value)" />
        <input v-model.number="r.strength" type="number" step="0.05" min="-2" max="2" :title="t('强度：0 = 不起作用，1 = 训练时的强度')" />
        <button class="btn ghost icon" :title="t('去掉这个 LoRA')" :aria-label="t('去掉这个 LoRA')" @click="rows.splice(i, 1)"><Glyph name="x" /></button>
      </div>
      <span class="hint">{{ noteFor(r.file) }}</span>
    </div>
  </div>
  <div><button class="btn ghost" @click="add">{{ t("+ 叠加 LoRA") }}</button></div>
</template>
