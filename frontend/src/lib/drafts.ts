// The create page keeps one draft per recipe in this browser. Its materials point at uploads by ref.
import type { Media } from "./types";

export const DRAFT_KEY = "tela.create.v1";

export interface Draft {
  recipe: string;
  inputs: Record<string, Media[]>;
  idea: string;
  prompt: string;
  problems: string[] | null;
  aspect: string;
  quality: string;
  seconds: number;
  sound: string;
  count: number;
  seed: string | number;
  steps: string | number;
  cfg: string | number;
  negative: string;
  video_start: number | string;
  finish: string;
  upscale: number;
  control_mode?: string;
  control_strength?: string;
  guidance?: boolean;
  slg?: boolean;
  dials?: { name: string; strength: number }[];
  pinJob?: string | null;
  // 改图 / 局部重绘: 改动幅度 (1 = free), the painted mask, 细节放大重画
  strength?: number;
  mask?: Media | null;
  facefix?: boolean;
}
// _last: the recipe open last (before 视频 and 图片 were two pages); _last_video / _last_image: per page
export type Drafts = Record<string, Draft> & { _last?: string; _last_video?: string; _last_image?: string };

export function loadDrafts(): Drafts {
  try { return JSON.parse(localStorage.getItem(DRAFT_KEY) || "null") || {}; } catch { return {}; }
}

export function saveDrafts(d: Drafts): void {
  localStorage.setItem(DRAFT_KEY, JSON.stringify(d));
}

/** deleted uploads: drop them from every draft so its cards don't break */
export function forgetInDrafts(names: string[]): void {
  const gone = new Set(names.map((n) => "u:" + n));
  let drafts: Record<string, unknown>;
  try { drafts = JSON.parse(localStorage.getItem(DRAFT_KEY) || "null") || {}; } catch { return; }
  for (const st of Object.values(drafts)) {
    if (!st || typeof st !== "object" || !("inputs" in st)) continue;
    const inputs = (st as Draft).inputs || {};
    for (const k of Object.keys(inputs)) inputs[k] = (inputs[k] || []).filter((m) => !gone.has(m.ref));
  }
  localStorage.setItem(DRAFT_KEY, JSON.stringify(drafts));
}
