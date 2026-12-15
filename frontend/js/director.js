// 导演：a storyboard of shots. Actors, scenes and props come from the shared library (their own pages);
// each shot ticks who / what appears and, per entry, which of its files to send. The left column keeps the
// film's own material (配乐、画风参考、音效). Each shot renders as its own clip (several takes if you like),
// "接上一镜" continues from the previous shot's last frame, and 合成成片 joins the chosen takes.
import { api, runTask, upload, h, clear, toast, dialog, timecode, framesFor, busy, ago, store, onJobs, refreshJobs, recipes, sizeFor } from "./core.js";
import { syncTakes, mediaFor } from "./take.js";
import { zoomable, removeButton, dimsLabel, sortable, moveItem, viewMaterial, popMenu } from "./material.js";
import { pickExisting } from "./picker.js";
import { KIND, chooseItems, editEntry } from "./entries.js";
import { t, tr } from "./i18n.js";
import { upscaleInfo, scaleRow, modelList, savedScale } from "./upscale.js";

// how a shot follows the one before it
const LINK_NAME = { cut: t("硬切"), chain: t("接上一镜"), extend: t("无缝续拍") };

const ROLE = { character: t("角色"), scene: t("场景"), prop: t("道具"), style: t("画风"), voice: t("人声"), music: t("配乐"), sound: t("音效参考") };
// the film's own cards; people, places and objects live in the library (演员 / 场景 / 道具 pages)
const IMAGE_ROLES = ["style"];
const AUDIO_ROLES = ["music", "sound"];
const LIB_KINDS = ["actor", "scene", "prop"];
const MAX_PICS = 4, MAX_AUDIOS = 2;   // what one full-reference shot can take
const ASPECTS = ["9:16", "16:9", "1:1", "4:3", "3:4", "21:9"];
const QUALITY = { draft: t("草稿"), standard: t("标准"), fine: t("精细") };
const uid = () => Math.random().toString(36).slice(2, 8);
const two = (n) => String(n).padStart(2, "0");

export async function mount(root, _q, rest) {
  if (rest && rest[0]) return studio(root, rest[0]);
  return projectList(root);
}

// ================================================================= project list
async function projectList(root) {
  const grid = h("div.projects");
  const newBtn = h("button.btn.go", { onclick: async () => {
    try {
      const d = await busy(newBtn, t("创建中…"), () => api("api/projects", { body: { title: t("未命名短片") } }));
      location.hash = `#/director/${d.id}`;
    } catch (e) { toast(e.message, true); }
  } }, t("新建短片"));
  // 导入短片: a zip made by 导出 here or on another machine becomes a new film
  const fileIn = h("input", { type: "file", hidden: true, accept: ".zip,application/zip" });
  const importBtn = h("button.btn", { title: t("导入别人分享或从别的电脑导出的短片（.zip）"), onclick: () => fileIn.click() }, t("导入短片"));
  fileIn.onchange = async () => {
    const f = fileIn.files[0];
    fileIn.value = "";
    if (!f) return;
    try {
      const p = await busy(importBtn, t("上传中…"), (label) => upload(f, (x) => {
        label(x < 1 ? t("上传中 {v}%", { v: Math.round(x * 100) }) : t("导入中…"));
      }, "api/projects/import"));
      toast(t("已导入「{title}」", { title: p.title }));
      location.hash = `#/director/${p.id}`;
    } catch (e) { toast(e.message, true); }
  };
  root.append(h("div.page",
    h("div.page-head", h("h1", t("导演")), importBtn, newBtn, fileIn),
    h("p.hint", { style: { margin: 0, maxWidth: "70ch" } },
      t("把角色、场景、声音做成卡片，把故事拆成一个个镜头。每个镜头单独渲染、可以多抽几条挑最好的，最后一键合成成片。")),
    grid));
  const list = await api("api/projects");
  if (!list.length) {
    grid.append(h("p.empty-note", { style: { gridColumn: "1/-1" } }, t("还没有短片。点「新建短片」开始，或者「导入短片」。")));
    return;
  }
  for (const p of list) {
    // 导出: one zip with the film, its actors / scenes / props and every file and take it needs
    const exportBtn = h("a.btn.small.ghost", { href: `api/projects/${p.id}/export`, download: "",
      title: t("导出成一个 zip：短片、用到的演员 / 场景 / 道具、所有素材和候选，换电脑或分享给别人"),
      onclick: () => toast(t("开始下载，视频多的话会比较大")) }, t("导出"));
    const card = h("div.project");
    const delBtn = h("button.btn.small.ghost.danger", { type: "button", title: t("删除这个短片"),
      onclick: () => deleteFilm(p, card, grid) }, t("删除"));
    grid.append(card);
    card.append(
      h("button.project-open", { type: "button", onclick: () => { location.hash = `#/director/${p.id}`; } },
        h("div.frame" + (p.cover ? "" : ".empty"), p.cover ? h("img", { src: p.cover, alt: "" }) : null),
        h("div.cap", h("b", p.title), h("span.tc", timecode(p.seconds)))),
      h("div.project-foot", h("span.hint", t("{shots} 个镜头 · {v}", { shots: p.shots, v: ago(p.updated) })), exportBtn, delBtn));
  }
}

// 删除短片: the film goes; its takes stay in 作品 unless ticked; never while any of its jobs is queued or rendering
async function deleteFilm(p, card, grid) {
  let takes;
  try { takes = await api(`api/jobs?project=${p.id}&limit=100000`); } catch (e) { toast(e.message, true); return; }
  const active = takes.filter((j) => j.status === "queued" || j.status === "running");
  if (active.length) {
    toast(t("「{title}」还有 {n} 个任务在排队或渲染，等它们完成或取消后再删除", { title: p.title, n: active.length }), true);
    return;
  }
  const withTakes = h("input", { type: "checkbox" });
  const go = h("button.btn.go", { type: "button" }, t("删除"));
  const dlg = dialog(t("删除短片「{title}」？", { title: p.title }), [
    h("p", { style: { margin: 0 } }, t("故事、分镜和本片的卡片会删除，不能恢复。演员、场景、道具在资料库里，不受影响。")),
    takes.length ? h("label.check", withTakes, t("同时删除它的 {n} 条候选和成片（文件一起删掉）", { n: takes.length })) : null,
    takes.length ? h("p.hint", { style: { margin: 0 } }, t("不勾的话，候选和成片留在「作品」页里。")) : null,
    h("div.btn-row", go)]);
  dlg.style.maxWidth = "520px";
  go.onclick = async () => {
    try {
      await busy(go, t("删除中…"), async () => {
        if (withTakes.checked) for (const j of takes) await api(`api/jobs/${j.id}`, { method: "DELETE" });
        await api(`api/projects/${p.id}`, { method: "DELETE" });
      });
      dlg.close();
      card.remove();
      if (!grid.querySelector(".project")) grid.append(h("p.empty-note", { style: { gridColumn: "1/-1" } }, t("还没有短片。点「新建短片」开始，或者「导入短片」。")));
      toast(t("已删除「{title}」", { title: p.title }));
      refreshJobs();
    } catch (e) { toast(e.message, true); }
  };
}

