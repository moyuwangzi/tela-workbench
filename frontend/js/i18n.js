// Interface language: 中文 (the source text in the code), English, Español.
// Every visible string is written in Chinese and looked up with t(); a missing entry shows the Chinese.
// Text that comes from the server (errors, recipe descriptions, job stages) goes through tr(), which also
// matches messages with values in them ("找不到模型文件 {0}") against the same dictionary.
// Changing the language reloads the page, so strings built once at start-up stay right.

export const LANGS = [
  { id: "zh", name: "中文", locale: "zh-CN" },
  { id: "en", name: "English", locale: "en-US" },
  { id: "es", name: "Español", locale: "es-ES" },
];
const KEY = "tela.lang";

function pick() {
  const saved = localStorage.getItem(KEY);
  if (LANGS.some((l) => l.id === saved)) return saved;
  for (const want of navigator.languages || [navigator.language || ""]) {
    const base = String(want).toLowerCase().split("-")[0];
    if (LANGS.some((l) => l.id === base)) return base;
  }
  return "en";
}

export const LANG = pick();
export const LOCALE = LANGS.find((l) => l.id === LANG).locale;
document.documentElement.lang = LOCALE;

// top-level await: every module that imports t() waits until the dictionary is in
const dict = LANG === "zh" ? {} : await fetch(`static/i18n/${LANG}.json`, { cache: "no-cache" })
  .then((r) => (r.ok ? r.json() : {})).catch(() => ({}));

const fill = (s, vars) => (!vars ? s : s
  // {n|item|items}: singular / plural by the number
  .replace(/\{(\w+)\|([^|{}]*)\|([^{}]*)\}/g, (m, k, one, many) => (k in vars ? (Number(vars[k]) === 1 ? one : many) : m))
  .replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m)));

export function t(src, vars) {
  const s = dict[src];
  return fill(typeof s === "string" && s ? s : src, vars);
}

// server text: exact entry, else a dictionary pattern with {0}… holes that matches it
let patterns = null;
export function tr(msg) {
  if (LANG === "zh" || msg === null || msg === undefined || msg === "") return msg;
  msg = String(msg);
  if (dict[msg]) return dict[msg];
  if (!/[一-鿿]/.test(msg)) return msg;
  if (!patterns) {
    patterns = [];
    for (const [k, v] of Object.entries(dict)) {
      if (!/\{\d+\}/.test(k) || !v) continue;
      const names = [];
      const re = k.split(/(\{\d+\})/).map((part) => {
        const m = part.match(/^\{(\d+)\}$/);
        if (m) { names.push(m[1]); return "([\\s\\S]+?)"; }
        return part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      }).join("");
      patterns.push({ re: new RegExp(`^${re}$`), names, out: v, fixed: k.replace(/\{\d+\}/g, "").length });
    }
    patterns.sort((a, b) => b.fixed - a.fixed);   // the most specific sentence wins
  }
  for (const p of patterns) {
    const m = msg.match(p.re);
    if (m) {
      const vars = {};
      p.names.forEach((n, i) => { vars[n] = tr(m[i + 1]).replace(/、/g, t("、")); });
      return fill(p.out, vars);
    }
  }
  return msg;
}

// translate every string in a server response (recipes, engine info); ids and file names have no Chinese and pass through
export function trDeep(v) {
  if (LANG === "zh") return v;
  if (typeof v === "string") return tr(v);
  if (Array.isArray(v)) return v.map(trDeep);
  if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, trDeep(x)]));
  return v;
}

export function setLang(id) {
  if (id === LANG) return;
  localStorage.setItem(KEY, id);
  location.reload();
}
