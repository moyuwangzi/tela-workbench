import { t, tr, trDeep, LANG, LOCALE } from "./i18n.js";
// Shared plumbing: API calls (always relative URLs, so the Jupyter proxy path keeps working),
// a tiny DOM builder, toasts, timecode formatting and the job poller every view subscribes to.

export async function api(path, { method, body, signal } = {}) {
  const opts = { method: method || (body !== undefined ? "POST" : "GET"), signal, headers: { "X-UI-Lang": LANG } };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const r = await fetch(path.replace(/^\//, ""), opts);
  const text = await r.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!r.ok) {
    let msg = data && data.detail ? data.detail : t("请求失败（{status}）", { status: r.status });
    if (Array.isArray(msg)) msg = msg.map((d) => d.msg).join(t("；"));
    throw new Error(tr(msg));
  }
  return data;
}

// Long LLM work runs as a server task; poll it so each request stays short.
export async function runTask(start, onTick) {
  const { task } = await start;
  const t0 = Date.now();
  for (;;) {
    await sleep(1500);
    const task_ = await api(`api/tasks/${task}`);
    onTick && onTick((Date.now() - t0) / 1000);
    if (task_.status === "done") return task_.result;
    if (task_.status === "failed") throw new Error(tr(task_.error) || t("AI 任务失败"));
  }
}

// 「分块上传」 (Settings › 上传方式, kept in this browser): files over CHUNK go up in pieces, because a proxy
// in front (e.g. a JupyterHub site's gateway) may answer 413 to any single request above a few MB. Each piece
// is PUT in order (and retried), then the real endpoint is called with the pieces' id instead of the file.
// Off (the default), every file goes up in one request.
const CHUNK = 5 * 1024 * 1024;
const CHUNKED_KEY = "tela.chunkedUpload";
export const uploadSettings = {
  get chunked() { return localStorage.getItem(CHUNKED_KEY) === "1"; },
  set chunked(on) { localStorage.setItem(CHUNKED_KEY, on ? "1" : "0"); },
};

function xhrSend(method, url, body, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, url);
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress && onProgress(e.loaded, e.total);
    xhr.onload = () => {
      let data = {};
      try { data = JSON.parse(xhr.responseText); } catch { /* not JSON */ }
      if (xhr.status >= 200 && xhr.status < 300) resolve(data);
      else {
        const err = new Error(tr(data.detail) || (xhr.status === 413
          ? t("文件太大，被网关拒绝（413）。到「设置 › 上传方式」打开「分块上传」再试。")
          : t("上传失败（{status}）", { status: xhr.status })));
        err.status = xhr.status;
        reject(err);
      }
    };
    xhr.onerror = () => reject(Object.assign(new Error(t("上传中断，检查网络后再试")), { status: 0 }));
    xhr.send(body);
  });
}

