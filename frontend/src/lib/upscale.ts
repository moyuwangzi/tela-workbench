// How much to upscale: factors (1.5× … 4×), and which upscalers can do each. Read from /api/engine at most
// once a minute; the chosen factor is remembered in this browser.
import { api } from "./api";
import { t, trDeep } from "./i18n";

// video_only: cannot take a still; max_side: the longest edge it makes (TaoMate-RefVSR: 2K)
export interface Upscaler { id: string; label: string; text: string; scales: number[]; video_only?: boolean; max_side?: number }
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

/** why an upscaler cannot take a take at a factor ("" = it can) */
export function unfit(u: Upscaler, job: SizedJob | null, scale: number): string {
  if (!u.scales.includes(scale)) return t("只能放大 {list}", { list: u.scales.map(fmtScale).join(" / ") });
  if (u.video_only && job?.kind === "image") return t("只能放大视频");
  if (u.max_side && job?.width && job.height && Math.max(job.width, job.height) * scale > u.max_side + 0.5) {
    return t("最大放大到长边 {n}，这个作品太大", { n: u.max_side });
  }
  return "";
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
