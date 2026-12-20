<script setup lang="ts">
// 局部重绘: paint over the original where it should be redrawn. The strokes are kept as lines (undo just
// redraws them) on a working canvas of at most 2048 px; 保存 scales the mask to the original's size, white =
// redraw, black = keep, and hands back the saved mask (d:mask_….png).
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import BusyButton from "../components/BusyButton.vue";
import Seg from "../components/Seg.vue";
import { api, errText } from "../lib/api";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { Media } from "../lib/types";

const props = defineProps<{ src: string; width: number; height: number; mask?: string | null }>();
const emit = defineEmits<{ done: [m?: Media] }>();

const WORK = 2048;
const scale = Math.min(1, WORK / Math.max(props.width, props.height));
const W = Math.max(8, Math.round(props.width * scale)), H = Math.max(8, Math.round(props.height * scale));

interface Stroke { erase: boolean; size: number; pts: [number, number][] }
const strokes: Stroke[] = [];
const count = ref(0); // strokes.length, for the buttons
const mode = ref<"paint" | "erase">("paint");
const size = ref(6); // % of the long side
const view = ref<HTMLCanvasElement>();
let mask: HTMLCanvasElement; // white on black, what is saved
let base: HTMLImageElement | null = null; // a mask painted before, under the new strokes
const cursor = ref<{ x: number; y: number; d: number } | null>(null);

const brushPx = () => (size.value / 100) * Math.max(W, H);

function line(ctx: CanvasRenderingContext2D, s: Stroke, color: string, from = 0) {
  ctx.save();
  ctx.lineCap = ctx.lineJoin = "round";
  ctx.lineWidth = s.size;
  ctx.strokeStyle = ctx.fillStyle = color;
  ctx.globalCompositeOperation = s.erase && color !== "#000" ? "destination-out" : "source-over";
  const p = s.pts;
  if (p.length === 1 || from >= p.length - 1) {
    const [x, y] = p[p.length - 1];
    ctx.beginPath(); ctx.arc(x, y, s.size / 2, 0, Math.PI * 2); ctx.fill();
  } else {
    ctx.beginPath(); ctx.moveTo(...p[Math.max(0, from)]);
    for (let i = Math.max(1, from + 1); i < p.length; i++) ctx.lineTo(...p[i]);
    ctx.stroke();
  }
  ctx.restore();
}
// one stroke on both canvases: the mask (white, or black to erase) and the tinted view
function draw(s: Stroke, from = 0) {
  line(mask.getContext("2d")!, s, s.erase ? "#000" : "#fff", from);
  line(view.value!.getContext("2d")!, s, "rgb(255, 64, 96)", from); // see-through by CSS: overlaps stay even
}
function redraw() {
  const m = mask.getContext("2d")!, v = view.value!.getContext("2d")!;
  m.fillStyle = "#000"; m.fillRect(0, 0, W, H);
  v.clearRect(0, 0, W, H);
  if (base) {
    m.drawImage(base, 0, 0, W, H);
    // the earlier mask, tinted: its brightness becomes the overlay's opacity
    const d = m.getImageData(0, 0, W, H), o = v.createImageData(W, H);
    for (let i = 0; i < d.data.length; i += 4) {
      o.data[i] = 255; o.data[i + 1] = 64; o.data[i + 2] = 96; o.data[i + 3] = d.data[i];
    }
    v.putImageData(o, 0, 0);
  }
  for (const s of strokes) draw(s);
  count.value = strokes.length;
}

let cur: Stroke | null = null;
function at(e: PointerEvent): [number, number] {
  const r = view.value!.getBoundingClientRect();
  return [((e.clientX - r.left) / r.width) * W, ((e.clientY - r.top) / r.height) * H];
}
function down(e: PointerEvent) {
  if (e.button !== 0) return;
  view.value!.setPointerCapture(e.pointerId);
  cur = { erase: mode.value === "erase", size: brushPx(), pts: [at(e)] };
  strokes.push(cur);
  draw(cur);
  count.value = strokes.length;
}
function move(e: PointerEvent) {
  const r = view.value!.getBoundingClientRect();
  cursor.value = { x: e.clientX - r.left, y: e.clientY - r.top, d: (brushPx() / W) * r.width };
  if (!cur) return;
  cur.pts.push(at(e));
  draw(cur, cur.pts.length - 2);
}
function up() { cur = null; }
function undo() { strokes.pop(); redraw(); }
function clear() { strokes.length = 0; base = null; redraw(); }
function key(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") { e.preventDefault(); undo(); }
}

