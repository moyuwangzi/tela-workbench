<script lang="ts">
export interface TakeCtx {
  onReuse?: (job: Job) => void;
  onChoose?: (job: Job) => void;
  onExtend?: (job: Job) => void; // 续拍 stays where the take is (导演台: a new shot after it)
  onDub?: (job: Job) => void; // 重新配音 likewise (导演台: another take of the shot)
  chosenId?: string | null;
  compact?: boolean; // no 删除 (the viewer)
  inViewer?: boolean; // the media plays in place instead of opening the viewer
}
</script>

<script setup lang="ts">
// A "take": one render in any state, with what can be done with it.
import { ask } from "../dialogs/confirm";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import Glyph from "./Glyph.vue";
import { api, errText } from "../lib/api";
import { closeAllDialogs } from "../lib/dialogs";
import { clock, timecode } from "../lib/format";
import { createPath, kindOf } from "../lib/createKind";
import { handoff } from "../lib/handoff";
import { t } from "../lib/i18n";
import { RECIPE_NAME, STATUS_TEXT } from "../lib/labels";
import { popMenu } from "../lib/popmenu";
import { toast } from "../lib/toast";
import type { Job } from "../lib/types";
import { compare, exportFrames, openViewer, refineDialog } from "../dialogs/open";
import { useJobs } from "../stores/jobs";
import { router } from "../router";

const props = defineProps<{ job: Job; ctx: TakeCtx }>();
// tela's live preview of a running render: a video's every few seconds (tela 0.5.26), a still's after each
// step (0.6.3)
const liveFailed = ref(0);
const liveUrl = computed(() => props.job.live && props.job.status === "running" && liveFailed.value !== props.job.live
  ? `api/jobs/${encodeURIComponent(props.job.id)}/preview?t=${props.job.live}` : "");
const jobs = useJobs();
const video = ref<HTMLVideoElement>();

const aspect = computed(() => {
  const j = props.job;
  const size = j.tela_request && j.tela_request.size;
  if (j.width && j.height) return `${j.width}/${j.height}`;
  if (size && /^\d+x\d+$/.test(size)) return size.replace("x", "/");
  return "9/16";
});
const active = computed(() => props.job.status === "queued" || props.job.status === "running");

// the clock of a running take ticks on its own (the record only changes when the stage does)
const now = ref(Date.now() / 1000);
let tick: ReturnType<typeof setInterval> | undefined;
watch(active, (on) => {
  clearInterval(tick);
  if (on) tick = setInterval(() => { now.value = Date.now() / 1000; }, 1000);
}, { immediate: true });
onBeforeUnmount(() => clearInterval(tick));
const elapsed = computed(() => (props.job.started ? (props.job.finished || now.value) - props.job.started : 0));

const meta = computed(() => {
  const j = props.job;
  const m = [RECIPE_NAME[j.recipe] || j.recipe];
  if (j.width) m.push(`${j.width}×${j.height}`);
  if (j.kind !== "image" && j.duration) m.push(timecode(j.duration));
  return m.join("  ");
});

// a click anywhere on a finished card opens the viewer; a video only previews (silent) under the pointer
function zoom() {
  if (video.value) { video.value.pause(); video.value.currentTime = 0; }
  openViewer(props.job, props.ctx);
}
function hover(on: boolean) {
  const v = video.value;
  if (!v) return;
  if (on) { v.muted = true; v.play().catch(() => {}); } else { v.pause(); v.currentTime = 0; }
}

async function act(fn: () => Promise<unknown>, okMsg?: string) {
  try { await fn(); if (okMsg) toast(okMsg); jobs.refresh(); } catch (e) { toast(errText(e), true); }
}
const cancel = () => act(() => api(`api/jobs/${props.job.id}/cancel`, { body: {} }), t("已取消"));

// the star repaints from the server's answer: in the viewer nothing else would redraw it
const starred = ref(!!props.job.starred);
watch(() => props.job.starred, (v) => { starred.value = !!v; });
const star = () => act(async () => {
  const res = await api<{ starred: boolean }>(`api/jobs/${props.job.id}/star`, { body: {} });
  starred.value = !!res.starred;
  jobs.patch(props.job.id, { starred: starred.value });
});

const parent = computed(() => (props.job.parent ? jobs.byId.get(props.job.parent) : undefined));

// 续拍 / 重新配音: open the create page on that recipe with this take already in its video slot
function useIn(recipe: string) {
  closeAllDialogs();
  handoff.value = { type: "use", recipe, ref: props.job.ref! };
  const to = createPath(kindOf(recipe));
  if (router.currentRoute.value.path !== to) router.push(to);
}

// the rest sit behind ⋯ so a card shows one or two clear actions, not a row of small words
const more = computed(() => {
  const j = props.job, out: [string, () => void][] = [];
  if (props.ctx.onReuse && j.kind !== "film" && j.recipe !== "import") out.push([t("复用参数"), () => props.ctx.onReuse!(j)]);
  if (j.status === "done" && j.kind !== "image") {
    out.push([t("导出首帧 / 尾帧"), () => exportFrames(j)]);
    const ctx = props.ctx;
    out.push([t("续拍：接着往下拍"), () => (ctx.onExtend ? (closeAllDialogs(), ctx.onExtend(j)) : useIn("extend"))]);
    out.push([t("重新配音"), () => (ctx.onDub ? (closeAllDialogs(), ctx.onDub(j)) : useIn("dub"))]);
  }
  if (!props.ctx.compact) {
    out.push([t("删除"), async () => {
      if (await ask(t("删除这个结果？文件会一起删掉。"), t("删除"))) act(() => api(`api/jobs/${j.id}`, { method: "DELETE" }), t("已删除"));
    }]);
  }
  return out;
});
const moreMenu = (e: MouseEvent) => popMenu(e.currentTarget as HTMLElement, more.value.map(([label, run]) => ({ label, run })));
</script>

