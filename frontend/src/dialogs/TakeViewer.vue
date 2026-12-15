<script setup lang="ts">
// The enlarged view of one take and how it was made (opened from any take card or 作品).
import { computed } from "vue";
import AppDialog from "../components/AppDialog.vue";
import TakeCard, { type TakeCtx } from "../components/TakeCard.vue";
import { timecode } from "../lib/format";
import { LOCALE, t } from "../lib/i18n";
import { RECIPE_NAME, STATUS_TEXT } from "../lib/labels";
import type { Job } from "../lib/types";
import { fmtScale } from "../lib/upscale";
import { useJobs } from "../stores/jobs";

const props = defineProps<{ job: Job; ctx: TakeCtx }>();
const emit = defineEmits<{ done: [] }>();
const jobs = useJobs();
// the live record (a star toggled here, a stage changing) when the job is still in the list
const j = computed(() => jobs.byId.get(props.job.id) || props.job);
const p = computed(() => j.value.params || {});
const req = computed(() => j.value.tela_request || {});
const inputs = computed(() => Object.values(j.value.inputs_url || {}).flat());
const cardCtx = computed<TakeCtx>(() => ({ ...props.ctx, compact: true, inViewer: true,
  onReuse: props.ctx.onReuse && ((x: Job) => { emit("done"); props.ctx.onReuse!(x); }),
  onChoose: props.ctx.onChoose && ((x: Job) => { emit("done"); props.ctx.onChoose!(x); }) }));
const isPic = (u: string) => /\.(png|jpe?g|webp)$/i.test(u);
const plain = (f: string) => f.replace(/\.safetensors$/, "");
</script>

<template>
  <AppDialog :title="j.title || j.id" max-width="1100px" @close="emit('done')">
    <div class="viewer">
      <TakeCard :job="j" :ctx="cardCtx" />
      <div style="display: flex; flex-direction: column; gap: 12px">
        <dl class="kv">
          <dt>{{ t("类型") }}</dt><dd>{{ RECIPE_NAME[j.recipe] || j.recipe }}</dd>
          <dt>{{ t("状态") }}</dt><dd>{{ STATUS_TEXT[j.status] + (j.error ? t("：{error}", { error: j.error }) : "") }}</dd>
          <template v-if="j.width"><dt>{{ t("尺寸") }}</dt><dd>{{ j.width }}×{{ j.height }}</dd></template>
          <template v-if="j.duration && j.kind !== 'image'"><dt>{{ t("时长") }}</dt><dd class="tc">{{ timecode(j.duration) }}</dd></template>
          <template v-if="req.model"><dt>{{ t("模型") }}</dt><dd style="word-break: break-all">{{ plain(req.model) }}</dd></template>
          <template v-if="(j.loras || []).length"><dt>LoRA</dt><dd style="word-break: break-all">
            <div v-for="(l, i) in j.loras" :key="i">{{ plain(l.file.split("/").pop()!) }} × {{ l.strength }}</div></dd></template>
          <template v-if="req.upscaler || req.upscale_model"><dt>{{ t("放大") }}</dt>
            <dd>{{ (req.upscaler || req.upscale_model) + (req.scale ? ` · ${fmtScale(req.scale)}` : "") }}</dd></template>
          <template v-if="req.seed !== undefined"><dt>{{ t("种子") }}</dt><dd>{{ String(req.seed) }}</dd></template>
          <template v-if="req.steps"><dt>{{ t("步数") }}</dt><dd>{{ String(req.steps) }}</dd></template>
          <template v-if="j.started && j.finished"><dt>{{ t("用时") }}</dt><dd>{{ t("{v} 秒", { v: Math.round(j.finished - j.started) }) }}</dd></template>
          <dt>{{ t("创建") }}</dt><dd>{{ new Date(j.created * 1000).toLocaleString(LOCALE) }}</dd>
        </dl>
        <div v-if="inputs.length">
          <h3>{{ t("用到的素材") }}</h3>
          <div class="chips">
            <template v-for="u in inputs" :key="u">
              <a v-if="isPic(u)" :href="u" target="_blank"><img :src="u" style="width: 56px; height: 72px; object-fit: cover; border-radius: 4px" /></a>
              <a v-else class="chip" :href="u" target="_blank">{{ u.split(".").pop()!.toUpperCase() }}</a>
            </template>
          </div>
        </div>
        <div v-if="p.idea"><h3>{{ t("想法") }}</h3><p style="margin: 4px 0 0">{{ p.idea }}</p></div>
        <div v-if="p.prompt"><h3>{{ t("提示词") }}</h3><pre>{{ p.prompt }}</pre></div>
      </div>
    </div>
  </AppDialog>
</template>