// ================================================================= studio
async function studio(root, pid) {
  let doc;
  try { doc = await api(`api/projects/${pid}`); }
  catch (e) { root.append(h("div.page", h("p.error", e.message), h("a.btn", { href: "#/director" }, t("回到短片列表")))); return; }
  let sel = doc.shots[0] ? doc.shots[0].id : null;
  let jobs = [];
  let lib = { actor: [], scene: [], prop: [] };
  const picked = new Set();   // shots ticked for 批量二采 / 放大
  async function loadLibrary() {
    try { lib = await api("api/library"); } catch (e) { toast(e.message, true); }
  }
  const entryOf = (id) => { for (const k of LIB_KINDS) { const e = lib[k].find((x) => x.id === id); if (e) return [k, e]; } return [null, null]; };

  // ---------------------------------------------------------- saving
  const savedEl = h("span.saved");
  let saveTimer = null, saving = Promise.resolve();
  function save(now = false) {
    clearTimeout(saveTimer);
    savedEl.textContent = t("未保存");
    const run = () => {
      saving = saving.then(async () => {
        try {
          savedEl.textContent = t("保存中…");
          const out = await api(`api/projects/${pid}`, { method: "PUT", body: doc });
          doc.rev = out.rev;
          savedEl.textContent = t("已保存");
        } catch (e) { savedEl.textContent = t("保存失败"); toast(e.message, true); }
      });
      return saving;
    };
    if (now) return run();
    saveTimer = setTimeout(run, 600);
    return null;
  }
  const flush = () => (saveTimer ? save(true) : saving);

  // ---------------------------------------------------------- layout
  const head = h("header.studio-head");
  const cast = h("aside.cast");
  const board = h("section.board");
  const inspector = h("aside.inspector");
  root.append(h("div.studio", head, cast, board, inspector));

  const shotIndex = (id) => doc.shots.findIndex((s) => s.id === id);
  const shotJobs = (id) => jobs.filter((j) => j.shot === id && j.kind !== "film");
  const currentTake = (s) => {
    const done = shotJobs(s.id).filter((j) => j.status === "done" && !j.parent);
    const refined = shotJobs(s.id).filter((j) => j.status === "done");
    return refined.find((j) => j.id === s.chosen) || done[0] || null;
  };
  const totalSeconds = () => doc.shots.reduce((a, s) => a + framesFor(s.seconds) / 24, 0);
  const cardById = (id) => doc.cards.find((c) => c.id === id);

  // ---------------------------------------------------------- header
  const runtime = h("div.tc.runtime");
  function drawRuntime() { clear(runtime, timecode(totalSeconds()), h("small", t("{n} 个镜头", { n: doc.shots.length }))); }
  function drawHead() {
    const title = h("input.title", { value: doc.title, "aria-label": t("短片名"),
      oninput: () => { doc.title = title.value; save(); } });
    const seg = (opts, val, set) => h("div.seg", opts.map(([v, label]) => h("button" + (v === val ? ".on" : ""), { type: "button",
      onclick: () => { set(v); save(); drawHead(); } }, label)));
    const renderAll = h("button.btn", { onclick: () => renderShots(doc.shots.map((s) => s.id), 1, renderAll) }, t("渲染全部镜头"));
    const assemble = h("button.btn.go", { onclick: () => doAssemble(assemble) }, t("合成成片"));
    clear(head, h("a.btn.ghost.small", { href: "#/director", title: t("所有短片") }, t("短片")), title, runtime,
      seg(ASPECTS.map((a) => [a, a]), doc.aspect, (v) => { doc.aspect = v; }),
      seg(Object.entries(QUALITY), doc.quality, (v) => { doc.quality = v; }),
      seg([["generate", t("生成声音")], ["none", t("静音")]], doc.sound, (v) => { doc.sound = v; }),
      h("span.spacer"), savedEl, renderAll, assemble);
    drawRuntime();
    drawRes();
  }

  // the pixel size each shot renders at, from 画幅 + 画质 (the buttons only say "9:16" and "标准")
  const resBox = h("div.res-box", { "aria-live": "polite" });
  let videoMP = null;
  recipes().then((r) => { videoMP = r.video_mp; drawRes(); }).catch(() => {});
  function drawRes() {
    if (!videoMP || !videoMP[doc.quality]) { clear(resBox, h("span.px", "…")); return; }
    const [aw, ah] = doc.aspect.split(":").map(Number);
    const [w, ht] = sizeFor(aw, ah, videoMP[doc.quality]);
    const mp = (w * ht) / 1e6;
    const [rw, rh] = sizeFor(w, ht, Math.min(Math.max(mp * 1.8, 0.92), 1.4));   // what 二采 renders (jobs.refine_of)
    resBox.title = t("每个镜头按 {w}×{ht} 渲染（{aspect} · {v}，24 fps）", { w, ht, aspect: doc.aspect, v: QUALITY[doc.quality] }) +
      (rw * rh > w * ht ? t("\n二采后约 {rw}×{rh}；放大按所选放大模型的倍数", { rw, rh }) : "");
    clear(resBox, h("span.px", `${w}×${ht}`), h("span.sub", `${mp.toFixed(2)} MP`));
  }

  // ---------------------------------------------------------- cast
  // ---------------------------------------------------------- 本片素材: a file tree
  // 演员 / 场景 / 道具 hold entries imported from the shared library (only those can be ticked in 出场);
  // 其他 holds the film's own files: 配乐、画风参考、音效参考.
  const GROUPS = [...LIB_KINDS, "other"];
  const GROUP_NAME = { actor: t("演员"), scene: t("场景"), prop: t("道具"), other: t("其他") };
  const treeOpen = (() => { try { return JSON.parse(localStorage.getItem("tela.castTree")) || {}; } catch { return {}; } })();
  const groupOpen = (g) => treeOpen[g] !== false;
  const entryOpen = new Set();
  const castOf = (k) => (doc.cast[k] || []).map((id) => lib[k].find((e) => e.id === id)).filter(Boolean);
  const shotsUsing = (eid) => doc.shots.filter((s) => (s.refs || []).some((r) => r.id === eid)).length;
  const icon = (paths) => { const el = h("span.svg"); el.innerHTML = `<svg viewBox="0 0 16 16" aria-hidden="true">${paths}</svg>`; return el; };
  const ICON = { edit: '<path d="M10.5 2.5l3 3L6 13H3v-3z"/>', remove: '<path d="M4 4l8 8M12 4l-8 8"/>',
    plus: '<path d="M8 3v10M3 8h10"/>' };
  const cardFileIn = h("input", { type: "file", hidden: true, multiple: true, accept: "image/png,image/jpeg,image/webp,audio/*" });
  // 导入视频 (a shot's take from a finished video)
  const shotFileIn = h("input", { type: "file", hidden: true, accept: "video/mp4,video/quicktime,video/webm" });
  cardFileIn.onchange = async () => {
    for (const f of cardFileIn.files) {
      try {
        const m = await upload(f);
        if (m.kind === "video") throw new Error(t("「其他」只收图片或音频"));
        doc.cards.push({ id: uid(), type: m.kind, src: m.ref, url: m.url, name: f.name.replace(/\.[^.]+$/, "").slice(0, 12),
          role: m.kind === "audio" ? "music" : "style", note: "" });
        treeOpen.other = true;
        save(); drawCast(); refreshShotChips(); drawFilms();
      } catch (e) { toast(e.message, true); }
    }
    cardFileIn.value = "";
  };

  function syncCast() {   // drop entries deleted from the library meanwhile
    doc.cast = doc.cast || {};
    for (const k of LIB_KINDS) doc.cast[k] = (doc.cast[k] || []).filter((id) => lib[k].some((e) => e.id === id));
  }

  function drawCast(focusKey) {
    const tree = h("div.tree", { role: "tree", "aria-label": t("本片素材") }, GROUPS.map(groupNode));
    tree.addEventListener("keydown", (e) => {
      const row = e.target;
      if (e.altKey || !row.classList || !row.classList.contains("tree-row")) return;
      const rows = [...tree.querySelectorAll(".tree-row")];
      const i = rows.indexOf(row);
      const exp = row.getAttribute("aria-expanded");
      if (e.key === "ArrowDown") rows[i + 1]?.focus();
      else if (e.key === "ArrowUp") rows[i - 1]?.focus();
      else if (e.key === "ArrowRight" && exp === "false") row.click();
      else if (e.key === "ArrowLeft" && exp === "true") row.click();
      else if (e.key === "Enter" || e.key === " ") row.click();
      else return;
      e.preventDefault();
    });
    clear(cast, h("div.cast-head", h("h2", t("本片素材"))), cardFileIn, tree,
      h("p.hint.tree-foot", t("导入到这里的演员、场景、道具，才能在镜头的「出场」里勾选。改动演员资料会同步到所有用到它的短片。")));
    if (focusKey) tree.querySelector(`[data-key="${focusKey}"]`)?.focus();
  }

  function row(key, attrs, ...kids) {
    return h("div.tree-row", { role: "treeitem", tabindex: 0, "data-key": key, ...attrs }, ...kids);
  }

  function groupNode(g) {
    const open = groupOpen(g);
    const list = g === "other" ? doc.cards : castOf(g);
    const key = `g-${g}`;
    const head = row(key, { class: "group", "aria-expanded": String(open), style: { "--lvl": 0 },
      onclick: () => { treeOpen[g] = !open; localStorage.setItem("tela.castTree", JSON.stringify(treeOpen)); drawCast(key); } },
      h("span.chev"), h("span.label", GROUP_NAME[g]), list.length ? h("span.count", String(list.length)) : null,
      h("button.tree-act.plus", { type: "button", title: g === "other" ? t("添加配乐、画风参考或音效") : t("导入或新建{v}", { v: GROUP_NAME[g] }),
        "aria-label": g === "other" ? t("添加到其他") : t("导入或新建{v}", { v: GROUP_NAME[g] }), "aria-haspopup": "menu",
        onclick: (ev) => { ev.stopPropagation(); addMenu(g, ev.currentTarget); } }, icon(ICON.plus)));
    if (!open) return h("div.tree-group", head);
    const kids = g === "other" ? doc.cards.map(otherRow) : list.flatMap((e, i) => entryRows(g, e, i, list.length));
    return h("div.tree-group", head, h("div.tree-children", { role: "group", style: { "--lvl": 1 } },
      kids.length ? kids : h("div.tree-empty", g === "other" ? t("配乐、画风参考图、音效参考。点 + 添加。")
        : t("还没有{v}。点 + 从资料库导入或新建。", { v: GROUP_NAME[g] }))));
  }

  function entryRows(k, e, i, count) {
    const key = `e-${e.id}`;
    const open = entryOpen.has(e.id);
    const cover = e.items.find((it) => it.type === "image");
    const used = shotsUsing(e.id);
    const r = row(key, { class: "entry", "aria-expanded": e.items.length ? String(open) : null,
      style: { "--lvl": 1 }, title: e.note || e.name,
      onclick: (ev) => {
        if (ev.target.closest(".tree-act")) return;
        if (!e.items.length) { editLib(k, e); return; }
        open ? entryOpen.delete(e.id) : entryOpen.add(e.id);
        drawCast(key);
      } },
      h("span.chev" + (e.items.length ? "" : ".none")),
      cover ? h("img.ico", { src: cover.url, alt: "" }) : h("span.ico", "♪"),
      h("span.label", e.name),
      used ? h("span.count", { title: t("{used} 个镜头用到", { used }) }, String(used)) : null,
      h("button.tree-act", { type: "button", title: t("编辑资料"), "aria-label": t("编辑{name}", { name: e.name }),
        onclick: (ev) => { ev.stopPropagation(); editLib(k, e); } }, icon(ICON.edit)),
      h("button.tree-act", { type: "button", title: t("移出本片"), "aria-label": t("把{name}移出本片", { name: e.name }),
        onclick: (ev) => { ev.stopPropagation(); removeFromFilm(k, e); } }, icon(ICON.remove)));
    sortable(r, { group: `tree-${k}`, index: i, count, handle: r, vertical: true, onMove: (from, to) => {
      if (moveItem(doc.cast[k], from, to)) { save(); drawCast(); refreshShotChips(); }
    } });
    if (!open) return [r];
    const K = KIND[k];
    return [r, ...e.items.map((it) => row(`i-${e.id}-${it.id}`, { class: "item", style: { "--lvl": 2 },
      title: t("点击放大"), onclick: () => viewMaterial(`${e.name}${it.label ? " · " + it.label : ""}`, it.url, it.type) },
      h("span.chev.none"), it.type === "image" ? h("img.ico", { src: it.url, alt: "" }) : h("span.ico", "♪"),
      h("span.label", it.label || (it.type === "image" ? K.imageLabel : K.audioLabel))))];
  }

  function otherRow(c, i) {
    const url = c.url || srcUrl(c.src);
    const r = row(`c-${c.id}`, { class: "card-row", style: { "--lvl": 1 }, title: c.note || c.name,
      onclick: (ev) => { if (!ev.target.closest(".tree-act")) editCard(c); } },
      h("span.chev.none"), c.type === "image" ? h("img.ico", { src: url, alt: "" }) : h("span.ico", "♪"),
      h("span.label", c.name), h("span.tag", ROLE[c.role] || c.role),
      h("button.tree-act", { type: "button", title: t("删除"), "aria-label": t("删除{name}", { name: c.name }),
        onclick: (ev) => { ev.stopPropagation(); removeCard(c); } }, icon(ICON.remove)));
    sortable(r, { group: "tree-other", index: i, count: doc.cards.length, handle: r, vertical: true, onMove: (from, to) => {
      if (moveItem(doc.cards, from, to)) { save(); drawCast(); refreshShotChips(); }
    } });
    return r;
  }

  // the + menu
  function addMenu(g, anchor) {
    const items = g === "other"
      ? [[t("上传文件…"), () => cardFileIn.click()], [t("从已有素材选…"), pickCardFromLibrary]]
      : [[t("从资料库导入…"), () => importDialog(g)], [KIND[g].add, () => createEntry(g)]];
    popMenu(anchor, items);
  }

  function importDialog(k) {
    const K = KIND[k];
    const have = new Set(doc.cast[k]);
    const picked = new Set();
    const grid = h("div.choose-grid");
    const go = h("button.btn.go", { type: "button", disabled: true, onclick: () => {
      dlg.close();
      doc.cast[k].push(...lib[k].filter((e) => picked.has(e.id)).map((e) => e.id));
      treeOpen[k] = true;
      save(); drawCast(); refreshShotChips();
      toast(t("已导入 {n} 个{name}", { n: picked.size, name: K.name }));
    } }, t("导入"));
    const draw = () => {
      clear(grid, lib[k].map((e) => {
        const inFilm = have.has(e.id), on = inFilm || picked.has(e.id);
        const cover = e.items.find((it) => it.type === "image");
        const toggle = () => { if (inFilm) return; picked.has(e.id) ? picked.delete(e.id) : picked.add(e.id); draw(); };
        return h("div.cell.choose" + (on ? ".picked" : "") + (inFilm ? ".locked" : ""), { tabindex: inFilm ? -1 : 0,
          role: "checkbox", "aria-checked": String(on), "aria-disabled": String(inFilm), title: inFilm ? t("已经在本片里") : "",
          onclick: toggle, onkeydown: (ev) => { if (ev.key === " " || ev.key === "Enter") { ev.preventDefault(); toggle(); } } },
          h("div.frame" + (cover ? "" : ".audio"), cover ? h("img", { src: cover.url, alt: "" }) : h("span", "♪")),
          h("span.pick", { "aria-hidden": "true" }),
          h("div.cap", h("span.t", e.name), h("span.m", inFilm ? t("已在本片") : t("{n} 个文件", { n: e.items.length }))));
      }));
      go.disabled = !picked.size;
      go.textContent = picked.size ? t("导入 {n} 个", { n: picked.size }) : t("导入");
    };
    draw();
    const dlg = dialog(t("从资料库导入{name}", { name: K.name }), h("div.choose-box",
      lib[k].length ? grid : h("p.empty-note", t("资料库里还没有{name}，点「新建{name}」。", { name: K.name }))),
      [h("button.btn", { type: "button", onclick: () => { dlg.close(); createEntry(k); } }, K.add), go]);
    dlg.classList.add("wide-dialog");
  }

  async function createEntry(k) {
    try {
      const e = await api(`api/library/${k}`, { body: { name: KIND[k].fresh, note: "", items: [] } });
      lib[k].push({ ...e, used: 0 });
      doc.cast[k].push(e.id);
      treeOpen[k] = true;
      save(); drawCast(`e-${e.id}`); refreshShotChips();
      editLib(k, lib[k][lib[k].length - 1]);
    } catch (err) { toast(err.message, true); }
  }

  function editLib(k, e) {
    editEntry(k, e, (saved) => {
      const i = lib[k].findIndex((x) => x.id === saved.id);
      if (i >= 0) lib[k][i] = { ...lib[k][i], ...saved };
      drawCast(); refreshShotChips();
    });
  }

  function removeFromFilm(k, e) {
    const n = shotsUsing(e.id);
    if (n && !confirm(t("把「{name}」移出本片？有 {n} 个镜头勾选了它，这些镜头会不再参考它。\n资料库里的{v}本身不会删除。", { name: e.name, n, v: KIND[k].name }))) return;
    doc.cast[k] = doc.cast[k].filter((id) => id !== e.id);
    doc.shots.forEach((s) => { s.refs = (s.refs || []).filter((r) => r.id !== e.id); });
    save(); drawCast(); refreshShotChips();
  }

  function removeCard(c) {
    const n = doc.shots.filter((s) => s.cards.includes(c.id)).length;
    if (!confirm(t("删除「{name}」？", { name: c.name }) + (n ? t("\n有 {n} 个镜头用到它，会一起去掉。", { n }) : "") + t("\n文件本身仍留在「素材」里。"))) return;
    doc.cards = doc.cards.filter((x) => x !== c);
    doc.shots.forEach((s) => { s.cards = s.cards.filter((id) => id !== c.id); });
    if (doc.music.card === c.id) doc.music.card = null;
    save(); drawCast(); refreshShotChips(); drawFilms();
  }

  function editCard(c) {
    const url = c.url || srcUrl(c.src);
    const roles = c.type === "audio" ? AUDIO_ROLES : IMAGE_ROLES;
    const name = h("input", { value: c.name, maxlength: 30, "aria-label": t("名字"),
      oninput: () => { c.name = name.value; save(); drawCast(); refreshShotChips(); } });
    const role = h("select", { "aria-label": t("用途"), onchange: () => { c.role = role.value; save(); drawCast(); refreshShotChips(); drawFilms(); } },
      roles.map((r) => h("option", { value: r, selected: r === c.role }, ROLE[r])));
    const note = h("textarea", { rows: 3, value: c.note, placeholder: c.type === "audio" ? t("什么风格的音乐 / 什么声音") : t("想要的画风：色彩、笔触、光影…"),
      oninput: () => { c.note = note.value; save(); } });
    const media = c.type === "image" ? h("div.frame", { style: { maxHeight: "46vh" } }, h("img", { src: url, alt: c.name }))
      : h("audio", { src: url, controls: true, preload: "none", style: { width: "100%" } });
    if (c.type === "image") zoomable(media, c.name, url, "image", c.name);
    const dlg = dialog(t("编辑"), h("div.entry-edit", { style: { minWidth: "min(460px, 86vw)" } }, media,
      h("div.row", h("div.field", { style: { flex: 1 } }, h("label", t("名字")), name), h("div.field", h("label", t("用途")), role)),
      h("div.field", h("label", t("说明（写提示词时用）")), note)),
      [h("button.btn.go", { type: "button", onclick: () => dlg.close() }, t("完成"))]);
  }

  // 从已有选: a picture or sound uploaded before, or a generated picture
  function pickCardFromLibrary() {
    pickExisting({ title: t("选配乐、画风参考或音效"), kinds: ["image", "audio"], room: 20, onPick: (list) => {
      for (const it of list) {
        const isAudio = it.kind === "audio";
        const name = it.from === "upload" ? it.name.replace(/\.[^.]+$/, "").slice(0, 12) : t("新素材");
        doc.cards.push({ id: uid(), type: it.kind, src: it.ref, url: it.url, name, role: isAudio ? "music" : "style", note: "" });
      }
      treeOpen.other = true;
      save(); drawCast(); refreshShotChips(); drawFilms();
    } });
  }

  // ---------------------------------------------------------- board
  const strip = h("div.strip");
  const films = h("div.films");
  function drawBoard() {
    const story = h("textarea", { rows: 3, value: doc.story, placeholder: t("用几句话讲这个故事：谁、想要什么、发生了什么、结果怎样。"),
      oninput: () => { doc.story = story.value; save(); } });
    const style = h("input", { value: doc.style, placeholder: t("画风：例如 真人电影感、日系动画、3D 卡通…"),
      oninput: () => { doc.style = style.value; save(); } });
    const total = h("input", { type: "number", min: 4, max: 180, value: Math.round(totalSeconds()) || 15, "aria-label": t("总时长（秒）") });
    const count = h("input", { type: "number", min: 1, max: 24, placeholder: t("自动"), "aria-label": t("镜头数") });
    const splitBtn = h("button.btn.go", { onclick: () => split(story.value, +total.value, count.value ? +count.value : null, splitBtn) }, t("AI 拆分镜"));
    clear(board,
      h("div.block", h("div.block-head", h("h2", t("故事"))),
        h("div.story", story, h("div.side",
          h("div.field", h("label", t("总时长（秒）")), total),
          h("div.field", h("label", t("镜头数")), count), splitBtn)),
        h("div.look-row",
          h("div.field.res", h("label", t("分辨率")), resBox),
          h("div.field", { style: { flex: 1, minWidth: 0 } }, h("label", t("整片画风")), style)),
        doc.logline ? h("p.logline", doc.logline) : null),
      h("div.block", h("div.block-head", h("h2", t("分镜")),
        h("span.hint", t("点镜头编辑，拖动调整顺序；黄色「接」表示从上一镜最后一帧续拍"))), strip, batch),
      h("div.block", h("div.block-head", h("h2", t("成片"))), films));
    drawStrip(); drawFilms();
  }

  async function split(text, total, count, btn) {
    if (!text.trim()) { toast(t("先写几句故事"), true); return; }
    await flush();
    let res;
    try {
      res = await busy(btn, t("AI 正在拆…"), (label) => runTask(api(`api/projects/${pid}/split`, { body: { story: text, total, count } }),
        (s) => label(t("AI 正在拆… {v} 秒", { v: Math.round(s) }))));
    } catch (e) { toast(e.message, true); return; }
    const shots = res.shots.map((s) => ({ ...s, refs: s.refs || [], id: uid(), prompt: "", chosen: null }));
    const apply = (mode) => {
      dlg.close();
      if (mode === "replace") doc.shots = shots; else doc.shots.push(...shots);
      if (res.logline) doc.logline = res.logline;
      if (doc.shots[0]) doc.shots[0].link = "cut";
      sel = shots[0].id;
      save(); drawBoard(); drawInspector(); drawRuntime();
    };
    const preview = h("ol", { style: { margin: 0, paddingLeft: "22px", display: "flex", flexDirection: "column", gap: "10px" } },
      shots.map((s, i) => h("li",
        h("b", `${s.title || t("镜头")}  `), h("span.tc.hint", timecode(s.seconds)),
        i && s.link !== "cut" ? h("span.tag", { style: { marginLeft: "8px" } }, LINK_NAME[s.link]) : null,
        h("div", s.text), s.dialogue ? h("div.hint", t("台词：") + s.dialogue) : null,
        s.cards.length || (s.refs || []).length ? h("div.hint", t("出场：") + [...s.cards.map((id) => (cardById(id) || {}).name),
          ...(s.refs || []).map((r) => (entryOf(r.id)[1] || {}).name)].filter(Boolean).join(t("、"))) : null)));
    const dlg = dialog(t("AI 拆出了 {n} 个镜头", { n: shots.length }), [res.logline ? h("p.logline", res.logline) : null, preview],
      [doc.shots.length ? h("button.btn", { onclick: () => apply("append") }, t("加到后面")) : null,
       h("button.btn.go", { onclick: () => apply("replace") }, doc.shots.length ? t("替换现有镜头") : t("用这套分镜"))]);
  }

  function drawStrip() {
    for (const id of [...picked]) if (shotIndex(id) < 0) picked.delete(id);
    const nodes = [];
    doc.shots.forEach((s, i) => {
      if (i > 0) nodes.push(h("div.join" + (s.link !== "cut" ? ".chain" : ""), { title: LINK_NAME[s.link] },
        { cut: t("切"), chain: t("接"), extend: t("续") }[s.link] || t("切")));
      nodes.push(shotCard(s, i));
    });
    nodes.push(h("button.add-shot", { onclick: addShot }, t("+ 加一个镜头")));
    strip.replaceChildren(...nodes);
    strip.classList.toggle("selecting", picked.size > 0);
    strip.style.setProperty("--ar", doc.aspect.replace(":", "/"));
    drawBatch();
  }

  function shotCard(s, i) {
    const take = currentTake(s);
    const active = shotJobs(s.id).find((j) => j.status === "running" || j.status === "queued");
    const frame = take ? h("div.frame", h("img", { src: take.poster_url, alt: "" })) : h("div.frame.empty");
    const name = s.title || s.text || t("第 {n} 镜", { n: i + 1 });
    const open = () => { sel = s.id; drawStrip(); drawInspector(); };
    const isPicked = picked.has(s.id);
    const tick = h("button.pick", { type: "button", role: "checkbox", "aria-checked": String(isPicked),
      title: isPicked ? t("取消勾选") : t("勾选，用来批量二采或放大"), "aria-label": t("勾选第 {n} 镜", { n: i + 1 }),
      onclick: (e) => { e.stopPropagation(); isPicked ? picked.delete(s.id) : picked.add(s.id); drawStrip(); } });
    frame.append(tick);
    const card = h("div.shot" + (s.id === sel ? ".on" : "") + (isPicked ? ".picked" : ""), { tabindex: 0, role: "button",
      "aria-label": t("第 {n} 镜：{name}", { n: i + 1, name }),
      onclick: (e) => {
        if (e.target.closest(".remove, .pick")) return;
        if (picked.size) { picked.has(s.id) ? picked.delete(s.id) : picked.add(s.id); drawStrip(); return; }
        open();
      },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); open(); } } },
      frame, h("span.num", two(i + 1)),
      active ? h("span.state", h("i.status-dot." + active.status, { title: active.stage })) : null,
      h("div.cap", h("span.tc", timecode(framesFor(s.seconds) / 24)), h("span.t", s.title || s.text || t("（还没写内容）"))),
      removeButton(t("第 {n} 镜", { n: i + 1 }), () => deleteShot(s.id)));
    sortable(card, { group: "shots", index: i, count: doc.shots.length, handle: card, onMove: (from, to) => {
      if (!moveItem(doc.shots, from, to)) return;
      doc.shots[0].link = "cut";
      save(); drawStrip(); drawInspector();
    } });
    return card;
  }

  function deleteShot(id) {
    const i = shotIndex(id);
    if (i < 0) return;
    const s = doc.shots[i];
    const n = shotJobs(id).length;
    if (!confirm(t("删除第 {n} 镜「{v}」？", { n: i + 1, v: s.title || s.text || t("未命名") }) + (n ? t("\n已渲染的 {n} 条结果还会留在「作品」里。", { n }) : ""))) return;
    doc.shots.splice(i, 1);
    picked.delete(id);
    if (doc.shots[0]) doc.shots[0].link = "cut";
    if (sel === id) sel = (doc.shots[i] || doc.shots[i - 1] || {}).id || null;
    save(); drawStrip(); drawInspector(); drawRuntime();
  }

  // ---------------------------------------------------------- 批量二采 / 放大 (queued one after another)
  const batch = h("div.batch");
  function drawBatch() {
    if (!picked.size) {
      clear(batch, doc.shots.length > 1 ? h("button.btn.small.ghost", { type: "button",
        onclick: () => { doc.shots.forEach((s) => picked.add(s.id)); drawStrip(); } }, t("全选镜头，批量提升画质")) : null);
      batch.classList.remove("on");
      return;
    }
    const ready = [...picked].filter((id) => currentTake(doc.shots[shotIndex(id)]));
    const op = (k, label) => h("button.btn.small" + (k === "refine" ? ".go" : ""), { type: "button",
      disabled: !ready.length, onclick: () => batchFinish(k) }, label);
    batch.classList.add("on");
    clear(batch,
      h("button.btn.small.ghost", { type: "button", onclick: () => { doc.shots.forEach((s) => picked.add(s.id)); drawStrip(); } }, t("全选")),
      h("button.btn.small.ghost", { type: "button", onclick: () => { picked.clear(); drawStrip(); } }, t("全不选")),
      h("span.sel-count", t("已选 {n} 个镜头", { n: picked.size }) + (ready.length < picked.size ? t("（{v} 个还没有成片，会跳过）", { v: picked.size - ready.length }) : "")),
      h("span.spacer"), op("refine", t("二采")), op("upscale", t("放大")), op("both", t("二采 + 放大")));
  }

  async function batchFinish(op) {
    const ids = doc.shots.filter((s) => picked.has(s.id) && currentTake(s)).map((s) => s.id);
    if (!ids.length) { toast(t("选中的镜头都还没有成片"), true); return; }
    let strength = "medium", model = null, scale = savedScale(), info = null;
    const go = async () => {
      dlg.close();
      await flush();
      try {
        const res = await api(`api/projects/${pid}/finish`, { body: { shots: ids, op, strength, model, scale } });
        // the new take becomes the chosen one as soon as it is done (until then the old one stays in use)
        for (const { shot, job } of res.jobs) { const s = doc.shots[shotIndex(shot)]; if (s) s.chosen = job.id; }
        if (res.jobs.length) save();
        picked.clear(); drawStrip(); drawTakes();
        toast(t("已排进队列：{n} 个镜头，一个接一个处理", { n: res.jobs.length }) + (res.skipped.length ? t("；跳过 {n} 个", { n: res.skipped.length }) : ""));
        if (res.skipped.length) dialog(t("这些镜头跳过了"), h("ul", res.skipped.map((x) => h("li", tr(x.reason)))));
        refreshJobs();
      } catch (e) { toast(e.message, true); }
    };
    const opt = (val, cur, set, name, text) => h("button.btn" + (val === cur ? ".go" : ""), { type: "button",
      style: { justifyContent: "flex-start", height: "auto", padding: "10px 12px" }, onclick: () => { set(val); draw(); } },
      h("div", { style: { textAlign: "left" } }, h("b", name), h("div.hint", text)));
    const body = h("div", { style: { display: "flex", flexDirection: "column", gap: "8px" } });
    // shots differ in size: the factor row shows no sizes; one that would pass 4K is lowered for that shot
    const pickModel = () => {
      if (!info) return;
      const cur = info.upscalers.find((u) => u.id === model);
      if (!cur || !cur.scales.includes(scale)) model = (info.upscalers.find((u) => u.scales.includes(scale)) || {}).id || null;
    };
    const draw = () => clear(body,
      h("p.hint", { style: { margin: 0 } }, t("对 {n} 个镜头各自选用的那条做处理。任务排进队列，显卡一次只做一个；", { n: ids.length })
        + t("做好后自动换成新的那条（不满意可以在候选里选回原来的）。")),
      op !== "upscale" ? [h("b", t("二采力度")),
        opt("light", strength, (v) => { strength = v; }, t("轻"), t("只补细节和清晰度，几乎不改画面")),
        opt("medium", strength, (v) => { strength = v; }, t("中（推荐）"), t("细节更多，脸和材质会更精致")),
        opt("strong", strength, (v) => { strength = v; }, t("重"), t("允许小幅改动，适合原片有瑕疵时"))] : null,
      op !== "refine" ? [h("b", t("放大倍数")),
        info ? scaleRow(info, null, scale, (v) => { scale = v; pickModel(); draw(); }) : null,
        h("p.hint", { style: { margin: 0 } }, t("哪个镜头放大后会超过 4K，就自动改成不超过 4K 的最大倍数。")),
        h("b", t("放大模型")), info ? modelList(info, scale, (u) => { model = u.id; draw(); }, { selected: model })
          : h("p.hint", t("读取放大模型…"))] : null);
    draw();
    const dlg = dialog({ refine: t("批量二采"), upscale: t("批量放大"), both: t("批量二采 + 放大") }[op], body,
      [h("button.btn.go", { type: "button", onclick: go }, t("开始（{n} 个）", { n: ids.length }))]);
    dlg.style.maxWidth = "460px";
    if (op !== "refine") {
      try { info = await upscaleInfo(); if (!info.scales.includes(scale)) scale = 2; pickModel(); draw(); }
      catch { /* keep the default */ }
    }
  }

  function addShot() {
    const s = { id: uid(), title: "", seconds: 4, text: "", dialogue: "", cards: [], refs: [], link: doc.shots.length ? "chain" : "cut", prompt: "", chosen: null };
    const prev = doc.shots[doc.shots.length - 1];
    if (prev) { s.cards = [...prev.cards]; s.refs = (prev.refs || []).map((r) => ({ id: r.id, items: [...r.items] })); }
    doc.shots.push(s);
    sel = s.id;
    save(); drawStrip(); drawInspector(); drawRuntime();
  }

  // ---------------------------------------------------------- inspector
  let takesBox = null;
  let chipsBox = null;
  let castCount = null;
  function drawInspector() {
    const i = shotIndex(sel);
    if (i < 0) {
      clear(inspector, h("p.empty-note", doc.shots.length ? t("点一个镜头来编辑。") : t("还没有镜头。写好故事后点「AI 拆分镜」，或者在分镜里「加一个镜头」。")));
      takesBox = chipsBox = castCount = null;
      return;
    }
    const s = doc.shots[i];
    const title = h("input", { value: s.title, placeholder: t("镜头标题"), oninput: () => { s.title = title.value; save(); drawStrip(); } });
    const tcEl = h("span.tc", { style: { fontSize: "22px" } });
    const showTc = () => { const fr = framesFor(s.seconds); clear(tcEl, timecode(fr / 24)); };
    const dur = h("input", { type: "range", min: 2, max: 15, step: 0.5, value: s.seconds, "aria-label": t("镜头时长"), style: { flex: 1, accentColor: "var(--marker)" },
      oninput: () => { s.seconds = +dur.value; showTc(); save(); drawStrip(); drawRuntime(); } });
    showTc();
    const text = h("textarea", { rows: 5, value: s.text, placeholder: t("这一镜发生什么：先写景别（特写/中景/远景），再写动作和方向，最后一句写镜头怎么动。"),
      oninput: () => { s.text = text.value; save(); drawStrip(); } });
    const dialogue = h("textarea", { rows: 2, value: s.dialogue, placeholder: t("台词（可选），例如  小雨: 停了。"),
      oninput: () => { s.dialogue = dialogue.value; save(); } });
    chipsBox = h("div.cast-pick");
    castCount = h("span.hint");
    refreshShotChips();
    const linkSeg = h("div.seg", Object.entries(LINK_NAME).map(([v, label]) =>
      h("button" + (s.link === v ? ".on" : ""), { type: "button", disabled: i === 0 && v !== "cut",
        onclick: () => { s.link = v; save(); drawStrip(); drawInspector(); } }, label)));
    const prompt = h("textarea.code", { rows: 8, value: s.prompt, spellcheck: false,
      placeholder: t("留空：渲染时 AI 会根据上面的描述和出场卡片自动写，每次抽卡都会重新写一版。\n想固定提示词，就点「AI 先写出来」再修改。"),
      oninput: () => { s.prompt = prompt.value; save(); } });
    const writeBtn = h("button.btn.small", { onclick: async () => {
      await flush();
      try {
        const res = await busy(writeBtn, t("AI 正在写…"), (label) => runTask(api(`api/projects/${pid}/shots/${s.id}/prompt`, { body: {} }),
          (secs) => label(t("AI 正在写… {v} 秒", { v: Math.round(secs) }))));
        s.prompt = res.prompt; prompt.value = res.prompt; save();
        toast(res.problems.length ? t("写好了，格式提示：") + res.problems.map(tr).join(t("；")) : t("写好了，渲染时会用这版"));
      } catch (e) { toast(e.message, true); }
    } }, t("AI 先写出来"));
    const r1 = h("button.btn.go", { onclick: () => renderShots([s.id], 1, r1) }, t("渲染这一镜"));
    const r2 = h("button.btn", { onclick: () => renderShots([s.id], 2, r2) }, t("再抽 2 条"));
    const imp = h("button.btn", { onclick: () => popMenu(imp, [
      [t("上传视频文件…"), () => { shotFileIn.onchange = () => importFile(s, imp); shotFileIn.click(); }],
      [t("从作品或素材选…"), () => pickExisting({ title: t("选一段视频作为这一镜"), kinds: ["video"], room: 1,
        onPick: ([it]) => importTake(s, it.ref, imp) })]]),
      title: t("用一段做好的视频当这一镜，不用渲染") }, t("导入视频"));
    takesBox = h("div.takes");
    clear(inspector,
      h("div.head", h("span.num", two(i + 1)), title),
      h("div.field", h("label", t("时长")), h("div.duration", dur, tcEl)),
      h("div.field", h("label", t("画面")), text),
      h("div.field", h("label", t("台词")), dialogue),
      h("div.field", h("div.block-head", h("label.label", { style: { flex: 1 } }, t("出场")), castCount), chipsBox),
      h("div.field", h("label", t("和上一镜的关系")), linkSeg,
        h("span.hint", { cut: t("换一个角度或场景，直接切过去。"),
          chain: t("从上一镜选中那条的最后一帧继续拍，画面接得上，动作和声音重新开始。"),
          extend: t("把上一镜最后 1.6 秒的画面和声音锁住接着拍，动作、运镜和声音都连着，像一个长镜头。") }[s.link] || "")),
      h("div.field", h("div.block-head", h("label.label", { style: { flex: 1 } }, t("提示词")), writeBtn,
        s.prompt ? h("button.btn.small.ghost", { onclick: () => { s.prompt = ""; prompt.value = ""; save(); } }, t("改回自动")) : null), prompt),
      h("div.btn-row", r1, r2, imp, shotFileIn),
      h("div.block", h("h2", t("这一镜的候选")), takesBox));
    drawTakes();
  }

  // 出场: tick the actors / scenes / props in this shot; click a tile to choose which of its files to send
  function refreshShotChips() {
    if (!chipsBox) return;
    const s = doc.shots[shotIndex(sel)];
    if (!s) return;
    s.refs = s.refs || [];
    const refOf = (id) => s.refs.find((r) => r.id === id);
    const setItems = (e, items) => {
      const r = refOf(e.id);
      if (!items.length) s.refs = s.refs.filter((x) => x.id !== e.id);
      else if (r) r.items = items;
      else s.refs.push({ id: e.id, items });
      save(); refreshShotChips();
    };
    const defaults = (e) => {
      const pic = e.items.find((it) => it.type === "image"), snd = e.items.find((it) => it.type === "audio");
      return [pic, snd].filter(Boolean).map((it) => it.id);
    };
    // counts against what one shot can take
    let pics = 0, snds = 0;
    for (const id of s.cards) { const c = cardById(id); if (c && c.role !== "music") c.type === "image" ? pics++ : snds++; }
    for (const r of s.refs) {
      const [, e] = entryOf(r.id);
      if (!e) continue;
      for (const it of e.items) if (r.items.includes(it.id)) it.type === "image" ? pics++ : snds++;
    }
    if (castCount) {
      castCount.textContent = t("参考图 {pics}/{MAX_PICS} · 声音 {snds}/{MAX_AUDIOS}", { pics, MAX_PICS, snds, MAX_AUDIOS });
      castCount.classList.toggle("warn", pics > MAX_PICS || snds > MAX_AUDIOS);
      castCount.title = pics > MAX_PICS || snds > MAX_AUDIOS ? t("超出了一个镜头能参考的数量，点开出场的卡片少选几个") : "";
    }
    const groups = LIB_KINDS.filter((k) => castOf(k).length).map((k) => {
      const tiles = castOf(k).map((e) => {
        const r = refOf(e.id);
        const on = !!r;
        const used = on ? e.items.filter((it) => r.items.includes(it.id)) : [];
        const cover = used.find((it) => it.type === "image") || e.items.find((it) => it.type === "image");
        const tick = h("button.pick", { type: "button", role: "checkbox", "aria-checked": String(on),
          "aria-label": t("{v}勾选{v2}「{name}」", { v: on ? t("取消") : "", v2: KIND[k].name, name: e.name }), title: on ? t("不出场") : t("出场（默认用第一张图）"),
          onclick: (ev) => {
            ev.stopPropagation();
            if (on) setItems(e, []);
            else if (defaults(e).length) setItems(e, defaults(e));
            else toast(t("「{name}」还没有文件，去「{v}」页面添加", { name: e.name, v: KIND[k].name }), true);
          } });
        const more = on && used.length ? `${used.length}/${e.items.length}` : e.items.length > 1 ? t("{n} 个", { n: e.items.length }) : "";
        return h("div.cast-tile" + (on ? ".on" : ""), { tabindex: 0, role: "button", title: t("点开挑这一镜用哪些图和声音"),
          onclick: () => chooseItems(k, e, on ? r.items : defaults(e), (items) => setItems(e, items)),
          onkeydown: (ev) => { if ((ev.key === "Enter" || ev.key === " ") && ev.target === ev.currentTarget) {
            ev.preventDefault(); chooseItems(k, e, on ? r.items : defaults(e), (items) => setItems(e, items)); } } },
          h("div.frame" + (cover ? "" : ".audio"), cover ? h("img", { src: cover.url, alt: "" }) : h("span", "♪")),
          tick, h("span.n", e.name), more ? h("span.k", more) : null);
      });
      return h("div.cast-group", h("div.cast-group-head", h("b", KIND[k].name)), h("div.cast-tiles", tiles));
    });
    const own = doc.cards.filter((c) => c.role !== "music");
    clear(chipsBox, groups.length || own.length ? null
      : h("p.hint", { style: { margin: 0 } }, t("先在左边「本片素材」里点 + 导入演员、场景、道具，这里就能勾选。")),
      groups, own.length ? h("div.cast-group", h("div.cast-group-head", h("b", t("其他"))),
      h("div.chips", own.map((c) => h("button.chip" + (s.cards.includes(c.id) ? ".on" : ""), { type: "button",
        "aria-pressed": s.cards.includes(c.id),
        onclick: () => {
          s.cards = s.cards.includes(c.id) ? s.cards.filter((x) => x !== c.id) : [...s.cards, c.id];
          save(); refreshShotChips();
        } }, c.type === "image" ? h("img", { src: c.url || srcUrl(c.src), alt: "" }) : h("span.ico", "♪"),
        `${c.name} · ${ROLE[c.role] || c.role}`)))) : null);
  }

  function drawTakes() {
    if (!takesBox) return;
    const s = doc.shots[shotIndex(sel)];
    if (!s) return;
    const cur = currentTake(s);
    syncTakes(takesBox, shotJobs(s.id), {
      chosenId: cur && cur.id, compact: false,
      onChoose: (job) => { s.chosen = job.id; save(); drawStrip(); drawTakes(); },
    }, h("p.empty-note", { style: { gridColumn: "1/-1" } }, t("还没有渲染。点「渲染这一镜」，或者「导入视频」。")));
  }

  // 导入视频: a finished video becomes a take of this shot and is chosen right away (合成、接上一镜 use it)
  async function importFile(s, btn) {
    const f = shotFileIn.files[0];
    shotFileIn.value = "";
    if (!f) return;
    try {
      const m = await busy(btn, t("上传中…"), () => upload(f));
      if (m.kind !== "video") throw new Error(t("只能导入视频"));
      await importTake(s, m.ref, btn);
    } catch (e) { toast(e.message, true); }
  }
  async function importTake(s, ref, btn) {
    await flush();
    try {
      const job = await busy(btn, t("导入中…"), () => api(`api/projects/${pid}/shots/${s.id}/import`, { body: { ref } }));
      s.chosen = job.id;
      if (job.duration) s.seconds = Math.min(20, Math.max(1, Math.round(job.duration * 10) / 10));
      save(); await refreshJobs(); drawStrip(); drawInspector();
      toast(t("已导入，并选作这一镜"));
    } catch (e) { toast(e.message, true); }
  }

  async function renderShots(ids, count, btn) {
    if (!ids.length) { toast(t("还没有镜头"), true); return; }
    const empty = ids.map((id) => doc.shots[shotIndex(id)]).filter((s) => !s.text.trim() && !s.prompt.trim());
    if (empty.length) { toast(t("有镜头还没写「画面」，先写一句再渲染"), true); return; }
    await flush();
    try {
      const res = await busy(btn, t("提交中…"), () => api(`api/projects/${pid}/render`, { body: { shots: ids, count } }));
      toast(t("已加入队列：{n} 条。AI 会先为每个镜头写提示词，再渲染", { n: res.length }));
      refreshJobs();
    } catch (e) { toast(e.message, true); }
  }

  // ---------------------------------------------------------- films
  function drawFilms() {
    const musicCards = doc.cards.filter((c) => c.role === "music");
    const music = h("select", { onchange: () => { doc.music.card = music.value || null; save(); } },
      h("option", { value: "" }, t("不加配乐")), musicCards.map((c) => h("option", { value: c.id, selected: doc.music.card === c.id }, c.name)));
    const vol = h("input", { type: "range", min: 0, max: 1, step: 0.05, value: doc.music.volume, "aria-label": t("配乐音量"),
      oninput: () => { doc.music.volume = +vol.value; volText.textContent = `${Math.round(vol.value * 100)}%`; save(); } });
    const volText = h("span.hint", `${Math.round(doc.music.volume * 100)}%`);
    const list = h("div.takes", { style: { display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(220px, 1fr))", gap: "14px" } });
    clear(films,
      h("div.music-row", h("span", t("配乐")), music, musicCards.length ? [h("span", t("音量")), vol, volText]
        : h("span.hint", t("（在左边「本片素材 › 其他」点 + 加一段音频，用途选「配乐」）"))),
      h("p.hint", { style: { margin: 0 } }, t("合成时按顺序拼接每个镜头选中的那条（没选就用最新的一条），各镜头自己的声音保留，配乐垫在下面。")),
      list);
    syncTakes(list, jobs.filter((j) => j.kind === "film"), {}, h("p.empty-note", t("还没有合成过。所有镜头都有成片后，点右上角「合成成片」。")));
  }

  async function doAssemble(btn) {
    const missing = doc.shots.map((s, i) => (currentTake(s) ? null : i + 1)).filter(Boolean);
    if (!doc.shots.length) { toast(t("还没有镜头"), true); return; }
    if (missing.length) { toast(t("第 {v} 镜还没有成片", { v: missing.join(t("、")) }), true); return; }
    await flush();
    try {
      await busy(btn, t("提交中…"), () => api(`api/projects/${pid}/assemble`, { body: {} }));
      toast(t("开始合成，完成后在「成片」里"));
      refreshJobs();
    } catch (e) { toast(e.message, true); }
  }

  // ---------------------------------------------------------- live updates
  let lastSig = "";
  const off = onJobs((all) => {
    jobs = all.filter((j) => j.project === pid);
    const sig = jobs.map((j) => j.id + j.status + j.stage + Math.floor(j.progress || 0)).join();
    if (sig === lastSig) return;
    lastSig = sig;
    drawStrip(); drawTakes();
    const filmList = films.querySelector(".takes");
    if (filmList) syncTakes(filmList, jobs.filter((j) => j.kind === "film"), {}, h("p.empty-note", t("还没有合成过。")));
  });
  jobs = store.jobs.filter((j) => j.project === pid);

  await loadLibrary();
  syncCast();
  drawHead(); drawCast(); drawBoard(); drawInspector();
  refreshJobs();
  const onFocus = async () => { await loadLibrary(); syncCast(); drawCast(); refreshShotChips(); };
  window.addEventListener("focus", onFocus);
  const beforeUnload = () => { if (saveTimer) save(true); };
  window.addEventListener("beforeunload", beforeUnload);
  return () => { off(); window.removeEventListener("beforeunload", beforeUnload); window.removeEventListener("focus", onFocus);
    if (saveTimer) save(true); };
}

function srcUrl(src) {
  const [p, name] = src.split(":");
  return ({ u: "files/uploads/", o: "files/outputs/", d: "files/derived/" })[p] + name;
}
