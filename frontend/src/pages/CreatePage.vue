<script setup lang="ts">
// 视频 / 图片 (one page each, kind): pick what to make, drop materials into named slots, let the AI write the
// prompt, render. One draft per recipe is kept in this browser.
import { computed, onBeforeUnmount, reactive, ref, watch, watchEffect } from "vue";
import { useRoute, useRouter } from "vue-router";
import BusyButton from "../components/BusyButton.vue";
import ScaleRow from "../components/ScaleRow.vue";
import Seg from "../components/Seg.vue";
import TakeList from "../components/TakeList.vue";
import EmptySlot from "../components/create/EmptySlot.vue";
import SlotCard from "../components/create/SlotCard.vue";
import GuideDialog from "../dialogs/GuideDialog.vue";
import { editPrompt, paintMask, pickExisting } from "../dialogs/open";
import { api, errText, runTask, upload } from "../lib/api";
import { type CreateKind, createPath, kindOf, rememberKind } from "../lib/createKind";
import { openDialog } from "../lib/dialogs";
import { type Draft, loadDrafts, saveDrafts } from "../lib/drafts";
import { framesFor, moveItem, sizeFor, sizeShort, timecode } from "../lib/format";
import { handoff, takeHandoff, type Handoff } from "../lib/handoff";
import { t, tr } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { Job, Media, Recipe, Slot } from "../lib/types";
import { fitting, fmtScale, savedScale, upscaleInfo, type UpscaleInfo } from "../lib/upscale";
import { useJobs } from "../stores/jobs";

const ASPECT_NAME: Record<string, string> = { auto: t("跟随素材"), "9:16": t("竖屏 9:16"), "16:9": t("横屏 16:9"), "1:1": t("方形 1:1"),
  "3:4": "3:4", "4:3": "4:3", "21:9": t("宽银幕 21:9"), "2:3": "2:3", "3:2": "3:2", "4:5": "4:5", "5:4": "5:4" };
// hd (768p) and 2k (1440p) are video only, sized by their short side as MiniMax-H3 does: a recipe offers
// the levels its size table has
const QUALITY: Record<string, string> = { draft: t("草稿"), standard: t("标准"), fine: t("精细"), hd: t("768p"), "2k": t("2K 直出"), ultra: t("超清") };
const NO_REFINE = ["ultra", "2k"]; // already rendered at or past the size a 二采 pass renders at
// finishing passes after the take: 二采 = light high-res re-render, 放大 = upscale model
const FINISH: Record<string, [string, string[]]> = { none: [t("直接出片"), []], refine: [t("二采"), ["refine"]],
  upscale: [t("模型放大"), ["upscale"]], both: [t("二采 + 放大"), ["refine", "upscale"]] };
const FINISH_HINT: Record<string, string> = { none: "", refine: t("出片后在更高分辨率下轻度重绘一遍，细节更足，约多一倍时间"),
  upscale: t("出片后自动放大，用能放这个倍数的最好的模型（SeedVR2 会补出细节，4 秒视频约 2 分钟）"),
  both: t("先二采，再模型放大，最清晰也最慢") };
const TYPE_TEXT: Record<string, string> = { image: t("图片"), video: t("视频"), audio: t("音频") };

function blank(r: Recipe): Draft {
  return { recipe: r.id, inputs: {}, idea: "", prompt: "", problems: null,
    aspect: r.slots.some((s) => s.type !== "audio") ? "auto" : "9:16", quality: "standard",
    seconds: r.id === "board" ? 10 : 5, sound: r.sound_options ? "keep" : "generate", count: 1,
    seed: "", steps: "", cfg: "", negative: "", video_start: 0, finish: "none", upscale: savedScale() };
}
const refsOf = (inputs: Record<string, Media[]>) =>
  Object.fromEntries(Object.entries(inputs).map(([k, v]) => [k, (v || []).map((m) => m.ref)]));

const props = defineProps<{ kind: CreateKind }>();
rememberKind(props.kind);
const lastKey = props.kind === "image" ? "_last_image" : "_last_video";
const route = useRoute();
const router = useRouter();
const jobs = useJobs();
const spec = await jobs.recipes();
const recipes = spec.recipes.filter((r) => r.kind === props.kind);
const drafts = reactive(loadDrafts());
const pick = (id: unknown) => recipes.find((r) => r.id === String(id || ""));
const current = ref<Recipe>(pick(route.query.r) || pick(drafts[lastKey]) || pick(drafts._last) || recipes[0]);
if (!drafts[current.value.id]) drafts[current.value.id] = blank(current.value);
const st = computed<Draft>(() => drafts[current.value.id]);
watch(drafts, () => { drafts[lastKey] = current.value.id; saveDrafts(drafts); }, { deep: true });
const composer = ref<HTMLElement>();

