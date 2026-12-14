// 素材：every file ever uploaded (pictures, clips, sounds). Click to enlarge, × to delete the file;
// pick several (tick box, Shift-click) to download them as one zip or delete them. Deleting removes the
// file itself, not just one use of it.
import { api, h, clear, toast, dialog, timecode, ago, glyph } from "./core.js";
import { zoomable, removeButton } from "./material.js";
import { selection, selectBar, download } from "./select.js";
import { t, tr } from "./i18n.js";

const FILTERS = [["all", t("全部")], ["image", t("图片")], ["video", t("视频")], ["audio", t("音频")], ["unused", t("没在用")]];
const DRAFT_KEY = "tela.create.v1"; // create.js keeps its drafts here

const used = (it) => it.jobs > 0 || it.projects.length > 0;
function size(bytes) {
  if (bytes >= 1 << 30) return (bytes / (1 << 30)).toFixed(1) + " GB";
  if (bytes >= 1 << 20) return (bytes / (1 << 20)).toFixed(1) + " MB";
  return Math.max(1, Math.round(bytes / 1024)) + " KB";
}
function useText(it) {
  const parts = [];
  if (it.jobs) parts.push(t("{jobs} 个作品", { jobs: it.jobs }));
  if (it.projects.length) parts.push(t("导演台项目「{v}」{v2}", { v: it.projects.slice(0, 2).join(t("」「")), v2: it.projects.length > 2 ? t(" 等 {n} 个", { n: it.projects.length }) : "" }));
  return parts.join(t("、"));
}

// The create page's drafts point at uploads by ref: drop the deleted ones so its cards don't break.
function forgetInDrafts(names) {
  const gone = new Set(names.map((n) => "u:" + n));
  let drafts;
  try { drafts = JSON.parse(localStorage.getItem(DRAFT_KEY)) || {}; } catch { return; }
  for (const st of Object.values(drafts)) {
    if (!st || typeof st !== "object" || !st.inputs) continue;
    for (const k of Object.keys(st.inputs)) st.inputs[k] = (st.inputs[k] || []).filter((m) => !gone.has(m.ref));
  }
  localStorage.setItem(DRAFT_KEY, JSON.stringify(drafts));
}

