// A "take": one render in any state. Nodes are kept per job and patched in place,
// so a playing video is never reset by the poller.
import { api, h, clear, toast, timecode, clock, store, refreshJobs, STATUS_TEXT, RECIPE_NAME, dialog, busy, glyph } from "./core.js";
import { t, tr, LOCALE } from "./i18n.js";
import { popMenu } from "./material.js";
import { upscaleInfo, upscalePanel, fmtScale } from "./upscale.js";

const svg = (d) => {
  const el = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  el.setAttribute("viewBox", "0 0 24 24"); el.setAttribute("aria-hidden", "true"); el.innerHTML = d;
  return el;
};
const ICON = { download: () => svg('<path d="M12 4v11m-5-5 5 5 5-5M5 20h14"/>') };

export function mediaFor(job, { cover = false } = {}) {
  if (job.kind === "image") return h("img", { src: job.url, alt: job.title || t("图片"), loading: "lazy" });
  if (cover) return h("img", { src: job.poster_url || "", alt: job.title || t("视频"), loading: "lazy" });
  return h("video", { src: job.url, poster: job.poster_url || "", controls: true, preload: "none", playsInline: true });
}

function aspect(job) {
  const size = job.tela_request && job.tela_request.size;
  if (job.width && job.height) return `${job.width}/${job.height}`;
  if (size && /^\d+x\d+$/.test(size)) return size.replace("x", "/");
  return "9/16";
}

// ctx: { onReuse(job), onChoose(job), chosenId, compact }
export function takeNode(job, ctx = {}) {
  const el = h("article.take");
  el._sig = "";
  updateTake(el, job, ctx);
  return el;
}

export function updateTake(el, job, ctx = {}) {
  const sig = [job.status, job.stage, Math.floor(job.progress || 0), job.starred, ctx.chosenId === job.id].join("|");
  const elapsed = job.started ? (job.finished || Date.now() / 1000) - job.started : 0;
  if (el._sig === sig && job.status !== "running") return;
  const stageOnly = el._sig.split("|")[0] === job.status && job.status === "running" && el._frame;
  el._sig = sig;
  el.style.setProperty("--ar", aspect(job));
  el.classList.toggle("chosen", ctx.chosenId === job.id);

  if (stageOnly) { // cheap update while rendering
    el._stage.textContent = job.stage || STATUS_TEXT[job.status];
    el._clock.textContent = clock(elapsed);
    el._bar.style.width = `${job.progress || 0}%`;
    return;
  }
  let frame;
  if (job.status === "done") {
    if (ctx.inViewer) frame = h("div.frame", mediaFor(job));
    else {
      // a click anywhere on the card opens the viewer, for videos as well as images; videos play there,
      // the card itself only shows a silent preview while the pointer rests on it
      const zoom = () => { if (video) { video.pause(); video.currentTime = 0; } openViewer(job, ctx); };
      const video = job.kind === "image" ? null : h("video", { src: job.url, poster: job.poster_url || "",
        muted: true, loop: true, preload: "none", playsInline: true, disablePictureInPicture: true });
      frame = h("div.frame.zoomable", { tabindex: 0, role: "button", "aria-label": t("放大查看{v}", { v: job.title ? t("：") + job.title : "" }),
        onclick: zoom, onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); zoom(); } } },
        video || mediaFor(job));
      if (video) {
        video.muted = true; // the attribute alone doesn't mute in every browser
        frame.onmouseenter = () => { video.play().catch(() => {}); };
        frame.onmouseleave = () => { video.pause(); video.currentTime = 0; };
        frame.append(h("span.play", glyph("play")));
      }
      frame.append(h("button.zoom", { title: t("放大查看"), "aria-label": t("放大查看"), tabindex: -1,
        onclick: (e) => { e.stopPropagation(); zoom(); } }, glyph("expand")));
    }
  } else if (job.status === "queued" || job.status === "running") {
    el._stage = h("div", job.stage || STATUS_TEXT[job.status]);
    el._clock = h("div.tc", clock(elapsed));
    el._bar = h("i", { style: { width: `${job.progress || 0}%` } });
    frame = h("div.frame.empty", h("div.pending", el._clock, el._stage));
  } else {
    frame = h("div.frame.empty", h("div.pending",
      h("div", job.status === "failed" ? t("没有生成出来") : t("已取消")),
      job.error ? h("div.error", job.error) : null));
  }
  el._frame = frame;
  const meta = [RECIPE_NAME[job.recipe] || job.recipe];
  if (job.width) meta.push(`${job.width}×${job.height}`);
  if (job.kind !== "image" && job.duration) meta.push(timecode(job.duration));
  const body = h("div.body",
    h("div.line1", h("i.status-dot." + job.status, { title: STATUS_TEXT[job.status] }),
      h("span.grow", meta.join("  ")),
      job.status === "done" && job.started ? h("span", t("{v} 秒", { v: Math.round(job.finished - job.started) })) : null),
    job.title ? h("div.title", { title: job.title }, job.title) : null,
    actions(job, ctx));
  clear(el, frame, job.status === "running" || job.status === "queued" ? h("div.progress", el._bar) : null, body);
}

