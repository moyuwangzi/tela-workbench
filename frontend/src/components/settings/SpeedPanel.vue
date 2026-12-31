<script setup lang="ts">
// 加速: tela's newer speed-ups. Each is used only when the tela here has it and the job can take it.
import { ref } from "vue";
import Seg from "../Seg.vue";
import { api, errText } from "../../lib/api";
import { t } from "../../lib/i18n";
import { toast } from "../../lib/toast";

type Feature = "liteca" | "spectral" | "speed" | "loras" | "ref_cache";
interface Speed {
  settings: { liteca: boolean; spectral: "off" | "on" | "speed"; spark: boolean; ref_cache: boolean };
  tela: string;
  needs: Record<Feature, string>;
  has: Record<Feature, boolean>;
}
const s = ref<Speed | null>(null);

async function load() {
  try { s.value = await api<Speed>("api/settings/speed"); } catch { /* the panel stays hidden */ }
}
async function save(patch: Partial<Speed["settings"]>) {
  if (!s.value) return;
  try {
    s.value = await api<Speed>("api/settings/speed", { body: { ...s.value.settings, ...patch } });
    toast(t("已保存，下一个任务起生效"));
  } catch (e) { toast(errText(e), true); }
}
// "needs tela 0.5.24 (this one is 0.5.22)" for what the tela here does not have yet
const needs = (f: Feature) => s.value && !s.value.has[f]
  ? (s.value.tela ? t("要 tela {v}（这里是 {v2}）", { v: s.value.needs[f], v2: s.value.tela }) : t("要 tela {v}", { v: s.value.needs[f] }))
  : "";
load();
</script>

<template>
  <section v-if="s" class="panel">
    <h2>{{ t("加速") }}</h2>
    <label class="switch"><input :checked="s.settings.liteca" type="checkbox" role="switch" @change="save({ liteca: ($event.target as HTMLInputElement).checked })" /><span class="switch-track" aria-hidden="true"></span><span>{{ t("步数缓存（LiteCa）") }}</span></label>
    <p class="hint" style="margin: 0">{{ t("默认打开。10 步以上、确定性采样（原生 25 步）的视频快约 1.7 倍，画面和不开时略有不同；8 步、6 步的加速模型和结构控制用不上，会自动跳过。") }}
      <span v-if="needs('liteca')" class="warn">{{ needs("liteca") }}</span></p>
    <div style="margin-top: 12px"><b>{{ t("由粗到细采样（Spectral）") }}</b></div>
    <Seg :model-value="s.settings.spectral" :label="t('由粗到细采样（Spectral）')" :disabled-for="(v) => v !== 'off' && !s!.has[v === 'on' ? 'spectral' : 'speed']"
      :options="[['off', t('关')], ['on', t('开'), t('画质优先')], ['speed', t('更快'), t('速度优先')]]" @update:model-value="(v) => save({ spectral: v })" />
    <p class="hint" style="margin: 0">{{ t("默认关闭。前几步先在低分辨率上算，再逐步回到全分辨率，能再快一些，细节可能稍软。只用在普通生成上：视频换人、视频编辑、续拍、配音、精修、超清、结构控制不用。和步数缓存不能叠加：开了它，步数缓存会自动停用。") }}
      <span v-if="needs('spectral')" class="warn">{{ needs("spectral") }}</span><span v-else-if="needs('speed')" class="warn">{{ t("「更快」要 tela {v}", { v: s.needs.speed }) }}</span></p>
    <label class="switch" style="margin-top: 12px"><input :checked="s.settings.spark" type="checkbox" role="switch" @change="save({ spark: ($event.target as HTMLInputElement).checked })" /><span class="switch-track" aria-hidden="true"></span><span>{{ t("稀疏注意力（Spark）") }}</span></label>
    <p class="hint" style="margin: 0">{{ t("默认打开。跳过不重要的注意力计算，视频越长越省时间：1344×768 实测，3 秒的快约 1.15 倍，8 秒以上的快约 1.4 倍，构图、动作和人物与不开时基本一样，细节略有不同。单个任务可以在「高级设置」里开关、调保留比例。") }}</p>
    <label class="switch" style="margin-top: 12px"><input :checked="s.settings.ref_cache" type="checkbox" role="switch" :disabled="!!needs('ref_cache')" @change="save({ ref_cache: ($event.target as HTMLInputElement).checked })" /><span class="switch-track" aria-hidden="true"></span><span>{{ t("参考图缓存") }}</span></label>
    <p class="hint" style="margin: 0">{{ t("默认关闭。参考图只在第一步算一次，后面重复用，画面几乎不变：4.5 秒、3 张参考图的镜头实测再快约 8%，视频越短、参考图越多越明显。只用在带参考图的视频上，结构控制不用。") }}
      <span v-if="needs('ref_cache')" class="warn">{{ needs("ref_cache") }}</span></p>
    <p class="hint" style="margin: 12px 0 0">
      <template v-if="!needs('loras')">{{ t("两个视频模型用不同的 LoRA 时，tela 会按每个任务换上对应的 LoRA，不用重启引擎（LoRA 放在 loras 文件夹最上层才行，放在子文件夹里的还是要重启）。") }}</template>
      <template v-else>{{ t("两个视频模型用不同的 LoRA 时，每次切换都要重启引擎；tela {v} 起可以按任务换 LoRA，不用重启。", { v: s.needs.loras }) }}</template>
    </p>
  </section>
</template>