export function mount(root) {
  let filter = "all";
  let data = { items: [], bytes: 0 };
  let shown = [];
  const seg = h("div.seg", { role: "group", "aria-label": t("筛选") });
  const grid = h("div.grid.uploads");
  const count = h("span.hint");
  const total = h("span.hint");
  const sel = selection({ grid, visible: () => shown.map((it) => it.name), onChange: () => bar.update(shown.length) });
  const dlBtn = h("button.btn", { type: "button", onclick: downloadPicked }, t("下载"));
  const delBtn = h("button.btn.danger", { type: "button", onclick: confirmDelete }, t("删除"));
  const bar = selectBar(sel, { info: total, actions: [dlBtn, delBtn] });
  root.append(h("div.page.uploads-page", h("div.page-head", h("h1", t("素材")), count, seg), grid, bar.el));

  const drawSeg = () => clear(seg, FILTERS.map(([k, label]) => h("button" + (k === filter ? ".on" : ""),
    { type: "button", onclick: () => { filter = k; drawSeg(); draw(); } }, label)));
  drawSeg();

  const pass = (it) => filter === "all" || (filter === "unused" ? !used(it) : it.kind === filter);
  function draw() {
    shown = data.items.filter(pass);
    count.textContent = t("{n} 个", { n: shown.length });
    total.textContent = data.items.length ? t("共 {n} 个文件，{v}", { n: data.items.length, v: size(data.bytes) }) : "";
    if (!shown.length) {
      grid.replaceChildren(h("p.empty-note", { style: { gridColumn: "1/-1" } },
        data.items.length ? t("这个分类里没有素材。") : t("还没有上传过素材。在「创作」或「导演」里添加的图片、视频、声音都会出现在这里。")));
    } else {
      grid.replaceChildren(...shown.map(cell));
    }
    sel.prune();
  }

  function cell(it) {
    const title = it.original || it.name;
    const frame = h("div.frame" + (it.kind === "audio" ? ".audio" : ""));
    if (it.kind === "image") frame.append(h("img", { src: it.url, alt: title, loading: "lazy" }));
    else if (it.kind === "video") frame.append(h("video", { src: it.url + "#t=0.1", muted: true, preload: "metadata", playsInline: true }),
      h("span.play", glyph("play")));
    else frame.append(h("span.note", "♪"));
    if (it.duration && it.kind !== "image") frame.append(h("span.dur.tc", timecode(it.duration)));
    zoomable(frame, title, it.url, it.kind, title);
    // while picking, a click on the picture picks it instead of enlarging it
    frame.addEventListener("click", (e) => {
      if (e.target.closest(".remove, .pick")) return; // those buttons do their own thing
      if (sel.size || e.shiftKey || e.ctrlKey || e.metaKey) { e.stopImmediatePropagation(); sel.toggle(it.name, e.shiftKey); }
    }, { capture: true });
    frame.append(sel.box(it.name, title), removeButton(title, () => removeOne(it)));
    const dims = it.width && it.height ? `${it.width}×${it.height}` : null;
    return h("div.cell.upload", { title, "data-id": it.name,
      onclick: (e) => { if (!e.target.closest(".frame")) sel.click(e, it.name, () => {}); } }, frame,
      h("div.cap", h("span.m", dims ? h("span", dims) : null, h("span", size(it.bytes)), h("span", ago(it.uploaded))),
        it.tela ? h("button.btn.small.ghost.tela-meta", { type: "button", onclick: (e) => { e.stopPropagation(); showSpec(it); } },
          t("tela 参数")) : null));
  }

  // a file tela rendered carries its settings: show them, and offer to start a new take from them
  function showSpec(it) {
    const m = it.tela;
    const ok = m.recipe && m.prompt;
    const kv = h("dl.kv",
      m.version ? [h("dt", t("tela 版本")), h("dd", m.version)] : null,
      m.model ? [h("dt", t("模型")), h("dd", { style: { wordBreak: "break-all" } }, m.model.replace(/\.safetensors$/, ""))] : null,
      m.loras.length ? [h("dt", "LoRA"), h("dd", { style: { wordBreak: "break-all" } }, m.loras.map((l) => h("div", l)))] : null,
      m.width ? [h("dt", t("尺寸")), h("dd", `${m.width}×${m.height}`)] : null,
      m.seconds ? [h("dt", t("时长")), h("dd.tc", timecode(m.seconds))] : null,
      m.seed !== null ? [h("dt", t("种子")), h("dd", String(m.seed))] : null,
      m.steps ? [h("dt", t("步数")), h("dd", String(m.steps))] : null,
      m.cfg !== null ? [h("dt", "CFG"), h("dd", String(m.cfg))] : null,
      m.options.length ? [h("dt", t("其他参数")), h("dd", { style: { wordBreak: "break-all" } }, m.options.map((o) => h("div.tc", o)))] : null);
    const use = h("button.btn.go", { disabled: !ok, onclick: () => {
      dlg.close();
      const job = { recipe: m.recipe, tela_request: { seed: m.seed ?? -1 },
        params: { prompt: m.prompt, negative: m.negative, steps: m.steps ?? "", cfg: m.cfg ?? "",
          seconds: m.seconds || 5, aspect: nearestAspect(m.width, m.height, m.seconds ? 6 : ASPECTS.length) } };
      location.hash = "#/create";
      setTimeout(() => window.dispatchEvent(new CustomEvent("reuse", { detail: job })), 80);
    } }, t("用这组参数"));
    const dlg = dialog(t("这个文件是 tela 生成的"), [
      h("p.hint", { style: { marginTop: 0 } }, ok
        ? t("文件里记着生成它的全部参数。点「用这组参数」会把提示词、种子、步数、时长和画幅填进创作页，可以原样重做或者改着用。")
        : t("文件里记着处理参数，但不是一次生成（比如只做了放大），没有可以重做的提示词。")),
      kv,
      m.inputs.length ? h("p.warn", t("原来用到的 {n} 个素材在渲染它的那台机器上（{v}），需要在创作页重新放进去。", { n: m.inputs.length, v: m.inputs.map((x) => x.split("/").pop()).join(t("、")) })) : null,
      m.prompt ? h("div", h("h3", t("提示词")), h("pre", m.prompt)) : null], [use]);
  }

  async function removeOne(it) {
    if (it.active) { toast(t("有排队中或正在渲染的任务在用它，等任务完成后再删"), true); return; }
    if (used(it) && !confirm(t("「{v}」被{v2}用到。\n删除后这些作品的「复用参数」「对比原版」会缺这个素材，导演台的卡片会显示不出来。\n\n确定删除？", { v: it.original || it.name, v2: useText(it) }))) return;
    try {
      const r = await api(`api/uploads/${encodeURIComponent(it.name)}`, { method: "DELETE" });
      forgetInDrafts(r.deleted);
      toast(t("已删除，释放 {v}", { v: size(r.bytes) }));
      await load();
    } catch (e) { toast(e.message, true); }
  }

  const pickedItems = () => data.items.filter((it) => sel.has(it.name));

  function downloadPicked() {
    const list = pickedItems();
    if (!list.length) return;
    if (list.length === 1) download(list[0].url, list[0].original || list[0].name);
    else download(`api/uploads/zip?names=${list.map((it) => it.name).join(",")}`);
    toast(list.length === 1 ? t("开始下载") : t("正在打包 {n} 个素材下载", { n: list.length }));
  }

  function confirmDelete() {
    const items = pickedItems();
    const active = items.filter((it) => it.active);
    const inUse = items.filter((it) => !it.active && used(it));
    const free = items.filter((it) => !used(it));
    const run = async (onlyUnused, btn) => {
      try {
        btn.disabled = true;
        const r = await api("api/uploads/delete", { body: { names: items.map((it) => it.name), only_unused: onlyUnused } });
        forgetInDrafts(r.deleted);
        dlg.close();
        sel.none();
        toast(t("已删除 {n} 个，释放 {v}", { n: r.deleted.length, v: size(r.bytes) }) + (r.kept.length ? t("；保留 {n} 个", { n: r.kept.length }) : ""));
        await load();
      } catch (e) { btn.disabled = false; toast(e.message, true); }
    };
    const n = items.length - active.length;
    const body = h("div.confirm-all",
      h("p", t("将删除选中的 {n} 个文件，共 {v}。删除后无法恢复，需要时得重新上传。", { n, v: size(items.filter((it) => !it.active).reduce((a, it) => a + it.bytes, 0)) })),
      inUse.length ? h("p.warn", t("其中 {n} 个被作品或导演台项目用到：删除后那些作品的「复用参数」「对比原版」会缺素材，导演台的卡片会显示不出来。", { n: inUse.length })) : null,
      active.length ? h("p.hint", t("{n} 个正被排队或渲染中的任务使用，会保留。", { n: active.length })) : null);
    const btnAll = h("button.btn.danger", { type: "button", disabled: !n, onclick: (e) => run(false, e.currentTarget) }, t("删除 {n} 个", { n }));
    const btnFree = inUse.length && free.length
      ? h("button.btn", { type: "button", onclick: (e) => run(true, e.currentTarget) }, t("只删没在用的（{n} 个）", { n: free.length })) : null;
    const dlg = dialog(t("删除选中的 {n} 个素材？", { n: items.length }), h("div", body, h("div.btn-row.end", btnFree, btnAll)));
  }

  async function load() {
    try { data = await api("api/uploads"); draw(); }
    catch (e) { clear(grid, h("p.error", e.message)); }
  }
  load();
  return () => sel.destroy();
}

const ASPECTS = [[9, 16], [16, 9], [1, 1], [3, 4], [4, 3], [21, 9], [2, 3], [3, 2], [4, 5], [5, 4]];
function nearestAspect(w, h, n) {   // video recipes offer only the first six
  if (!w || !h) return "auto";
  const r = Math.log(w / h);
  const [a, b] = ASPECTS.slice(0, n).reduce((best, x) => Math.abs(Math.log(x[0] / x[1]) - r) < Math.abs(Math.log(best[0] / best[1]) - r) ? x : best);
  return `${a}:${b}`;
}