let canDo: Set<string> | null = null;
try { canDo = new Set((await api("api/engine")).about.recipes); } catch { /* engine info optional */ }

function switchTo(r: Recipe, state?: Draft) {
  if (state) drafts[r.id] = state;
  else if (!drafts[r.id]) drafts[r.id] = blank(r);
  current.value = r;
  drafts[lastKey] = r.id;
}
const isVideo = computed(() => current.value.kind === "video");

// ------------------------------------------------------------ materials
const tags = computed(() => {
  const n: Record<string, number> = { Picture: 0, Video: 0, Audio: 0 };
  const out: Record<string, string> = {};
  for (const s of current.value.slots) for (const m of st.value.inputs[s.key] || []) out[m.ref + s.key] = `<${s.tag} ${++n[s.tag]}>`;
  return out;
});
const uploading = reactive<Record<string, string>>({});
const inputsOf = (slot: Slot) => (st.value.inputs[slot.key] ||= []);

function add(slot: Slot, m: Media) {
  inputsOf(slot).push(m);
  if (slot.type === "video" && m.duration) st.value.seconds = Math.min(m.duration, 22);
}
async function takeFiles(slot: Slot, files: File[]) {
  for (const f of files) {
    try {
      const m = await upload<Media>(f, (p) => { uploading[slot.key] = t("上传中 {v}%", { v: Math.round(p * 100) }); });
      if (m.kind !== slot.type) throw new Error(t("{label}需要{v}，这是{v2}", { label: slot.label, v: TYPE_TEXT[slot.type], v2: TYPE_TEXT[m.kind] }));
      add(slot, m);
    } catch (e) { toast(errText(e), true); }
  }
  delete uploading[slot.key];
  st.value.problems = null;
}
// 从已有选: earlier uploads (素材) or finished takes (作品) of the kind this slot takes
async function pickFor(slot: Slot) {
  const have = (st.value.inputs[slot.key] || []).length;
  const list = await pickExisting({ title: t("选{label}", { label: slot.label }), kinds: [slot.type], room: slot.max - have });
  for (const it of list) {
    try {
      const m = await api<Media>(`api/media?ref=${encodeURIComponent(it.ref)}`);
      if (m.kind !== slot.type) throw new Error(t("{label}需要{v}", { label: slot.label, v: TYPE_TEXT[slot.type] }));
      add(slot, m);
    } catch (e) { toast(errText(e), true); }
  }
  if (list.length) st.value.problems = null;
}
function removeAt(slot: Slot, i: number) { st.value.inputs[slot.key].splice(i, 1); st.value.problems = null; }
function moveIn(slot: Slot, from: number, to: number) { if (moveItem(st.value.inputs[slot.key], from, to)) st.value.problems = null; }

const guide = computed(() => (st.value.inputs.video || [])[0]);
const cuts = computed(() => (guide.value && guide.value.cuts && current.value.id === "motion" ? guide.value.cuts : []));

// 视频编辑 needs an edited first frame: repaint the video's first frame from the idea, then drop it in the slot
const pinPending = computed(() => (st.value.pinJob ? jobs.byId.get(st.value.pinJob) : undefined));
const pinRunning = computed(() => !!pinPending.value && (pinPending.value.status === "queued" || pinPending.value.status === "running"));
async function frameEdit() {
  const job = await api<Job>("api/frame-edit", { body: { video: guide.value!.ref, at: +st.value.video_start || 0, idea: st.value.idea } });
  st.value.pinJob = job.id;
  jobs.refresh();
  toast(t("正在改首帧，做好后会自动放进「改好的首帧」"));
}

// 改图 / 局部重绘: how much may change (局部重绘: inside the painted part), and the mask itself
const editing = computed(() => current.value.id === "imgedit" || current.value.id === "inpaint");
const STRENGTHS = computed<[number, string, string][]>(() => current.value.id === "inpaint"
  ? [[1, t("完全重画"), t("涂到的地方按提示词重新画")], [0.75, t("参考原来的"), t("保留那块原来的颜色和大致形状")], [0.5, t("微调"), t("只修细节，改动很小")]]
  : [[1, t("自由改"), t("原图只当参考，按提示词改，构图也可能变")], [0.75, t("中"), t("在原图上改：构图和颜色基本不变，换衣服、换颜色要用「自由改」")], [0.55, t("贴近原图"), t("只改质感、光线和小细节")]]);
const strength = computed(() => STRENGTHS.value.find(([v]) => v === (st.value.strength ?? 1)) || STRENGTHS.value[0]);
const source = computed(() => (st.value.inputs.source || [])[0]);
// a mask belongs to one picture: another original (or one of another size) drops it
watch(() => source.value?.ref, (now, before) => { if (before !== undefined && now !== before && st.value.mask) st.value.mask = null; });
async function paint() {
  const src = source.value;
  if (!src || !src.width || !src.height) return;
  const m = await paintMask(src.url, src.width, src.height, st.value.mask?.url);
  if (m) { st.value.mask = m; st.value.problems = null; }
}

