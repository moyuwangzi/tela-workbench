// 「高级设置」: the settings a job may change, shared by the create pages and the storyboard's shots.
import { api } from "./api";
import { t } from "./i18n";

export interface Adv {
  seed?: string | number;
  steps?: string | number;
  cfg?: string | number;
  negative?: string;
  guidance?: boolean;
  slg?: boolean;
  dials?: { name: string; strength: number }[];
  sampler?: string;
  shift?: string | number;
  spark?: string; // "" = as in the settings, on, off
  spark_keep?: string | number;
  ref_cache?: string;
  effort?: string; // how hard the AI thinks about the prompt, "" = its own default
}
const KEYS: (keyof Adv)[] = ["seed", "steps", "cfg", "negative", "guidance", "slg", "dials", "sampler", "shift", "spark",
  "spark_keep", "ref_cache", "effort"];

const isSet = (v: unknown) => (Array.isArray(v) ? v.length > 0 : v !== "" && v !== undefined && v !== null && v !== false);
/** only what is set, as the server keeps it for a shot (undefined = nothing) */
export function compact(a: Adv | undefined | null): Adv | undefined {
  const out = Object.fromEntries(KEYS.filter((k) => isSet(a?.[k])).map((k) => [k, a![k]]));
  return Object.keys(out).length ? (out as Adv) : undefined;
}
export const changed = (a: Adv | undefined | null) => Object.keys(compact(a) || {}).length;
/** the part of a job request that is not sent any other way */
export function tuningBody(a: Adv) {
  const num = (v: unknown) => (isSet(v) ? Number(v) : null);
  return { sampler: a.sampler || "", shift: num(a.shift), spark: a.spark || "", spark_keep: a.spark === "off" ? null : num(a.spark_keep),
    ref_cache: a.ref_cache || "", effort: a.effort || "" };
}

/** what a recipe renders with when nothing here is changed, and what can be changed */
export interface Tuning {
  steps: number; slot_steps: number; label: string; sampler: string; shift: number; samplers: string[];
  tunable: boolean; cfg: boolean; guidance: boolean; slg: boolean; spark: boolean; spark_always: boolean; ref_cache: boolean;
  speed: { spark: boolean; ref_cache: boolean };
}
export const tuningOf = (recipe: string) => api<Tuning>(`api/tuning/${encodeURIComponent(recipe)}`);

// ---------------------------------------------------------------- thinking effort
export interface EffortInfo {
  name: string; model: string;
  effort: { levels: string[]; default: string; switch: boolean; asked: boolean; why: string };
}
export const EFFORTS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
export function effortName(level: string, onOff = false): string {
  if (onOff) return level === "none" ? t("关闭思考") : t("开启思考");
  return ({ none: t("不思考"), minimal: t("极低"), low: t("低"), medium: t("中"), high: t("高"), xhigh: t("很高"), max: t("最高") } as Record<string, string>)[level] || level;
}
/** the level an AI uses for one picked with another AI: the closest it has (the server does the same) */
export function nearest(levels: string[], want: string): string {
  const w = EFFORTS.indexOf(want);
  if (w < 0) return "";
  let best = "", dist = Infinity;
  for (const l of levels) {
    if (l === "none" && want !== "none" && levels.length > 1) continue;
    const d = Math.abs(EFFORTS.indexOf(l) - w);
    if (d < dist) { best = l; dist = d; }
  }
  return best;
}
let asked: { at: number; p: Promise<EffortInfo> } | null = null;
/** the levels of the AI in use; asked once a minute at most */
export function effortInfo(): Promise<EffortInfo> {
  if (!asked || Date.now() - asked.at > 60_000) {
    const p = api<EffortInfo>("api/llm/effort");
    asked = { at: Date.now(), p };
    p.catch(() => { asked = null; });
  }
  return asked.p;
}
export const forgetEffort = () => { asked = null; };
