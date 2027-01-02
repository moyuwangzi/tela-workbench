<script setup lang="ts">
// 关键帧: pictures the shot must pass through — its first frame, its last frame, frames in between at a set
// second. Each comes from an upload, 作品 / 素材, a cast card's picture, or is drawn by the 出图 model (those
// drafts wait below until one is put to use). 接上一镜 takes its first frame from the shot before; 无缝续拍
// locks the start, so it takes no keyframes.
import { computed, ref, watch } from "vue";
import Glyph from "../Glyph.vue";
import RemoveButton from "../RemoveButton.vue";
import { MAX_PICS, useStudio } from "../../composables/studio";
import { ask } from "../../dialogs/confirm";
import { pickExisting, viewGallery } from "../../dialogs/open";
import { api, errText, upload } from "../../lib/api";
import { openDialog } from "../../lib/dialogs";
import { framesFor, srcUrl } from "../../lib/format";
import { t } from "../../lib/i18n";
import { LIB_KINDS, KIND } from "../../lib/kinds";
import { items, popMenu } from "../../lib/popmenu";
import { toast } from "../../lib/toast";
import type { Job, Media, Shot, ShotKey } from "../../lib/types";
import DrawKeyframe from "../../dialogs/DrawKeyframe.vue";
import PickCastImage, { type CastGroup } from "../../dialogs/PickCastImage.vue";

const props = defineProps<{ pics: number; sketch: number }>(); // pictures the shot already sends: the cast's, its 分镜草稿
const s = useStudio();
const MAX_MID = 3;
const shot = computed(() => s.shot.value!);
const i = computed(() => s.shotIndex(shot.value.id));
const chained = computed(() => i.value > 0 && shot.value.link === "chain");
const extend = computed(() => i.value > 0 && shot.value.link === "extend");
const keys = computed(() => shot.value.keys || []);
const first = computed(() => keys.value.find((k) => k.pos === "first"));
const last = computed(() => keys.value.find((k) => k.pos === "last"));
const mids = computed(() => keys.value.filter((k) => k.pos === "mid").sort((a, b) => (a.at || 0) - (b.at || 0)));
const length = computed(() => framesFor(shot.value.seconds) / 24);
const roomMid = computed(() => mids.value.length < MAX_MID && props.pics + props.sketch + mids.value.length < MAX_PICS);
const midBlocked = computed(() => mids.value.length >= MAX_MID ? t("中间帧最多 {n} 张", { n: MAX_MID })
  : t("出场的图、分镜草稿和中间帧加起来最多 {n} 张", { n: MAX_PICS }));
const NAME: Record<ShotKey["pos"], string> = { first: t("首帧"), last: t("尾帧"), mid: t("中间帧") };

function keyList(x: Shot): ShotKey[] { if (!x.keys) x.keys = []; return x.keys; }
/** put a picture in place: first / last replace theirs; a frame in between goes to `at` (or the middle) */
function setKey(pos: ShotKey["pos"], src: string, replacing?: ShotKey) {
  const list = keyList(shot.value);
  if (replacing) { replacing.src = src; return; }
  if (pos !== "mid") {
    const old = list.find((k) => k.pos === pos);
    if (old) old.src = src; else list.push({ src, pos });
    return;
  }
  // the middle of the widest gap between the frames already there
  const marks = [0, ...mids.value.map((k) => k.at || 0), shot.value.seconds];
  let at = shot.value.seconds / 2, gap = 0;
  for (let n = 1; n < marks.length; n++) if (marks[n] - marks[n - 1] > gap) { gap = marks[n] - marks[n - 1]; at = (marks[n] + marks[n - 1]) / 2; }
  list.push({ src, pos: "mid", at: inside(at) });
}
function removeKey(k: ShotKey) { const list = keyList(shot.value); list.splice(list.indexOf(k), 1); }
// a frame in between stays inside the shot (0.3 s from either end), as the server keeps it
const inside = (v: number) => Math.round(Math.min(Math.max(v, 0.3), Math.max(0.3, shot.value.seconds - 0.3)) * 10) / 10;
function setAt(k: ShotKey, el: HTMLInputElement) {
  if (el.value.trim() !== "" && Number.isFinite(Number(el.value))) k.at = inside(Number(el.value));
  el.value = String(k.at);
}
watch(() => shot.value.seconds, () => { for (const k of mids.value) if (inside(k.at || 0) !== k.at) k.at = inside(k.at || 0); });

