// Checks the en / es dictionaries (public/static/i18n, the source of truth) against the code.
//   npm run i18n:check             exit 1 on a problem
//   npm run i18n:check -- --server also list the server messages that would show in Chinese
// Problems: a t("…") in src/ or a Chinese text of internal/recipes/recipes.json without a translation, or a
// {placeholder} in a translation that its Chinese key does not have.
// Warnings (not problems): Chinese messages in the Go code that no entry matches. The browser translates
// server text with tr(): the exact entry, or an entry with {0}… holes (a Go %v / %d / %s fills a hole).
// Prompt text for the AI (internal/prompts), API field checks ("seconds 要在 …") and pieces glued to other
// text are skipped.
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";

const ROOT = new URL("..", import.meta.url).pathname;
const REPO = join(ROOT, "..");
const CJK = /[\u4e00-\u9fff]/;
const LANGS = ["en", "es"];

function files(dir, re) {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n);
    return statSync(p).isDirectory() ? files(p, re) : re.test(n) ? [p] : [];
  });
}

// t("…") / t('…') with a literal first argument; not obj.t( or at(
const CALL = /(?<![\w$.])t\(\s*("(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*')/g;
const unquote = (lit) => (lit[0] === '"' ? JSON.parse(lit) : JSON.parse(`"${lit.slice(1, -1).replace(/\\'/g, "'").replace(/"/g, '\\"')}"`));
/** placeholders: {name} and {n|one|other} -> name, n */
const holes = (s) => new Set([...s.matchAll(/\{(\w+)(?:\|[^{}]*)?\}/g)].map((m) => m[1]));

export function usedKeys(srcDir = join(ROOT, "src")) {
  const keys = new Map(); // key -> first place it is used
  for (const f of files(srcDir, /^(?!.*\.test\.ts$).*\.(ts|vue)$/)) {
    if (f.endsWith(join("lib", "i18n.ts"))) continue;
    const text = readFileSync(f, "utf8");
    for (const m of text.matchAll(CALL)) {
      const key = unquote(m[1]);
      const line = text.slice(0, m.index).split("\n").length;
      if (!keys.has(key)) keys.set(key, `${relative(ROOT, f)}:${line}`);
    }
  }
  return keys;
}

/** every Chinese text of the recipes (names, descriptions, slot labels, guides, prompt skeletons) */
export function recipeKeys(path = join(REPO, "internal/recipes/recipes.json")) {
  const keys = new Map();
  (function walk(v, at) {
    if (typeof v === "string") { if (CJK.test(v) && !keys.has(v)) keys.set(v, `recipes.json ${at}`); }
    else if (v && typeof v === "object") for (const [k, x] of Object.entries(v)) walk(x, `${at}.${k}`);
  })(JSON.parse(readFileSync(path, "utf8")), "");
  return keys;
}

/** the names and descriptions of the looks (internal/skills/builtin) */
export function skillKeys(dir = join(REPO, "internal/skills/builtin")) {
  const keys = new Map();
  for (const f of files(dir, /\.md$/)) {
    for (const m of readFileSync(f, "utf8").matchAll(/^(?:name|about): *(.+)$/gm)) keys.set(m[1].trim(), relative(REPO, f));
  }
  return keys;
}

const goUnquote = (body) => body.replace(/\\(x[0-9a-fA-F]{2}|u[0-9a-fA-F]{4}|.)/g, (_, e) =>
  e[0] === "x" || e[0] === "u" ? String.fromCharCode(parseInt(e.slice(1), 16)) : ({ n: "\n", t: "\t", r: "\r" })[e] ?? e);
/** a Go format with each verb as a sample value, the way the browser receives it */
export const goSample = (s) => s.replace(/%%/g, "\0").replace(/%[-+# 0]*\d*(?:\.\d+)?[vsdqgfxT]/g, "X").replace(/\0/g, "%");
/** API field checks ("seconds 要在 …", "%q 只能是 …") and pieces glued to other text: not whole messages */
const notAMessage = (s) => /^(%[qs][\w.]*|[a-z_][\w.]*)\s/.test(s) || /^[\s·：、」（）]|[「（：\s]$/.test(s) || s.length < 2
  || /\.zip$/.test(s); // download file names

/** Chinese string literals of the Go code that the browser may show (see the header) */
export function serverMessages(dir = join(REPO, "internal")) {
  const out = new Map();
  for (const f of files(dir, /^(?!.*_test\.go$).*\.go$/)) {
    if (f.includes(join("internal", "prompts"))) continue;
    if (f.includes(join("internal", "desktop"))) continue; // the tray's own texts (desktop/i18n.go), never in the page
    const text = readFileSync(f, "utf8");
    // a run of literals joined with + is one message
    for (const m of text.matchAll(/"(?:[^"\\\n]|\\.)*"(?:\s*\+\s*"(?:[^"\\\n]|\\.)*")*/g)) {
      const s = [...m[0].matchAll(/"((?:[^"\\\n]|\\.)*)"/g)].map((x) => goUnquote(x[1])).join("");
      if (!CJK.test(s) || notAMessage(s) || out.has(s)) continue;
      out.set(s, `${relative(REPO, f)}:${text.slice(0, m.index).split("\n").length}`);
    }
  }
  return out;
}

/** what tr() in the browser would find for a server message: the exact entry or a {0}… pattern */
export function matcher(dict) {
  const patterns = Object.keys(dict).filter((k) => /\{\d+\}/.test(k)).map((k) => new RegExp(`^${k.split(/(\{\d+\})/)
    .map((part) => (/^\{\d+\}$/.test(part) ? "([\\s\\S]+?)" : part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))).join("")}$`));
  return (msg) => msg in dict || patterns.some((re) => re.test(msg));
}

export function check(keys, dicts) {
  const problems = [];
  for (const [lang, dict] of Object.entries(dicts)) {
    for (const [key, where] of keys) {
      if (!(key in dict)) problems.push(`${lang}: no translation for ${JSON.stringify(key)} (${where})`);
    }
    for (const [key, value] of Object.entries(dict)) {
      if (typeof value !== "string") { problems.push(`${lang}: ${JSON.stringify(key)} is not a string`); continue; }
      const have = holes(key);
      for (const h of holes(value)) if (!have.has(h)) problems.push(`${lang}: {${h}} in the translation of ${JSON.stringify(key)} is not in the key`);
    }
  }
  return problems;
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const dicts = Object.fromEntries(LANGS.map((l) => [l, JSON.parse(readFileSync(join(ROOT, `public/static/i18n/${l}.json`), "utf8"))]));
  const page = usedKeys(), recipes = recipeKeys(), skills = skillKeys();
  const problems = check(new Map([...page, ...recipes, ...skills]), dicts);
  for (const p of problems) console.log(p);
  const known = matcher(dicts.en);
  const server = [...serverMessages()].filter(([s]) => !known(goSample(s)));
  if (process.argv.includes("--server")) for (const [s, where] of server) console.log(`server, no entry: ${JSON.stringify(s)} (${where})`);
  console.log(`${page.size} strings in the page, ${recipes.size} in the recipes; ${LANGS.map((l) => `${l} ${Object.keys(dicts[l]).length}`).join(", ")} entries: `
    + (problems.length ? `${problems.length} problem(s)` : "all translated")
    + (server.length ? `; ${server.length} server message(s) without an entry (--server lists them)` : ""));
  process.exit(problems.length ? 1 : 0);
}
