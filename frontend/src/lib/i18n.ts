// Interface language: 中文 (the source text in the code), English, Español.
// Every visible string is written in Chinese and looked up with t(); a missing entry shows the Chinese.
// Text that comes from the server (errors, recipe descriptions, job stages) goes through tr(), which also
// matches messages with values in them ("找不到模型文件 {0}") against the same dictionary.
// Changing the language reloads the page, so strings built once at start-up stay right: main.ts loads the
// dictionary first and only then imports the app.

export type LangId = "zh" | "en" | "es";
export const LANGS: { id: LangId; name: string; locale: string }[] = [
  { id: "zh", name: "中文", locale: "zh-CN" },
  { id: "en", name: "English", locale: "en-US" },
  { id: "es", name: "Español", locale: "es-ES" },
];
const KEY = "tela.lang";

function pick(): LangId {
  const saved = localStorage.getItem(KEY);
  const found = LANGS.find((l) => l.id === saved);
  if (found) return found.id;
  for (const want of navigator.languages || [navigator.language || ""]) {
    const base = String(want).toLowerCase().split("-")[0];
    const l = LANGS.find((x) => x.id === base);
    if (l) return l.id;
  }
  return "en";
}

export let LANG: LangId = pick();
export let LOCALE = LANGS.find((l) => l.id === LANG)!.locale;

type Dict = Record<string, string>;
let dict: Dict = {};
let patterns: { re: RegExp; names: string[]; out: string; fixed: number }[] | null = null;

/** Fetch the dictionary of the chosen language (none for Chinese). */
export async function loadDictionary(): Promise<void> {
  document.documentElement.lang = LOCALE;
  if (LANG === "zh") return;
  try {
    const r = await fetch(`static/i18n/${LANG}.json`, { cache: "no-cache" });
    useDictionary(r.ok ? await r.json() : {}, LANG);
  } catch { /* offline: Chinese it is */ }
}

/** Set the language and its dictionary directly (tests). */
export function useDictionary(d: Dict, lang: LangId): void {
  dict = d;
  LANG = lang;
  LOCALE = LANGS.find((l) => l.id === lang)!.locale;
  patterns = null;
}

export type Vars = Record<string, string | number>;

const fill = (s: string, vars?: Vars) => (!vars ? s : s
  // {n|item|items}: singular / plural by the number
  .replace(/\{(\w+)\|([^|{}]*)\|([^{}]*)\}/g, (m, k: string, one: string, many: string) =>
    (k in vars ? (Number(vars[k]) === 1 ? one : many) : m))
  .replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k]) : m)));

export function t(src: string, vars?: Vars): string {
  const s = dict[src];
  return fill(typeof s === "string" && s ? s : src, vars);
}

/** Server text: the exact entry, else a dictionary pattern with {0}… holes that matches it. */
export function tr<T extends string | null | undefined>(msg: T): T | string {
  if (LANG === "zh" || msg === null || msg === undefined || msg === "") return msg;
  const text = String(msg);
  if (dict[text]) return dict[text];
  if (!/[一-鿿]/.test(text)) return text;
  if (!patterns) {
    patterns = [];
    for (const [k, v] of Object.entries(dict)) {
      if (!/\{\d+\}/.test(k) || !v) continue;
      const names: string[] = [];
      const re = k.split(/(\{\d+\})/).map((part) => {
        const m = part.match(/^\{(\d+)\}$/);
        if (m) { names.push(m[1]); return "([\\s\\S]+?)"; }
        return part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      }).join("");
      patterns.push({ re: new RegExp(`^${re}$`), names, out: v, fixed: k.replace(/\{\d+\}/g, "").length });
    }
    patterns.sort((a, b) => b.fixed - a.fixed); // the most specific sentence wins
  }
  for (const p of patterns) {
    const m = text.match(p.re);
    if (m) {
      const vars: Vars = {};
      p.names.forEach((n, i) => { vars[n] = String(tr(m[i + 1])).replace(/、/g, t("、")); });
      return fill(p.out, vars);
    }
  }
  return text;
}

/** Translate every string in a server answer (recipes, engine info); ids and file names pass through. */
export function trDeep<T>(v: T): T {
  if (LANG === "zh") return v;
  if (typeof v === "string") return tr(v) as T;
  if (Array.isArray(v)) return v.map(trDeep) as T;
  if (v && typeof v === "object") {
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, trDeep(x)])) as T;
  }
  return v;
}

export function setLang(id: LangId): void {
  if (id === LANG) return;
  localStorage.setItem(KEY, id);
  location.reload();
}