// ---------------------------------------------------------------- where a picture comes from
const fileIn = ref<HTMLInputElement>();
let pending: { pos: ShotKey["pos"]; replacing?: ShotKey } | null = null;
const uploading = ref(false);
function sources(ev: MouseEvent, pos: ShotKey["pos"], replacing?: ShotKey) {
  const anchor = ev.currentTarget as HTMLElement;
  popMenu(anchor, items([
    [t("上传图片…"), () => { pending = { pos, replacing }; fileIn.value!.click(); }],
    [t("从作品或素材选…"), async () => {
      const [it] = await pickExisting({ title: t("选一张图作为{v}", { v: NAME[pos] }), kinds: ["image"], room: 1 });
      if (it) setKey(pos, it.ref, replacing);
    }],
    [t("从出场卡片里挑…"), async () => {
      const it = await openDialog<{ src: string }>(PickCastImage, { groups: castGroups() });
      if (it) setKey(pos, it.src, replacing);
    }],
    [t("用图片模型画一张…"), () => draw()],
  ]));
}
async function onFile() {
  const f = fileIn.value!.files?.[0];
  fileIn.value!.value = "";
  const want = pending;
  pending = null;
  if (!f || !want) return;
  uploading.value = true;
  try {
    const m = await upload<Media>(f);
    if (m.kind !== "image") throw new Error(t("关键帧只能用图片"));
    setKey(want.pos, m.ref, want.replacing);
  } catch (e) { toast(errText(e), true); }
  finally { uploading.value = false; }
}
/** the film's cast pictures, the cards this shot uses first */
function castGroups(): CastGroup[] {
  const used = new Set((shot.value.refs || []).map((r) => r.id));
  const out: (CastGroup & { on: boolean })[] = [];
  for (const k of LIB_KINDS) for (const e of s.castOf(k)) {
    const pics = e.items.filter((it) => it.type === "image").map((it) => ({ src: it.src, url: it.url, label: it.label }));
    if (pics.length) out.push({ name: `${KIND[k].name} · ${e.name}`, items: pics, on: used.has(e.id) });
  }
  return out.sort((a, b) => Number(b.on) - Number(a.on));
}

// ---------------------------------------------------------------- pictures drawn by the 出图 model
const drafts = computed(() => s.jobs.value.filter((j) => j.kind === "image" && j.params?.keyframe_for === shot.value.id).slice(0, 12));
async function draw() {
  await s.flush();
  const idea = shot.value.text;
  const n = await openDialog<number>(DrawKeyframe, { pid: s.pid, sid: shot.value.id, idea, cast: props.pics });
  if (n) { s.refresh(); toast(t("正在画 {n} 张，画好后在下面点一张来用", { n })); }
}
function useDraft(ev: MouseEvent, j: Job) {
  if (j.status !== "done" || !j.ref) return;
  const src = j.ref;
  const list: [string, () => void][] = [];
  if (!chained.value) list.push([t("设为首帧"), () => setKey("first", src)]);
  list.push([t("设为尾帧"), () => setKey("last", src)]);
  if (roomMid.value) list.push([t("加为中间帧"), () => setKey("mid", src)]);
  list.push([t("放大查看"), () => viewGallery(doneDrafts().map((d) => ({ title: d.title || t("关键帧"), url: d.url!, kind: "image" })), doneDrafts().indexOf(j))]);
  popMenu(ev.currentTarget as HTMLElement, items(list));
}
const doneDrafts = () => drafts.value.filter((j) => j.status === "done" && j.url);
async function dropDraft(j: Job) {
  if (j.status === "running" || j.status === "queued") {
    if (!(await ask(t("取消这张还没画完的关键帧？"), t("取消")))) return;
  }
  try { await api(`api/jobs/${j.id}`, { method: "DELETE" }); s.refresh(); } catch (e) { toast(errText(e), true); }
}

// all the keyframes in time order, to page through large
function zoom(k: ShotKey) {
  const all = [first.value, ...mids.value, last.value].filter(Boolean) as ShotKey[];
  viewGallery(all.map((x) => ({ title: x.pos === "mid" ? t("中间帧 · {v} 秒", { v: x.at ?? 0 }) : NAME[x.pos], url: srcUrl(x.src), kind: "image" })), all.indexOf(k));
}
</script>

