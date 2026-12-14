// 「从已有选」: pick material that is already on the server, from earlier uploads (素材) or from
// finished takes (作品), instead of uploading it again. Used by 创作 slots and the 导演台 cast.
import { api, h, clear, dialog, timecode, ago, store } from "./core.js";
import { mediaFor } from "./take.js";
import { t, tr, LOCALE } from "./i18n.js";

const KIND_TEXT = { image: t("图片"), video: t("视频"), audio: t("声音") };

// kinds: which media kinds fit ("image", "video", "audio"); room: how many may still be added.
// onPick(list) gets [{ ref, url, kind, name, from: "upload" | "job" }] in the order they were picked.
export async function pickExisting({ title, kinds, room = 1, onPick }) {
  const multi = room > 1;
  let tab = "uploads";
  let uploads = [];
  const chosen = new Map(); // ref -> item, insertion order = pick order
  const seg = h("div.seg", { role: "group", "aria-label": t("来源") });
  const grid = h("div.grid.pick-grid");
  const note = h("span.hint");
  const addBtn = h("button.btn.go", { type: "button", onclick: () => finish([...chosen.values()]) }, t("添加"));
  const foot = multi ? h("div.pick-foot", note, h("span.spacer"), addBtn) : null;
  const dlg = dialog(title, h("div.picker", seg, grid, foot));
  dlg.classList.add("wide-dialog");

  const works = store.jobs.filter((j) => j.status === "done" && j.ref && kinds.includes(j.kind === "image" ? "image" : "video"));

  function finish(list) {
    if (!list.length) return;
    dlg.close();
    onPick(list);
  }
  function updateFoot() {
    if (!multi) return;
    note.textContent = chosen.size ? t("已选 {n} 个（最多 {room} 个）", { n: chosen.size, room }) : t("可以选 {room} 个", { room });
    addBtn.disabled = !chosen.size;
    addBtn.textContent = chosen.size ? t("添加 {n} 个", { n: chosen.size }) : t("添加");
  }
  function toggle(item, el) {
    if (!multi) { finish([item]); return; }
    if (chosen.has(item.ref)) chosen.delete(item.ref);
    else if (chosen.size < room) chosen.set(item.ref, item);
    else return;
    el.classList.toggle("picked", chosen.has(item.ref));
    updateFoot();
  }
  function cellFor(item, frameKids, capKids) {
    const el = h("button.cell" + (chosen.has(item.ref) ? ".picked" : ""), { type: "button", title: item.name,
      onclick: () => toggle(item, el) }, h("div.frame", frameKids, multi ? h("span.pick", { "aria-hidden": "true" }) : null),
      h("div.cap", capKids));
    return el;
  }

  function drawSeg() {
    const n = { uploads: uploads.length, works: works.length };
    clear(seg, [["uploads", t("上传的素材")], ["works", t("作品")]].map(([k, t]) => h("button" + (k === tab ? ".on" : ""),
      { type: "button", onclick: () => { tab = k; drawSeg(); draw(); } }, t, h("small", n[k]))));
  }
  function draw() {
    if (tab === "uploads") {
      if (!uploads.length) {
        grid.replaceChildren(h("p.empty-note", { style: { gridColumn: "1/-1" } },
          t("还没有上传过{v}。", { v: kinds.map((k) => KIND_TEXT[k].toLocaleLowerCase(LOCALE)).join(t("或")) })));
        return;
      }
      grid.replaceChildren(...uploads.map((it) => {
        const item = { ref: it.ref, url: it.url, kind: it.kind, name: it.original || it.name, from: "upload" };
        const media = it.kind === "image" ? h("img", { src: it.url, alt: "", loading: "lazy" })
          : it.kind === "video" ? h("video", { src: it.url + "#t=0.1", muted: true, preload: "metadata" })
          : h("span.note", "♪");
        const extra = it.duration && it.kind !== "image" ? h("span.badge.tc.dur", timecode(it.duration)) : null;
        return cellFor(item, [media, extra], [h("span.t", item.name),
          h("span.m", it.width ? h("span", `${it.width}×${it.height}`) : null, h("span", ago(it.uploaded)))]);
      }));
    } else {
      if (!works.length) {
        grid.replaceChildren(h("p.empty-note", { style: { gridColumn: "1/-1" } }, t("还没有可用的作品。")));
        return;
      }
      grid.replaceChildren(...works.slice(0, 120).map((j) => {
        const item = { ref: j.ref, url: j.url, kind: j.kind === "image" ? "image" : "video", name: j.title || j.id, from: "job" };
        return cellFor(item, mediaFor(j, { cover: true }), [h("span.t", item.name),
          h("span.m", h("span", ago(j.created)), j.width ? h("span", `${j.width}×${j.height}`) : null)]);
      }));
    }
  }

  drawSeg();
  grid.replaceChildren(h("p.hint", t("加载中…")));
  updateFoot();
  try {
    uploads = (await api("api/uploads")).items.filter((it) => kinds.includes(it.kind));
  } catch (e) {
    uploads = [];
    grid.replaceChildren(h("p.error", e.message));
  }
  if (!uploads.length && works.length) tab = "works";
  drawSeg();
  draw();
}