export async function upload(file, onProgress, url = "api/upload") {
  const fd = new FormData();
  if (!uploadSettings.chunked || file.size <= CHUNK) {
    fd.append("file", file);
    return xhrSend("POST", url, fd, (loaded, total) => onProgress && onProgress(loaded / total));
  }
  const id = Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, "0")).join("");
  for (let offset = 0; offset < file.size; offset += CHUNK) {
    const piece = file.slice(offset, offset + CHUNK);
    for (let attempt = 1; ; attempt++) {
      try {
        await xhrSend("PUT", `api/chunks/${id}?offset=${offset}`, piece,
          (loaded) => onProgress && onProgress(Math.min(0.999, (offset + loaded) / file.size)));
        break;
      } catch (e) {
        // a dropped connection or a busy gateway: try the same piece again (the server replaces it)
        if (attempt >= 3 || (e.status >= 400 && e.status < 500 && e.status !== 408 && e.status !== 429)) throw e;
        await sleep(1000 * attempt);
      }
    }
  }
  onProgress && onProgress(1);
  fd.append("chunks", id);
  fd.append("filename", file.name);
  return xhrSend("POST", url, fd);
}

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// h("div.a.b", {onclick, ...attrs}, ...children)
// Small icons for buttons and overlays, drawn rather than typed: a "×", "⤢", "⋯" or "▶" glyph sits wherever
// its font puts it (Figtree's × is about a pixel high, and it has no ⤢ or ⋯, so those come from a fallback
// font), while a drawn one fills its box and is centred by the button's grid / flex. The play triangle sits a
// little right of its box's middle, so it looks centred by its weight rather than by its bounding box.
const GLYPHS = {
  x: '<svg viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M1.5 1.5l7 7M8.5 1.5l-7 7"/></svg>',
  expand: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M9.5 2.5h4v4M13.5 2.5l-4 4M6.5 13.5h-4v-4M2.5 13.5l4-4"/></svg>',
  more: '<svg viewBox="0 0 16 16" fill="currentColor"><circle cx="3" cy="8" r="1.5"/><circle cx="8" cy="8" r="1.5"/><circle cx="13" cy="8" r="1.5"/></svg>',
  play: '<svg viewBox="0 0 16 16" fill="currentColor"><path d="M4.5 2.5v11L13 8z"/></svg>',
  star: '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M8 1.8l1.9 3.9 4.3.6-3.1 3 .7 4.3L8 11.6l-3.8 2 .7-4.3-3.1-3 4.3-.6z"/></svg>',
  starred: '<svg viewBox="0 0 16 16" fill="currentColor" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M8 1.8l1.9 3.9 4.3.6-3.1 3 .7 4.3L8 11.6l-3.8 2 .7-4.3-3.1-3 4.3-.6z"/></svg>',
};

export function glyph(name) {
  const el = document.createElement("span");
  el.className = `glyph glyph-${name}`;
  el.setAttribute("aria-hidden", "true");
  el.innerHTML = GLYPHS[name];
  return el;
}

export const xIcon = () => glyph("x");

export function h(sel, attrs, ...kids) {
  const [tag, ...cls] = sel.split(".");
  const el = document.createElement(tag || "div");
  if (cls.length) el.className = cls.join(" ");
  if (attrs && (typeof attrs !== "object" || attrs instanceof Node || Array.isArray(attrs))) {
    kids.unshift(attrs);
    attrs = null;
  }
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "style" && typeof v === "object") {
      for (const [sk, sv] of Object.entries(v)) sk.startsWith("--") ? el.style.setProperty(sk, sv) : (el.style[sk] = sv);
    }
    else if (k === "class") el.className += (el.className ? " " : "") + v;
    else if (k === "value" || (k in el && typeof v !== "string")) el[k] = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  append(el, kids);
  return el;
}
function append(el, kids) {
  for (const k of kids.flat(Infinity)) {
    if (k === null || k === undefined || k === false) continue;
    el.append(k instanceof Node ? k : document.createTextNode(String(k)));
  }
}
export function clear(el, ...kids) { el.replaceChildren(); append(el, kids); return el; }

export function toast(msg, bad = false) {
  const el = h("div.toast" + (bad ? ".bad" : ""), msg);
  document.getElementById("toasts").append(el);
  setTimeout(() => el.remove(), bad ? 7000 : 3500);
}

export function dialog(title, body, actions = []) {
  const dlg = h("dialog",
    h("div.dlg-head", h("h2", title), ...actions, h("button.btn.ghost", { onclick: () => dlg.close(), "aria-label": t("关闭") }, t("关闭"))),
    h("div.dlg-body", body));
  dlg.addEventListener("close", () => dlg.remove());
  // a click on the dimmed area outside the box closes it (clicks inside land on its children)
  dlg.addEventListener("click", (e) => {
    if (e.target !== dlg) return;
    const r = dlg.getBoundingClientRect();
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) dlg.close();
  });
  document.body.append(dlg);
  dlg.showModal();
  return dlg;
}