// ------------------------------------------------------------ idea + prompt
async function writePrompt(label: (s: string) => void) {
  const s = st.value, r = current.value;
  const inpaint = r.id === "inpaint"; // the AI sees where the picture changes, and writes for that part alone close up
  const body = { recipe: r.id, idea: s.idea, inputs: refsOf(s.inputs), seconds: s.seconds, sound: s.sound,
    video_start: +s.video_start || 0, aspect: r.aspect_lock ? "auto" : s.aspect,
    mask_ref: inpaint ? s.mask?.ref || "" : "", facefix: inpaint && !!s.facefix };
  const res = await runTask<{ prompt: string; problems: string[]; aspect?: string }>(api("api/prompt", { body }),
    (secs) => label(t("AI 正在写… {v} 秒", { v: Math.round(secs) })));
  s.prompt = res.prompt;
  s.problems = res.problems;
  // 画幅「自动 / 跟随素材」: take the canvas the AI chose for this picture
  const picked = res.aspect && s.aspect === "auto" && !r.aspect_lock ? res.aspect : null;
  if (picked) s.aspect = picked;
  toast((res.problems.length ? t("写好了，但格式有问题，请看提示") : t("提示词写好了，可以直接生成，也可以先改"))
    + (picked ? t("；画幅按 AI 的建议改成了 {v}", { v: ASPECT_NAME[picked] || picked }) : ""));
}
async function openPrompt() {
  const s = st.value;
  const text = await editPrompt(s.prompt);
  if (text !== undefined && text !== s.prompt) { s.prompt = text; s.problems = null; }
}
const showGuide = () => openDialog(GuideDialog, { name: current.value.name, guide: current.value.guide });

// ------------------------------------------------------------ parameters
const aspects = computed(() => ["auto", ...(current.value.aspects || spec.aspects)]
  .filter((a) => a !== "auto" || current.value.slots.some((s) => s.type !== "audio")));
// a still with no pictures: 「自动」 = the ratio the AI picks when it writes the prompt (else 9:16)
const autoName = computed(() => {
  const r = current.value;
  const hasPics = r.slots.some((s) => s.type !== "audio" && (st.value.inputs[s.key] || []).length);
  const needsPic = r.slots.some((s) => s.type === "image" && s.min > 0);
  return r.kind === "image" && !hasPics && !needsPic ? t("自动（AI 选）") : ASPECT_NAME.auto;
});
const mp = computed(() => current.value.mp || (isVideo.value ? spec.video_mp : spec.image_mp));
const levels = computed(() => Object.keys(QUALITY).filter((q) => (q === "ultra" ? current.value.lift : q in (mp.value || {}))));

function autoAspect(): [number, number] {
  const r = current.value;
  for (const s of r.slots) {
    if (r.aspect_from && s.key !== r.aspect_from) continue;
    const m = (st.value.inputs[s.key] || [])[0];
    if (m && m.width) return [m.width, m.height!];
  }
  for (const s of r.slots) { const m = (st.value.inputs[s.key] || [])[0]; if (m && m.width) return [m.width, m.height!]; }
  return [9, 16];
}
function sizeText(q: string, m: Record<string, number>): string {
  const [aw, ah] = st.value.aspect === "auto" || current.value.aspect_lock ? autoAspect() : st.value.aspect.split(":").map(Number);
  if (q === "ultra") return sizeFor(aw, ah, m.standard, current.value.max_side).map((v) => v * 2).join("×");
  const short = isVideo.value && spec.video_short?.[q];
  if (short) return sizeShort(aw, ah, short).join("×");
  return sizeFor(aw, ah, m[q], current.value.max_side).join("×");
}
const qualityOptions = computed(() => levels.value.map((q) => [q, QUALITY[q], sizeText(q, mp.value)] as [string, string, string]));

// how long the clip may be: a guide video bounds it (from the start point), 续拍 adds up to 20 s
const maxSeconds = computed(() => {
  const g = current.value.extend ? null : guide.value;
  return g ? Math.max(1, Math.min(22, (g.duration || 5) - (+st.value.video_start || 0))) : current.value.extend ? 20 : 15;
});
// motion transfer can't run past the end of its guide video, so it rounds down; everything else rounds up
function clipFrames(): number {
  const s = st.value;
  if (current.value.extend) { const total = framesFor((39 + framesFor(s.seconds)) / 24); return total - 39; }
  if ((s.inputs.video || [])[0]) return Math.max(22, Math.floor((s.seconds * 24 - 5) / 17) * 17 + 5);
  return framesFor(s.seconds);
}
const wholeLen = computed(() => (guide.value ? Math.min(22, Math.max(0, (guide.value.duration || 0) - (+st.value.video_start || 0))) : 0));
const videoSlotLabel = computed(() => current.value.slots.find((s) => s.key === "video")?.label || "");
const allowedFinish = computed(() => (current.value.finish || Object.keys(FINISH))
  .filter((k) => !NO_REFINE.includes(st.value.quality) || !FINISH[k][1].includes("refine")));
