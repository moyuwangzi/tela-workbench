// How much to upscale: one row of factors (1.5× … 4×), each with the size it gives.
// The models listed under it follow the factor: one that can't do it is greyed out and says what it can do.
import { api, h, clear } from "./core.js";
import { t, trDeep } from "./i18n.js";

const KEY = "tela.upscale";
let cache = null;

/** {upscalers:[{id,label,text,scales}], scales:[…], maxSide:{video,image}} from /api/engine, fetched once a minute */
export async function upscaleInfo() {
  if (!cache || Date.now() - cache.at > 60000) {
    const a = trDeep((await api("api/engine")).available);
    cache = { at: Date.now(), upscalers: a.upscalers || [], scales: a.upscale_scales || [1.5, 2, 3, 4],
      maxSide: a.upscale_max_side || { video: 4096, image: 8192 } };
  }
  return cache;
}

export const fmtScale = (s) => `${+s}×`;

export function savedScale() {
  const v = parseFloat(localStorage.getItem(KEY) || "2");
  return Number.isFinite(v) ? v : 2;
}

export function rememberScale(s) { try { localStorage.setItem(KEY, String(s)); } catch { /* private mode */ } }

export function targetSize(w, ht, s) {
  const even = (n) => { n = Math.round(n); return n - (n % 2); };
  return [even(w * s), even(ht * s)];
}

/** the factors that fit a take (a video up to 4K, a still up to 8K) */
export function fitting(info, job) {
  if (!job || !job.width || !job.height) return info.scales;
  const limit = info.maxSide[job.kind === "image" ? "image" : "video"];
  return info.scales.filter((s) => Math.max(job.width, job.height) * s <= limit + 0.5);
}

/** default: the remembered factor if it fits, else the largest that does */
export function pickScale(info, job) {
  const ok = fitting(info, job);
  const want = savedScale();
  return ok.includes(want) ? want : (ok.filter((s) => s <= want).pop() ?? ok[0] ?? null);
}

/** segmented factor row; `job` (width/height/kind) adds the resulting size under each factor */
export function scaleRow(info, job, value, onPick) {
  const ok = fitting(info, job);
  const limit = job && job.kind === "image" ? "8K" : "4K";
  return h("div.seg.scale-seg", { role: "radiogroup", "aria-label": t("放大倍数") }, info.scales.map((s) => {
    const fits = ok.includes(s);
    const size = job && job.width ? targetSize(job.width, job.height, s).join("×") : "";
    return h("button" + (s === value ? ".on" : ""), { type: "button", role: "radio", "aria-checked": s === value ? "true" : "false",
      disabled: !fits, title: fits ? (size ? t("放大到 {size}", { size }) : "") : t("超过 {limit}", { limit }),
      onclick: () => { rememberScale(s); onPick(s); } },
    h("b", fmtScale(s)), size ? h("small", size) : null);
  }));
}

/** the models for one factor: the first that can do it is the recommended one */
export function modelList(info, scale, onPick, { selected = null } = {}) {
  const first = info.upscalers.find((u) => u.scales.includes(scale));
  return info.upscalers.map((u) => {
    const can = u.scales.includes(scale);
    const on = selected ? selected === u.id : false;
    return h("button.btn" + (on ? ".go" : ""), { type: "button", disabled: !can,
      style: { justifyContent: "flex-start", height: "auto", padding: "10px 12px" },
      onclick: () => onPick(u) },
    h("div", { style: { textAlign: "left" } },
      h("b", u.label + (u === first ? t("（推荐）") : "")),
      h("div.hint", can ? u.text : t("只能放大 {list}", { list: u.scales.map(fmtScale).join(" / ") }))));
  });
}

/** a little block: factor row + model list, redrawn when the factor changes */
export function upscalePanel(info, job, { onModel, selected = null } = {}) {
  let scale = pickScale(info, job);
  const box = h("div.upscale-panel");
  const draw = () => {
    if (scale == null) { clear(box, h("p.hint", t("已经够大了，不需要再放大"))); return; }
    clear(box, scaleRow(info, job, scale, (s) => { scale = s; draw(); }),
      info.upscalers.length ? h("div.upscale-models", modelList(info, scale, (u) => onModel(u, scale), { selected: selected && selected() }))
        : h("p.hint", t("没有放大模型")));
  };
  draw();
  return { el: box, scale: () => scale, redraw: draw };
}

