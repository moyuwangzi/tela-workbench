// 演员 / 场景 / 道具: the shared library the director's shots pick from. One entry = one person, place or
// object with as many reference files as it needs (a setting sheet per outfit, a voice sample, …).
// Click a card to edit it; × deletes it; drag to reorder.
import { api, runTask, upload, h, clear, toast, dialog, busy, xIcon, glyph } from "./core.js";
import { zoomable, removeButton, dimsLabel, sortable, moveItem, viewMaterial } from "./material.js";
import { pickExisting } from "./picker.js";
import { t, tr } from "./i18n.js";

export const KIND = {
  actor: { name: t("演员"), fresh: t("新演员"), add: t("新建演员"), route: "actors", audio: true,
    intro: t("每个演员可以放多张设定图（不同服装、发型各一张）和一段参考声音。导演台里勾选演员时，再挑这一镜用哪几张。"),
    imageLabel: t("设定图"), audioLabel: t("参考声音"), labelHint: t("比如 校服、便服、正面"),
    note: t("必须保持的特征：脸、发型、体型、标志性的服装或颜色…") },
  scene: { name: t("场景"), fresh: t("新场景"), add: t("新建场景"), route: "scenes", audio: true,
    intro: t("一个地点放几张不同角度或时段的图，也可以放一段环境声。"),
    imageLabel: t("场景图"), audioLabel: t("环境声"), labelHint: t("比如 白天、夜晚、远景"),
    note: t("这个地方的样子：布局、光线、季节、关键陈设…") },
  prop: { name: t("道具"), fresh: t("新道具"), add: t("新建道具"), route: "props", audio: false,
    intro: t("重要的物件：多放几个角度，镜头里会更认得出来。"),
    imageLabel: t("道具图"), labelHint: t("比如 正面、打开时"),
    note: t("必须保持的特征：形状、颜色、材质、上面的文字…") },
};
// a name nobody chose yet: the default one in any interface language (entries made before keep "新演员")
export const unnamed = (name) => !name || /^新(演员|场景|道具)$/.test(name) || Object.values(KIND).some((k) => k.fresh === name);

const counts = (e) => {
  const pics = e.items.filter((i) => i.type === "image").length;
  const snd = e.items.filter((i) => i.type === "audio").length;
  return [pics ? t("{pics} 张图", { pics }) : "", snd ? t("{snd} 段声音", { snd }) : ""].filter(Boolean).join(" · ") || t("还没有放文件");
};

export function mountKind(kind) {
  return (root) => mount(root, kind);
}

async function mount(root, kind) {
  const K = KIND[kind];
  let list = [];
  const grid = h("div.grid.entries");
  const count = h("span.hint");
  const newBtn = h("button.btn.go", { type: "button", onclick: async () => {
    try {
      const e = await busy(newBtn, t("创建中…"), () => api(`api/library/${kind}`, { body: { name: KIND[kind].fresh, note: "", items: [] } }));
      list.push({ ...e, used: 0 });
      draw();
      editEntry(kind, e, (saved) => { replace(saved); });
    } catch (err) { toast(err.message, true); }
  } }, K.add);
  root.append(h("div.page.entries-page",
    h("div.page-head", h("h1", K.name), count, newBtn),
    h("p.hint", { style: { margin: 0, maxWidth: "72ch" } }, K.intro),
    grid));

  const replace = (saved) => {
    const i = list.findIndex((x) => x.id === saved.id);
    if (i >= 0) list[i] = { ...list[i], ...saved };
    draw();
  };

  function draw() {
    count.textContent = list.length ? t("{n} 个", { n: list.length }) : "";
    if (!list.length) {
      grid.replaceChildren(h("p.empty-note", { style: { gridColumn: "1/-1" } },
        t("还没有{name}。点「新建{name}」，放上图片{v}。", { name: K.name, v: K.audio ? t("和声音") : "" })));
      return;
    }
    grid.replaceChildren(...list.map((e, i) => card(e, i)));
  }

  function card(e, i) {
    const cover = e.items.find((it) => it.type === "image");
    const frame = h("div.frame" + (cover ? "" : ".audio"),
      cover ? h("img", { src: cover.url, alt: e.name, loading: "lazy" }) : h("span.note", e.items.length ? "♪" : t("＋")),
      cover && e.items.some((it) => it.type === "audio") ? h("span.badge", t("♪ 有声音")) : null);
    const open = () => editEntry(kind, e, replace);
    const el = h("div.cell.entry", { tabindex: 0, role: "button", "aria-label": t("编辑{name}「{name2}」", { name: K.name, name2: e.name }),
      onclick: (ev) => { if (!ev.target.closest(".remove")) open(); },
      onkeydown: (ev) => { if ((ev.key === "Enter" || ev.key === " ") && ev.target === el) { ev.preventDefault(); open(); } } },
      frame,
      h("div.cap", h("span.t", e.name), h("span.m", h("span", counts(e)),
        e.used ? h("span", t("用在 {used} 个镜头", { used: e.used })) : null)),
      removeButton(t("{name}「{name2}」", { name: K.name, name2: e.name }), async () => {
        const warn = e.used ? t("\n导演台里有 {used} 个镜头勾选了它，删除后这些镜头不再参考它。", { used: e.used }) : "";
        if (!confirm(t("删除{name}「{name2}」？上传的图片和声音仍留在「素材」里。{warn}", { name: K.name, name2: e.name, warn }))) return;
        try {
          await api(`api/library/${kind}/${e.id}`, { method: "DELETE" });
          list = list.filter((x) => x.id !== e.id);
          draw();
        } catch (err) { toast(err.message, true); }
      }));
    sortable(el, { group: `lib-${kind}`, index: i, count: list.length, handle: el, onMove: async (from, to) => {
      if (!moveItem(list, from, to)) return;
      draw();
      try { await api(`api/library/${kind}/order`, { body: { ids: list.map((x) => x.id) } }); }
      catch (err) { toast(err.message, true); }
    } });
    return el;
  }

  try { list = (await api(`api/library`))[kind]; } catch (err) { toast(err.message, true); }
  draw();
}