// mm:ss:ff at 24 fps — durations read like an edit decision list
// durations read like people say them: "4.2 秒", "1:05" — not frame timecode
const dec = new Intl.NumberFormat(LOCALE, { maximumFractionDigits: 1 });
export function timecode(seconds) {
  const s = Math.max(0, seconds || 0);
  if (s < 59.95) return t("{s} 秒", { s: dec.format(Math.round(s * 10) / 10) });
  const r = Math.round(s);
  return `${Math.floor(r / 60)}:${String(r % 60).padStart(2, "0")}`;
}
// a running clock: whole seconds
export const clock = (seconds) => timecode(Math.floor(Math.max(0, seconds || 0)));
export const framesFor = (s) => Math.max(1, Math.ceil((s * 24 - 5) / 17)) * 17 + 5;

export function ago(ts) {
  const d = Date.now() / 1000 - ts;
  if (d < 60) return t("刚刚");
  if (d < 3600) return t("{v} 分钟前", { v: Math.floor(d / 60) });
  if (d < 86400) return t("{v} 小时前", { v: Math.floor(d / 3600) });
  return new Date(ts * 1000).toLocaleDateString(LOCALE);
}

export async function busy(btn, label, fn) {
  const old = [...btn.childNodes];
  btn.disabled = true;
  clear(btn, h("i.spin"), label);
  try { return await fn((txt) => clear(btn, h("i.spin"), txt)); }
  finally { btn.disabled = false; btn.replaceChildren(...old); }
}

// ---------------------------------------------------------------- job store
// One poller for the whole app: fast while something renders, slow when idle.
const listeners = new Set();
export const store = { jobs: [], byId: new Map(), recipes: null, status: null };

export function onJobs(fn) { listeners.add(fn); return () => listeners.delete(fn); }

let pollTimer = null;
export async function refreshJobs() {
  clearTimeout(pollTimer);
  try {
    store.jobs = (await api("api/jobs?limit=400")).map((j) => ({ ...j, stage: tr(j.stage), error: tr(j.error) }));
    store.byId = new Map(store.jobs.map((j) => [j.id, j]));
    listeners.forEach((fn) => fn(store.jobs));
  } catch { /* server restarting: try again soon */ }
  const active = store.jobs.some((j) => j.status === "queued" || j.status === "running");
  pollTimer = setTimeout(refreshJobs, active ? 1500 : 6000);
}

// Same rounding as media.size_for on the server: multiples of 32 near the pixel budget (in megapixels),
// keeping the aspect ratio closest, the long side at most `cap` when given.
export function sizeFor(aw, ah, mp, cap = null) {
  let w = Math.sqrt(mp * 1e6 * aw / ah), hh = w * ah / aw;
  if (cap && Math.max(w, hh) > cap) { const k = cap / Math.max(w, hh); w *= k; hh *= k; }
  const r32 = (v, f) => Math.max(256, f(v / 32) * 32);
  let best = null, score = Infinity;
  for (const cw of [r32(w, Math.floor), r32(w, Math.ceil)]) for (const ch of [r32(hh, Math.floor), r32(hh, Math.ceil)]) {
    if (cap && Math.max(cw, ch) > cap) continue;
    const sc = Math.abs(Math.log(cw / ch / (aw / ah))) + 0.3 * Math.abs(Math.log(cw * ch / (w * hh)));
    if (sc < score) { score = sc; best = [cw, ch]; }
  }
  return best || [r32(w, Math.round), r32(hh, Math.round)];
}

export async function recipes() {
  if (!store.recipes) store.recipes = trDeep(await api("api/recipes"));
  return store.recipes;
}

export const STATUS_TEXT = { queued: t("排队中"), running: t("渲染中"), done: t("完成"), failed: t("失败"), cancelled: t("已取消") };
export const RECIPE_NAME = { image: t("出图"), t2v: t("文生视频"), i2v: t("图生视频"), fl2v: t("首尾帧"), ref: t("全能参考"),
  motion: t("动作迁移"), swap: t("视频换人"), vedit: t("视频编辑"), film: t("成片"), import: t("导入的视频") };