<template>
  <div class="field shot-keys">
    <div class="block-head"><label class="label" style="flex: 1">{{ t("关键帧") }}</label>
      <button v-if="!extend" class="btn small ghost" type="button" @click="draw">{{ t("用图片模型画") }}</button></div>
    <p v-if="extend" class="hint" style="margin: 0">{{ t("无缝续拍的开头锁在上一镜的结尾，不能再加关键帧。想用关键帧，把和上一镜的关系改成「硬切」或「接上一镜」。") }}</p>
    <template v-else>
      <div class="key-row" :style="{ '--ar': s.doc.aspect.replace(':', '/') }">
        <!-- 首帧 -->
        <div class="key">
          <div v-if="chained" class="frame key-empty fixed" :title="t('接上一镜：首帧是上一镜选中那条的最后一帧')"><span>{{ t("上一镜结尾") }}</span></div>
          <template v-else-if="first">
            <div class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看首帧')" @click="zoom(first)" @keydown.self.enter.prevent="zoom(first)">
              <img :src="srcUrl(first.src)" alt="" />
              <button class="zoom" type="button" :title="t('换一张')" :aria-label="t('换一张首帧')" @click.stop="(e) => sources(e, 'first', first)"><Glyph name="more" /></button></div>
            <RemoveButton :label="t('首帧')" @remove="removeKey(first)" />
          </template>
          <button v-else class="frame key-empty" type="button" :disabled="uploading" @click="(e) => sources(e, 'first')"><span>{{ t("+ 首帧") }}</span></button>
          <span class="key-cap">{{ t("首帧 · 0 秒") }}</span>
        </div>
        <!-- 中间帧 -->
        <div v-for="k in mids" :key="keys.indexOf(k)" class="key">
          <div class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看中间帧')" @click="zoom(k)" @keydown.self.enter.prevent="zoom(k)">
            <img :src="srcUrl(k.src)" alt="" />
            <button class="zoom" type="button" :title="t('换一张')" :aria-label="t('换一张中间帧')" @click.stop="(e) => sources(e, 'mid', k)"><Glyph name="more" /></button></div>
          <RemoveButton :label="t('中间帧')" @remove="removeKey(k)" />
          <label class="key-cap at">{{ t("第") }}<input :value="k.at" type="number" min="0.3" :max="Math.max(0.3, shot.seconds - 0.3)" step="0.1"
            :aria-label="t('中间帧在第几秒')" @change="(e) => setAt(k, e.target as HTMLInputElement)" />{{ t("秒") }}</label>
        </div>
        <button class="frame key-empty add-mid" type="button" :disabled="!roomMid || uploading" :title="roomMid ? t('视频要在这一秒正好是这张图') : midBlocked"
          @click="(e) => sources(e, 'mid')"><span>{{ t("+ 中间帧") }}</span></button>
        <!-- 尾帧 -->
        <div class="key">
          <template v-if="last">
            <div class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看尾帧')" @click="zoom(last)" @keydown.self.enter.prevent="zoom(last)">
              <img :src="srcUrl(last.src)" alt="" />
              <button class="zoom" type="button" :title="t('换一张')" :aria-label="t('换一张尾帧')" @click.stop="(e) => sources(e, 'last', last)"><Glyph name="more" /></button></div>
            <RemoveButton :label="t('尾帧')" @remove="removeKey(last)" />
          </template>
          <button v-else class="frame key-empty" type="button" :disabled="uploading" @click="(e) => sources(e, 'last')"><span>{{ t("+ 尾帧") }}</span></button>
          <span class="key-cap">{{ t("尾帧 · {v} 秒", { v: length.toFixed(1) }) }}</span>
        </div>
      </div>
      <span class="hint">{{ uploading ? t("上传中…") : t("可选。给了关键帧，视频会在那一刻正好是那张图，人物动作和构图更可控；和出场卡片可以一起用。图会按短片画幅裁切。") }}</span>
      <div v-if="drafts.length" class="key-drafts">
        <span class="label">{{ t("画好的关键帧") }}</span>
        <div class="draft-row" :style="{ '--ar': s.doc.aspect.replace(':', '/') }">
          <div v-for="j in drafts" :key="j.id" class="key draft">
            <button v-if="j.status === 'done' && j.url" class="frame" type="button" :title="t('点一下选择怎么用')" @click="(e) => useDraft(e, j)">
              <img :src="j.url" alt="" /></button>
            <div v-else :class="['frame', 'key-empty', { failed: j.status === 'failed' }]" :title="j.error || j.stage || ''">
              <span v-if="j.status === 'failed'">{{ t("没画成") }}</span><span v-else><i class="spin"></i>{{ j.stage || t("排队中") }}</span></div>
            <RemoveButton :label="t('这张关键帧草稿')" @remove="dropDraft(j)" />
          </div>
        </div>
      </div>
    </template>
    <input ref="fileIn" type="file" hidden accept="image/png,image/jpeg,image/webp" @change="onFile" />
  </div>
</template>