function paintStar(btn, on) {
  const label = on ? t("取消收藏") : t("收藏");
  btn.classList.toggle("starred", on);
  btn.title = label;
  btn.setAttribute("aria-label", label);
  btn.setAttribute("aria-pressed", on ? "true" : "false");
  btn.replaceChildren(glyph(on ? "starred" : "star"));
}

function actions(job, ctx) {
  const acts = h("div.acts");
  const act = async (fn, okMsg) => {
    try { await fn(); okMsg && toast(okMsg); refreshJobs(); } catch (e) { toast(e.message, true); }
  };
  if (job.status === "queued" || job.status === "running") {
    acts.append(h("button.btn.small", { onclick: () => act(() => api(`api/jobs/${job.id}/cancel`, { body: {} }), t("已取消")) }, t("取消")));
    return acts;
  }
  if (ctx.onChoose && job.status === "done") {
    acts.append(h("button.btn.small" + (ctx.chosenId === job.id ? ".go" : ""),
      { onclick: () => ctx.onChoose(job) }, ctx.chosenId === job.id ? t("已选用") : t("选这条")));
  }
  if (job.status === "done" && job.kind !== "film" && (job.can_refine || job.can_upscale)) {
    acts.append(h("button.btn.small", { onclick: (e) => refineMenu(e.currentTarget, job),
      title: t("二采重绘细节，或用放大模型放大") }, t("提升画质")));
  }
  const parent = job.parent && store.byId.get(job.parent);
  if (job.status === "done" && parent && parent.status === "done") {
    acts.append(h("button.btn.small", { onclick: () => compare(parent, job), title: t("拖动分割线对比前后") }, t("对比原版")));
  } else if (job.status === "done" && job.edit_source) {
    // 改图 / AI 改首帧: the picture it started from on the left, the edit on the right
    acts.append(h("button.btn.small", { onclick: () => compare(job.edit_source, job, "edit"),
      title: t("拖动分割线对比改图前后") }, t("对比原图")));
  }
  // the rest sit behind ⋯ so a card shows one or two clear actions, not a row of small words
  const more = [];
  if (ctx.onReuse && job.kind !== "film" && job.recipe !== "import") more.push([t("复用参数"), () => ctx.onReuse(job)]);
  if (job.status === "done" && job.kind !== "image") more.push([t("导出首帧 / 尾帧"), () => exportFrames(job)]);
  if (job.status === "done" && job.kind !== "image") {
    more.push([t("续拍：接着往下拍"), () => useIn("extend", job)]);
    more.push([t("重新配音"), () => useIn("dub", job)]);
  }
  if (!ctx.compact) {
    more.push([t("删除"), () => {
      if (confirm(t("删除这个结果？文件会一起删掉。"))) act(() => api(`api/jobs/${job.id}`, { method: "DELETE" }), t("已删除"));
    }]);
  }
  const tail = h("span.acts-tail");
  if (job.status === "done") {
    // the button repaints itself from the server's answer: inside the viewer nothing redraws the card
    // (and redrawing it would restart a playing video), so waiting for the job list isn't enough
    const star = h("button.btn.small.ghost.icon-btn", { type: "button",
      onclick: () => act(async () => {
        const res = await api(`api/jobs/${job.id}/star`, { body: {} });
        job.starred = !!res.starred;
        paintStar(star, job.starred);
      }) });
    paintStar(star, !!job.starred);
    tail.append(star);
    tail.append(h("a.btn.small.ghost.icon-btn", { href: job.url, download: `${job.id}.${job.kind === "image" ? "png" : "mp4"}`,
      title: t("下载"), "aria-label": t("下载") }, ICON.download()));
  }
  if (more.length) {
    tail.append(h("button.btn.small.ghost.icon-btn", { type: "button", title: t("更多"), "aria-label": t("更多"),
      "aria-haspopup": "menu", "aria-expanded": "false",
      onclick: (e) => { e.currentTarget.setAttribute("aria-expanded", "true"); popMenu(e.currentTarget, more); } }, glyph("more")));
  }
  if (tail.childNodes.length) acts.append(tail);
  return acts;
}