// ------------------------------------------------------------------ editing one entry
export function editEntry(kind, entry, onSaved) {
  const K = KIND[kind];
  const e = { ...entry, items: entry.items.map((it) => ({ ...it })) };
  let timer = null, saving = Promise.resolve();
  const status = h("span.hint");
  const save = (now = false) => {
    clearTimeout(timer);
    status.textContent = t("未保存");
    const run = () => {
      saving = saving.then(async () => {
        try {
          status.textContent = t("保存中…");
          const out = await api(`api/library/${kind}/${e.id}`, { method: "PUT",
            body: { name: e.name, note: e.note, items: e.items.map(({ id, src, label }) => ({ id, src, label })) } });
          // keep local item ids in step with the server (new items get theirs there)
          out.items.forEach((it, i) => { if (e.items[i]) Object.assign(e.items[i], { id: it.id, type: it.type, url: it.url }); });
          status.textContent = t("已保存");
          onSaved && onSaved({ ...out, used: entry.used || 0 });
        } catch (err) { status.textContent = t("保存失败"); toast(err.message, true); }
      });
      return saving;
    };
    if (now) return run();
    timer = setTimeout(run, 500);
    return null;
  };

  const name = h("input", { value: e.name, maxlength: 30, "aria-label": t("名字"),
    oninput: () => { e.name = name.value; save(); } });
  const note = h("textarea", { rows: 3, value: e.note, placeholder: K.note, oninput: () => { e.note = note.value; save(); } });
  const aiBtn = h("button.btn.small", { type: "button", onclick: async () => {
    const pic = e.items.find((it) => it.type === "image");
    if (!pic) { toast(t("先放一张图"), true); return; }
    try {
      const res = await busy(aiBtn, t("识别中…"), () => runTask(api("api/cards/analyze", { body: { ref: pic.src } })));
      if (res.note) { e.note = res.note; note.value = res.note; }
      if (res.name && unnamed(e.name)) { e.name = res.name; name.value = res.name; }
      save();
    } catch (err) { toast(err.message, true); }
  } }, t("AI 识别"));

  const imgGrid = h("div.entry-items");
  const sndList = h("div.entry-sounds");
  const fileIn = h("input", { type: "file", hidden: true, multiple: true,
    accept: "image/png,image/jpeg,image/webp" + (K.audio ? ",audio/*" : "") });
  fileIn.onchange = async () => {
    for (const f of fileIn.files) {
      try {
        const m = await upload(f);
        if (m.kind === "video" || (m.kind === "audio" && !K.audio)) throw new Error(t("{name}只能放图片{v}", { name: K.name, v: K.audio ? t("或声音") : "" }));
        e.items.push({ src: m.ref, url: m.url, type: m.kind, label: "", width: m.width, height: m.height });
        drawItems(); save();
      } catch (err) { toast(err.message, true); }
    }
    fileIn.value = "";
  };
  const addBtn = h("button.btn.small", { type: "button", onclick: () => fileIn.click() }, t("上传"));
  const pickBtn = h("button.btn.small.ghost", { type: "button", onclick: () => pickExisting({
    title: t("给「{v}」选文件", { v: e.name || K.name }), kinds: K.audio ? ["image", "audio"] : ["image"], room: 24,
    onPick: (got) => {
      for (const it of got) e.items.push({ src: it.ref, url: it.url, type: it.kind, label: "" });
      drawItems(); save();
    } }) }, t("从已有选"));

  function drawItems() {
    const pics = e.items.filter((it) => it.type === "image");
    const snds = e.items.filter((it) => it.type === "audio");
    const remove = (it) => { e.items.splice(e.items.indexOf(it), 1); drawItems(); save(); };
    const label = (it) => h("input.label", { value: it.label || "", maxlength: 30, placeholder: K.labelHint,
      "aria-label": t("这个文件的说明"), oninput: (ev) => { it.label = ev.target.value; save(); } });
    clear(imgGrid, pics.length ? pics.map((it, i) => {
      const img = h("img", { src: it.url, alt: it.label || e.name });
      const frame = h("div.frame", img);
      zoomable(frame, `${e.name}${it.label ? " · " + it.label : ""}`, it.url, "image", it.label || e.name);
      const tile = h("div.entry-item", h("div.thumb", frame, dimsLabel(img, it.width, it.height)), label(it),
        removeButton(it.label || t("这张图"), () => remove(it)));
      sortable(tile, { group: "entry-pics", index: i, count: pics.length, handle: frame, onMove: (from, to) => {
        // reorder among pictures only, then write them back around the sounds
        if (!moveItem(pics, from, to)) return;
        e.items = [...pics, ...snds];
        drawItems(); save();
      } });
      return tile;
    }) : h("p.hint", { style: { margin: 0 } }, t("还没有{imageLabel}。第一张会作为封面，也是导演台勾选时默认用的那张。", { imageLabel: K.imageLabel })));
    if (K.audio) {
      clear(sndList, snds.length ? snds.map((it) => h("div.entry-sound",
        h("audio", { src: it.url, controls: true, preload: "none" }), label(it),
        h("button.btn.ghost.icon", { type: "button", title: t("去掉这段声音"), "aria-label": t("去掉这段声音"),
          onclick: () => remove(it) }, xIcon())))
        : h("p.hint", { style: { margin: 0 } }, kind === "actor"
          ? t("可选。几秒到十几秒清楚的说话声，镜头里会用这个音色说台词。") : t("可选。这个地方的环境声。")));
    }
  }
  drawItems();

  const dlg = dialog(t("编辑{name}", { name: K.name }), h("div.entry-edit",
    h("div.row", h("div.field", { style: { flex: 1 } }, h("label", t("名字")), name)),
    h("div.field", h("div.block-head", h("label.label", { style: { flex: 1 } }, t("特征描述（写提示词时用）")), aiBtn), note),
    h("div.field", h("div.block-head", h("label.label", { style: { flex: 1 } }, K.imageLabel + (K.audio ? t("与{audioLabel}", { audioLabel: K.audioLabel }) : "")),
      addBtn, pickBtn), fileIn, imgGrid,
      K.audio ? [h("label.label", { style: { marginTop: "6px" } }, K.audioLabel), sndList] : null)),
    [status, h("button.btn.go", { type: "button", onclick: async () => { await (timer ? save(true) : saving); dlg.close(); } }, t("完成"))]);
  dlg.classList.add("wide-dialog");
  dlg.addEventListener("close", () => { if (timer) save(true); });
  if (unnamed(e.name)) setTimeout(() => name.select(), 50);
}

