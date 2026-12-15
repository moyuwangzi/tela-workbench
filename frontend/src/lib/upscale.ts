// How much to upscale: factors (1.5× … 4×), and which upscalers can do each. Read from /api/engine at most
// once a minute; the chosen factor is remembered in this browser.
import { api } from "./api";
import { trDeep } from "./i18n";

export interface Upscaler { id: string; label: string; text: string; scales: number[] }
export interface UpscaleInfo { at: number; upscalers: Upscaler[]; scales: number[]; maxSide: { video: number; image: number } }
interface SizedJob { width?: number; height?: number; kind?: string }

const KEY = "tela.upscale";
let cache: UpscaleInfo | null = null;

export async function upscaleInfo(): Promise<UpscaleInfo> {
  if (!cache || Date.now() - cache.at > 60000) {
    const a = trDeep((await api("api/engine")).available);
    cache = { at: Date.now(), upscalers: a.upscalers || [], scales: a.upscale_scales || [1.5, 2, 3, 4],
      maxSide: a.upscale_max_side || { video: 4096, image: 8192 } };
  }
  return cache;
}

export const fmtScale = (s: number) => `${+s}×`;

export function savedScale(): number {
  const v = parseFloat(localStorage.getItem(KEY) || "2");
  return Number.isFinite(v) ? v : 2;
}

export function rememberScale(s: number): void {
  try { localStorage.setItem(KEY, String(s)); } catch { /* private mode */ }
}

export function targetSize(w: number, h: number, s: number): [number, number] {
  const even = (n: number) => { n = Math.round(n); return n - (n % 2); };
  return [even(w * s), even(h * s)];
}

/** the factors that fit a take (a video up to 4K, a still up to 8K) */
export function fitting(info: UpscaleInfo, job: SizedJob | null): number[] {
  if (!job || !job.width || !job.height) return info.scales;
  const limit = info.maxSide[job.kind === "image" ? "image" : "video"];
  return info.scales.filter((s) => Math.max(job.width!, job.height!) * s <= limit + 0.5);
}

/** default: the remembered factor if it fits, else the largest that does */
export function pickScale(info: UpscaleInfo, job: SizedJob | null): number | null {
  const ok = fitting(info, job);
  const want = savedScale();
  return ok.includes(want) ? want : (ok.filter((s) => s <= want).pop() ?? ok[0] ?? null);
}