// 续拍 / 重新配音: open the create page on that recipe with this take already in its video slot
function useIn(recipe, job) {
  sessionStorage.setItem("tela.use", JSON.stringify({ recipe, ref: job.ref }));
  document.querySelectorAll("dialog[open]").forEach((d) => d.close());
  if ((location.hash || "").startsWith("#/create")) window.dispatchEvent(new Event("tela-use"));
  else location.hash = "#/create";
}

// 导出首帧 / 尾帧: download the frame, or keep it in 素材 to use it right away (a new shot's first frame, a setting sheet…)
function exportFrames(job) {
  const pane = (which, label) => {
    const url = `api/jobs/${job.id}/frame/${which}`;
    const img = h("img", { src: url, alt: label });
    const frame = h("div.frame", { style: { aspectRatio: job.width && job.height ? `${job.width}/${job.height}` : "9/16" } }, img);
    const keep = h("button.btn.small", { type: "button", onclick: async () => {
      try {
        await busy(keep, t("保存中…"), () => api(`api/jobs/${job.id}/frame/${which}/save`, { body: {} }));
        keep.textContent = t("已存到素材");
        keep.disabled = true;
        toast(t("{label}已存到「素材」，在「从已有选」里能直接选到", { label }));
      } catch (e) { toast(e.message, true); }
    } }, t("存到素材"));
    img.addEventListener("error", () => { frame.replaceChildren(h("p.error", t("取帧失败"))); keep.disabled = true; });
    return h("figure.frame-pane", h("figcaption", label), frame,
      h("div.btn-row", h("a.btn.small", { href: url, download: `${job.id}_${which === "first" ? t("首帧") : t("尾帧")}.png` }, t("下载")), keep));
  };
  const dlg = dialog(t("导出帧"), h("div.frame-export", pane("first", t("首帧")), pane("last", t("尾帧"))));
  dlg.classList.add("wide-dialog");
}