// ------------------------------------------------------------------ the director's picker
// Pick which files of one entry a shot uses. onDone(ids) — an empty list means "not in this shot".
export function chooseItems(kind, entry, chosen, onDone) {
  const K = KIND[kind];
  const picked = new Set(chosen);
  const tiles = h("div.choose-grid");
  const sum = h("span.hint");
  const draw = () => {
    clear(tiles, entry.items.map((it) => {
      const on = picked.has(it.id);
      const toggle = () => { on ? picked.delete(it.id) : picked.add(it.id); draw(); };
      const media = it.type === "image" ? h("img", { src: it.url, alt: it.label || entry.name })
        : h("div.audio-tile", h("span", "♪"), h("audio", { src: it.url, controls: true, preload: "none",
          onclick: (ev) => ev.stopPropagation() }));
      const zoom = it.type === "image" ? h("button.zoom", { type: "button", title: t("放大查看"), "aria-label": t("放大查看"),
        onclick: (ev) => { ev.stopPropagation(); viewMaterial(it.label || entry.name, it.url, "image"); } }, glyph("expand")) : null;
      return h("div.cell.choose" + (on ? ".picked" : ""), { tabindex: 0, role: "checkbox", "aria-checked": String(on),
        onclick: toggle, onkeydown: (ev) => { if (ev.key === " " || ev.key === "Enter") { ev.preventDefault(); toggle(); } } },
        h("div.frame", media, zoom), h("span.pick", { "aria-hidden": "true" }),
        h("div.cap", h("span.t", it.label || (it.type === "image" ? K.imageLabel : K.audioLabel))));
    }));
    const n = [...picked].length;
    sum.textContent = n ? t("选了 {n} 个", { n }) : t("一个都不选 = 这一镜不出现");
  };
  draw();
  const dlg = dialog(t("「{name}」这一镜用哪些", { name: entry.name }), h("div.choose-box",
    entry.note ? h("p.hint", { style: { margin: 0 } }, entry.note) : null,
    entry.items.length ? tiles : h("p.empty-note", t("这个{name}还没有文件，去「{name}」页面添加。", { name: K.name }))),
    [sum, h("button.btn", { type: "button", onclick: () => { dlg.close(); onDone([]); } }, t("不出场")),
     h("button.btn.go", { type: "button", onclick: () => {
       dlg.close();
       onDone(entry.items.filter((it) => picked.has(it.id)).map((it) => it.id)); // keep the entry's own order
     } }, t("确定"))]);
  dlg.classList.add("wide-dialog");
}