const fin = computed(() => (allowedFinish.value.includes(st.value.finish) ? st.value.finish : "none"));
const soundOpts = computed(() => current.value.sound_options || ["generate", "none"]);

// 出片后放大: the factor, with the size it gives (after 二采 the size isn't known yet, so no sizes then)
const upInfo = ref<UpscaleInfo | null>(null);
const upTake = computed(() => {
  if (fin.value !== "upscale") return null;
  const [w, h] = sizeText(st.value.quality, current.value.mp || mp.value).split("×").map(Number);
  return w ? { width: w, height: h, kind: current.value.kind } : null;
});
watch(() => FINISH[fin.value][1].includes("upscale"), (on) => {
  if (on && !upInfo.value) upscaleInfo().then((i) => { upInfo.value = i; }).catch(() => {});
}, { immediate: true });

// keep the draft inside what this recipe allows
watchEffect(() => {
  const s = st.value;
  if (mp.value && !levels.value.includes(s.quality)) s.quality = "standard"; // (not before the sizes are known)
  if (isVideo.value && !current.value.whole_video && s.seconds > maxSeconds.value) s.seconds = maxSeconds.value;
  if (spec.dials && spec.dials.length && s.dials && s.dials.some((d) => !spec.dials!.includes(d.name))) {
    s.dials = s.dials.filter((d) => spec.dials!.includes(d.name));
  }
  if (upInfo.value && FINISH[fin.value][1].includes("upscale")) {
    const ok = fitting(upInfo.value, upTake.value);
    if (!ok.includes(+s.upscale)) s.upscale = ok.filter((x) => x <= s.upscale).pop() ?? ok[0] ?? 2;
  }
});

const dialOn = (name: string) => (st.value.dials || []).find((d) => d.name === name);
const dialStrength = reactive<Record<string, number>>({});
function toggleDial(name: string, on: boolean) {
  const s = st.value;
  s.dials = (s.dials || []).filter((d) => d.name !== name);
  if (on) s.dials.push({ name, strength: dialStrength[name] ?? dialOn(name)?.strength ?? 1 });
}
function setDial(name: string, v: number) {
  dialStrength[name] = v;
  const d = dialOn(name);
  if (d) d.strength = v || 0;
}

// ------------------------------------------------------------ go
const missing = computed(() => current.value.slots.filter((s) => (st.value.inputs[s.key] || []).length < s.min).map((s) => s.label));
const why = computed(() => (missing.value.length ? t("还差：{v}", { v: missing.value.join(t("、")) })
  : current.value.id === "inpaint" && !st.value.mask ? t("先在原图上涂出要重画的地方")
  : !st.value.prompt.trim() ? t("先写提示词（可以让 AI 写）") : ""));
const summary = computed(() => {
  const s = st.value, r = current.value;
  const f = (r.finish || []).includes(s.finish) && s.finish !== "none"
    ? ` · ${FINISH[s.finish][0]}` + (FINISH[s.finish][1].includes("upscale") ? ` ${fmtScale(+s.upscale || 2)}` : "") : "";
  return (r.whole_video ? t("整段配音")
    : r.extend ? t("{v}画质 · 往后接 {v2}", { v: QUALITY[s.quality], v2: timecode(clipFrames() / 24) })
    : isVideo.value ? t("{v}画质 · {v2}", { v: QUALITY[s.quality], v2: timecode(clipFrames() / 24) }) : t("{v}画质", { v: QUALITY[s.quality] })) + f;
});
async function generate() {
  const s = st.value, r = current.value;
  const body = { recipe: r.id, prompt: s.prompt, idea: s.idea, inputs: refsOf(s.inputs),
    aspect: s.aspect, quality: s.quality, seconds: s.seconds, sound: s.sound, count: s.count,
    video_start: +s.video_start || 0, negative: s.negative,
    after: ((r.finish || []).includes(s.finish) ? FINISH[s.finish] : FINISH.none)[1],
    upscale_scale: +s.upscale || 2,
    control_mode: s.control_mode || "canny", control_strength: s.control_strength || "medium",
    guidance: !!s.guidance, slg: !!s.slg, dials: s.dials || [],
    edit_strength: editing.value ? s.strength ?? 1 : null, mask_ref: r.id === "inpaint" ? s.mask?.ref || "" : "",
    facefix: r.id === "inpaint" && !!s.facefix,
    seed: s.seed === "" ? -1 : +s.seed, steps: s.steps === "" ? null : +s.steps, cfg: s.cfg === "" ? null : +s.cfg };
  await api("api/jobs", { body });
  toast(s.count > 1 ? t("已加入队列：{count} 条", { count: s.count }) : t("已加入队列"));
  jobs.refresh();
}