function refineMenu(anchor, job) {
  const upBox = h("div", h("p.hint", t("读取放大模型…")));
  upscaleInfo().then((info) => {
    const panel = upscalePanel(info, job, { onModel: async (u, scale) => {
      dlg.close();
      try {
        await api(`api/jobs/${job.id}/upscale`, { body: { model: u.id, scale } });
        toast(t("已加入队列：{label} 放大 {scale}", { label: u.label, scale: fmtScale(scale) }));
        refreshJobs();
      } catch (err) { toast(err.message, true); }
    } });
    clear(upBox, panel.el);
  }).catch(() => clear(upBox, h("p.hint", t("读取放大模型失败"))));
  const pick = async (strength) => {
    dlg.close();
    try {
      await api(`api/jobs/${job.id}/refine`, { body: { strength } });
      toast(t("已加入队列：二采"));
      refreshJobs();
    } catch (e) { toast(e.message, true); }
  };
  const opt = (k, name, text) => h("button.btn", { style: { justifyContent: "flex-start", height: "auto", padding: "10px 12px" },
    onclick: () => pick(k) }, h("div", { style: { textAlign: "left" } }, h("b", name), h("div.hint", text)));
  const dlg = dialog(t("提升画质"), [
    ...(job.can_refine ? [
      h("p.hint", { style: { margin: 0 } }, t("二采：用这次的画面打底，在更高分辨率下重新画一遍细节。构图、动作和声音都保留。")),
      opt("light", t("轻"), t("只补细节和清晰度，几乎不改画面")),
      opt("medium", t("中（推荐）"), t("细节更多，脸和材质会更精致")),
      opt("strong", t("重"), t("允许小幅改动，适合原图有瑕疵时"))] : []),
    ...(job.can_upscale ? [
      h("p.hint", { style: { margin: job.can_refine ? "6px 0 0" : 0 } },
        t("不想改画面，只要放大：先选倍数，再点一个放大模型（{w}×{ht} 起）", { w: job.width, ht: job.height })),
      upBox] : []),
  ]);
  dlg.style.maxWidth = "460px";
}

// wipe comparison: original on the left of the divider, refined (or, for mode "edit", the edited picture) on the right
export function compare(before, after, mode = "refine") {
  const edit = mode === "edit";
  const isVid = after.kind !== "image";
  const mk = (j) => isVid ? h("video", { src: j.url, muted: true, playsInline: true, loop: true, preload: "auto" })
    : h("img", { src: j.url, alt: "" });
  const a = mk(before), b = mk(after);
  const top = h("div.wipe-top", b);
  const line = h("div.wipe-line");
  const stage = h("div.wipe", { style: { aspectRatio: `${after.width}/${after.height}` } }, a, top, line,
    h("span.wipe-tag", { style: { left: "10px" } }, edit ? t("原图 {width}×{height}", { width: before.width, height: before.height })
      : t("原版 {width}×{height}", { width: before.width, height: before.height })),
    h("span.wipe-tag", { style: { right: "10px" } }, edit ? t("改后 {width}×{height}", { width: after.width, height: after.height })
      : t("新版 {width}×{height}", { width: after.width, height: after.height })));
  const set = (pct) => { top.style.clipPath = `inset(0 0 0 ${pct}%)`; line.style.left = `${pct}%`; };
  const range = h("input", { type: "range", min: 0, max: 100, value: 50, "aria-label": t("分割线位置"),
    oninput: () => set(+range.value), style: { width: "100%", accentColor: "var(--marker)" } });
  stage.addEventListener("pointermove", (e) => {
    if (e.buttons !== 1 && e.pointerType !== "mouse") return;
    const r = stage.getBoundingClientRect();
    const pct = Math.max(0, Math.min(100, ((e.clientX - r.left) / r.width) * 100));
    range.value = pct; set(pct);
  });
  set(50);
  const controls = [range];
  if (isVid) {
    const play = h("button.btn.small", { onclick: () => {
      if (b.paused) { a.currentTime = b.currentTime; a.play(); b.play(); play.textContent = t("暂停"); }
      else { a.pause(); b.pause(); play.textContent = t("播放"); }
    } }, t("播放"));
    b.addEventListener("timeupdate", () => { if (Math.abs(a.currentTime - b.currentTime) > 0.08) a.currentTime = b.currentTime; });
    controls.unshift(play);
  }
  const dlg = dialog(t("前后对比"), [stage, h("div", { style: { display: "flex", gap: "12px", alignItems: "center" } }, controls),
    h("p.hint", { style: { margin: 0 } }, edit ? t("鼠标在画面上移动就能挪分割线。左边是原图，右边是改后。")
      : t("鼠标在画面上移动就能挪分割线。左边是原版，右边是新版。"))]);
  dlg.style.maxWidth = "min(1100px, 94vw)";
  dlg.addEventListener("close", () => { a.pause && a.pause(); b.pause && b.pause(); });
}