<template>
  <article :class="['take', { chosen: ctx.chosenId === job.id }]" :style="{ '--ar': aspect }">
    <template v-if="job.status === 'done'">
      <div v-if="ctx.inViewer" class="frame">
        <img v-if="job.kind === 'image'" :src="job.url" :alt="job.title || t('图片')" loading="lazy" />
        <video v-else :src="job.url" :poster="job.poster_url || ''" controls preload="metadata" playsinline></video>
      </div>
      <div v-else class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看{v}', { v: job.title ? t('：') + job.title : '' })"
        @click="zoom" @keydown.enter.space.prevent="zoom" @mouseenter="hover(true)" @mouseleave="hover(false)">
        <img v-if="job.kind === 'image'" :src="job.url" :alt="job.title || t('图片')" loading="lazy" />
        <template v-else>
          <video ref="video" :src="job.url" :poster="job.poster_url || ''" muted loop preload="none" playsinline disablepictureinpicture></video>
          <span class="play"><Glyph name="play" /></span>
        </template>
        <button class="zoom" :title="t('放大查看')" :aria-label="t('放大查看')" tabindex="-1" @click.stop="zoom"><Glyph name="expand" /></button>
      </div>
    </template>
    <div v-else-if="active" :class="['frame', 'empty', { live: liveUrl }]">
      <img v-if="liveUrl" class="live-img" :src="liveUrl" :alt="t('实时预览')" @error="liveFailed = job.live || 0" />
      <div class="pending"><div class="tc">{{ clock(elapsed) }}</div><div>{{ job.stage || STATUS_TEXT[job.status] }}</div></div>
    </div>
    <div v-else class="frame empty">
      <div class="pending">
        <div>{{ job.status === "failed" ? t("没有生成出来") : t("已取消") }}</div>
        <div v-if="job.error" class="error">{{ job.error }}</div>
      </div>
    </div>
    <div v-if="active" class="progress"><i :style="{ width: `${job.progress || 0}%` }"></i></div>
    <div class="body">
      <div class="line1">
        <i :class="['status-dot', job.status]" :title="STATUS_TEXT[job.status]"></i>
        <span class="grow">{{ meta }}</span>
        <span v-if="job.status === 'done' && job.started">{{ t("{v} 秒", { v: Math.round((job.finished || 0) - job.started) }) }}</span>
      </div>
      <div v-if="job.title" class="title" :title="job.title">{{ job.title }}</div>
      <div class="acts">
        <button v-if="active" class="btn small" @click="cancel">{{ t("取消") }}</button>
        <template v-else>
          <button v-if="ctx.onChoose && job.status === 'done'" :class="['btn', 'small', { go: ctx.chosenId === job.id }]"
            @click="ctx.onChoose(job)">{{ ctx.chosenId === job.id ? t("已选用") : t("选这条") }}</button>
          <button v-if="job.status === 'done' && job.kind !== 'film' && (job.can_refine || job.can_upscale)" class="btn small"
            :title="t('二采重绘细节，或用放大模型放大')" @click="refineDialog(job)">{{ t("提升画质") }}</button>
          <button v-if="job.status === 'done' && parent && parent.status === 'done' && job.recipe !== 'dub'" class="btn small"
            :title="t('拖动分割线对比前后')" @click="compare(parent, job)">{{ t("对比原版") }}</button>
          <button v-else-if="job.status === 'done' && job.edit_source" class="btn small"
            :title="t('拖动分割线对比改图前后')" @click="compare(job.edit_source, job, 'edit')">{{ t("对比原图") }}</button>
          <span v-if="job.status === 'done' || more.length" class="acts-tail">
            <template v-if="job.status === 'done'">
              <button :class="['btn', 'small', 'ghost', 'icon-btn', { starred }]" type="button" :title="starred ? t('取消收藏') : t('收藏')"
                :aria-label="starred ? t('取消收藏') : t('收藏')" :aria-pressed="starred ? 'true' : 'false'" @click="star">
                <Glyph :name="starred ? 'starred' : 'star'" /></button>
              <a class="btn small ghost icon-btn" :href="job.url" :download="`${job.id}.${job.kind === 'image' ? 'png' : 'mp4'}`"
                :title="t('下载')" :aria-label="t('下载')"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v11m-5-5 5 5 5-5M5 20h14"/></svg></a>
            </template>
            <button v-if="more.length" class="btn small ghost icon-btn" type="button" :title="t('更多')" :aria-label="t('更多')"
              aria-haspopup="menu" aria-expanded="false" @click="moreMenu"><Glyph name="more" /></button>
          </span>
        </template>
      </div>
    </div>
  </article>
</template>