// ------------------------------------------------------------ tray, 复用参数, 续拍 / 重新配音
async function reuse(job: Partial<Job> & { recipe: string }) {
  const r = spec.recipes.find((x) => x.id === job.recipe);
  if (!r) return;
  const p = job.params || {};
  const next: Draft = { ...blank(r), idea: p.idea || "", prompt: p.prompt || "", aspect: p.aspect || "auto",
    quality: p.quality || "standard", seconds: p.seconds || 5, sound: p.sound || "generate",
    seed: job.tela_request && job.tela_request.seed >= 0 ? job.tela_request.seed : "",
    steps: p.steps ?? "", cfg: p.cfg ?? "", negative: p.negative || "", video_start: p.video_start || 0,
    strength: p.edit_strength ?? 1, facefix: !!p.facefix };
  try {
    for (const [k, refs] of Object.entries((p.inputs || {}) as Record<string, string[]>)) {
      next.inputs[k] = await Promise.all(refs.map((ref) => api<Media>(`api/media?ref=${encodeURIComponent(ref)}`)));
    }
    if (p.mask_ref) next.mask = await api<Media>(`api/media?ref=${encodeURIComponent(p.mask_ref)}`);
  } catch (e) { toast(t("有素材已经被删除了：") + errText(e), true); }
  switchTo(r, next);
  toast(t("已填回这次的素材和参数（种子也固定了）"));
  if (composer.value) composer.value.scrollTop = 0;
}
async function useTake(recipe: string, ref: string) {
  const r = spec.recipes.find((x) => x.id === recipe);
  if (!r) return;
  const next: Draft = { ...(drafts[r.id] || blank(r)), prompt: "", problems: null };
  try { next.inputs = { ...next.inputs, video: [await api<Media>(`api/media?ref=${encodeURIComponent(ref)}`)] }; }
  catch (e) { toast(errText(e), true); return; }
  switchTo(r, next);
  if (composer.value) composer.value.scrollTop = 0;
  toast(t("已放进「{name}」，写一句想法就能生成", { name: r.name }));
}
function consume(h: Handoff | null) {
  if (!h) return;
  const k = h.type === "reuse" ? kindOf(h.job.recipe, h.job.kind) : kindOf(h.recipe);
  if (k !== props.kind) { // belongs on the other page: hand it on
    handoff.value = h;
    router.push(createPath(k));
    return;
  }
  if (h.type === "reuse") reuse(h.job); else useTake(h.recipe, h.ref);
}
const stopHandoff = watch(handoff, (h) => { if (h) consume(takeHandoff()); }, { immediate: true });
onBeforeUnmount(stopHandoff);

const tray = computed(() => jobs.jobs.filter((j) => !j.project && j.kind === props.kind).slice(0, 16));
// AI 改首帧 finished: put it into that draft's slot
watch(() => jobs.jobs, () => {
  for (const [, d] of Object.entries(drafts)) {
    if (!d || typeof d !== "object") continue;
    const j = d.pinJob ? jobs.byId.get(d.pinJob) : undefined;
    if (!j || j.status === "queued" || j.status === "running") continue;
    d.pinJob = null;
    if (j.status === "done") {
      d.inputs.pin = [{ ref: j.ref!, url: j.url!, kind: "image", width: j.width, height: j.height }];
      d.problems = null;
      toast(t("首帧改好了，已放进「改好的首帧」"));
    } else if (j.status === "failed") toast(t("改首帧失败：") + (j.error || ""), true);
  }
}, { immediate: true });
jobs.refresh();
</script>

