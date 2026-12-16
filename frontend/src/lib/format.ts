// Numbers as people read them: durations, ages, sizes; the frame and pixel rounding the server uses.
import { t, LOCALE } from "./i18n";

// durations read like people say them: "4.2 秒", "1:05" — not frame timecode
export function timecode(seconds: number | null | undefined): string {
  const s = Math.max(0, seconds || 0);
  if (s < 59.95) {
    const dec = new Intl.NumberFormat(LOCALE, { maximumFractionDigits: 1 });
    return t("{s} 秒", { s: dec.format(Math.round(s * 10) / 10) });
  }
  const r = Math.round(s);
  return `${Math.floor(r / 60)}:${String(r % 60).padStart(2, "0")}`;
}

/** a running clock: whole seconds */
export const clock = (seconds: number) => timecode(Math.floor(Math.max(0, seconds || 0)));

/** frames tela renders for a duration at 24 fps (17k + 5) */
export const framesFor = (s: number) => Math.max(1, Math.ceil((s * 24 - 5) / 17)) * 17 + 5;

export function ago(ts: number): string {
  const d = Date.now() / 1000 - ts;
  if (d < 60) return t("刚刚");
  if (d < 3600) return t("{v} 分钟前", { v: Math.floor(d / 60) });
  if (d < 86400) return t("{v} 小时前", { v: Math.floor(d / 3600) });
  return new Date(ts * 1000).toLocaleDateString(LOCALE);
}

/** file sizes: KB / MB / GB */
export function bytes(n: number): string {
  if (n <= 0) return "0 KB";
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + " GB";
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  return Math.max(1, Math.round(n / 1024)) + " KB";
}

// Same as media.SizeShort: a video level set by its short side (MiniMax-H3's 768p, 2K = 1440p), the long
// side rounded down to a multiple of 32.
export function sizeShort(aw: number, ah: number, short: number): [number, number] {
  const long = (r: number) => Math.max(short, Math.floor(short * r / 32) * 32);
  return aw >= ah ? [long(aw / ah), short] : [short, long(ah / aw)];
}

// Same rounding as media.SizeFor on the server: multiples of 32 near the pixel budget (in megapixels),
// keeping the aspect ratio closest, the long side at most `cap` when given.
export function sizeFor(aw: number, ah: number, mp: number, cap: number | null = null): [number, number] {
  let w = Math.sqrt(mp * 1e6 * aw / ah), hh = w * ah / aw;
  if (cap && Math.max(w, hh) > cap) { const k = cap / Math.max(w, hh); w *= k; hh *= k; }
  const r32 = (v: number, f: (x: number) => number) => Math.max(256, f(v / 32) * 32);
  let best: [number, number] | null = null, score = Infinity;
  for (const cw of [r32(w, Math.floor), r32(w, Math.ceil)]) for (const ch of [r32(hh, Math.floor), r32(hh, Math.ceil)]) {
    if (cap && Math.max(cw, ch) > cap) continue;
    const sc = Math.abs(Math.log(cw / ch / (aw / ah))) + 0.3 * Math.abs(Math.log(cw * ch / (w * hh)));
    if (sc < score) { score = sc; best = [cw, ch]; }
  }
  return best || [r32(w, Math.round), r32(hh, Math.round)];
}

export const two = (n: number) => String(n).padStart(2, "0");
export const uid = () => Math.random().toString(36).slice(2, 8);

/** move item `from` to position `to` in place; false when nothing moved */
export function moveItem<T>(arr: T[], from: number, to: number): boolean {
  if (from === to || to < 0 || to >= arr.length) return false;
  arr.splice(to, 0, arr.splice(from, 1)[0]);
  return true;
}

/** a files/… URL from a stored ref ("u:name", "o:name", "d:name") */
export function srcUrl(src: string): string {
  const [p, name] = src.split(":");
  return ({ u: "files/uploads/", o: "files/outputs/", d: "files/derived/" } as Record<string, string>)[p] + name;
}