onMounted(async () => {
  mask = document.createElement("canvas");
  mask.width = W; mask.height = H;
  view.value!.width = W; view.value!.height = H;
  if (props.mask) {
    const img = new Image();
    img.src = props.mask;
    try { await img.decode(); base = img; } catch { /* start blank */ }
  }
  redraw();
  window.addEventListener("keydown", key);
});
onBeforeUnmount(() => window.removeEventListener("keydown", key));

const empty = computed(() => count.value === 0 && !base);
async function save() {
  const d = mask.getContext("2d")!.getImageData(0, 0, W, H).data;
  let any = false;
  for (let i = 0; i < d.length && !any; i += 4) any = d[i] > 127;
  if (!any) { toast(t("先涂出要重画的地方"), true); return; }
  const out = document.createElement("canvas");
  out.width = props.width; out.height = props.height;
  const o = out.getContext("2d")!;
  o.fillStyle = "#000"; o.fillRect(0, 0, out.width, out.height);
  o.imageSmoothingQuality = "high";
  o.drawImage(mask, 0, 0, out.width, out.height);
  const blob = await new Promise<Blob | null>((res) => out.toBlob(res, "image/png"));
  if (!blob) { toast(t("遮罩保存失败"), true); return; }
  try { emit("done", await api<Media>("api/masks", { body: blob })); } catch (e) { toast(errText(e), true); }
}
</script>

<template>
  <AppDialog :title="t('涂出要重画的地方')" wide @close="emit('done')">
    <template #actions>
      <BusyButton class="btn go" :busy-label="t('保存中…')" :disabled="empty" :run="save">{{ t("用这个遮罩") }}</BusyButton>
    </template>
    <div class="mask-tools">
      <Seg v-model="mode" :options="[['paint', t('涂')], ['erase', t('擦')]]" :label="t('画笔')" />
      <label class="mask-size">{{ t("笔刷") }}<input v-model.number="size" type="range" min="1" max="20" step="0.5" :aria-label="t('笔刷大小')" /></label>
      <button class="btn small" type="button" :disabled="!count" @click="undo">{{ t("撤销") }}</button>
      <button class="btn small" type="button" :disabled="empty" @click="clear">{{ t("全部清掉") }}</button>
      <span class="hint">{{ t("涂到的地方会重画，其余保持原样。涂得比要改的东西稍大一点，边缘会自然过渡。") }}</span>
    </div>
    <div class="mask-stage" :style="{ aspectRatio: `${width} / ${height}`, width: `min(100%, calc(68vh * ${width / height}))` }">
      <img :src="src" alt="" draggable="false" />
      <canvas ref="view" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up"
        @pointerleave="cursor = null"></canvas>
      <i v-if="cursor" class="mask-cursor" :style="{ left: `${cursor.x}px`, top: `${cursor.y}px`, width: `${cursor.d}px`, height: `${cursor.d}px` }"></i>
    </div>
  </AppDialog>
</template>

<style scoped>
.mask-tools { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin-bottom: 10px; }
.mask-tools .hint { flex: 1 1 260px; margin: 0; }
.mask-size { display: flex; align-items: center; gap: 6px; font-size: 13px; }
.mask-stage { position: relative; margin: 0 auto; overflow: hidden; border-radius: 8px;
  background: var(--panel-2, #111); touch-action: none; }
.mask-stage img, .mask-stage canvas { position: absolute; inset: 0; width: 100%; height: 100%; display: block; user-select: none; }
.mask-stage canvas { cursor: none; opacity: 0.55; }
.mask-cursor { position: absolute; transform: translate(-50%, -50%); border: 1.5px solid #fff; border-radius: 50%;
  box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.6); pointer-events: none; }
</style>