<template>
  <div class="create">
    <nav class="recipes" :aria-label="t('配方')">
      <h1>{{ kind === "image" ? t("图片") : t("视频") }}</h1>
      <button v-for="r in recipes" :key="r.id" :class="['recipe', { off: canDo && !canDo.has(r.id), on: r.id === current.id }]" :data-id="r.id"
        :title="canDo && !canDo.has(r.id) ? t('「设置」里还没有配好这个玩法要用的模型') : undefined" @click="switchTo(r)">
        <b>{{ r.name }}</b><span>{{ canDo && !canDo.has(r.id) ? t("设置里没有配好它要用的模型") : r.blurb }}</span>
      </button>
    </nav>

    <section ref="composer" class="composer">
      <header><h1>{{ current.name }}</h1><p>{{ current.blurb }}</p></header>

      <div v-if="current.slots.length" class="block">
        <div class="block-head"><h2>{{ t("素材") }}</h2><span class="hint">{{ t("提示词里用素材下方的标签来指代它们") }}</span></div>
        <div class="slots">
          <template v-for="slot in current.slots" :key="slot.key">
            <SlotCard v-for="(m, i) in st.inputs[slot.key] || []" :key="m.ref + i" :slot="slot" :m="m" :index="i"
              :count="(st.inputs[slot.key] || []).length" :tag="tags[m.ref + slot.key]" @remove="removeAt(slot, i)" @move="(a, b) => moveIn(slot, a, b)" />
            <EmptySlot v-if="(st.inputs[slot.key] || []).length < slot.max" :slot="slot" :have="(st.inputs[slot.key] || []).length"
              :uploading="uploading[slot.key]" @files="(f) => takeFiles(slot, f)" @pick="pickFor(slot)" />
          </template>
        </div>
        <div v-if="current.id === 'vedit'" class="frame-edit">
          <BusyButton class="btn" :busy-label="t('提交中…')" :disabled="!guide || !st.idea.trim() || pinRunning" :run="frameEdit">
            {{ pinRunning ? t("正在改首帧… {v}", { v: pinPending!.stage || "" }) : (st.inputs.pin || []).length ? t("AI 重新改首帧") : t("AI 改首帧") }}</BusyButton>
          <span class="hint">{{ !guide ? t("先放原视频。") : !st.idea.trim() ? t("先在下面「想法」里写要怎么改，比如“把黑T恤换成红色卫衣”。")
            : t("截取原视频第一帧（从「高级设置」的起点算），按想法轻度重绘一张，约 1 分钟。不满意可以再点一次，或自己上传修好的图。") }}</span>
        </div>
        <div v-if="current.id === 'inpaint'" class="mask-row">
          <div v-if="source && st.mask" class="mask-thumb" :style="{ aspectRatio: `${source.width} / ${source.height}` }">
            <img :src="source.url" alt="" /><img :src="st.mask.url" alt="" class="mask-over" />
          </div>
          <button class="btn" type="button" :disabled="!source" @click="paint">{{ st.mask ? t("修改遮罩") : t("涂出要重画的地方") }}</button>
          <span class="hint">{{ !source ? t("先放原图，再在上面涂出要重画的地方。") : st.mask ? t("亮的地方会重画，其余保持原样。")
            : t("在原图上涂出要改的地方：只有涂到的部分会重画。") }}</span>
        </div>
        <p v-if="cuts.length" class="warn" style="margin: 0">{{ t("动作视频在 {v}{v2}有剪辑切换，换镜头会让动作乱掉。",
          { v: cuts.slice(0, 4).map((c) => c.toFixed(1) + t(" 秒")).join(t("、")), v2: cuts.length > 4 ? t(" 等处") : " " })
          }}{{ t("最好只截一个连续镜头：在「高级设置」里调起点，或把时长缩到第一个切点之前。") }}</p>
      </div>

      <div class="block">
        <div class="block-head"><h2>{{ t("想法") }}</h2><span class="hint">{{ t("用中文写就行，AI 会看着素材写成 MiniMax H3 的格式") }}</span></div>
        <div class="idea-row">
          <textarea v-model="st.idea" rows="3" :placeholder="current.idea_hint"></textarea>
          <BusyButton class="btn go" :busy-label="t('AI 正在写…')" :run="writePrompt">{{ t("AI 写提示词") }}</BusyButton>
        </div>
      </div>

      <div class="block prompt-box">
        <div class="block-head">
          <h2>{{ t("提示词") }}</h2>
          <button v-if="current.guide" class="btn small ghost" @click="showGuide">{{ t("提示词怎么写") }}</button>
          <button class="btn small" type="button" :title="t('放大编辑，可以翻译成自己的语言来改')" @click="openPrompt">{{ t("编辑") }}</button>
          <button v-if="st.prompt" class="btn small ghost" @click="st.prompt = ''; st.problems = null">{{ t("清空") }}</button>
        </div>
        <textarea v-model="st.prompt" class="code" spellcheck="false" :placeholder="t('点上面的「AI 写提示词」，或者直接在这里写英文提示词。')"
          @input="st.problems = null"></textarea>
        <div class="check">
          <template v-if="st.problems">
            <span v-if="!st.problems.length" class="ok">{{ t("格式检查通过") }}</span>
            <span v-for="p in st.problems" :key="p" class="warn">{{ tr(p) }}</span>
          </template>
        </div>
      </div>

      <div class="block">
        <h2>{{ t("参数") }}</h2>
        <div class="params">
          <div v-if="!current.aspect_lock" class="field"><label>{{ t("画幅") }}</label>
            <Seg v-model="st.aspect" :options="aspects.map((a) => [a, a === 'auto' ? autoName : ASPECT_NAME[a]] as [string, string])" /></div>
          <div v-if="!current.fixed_size && !(editing && (st.strength ?? 1) < 1)" class="field"><label>{{ t("画质") }}</label>
            <div><Seg v-model="st.quality" :options="qualityOptions" />
              <div v-if="st.quality === '2k'" class="hint">{{ t("直接按 2K 尺寸采样，不用放大。要很大的显存，用时也长很多；显存不够会失败，那就改用精细 + 模型放大") }}</div>
              <div v-if="st.quality === 'ultra'" class="hint">{{ t("先按标准尺寸采样，最后两步在潜空间放大 2 倍再采，细节是真画出来的，不是插值。用时约标准的 2.5 倍") }}</div></div></div>
          <div v-if="isVideo && current.whole_video" class="field"><label>{{ t("时长") }}</label>
            <div class="hint" style="margin: 6px 0 0">{{ guide ? t("整段配音：{v}。画面原样保留，只换声音（最长 22 秒，起点在「高级设置」里调）", { v: timecode(wholeLen) })
              : t("整段配音，最长 22 秒。画面原样保留，只换声音") }}</div></div>
          <div v-else-if="isVideo" class="field">
            <label>{{ current.extend ? t("往后接多长") : guide ? t("时长（从{label}里截取）", { label: videoSlotLabel }) : t("时长") }}</label>
            <div>
              <div class="duration">
                <input v-model.number="st.seconds" type="range" min="1" :max="maxSeconds" step="0.5" :aria-label="t('时长')" />
                <div class="tc" :title="t('{fr} 帧 · 24 fps', { fr: clipFrames() })">{{ timecode(clipFrames() / 24) }}</div>
              </div>
              <div v-if="current.extend" class="hint">{{ t("从原视频最后 1.6 秒接着往下拍，动作和声音都连着。成片 = 原视频 + 新拍的这一段") }}</div>
              <div v-if="!current.extend && guide && (guide.duration || 0) > 22" class="hint">{{ t("单段最长 22 秒，再长画面会重复。更长的视频可以调「高级设置」里的起点分几段做，或用导演台。") }}</div>
            </div>
          </div>
          <div v-if="isVideo && soundOpts.length > 1" class="field"><label>{{ t("声音") }}</label>
            <Seg v-model="st.sound" :options="soundOpts.map((o) => [o, spec.sound_label[o]] as [string, string])" /></div>
          <template v-if="current.control">
            <div class="field"><label>{{ t("结构怎么取") }}</label>
              <div><Seg :model-value="st.control_mode || 'canny'" :options="Object.entries(spec.control_modes) as [string, string][]" @update:model-value="(v) => (st.control_mode = v)" />
                <div class="hint">{{ (st.control_mode || "canny") === "canny" ? t("从视频里自动描出轮廓线，人物、物体的外形和位置都会照着来，颜色和材质不受影响")
                  : t("视频本身就是深度图、骨架图或线稿时选这个，原样交给模型") }}</div></div></div>
            <div class="field"><label>{{ t("跟随程度") }}</label>
              <div><Seg :model-value="st.control_strength || 'medium'" :options="[['loose', t('松')], ['medium', t('中')], ['strict', t('紧')]]"
                @update:model-value="(v) => (st.control_strength = v)" />
                <div class="hint">{{ ({ loose: t("只借大致的构图和动作，画面自由度最大"), medium: t("轮廓和动作都跟着走，细节由提示词决定"),
                  strict: t("尽量贴着结构视频，一直跟到最后几步") } as Record<string, string>)[st.control_strength || "medium"] }}</div></div></div>
          </template>
          <div v-if="editing" class="field"><label>{{ t("改动幅度") }}</label>
            <div><Seg :model-value="strength[0]" :options="STRENGTHS.map(([v, name]) => [v, name] as [number, string])" @update:model-value="(v) => (st.strength = v)" />
              <div class="hint">{{ strength[2] }}{{ current.id === "imgedit" && strength[0] < 1 ? t("；结果和原图一样大") : "" }}</div></div></div>
          <div v-if="current.id === 'inpaint'" class="field"><label>{{ t("细节") }}</label>
            <div><label class="switch"><input v-model="st.facefix" type="checkbox" role="switch" /><span class="switch-track" aria-hidden="true"></span><span>{{ t("细节放大重画") }}</span></label>
              <div class="hint">{{ t("要改的地方很小（脸、手、小字）时打开：把那一块放大单独画，再贴回原图。") }}
                <span v-if="st.facefix" class="warn">{{ t("打开后提示词只写涂到的这一块里有什么，不要写整张图，否则会在这一块里再画出人物。") }}</span></div></div></div>
          <div class="field"><label>{{ t("一次出几条") }}</label>
            <Seg v-model="st.count" :options="[1, 2, 3, 4].map((n) => [n, t('{n} 条', { n })] as [number, string])" /></div>
          <div v-if="allowedFinish.length > 1" class="field"><label>{{ t("出片后") }}</label>
            <div><Seg :model-value="fin" :options="allowedFinish.map((k) => [k, FINISH[k][0]] as [string, string])" @update:model-value="(v) => (st.finish = v)" />
              <div v-if="FINISH_HINT[fin]" class="hint">{{ FINISH_HINT[fin] }}</div></div></div>
          <div v-if="FINISH[fin][1].includes('upscale')" class="field"><label>{{ t("放大倍数") }}</label>
            <p v-if="!upInfo" class="hint">{{ t("读取放大模型…") }}</p>
            <div v-else><ScaleRow :info="upInfo" :job="upTake" :model-value="+st.upscale" @update:model-value="(v) => (st.upscale = v)" />
              <div v-if="fin === 'both'" class="hint">{{ t("二采后的尺寸再乘这个倍数；超过 4K 时自动改成不超过 4K 的最大倍数") }}</div></div>
          </div>
        </div>
        <details class="adv">
          <summary>{{ t("高级设置") }}</summary>
          <div class="adv-grid">
            <div class="field"><label>{{ t("种子") }}</label><input v-model="st.seed" type="number" :placeholder="t('留空 = 随机')" /></div>
            <div class="field"><label>{{ t("步数") }}</label><input v-model="st.steps" type="number" :placeholder="t('留空 = 设置里的步数')" /></div>
            <div v-if="current.family !== 'ideogram'" class="field"><label>CFG</label><input v-model="st.cfg" type="number" :placeholder="t('默认 1.0')" /></div>
            <div v-if="current.guide_video || current.whole_video" class="field"><label>{{ t("{v}起点（秒）", { v: videoSlotLabel }) }}</label>
              <input v-model="st.video_start" type="number" placeholder="0" /></div>
            <p v-if="current.family === 'ideogram'" class="hint" style="grid-column: 1 / -1; margin: 0">{{ t("Ideogram 4.6 不用 CFG，也没有负面提示词：在提示词里只写想要的内容。") }}</p>
            <div v-else class="field" style="grid-column: 1 / -1"><label>{{ t("不想要的内容（负面提示词，可选）") }}</label><input v-model="st.negative" /></div>
            <div v-if="isVideo && !current.remake" class="field" style="grid-column: 1 / -1">
              <label>{{ t("引导增强（只在 CFG 大于 1 时生效，适合不带加速 LoRA 的原生模型）") }}</label>
              <div class="checks">
                <label class="check" :title="t('减少 CFG 调高后的过饱和、发灰和崩坏（zero-star + tcfg）')"><input v-model="st.guidance" type="checkbox" />{{ t("稳住画面") }}</label>
                <label v-if="!current.control" class="check" :title="t('跳过几层再对比一次，人体和物体结构更稳（SLG）')"><input v-model="st.slg" type="checkbox" />{{ t("结构更稳") }}</label>
              </div>
            </div>
            <div v-if="spec.dials && spec.dials.length" class="field" style="grid-column: 1 / -1">
              <label>{{ t("旋钮（dials/ 里的方向向量，勾上就用，数字是力度）") }}</label>
              <div class="checks">
                <label v-for="name in spec.dials" :key="name" class="check">
                  <input type="checkbox" :checked="!!dialOn(name)" @change="(e) => toggleDial(name, (e.target as HTMLInputElement).checked)" />{{ name }}
                  <input class="dial-strength" type="number" step="0.1" min="-3" max="3" :value="dialOn(name)?.strength ?? dialStrength[name] ?? 1"
                    :aria-label="t('{name} 的力度', { name })" @input="(e) => setDial(name, +(e.target as HTMLInputElement).value)" />
                </label>
              </div>
            </div>
          </div>
        </details>
      </div>

      <div class="go-row">
        <BusyButton class="btn go big" :busy-label="t('提交中…')" :disabled="!!why" :run="generate">
          {{ st.count > 1 ? t("生成 {count} 条", { count: st.count }) : t("生成") }}</BusyButton>
        <span class="summary">{{ why || summary }}</span>
      </div>
    </section>

    <aside class="tray">
      <div class="tray-head"><h2>{{ t("最近的结果") }}</h2><a class="btn small ghost" href="#/library">{{ t("全部作品") }}</a></div>
      <TakeList :jobs="tray" :ctx="{ onReuse: reuse }" :empty="(kind === 'image' ? t('生成的图片会出现在这里。') : t('生成的视频会出现在这里。')) + '\n' + t('渲染时这里会显示计时和进度。')" />
    </aside>
  </div>
</template>
