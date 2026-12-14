// 作品：everything ever rendered, filterable; open one to see exactly how it was made.
// Pick several (tick box, Shift-click) to download them as one zip or delete them; × deletes one.
import { api, h, clear, toast, dialog, timecode, ago, onJobs, refreshJobs, RECIPE_NAME, STATUS_TEXT, glyph } from "./core.js";
import { mediaFor, openViewer } from "./take.js";
import { removeButton } from "./material.js";
import { selection, selectBar, download } from "./select.js";
import { t, tr } from "./i18n.js";

const FILTERS = [["all", t("全部")], ["image", t("图片")], ["video", t("视频")], ["film", t("成片")], ["star", t("收藏")], ["failed", t("失败")]];
const busyJob = (j) => j.status === "queued" || j.status === "running";
const ext = (j) => (j.kind === "image" ? "png" : "mp4");

export function mount(root) {
  let filter = "all";
  let lastJobs = [];
  let shown = [];
  const seg = h("div.seg", { role: "group", "aria-label": t("筛选") });
  const grid = h("div.grid");
  const count = h("span.hint");
  const sel = selection({ grid, visible: () => shown.filter((j) => !busyJob(j)).map((j) => j.id), onChange: () => bar.update(shown.length) });
  const dlBtn = h("button.btn", { type: "button", onclick: downloadPicked }, t("下载"));
  const delBtn = h("button.btn.danger", { type: "button", onclick: deletePicked }, t("删除"));
  const bar = selectBar(sel, { info: null, actions: [dlBtn, delBtn] });
  root.append(h("div.page.library-page", h("div.page-head", h("h1", t("作品")), count, seg), grid, bar.el));

  const drawSeg = () => clear(seg, FILTERS.map(([k, label]) => h("button" + (k === filter ? ".on" : ""),
    { type: "button", onclick: () => { filter = k; drawSeg(); draw(lastJobs); sel.prune(); } }, label)));
  drawSeg();

  function pass(j) {
    if (filter === "all") return j.status !== "cancelled";
    if (filter === "image") return j.kind === "image" && j.status === "done";
    if (filter === "video") return j.kind === "video" && j.status === "done";
    if (filter === "film") return j.kind === "film";
    if (filter === "star") return j.starred;
    return j.status === "failed";
  }
  const sigs = new Map();
  function draw(jobs) {
    lastJobs = jobs;
    shown = jobs.filter(pass);
    count.textContent = t("{n} 个", { n: shown.length });
    if (!shown.length) {
      grid.replaceChildren(h("p.empty-note", { style: { gridColumn: "1/-1" } },
        filter === "all" ? t("还没有作品。去「创作」生成第一个吧。") : t("这个分类里还没有内容。")));
    } else {
      const nodes = shown.map((j) => {
        const sig = [j.status, j.starred, j.poster_url, j.title].join("|");
        let n = sigs.get(j.id);
        if (!n || n._sig !== sig) {
          n = cell(j);
          n._sig = sig;
          sigs.set(j.id, n);
        }
        return n;
      });
      if (nodes.length !== grid.children.length || nodes.some((n, i) => grid.children[i] !== n)) grid.replaceChildren(...nodes);
    }
    // a job deleted elsewhere (or that started running) can no longer be picked
    const ok = new Set(shown.filter((j) => !busyJob(j)).map((j) => j.id));
    if ([...sel.picked].some((id) => !ok.has(id))) sel.prune(); else sel.paint();
  }

  function cell(j) {
    const frame = j.status === "done" ? h("div.frame", mediaFor(j, { cover: true })) : h("div.frame.empty",
      h("div.pending", STATUS_TEXT[j.status]));
    frame.append(h("span.badge", j.starred ? h("b.fav", glyph("starred")) : null, RECIPE_NAME[j.recipe] || j.recipe));
    if (j.kind !== "image" && j.duration) frame.append(h("span.badge.tc.dur", timecode(j.duration)));
    if (!busyJob(j)) {
      frame.append(sel.box(j.id, j.title || j.id));
      frame.append(removeButton(j.title || t("这个作品"), () => removeOne(j)));
    }
    const open = () => openViewer(j, { onReuse: () => { location.hash = "#/create";
      setTimeout(() => window.dispatchEvent(new CustomEvent("reuse", { detail: j })), 50); } });
    return h("div.cell", { tabindex: 0, role: "button", "data-id": j.id,
      onclick: (e) => (busyJob(j) ? open() : sel.click(e, j.id, open)),
      onkeydown: (e) => { if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); open(); } } },
    frame,
    h("div.cap", h("span.t", j.title || j.id), h("span.m", h("span", ago(j.created)), j.width ? h("span", `${j.width}×${j.height}`) : null)));
  }

  async function removeOne(j) {
    if (!confirm(t("删除「{v}」？文件会一起删掉，无法恢复。", { v: j.title || j.id }))) return;
    try {
      await api(`api/jobs/${j.id}`, { method: "DELETE" });
      toast(t("已删除"));
      refreshJobs();
    } catch (e) { toast(e.message, true); }
  }

  const pickedJobs = () => lastJobs.filter((j) => sel.has(j.id));

  function downloadPicked() {
    const list = pickedJobs();
    const ready = list.filter((j) => j.status === "done" && j.url);
    if (!ready.length) { toast(t("选中的作品还没有出好的文件"), true); return; }
    if (ready.length === 1) download(ready[0].url, `${ready[0].id}.${ext(ready[0])}`);
    else download(`api/jobs/zip?ids=${ready.map((j) => j.id).join(",")}`);
    const skip = list.length - ready.length;
    toast(ready.length === 1 ? t("开始下载") : t("正在打包 {n} 个作品下载", { n: ready.length }) + (skip ? t("；{skip} 个失败或没有文件，跳过", { skip }) : ""));
  }

  function deletePicked() {
    const list = pickedJobs();
    const starred = list.filter((j) => j.starred).length;
    const shots = list.filter((j) => j.project).length;
    const go = h("button.btn.danger", { type: "button", onclick: async () => {
      go.disabled = true;
      try {
        const r = await api("api/jobs/delete", { body: { ids: list.map((j) => j.id) } });
        dlg.close();
        sel.none();
        toast(t("已删除 {n} 个", { n: r.deleted.length }) + (r.skipped.length ? t("；{n} 个正在排队或渲染，没有删", { n: r.skipped.length }) : ""));
        refreshJobs();
      } catch (e) { go.disabled = false; toast(e.message, true); }
    } }, t("删除 {n} 个", { n: list.length }));
    const dlg = dialog(t("删除选中的 {n} 个作品？", { n: list.length }), h("div.confirm-all",
      h("p", t("作品文件会一起删掉，无法恢复。")),
      starred ? h("p.warn", t("其中 {starred} 个已收藏。", { starred })) : null,
      shots ? h("p.warn", t("其中 {shots} 个是导演台的镜头，删除后对应的镜头会没有画面。", { shots })) : null,
      h("div.btn-row.end", go)));
  }

  const off = onJobs(draw);
  refreshJobs();
  return () => { off(); sel.destroy(); };
}
