<script setup lang="ts">
// 提升画质: 二采 (re-render the details at a higher resolution) or an upscaler.
import { onMounted, ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import UpscalePanel from "../components/UpscalePanel.vue";
import { api, errText } from "../lib/api";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { Job } from "../lib/types";
import { fmtScale, upscaleInfo, type Upscaler, type UpscaleInfo } from "../lib/upscale";
import { useJobs } from "../stores/jobs";

const props = defineProps<{ job: Job }>();
const emit = defineEmits<{ done: [] }>();
const jobs = useJobs();
const info = ref<UpscaleInfo | null>(null);
const infoFailed = ref(false);
onMounted(() => { upscaleInfo().then((i) => { info.value = i; }).catch(() => { infoFailed.value = true; }); });

const STRENGTHS: [string, string, string][] = [
  ["light", t("轻"), t("只补细节和清晰度，几乎不改画面")],
  ["medium", t("中（推荐）"), t("细节更多，脸和材质会更精致")],
  ["strong", t("重"), t("允许小幅改动，适合原图有瑕疵时")],
];
async function refine(strength: string) {
  emit("done");
  try {
    await api(`api/jobs/${props.job.id}/refine`, { body: { strength } });
    toast(t("已加入队列：二采"));
    jobs.refresh();
  } catch (e) { toast(errText(e), true); }
}
async function upscale(u: Upscaler, scale: number) {
  emit("done");
  try {
    await api(`api/jobs/${props.job.id}/upscale`, { body: { model: u.id, scale } });
    toast(t("已加入队列：{label} 放大 {scale}", { label: u.label, scale: fmtScale(scale) }));
    jobs.refresh();
  } catch (e) { toast(errText(e), true); }
}
</script>

<template>
  <AppDialog :title="t('提升画质')" max-width="460px" @close="emit('done')">
    <template v-if="job.can_refine">
      <p class="hint" style="margin: 0">{{ t("二采：用这次的画面打底，在更高分辨率下重新画一遍细节。构图、动作和声音都保留。") }}</p>
      <button v-for="[k, name, text] in STRENGTHS" :key="k" class="btn" style="justify-content: flex-start; height: auto; padding: 10px 12px"
        @click="refine(k)"><div style="text-align: left"><b>{{ name }}</b><div class="hint">{{ text }}</div></div></button>
    </template>
    <template v-if="job.can_upscale">
      <p class="hint" :style="{ margin: job.can_refine ? '6px 0 0' : 0 }">
        {{ t("不想改画面，只要放大：先选倍数，再点一个放大模型（{w}×{ht} 起）", { w: job.width!, ht: job.height! }) }}</p>
      <div>
        <UpscalePanel v-if="info" :info="info" :job="job" @model="upscale" />
        <p v-else class="hint">{{ infoFailed ? t("读取放大模型失败") : t("读取放大模型…") }}</p>
      </div>
    </template>
  </AppDialog>
</template>