// keep a container of takes in sync with a list of jobs (newest first)
export function syncTakes(container, list, ctx = {}, emptyNode = null) {
  const keep = new Map([...container.children].filter((n) => n._jid).map((n) => [n._jid, n]));
  const nodes = list.map((job) => {
    let n = keep.get(job.id);
    if (n) updateTake(n, job, ctx);
    else { n = takeNode(job, ctx); n._jid = job.id; }
    return n;
  });
  if (!nodes.length && emptyNode) { container.replaceChildren(emptyNode); return; }
  const same = nodes.length === container.children.length && nodes.every((n, i) => container.children[i] === n);
  if (!same) container.replaceChildren(...nodes);
}

// The enlarged view of one result with how it was made (opened from any result card or the library).
// ctx: the card's own ctx (onReuse / onChoose / chosenId) so the buttons keep working inside it.
export function openViewer(j, ctx = {}) {
  const p = j.params || {};
  const req = j.tela_request || {};
  const info = h("dl.kv",
    h("dt", t("类型")), h("dd", RECIPE_NAME[j.recipe] || j.recipe),
    h("dt", t("状态")), h("dd", STATUS_TEXT[j.status] + (j.error ? t("：{error}", { error: j.error }) : "")),
    j.width ? [h("dt", t("尺寸")), h("dd", `${j.width}×${j.height}`)] : null,
    j.duration && j.kind !== "image" ? [h("dt", t("时长")), h("dd.tc", timecode(j.duration))] : null,
    req.model ? [h("dt", t("模型")), h("dd", { style: { wordBreak: "break-all" } }, req.model.replace(/\.safetensors$/, ""))] : null,
    (j.loras || []).length ? [h("dt", "LoRA"), h("dd", { style: { wordBreak: "break-all" } },
      j.loras.map((l) => h("div", `${l.file.split("/").pop().replace(/\.safetensors$/, "")} × ${l.strength}`)))] : null,
    req.upscaler || req.upscale_model ? [h("dt", t("放大")), h("dd", (req.upscaler || req.upscale_model) + (req.scale ? ` · ${fmtScale(req.scale)}` : ""))] : null,
    req.seed !== undefined ? [h("dt", t("种子")), h("dd", String(req.seed))] : null,
    req.steps ? [h("dt", t("步数")), h("dd", String(req.steps))] : null,
    j.started && j.finished ? [h("dt", t("用时")), h("dd", t("{v} 秒", { v: Math.round(j.finished - j.started) }))] : null,
    h("dt", t("创建")), h("dd", new Date(j.created * 1000).toLocaleString(LOCALE)));
  const inputs = Object.values(j.inputs_url || {}).flat();
  const side = h("div", { style: { display: "flex", flexDirection: "column", gap: "12px" } },
    info,
    inputs.length ? h("div", h("h3", t("用到的素材")), h("div.chips", inputs.map((u) =>
      /\.(png|jpe?g|webp)$/i.test(u) ? h("a", { href: u, target: "_blank" }, h("img", { src: u, style: { width: "56px", height: "72px", objectFit: "cover", borderRadius: "4px" } }))
        : h("a.chip", { href: u, target: "_blank" }, u.split(".").pop().toUpperCase())))) : null,
    p.idea ? h("div", h("h3", t("想法")), h("p", { style: { margin: "4px 0 0" } }, p.idea)) : null,
    p.prompt ? h("div", h("h3", t("提示词")), h("pre", p.prompt)) : null);
  const take = takeNode(j, { ...ctx, compact: true, inViewer: true,
    onReuse: ctx.onReuse && (() => { dlg.close(); ctx.onReuse(j); }),
    onChoose: ctx.onChoose && ((x) => { dlg.close(); ctx.onChoose(x); }) });
  const dlg = dialog(j.title || j.id, h("div.viewer", take, side));
  dlg.style.maxWidth = "1100px";
  dlg.addEventListener("close", () => take.querySelectorAll("video").forEach((v) => v.pause()));
}

export { store };
