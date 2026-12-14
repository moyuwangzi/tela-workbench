// 创作：pick what you want to make, drop materials into named slots, let the AI write the prompt, render.
import { api, runTask, upload, h, clear, toast, dialog, timecode, framesFor, busy, store, onJobs, refreshJobs, recipes, sizeFor, glyph } from "./core.js";
import { syncTakes, mediaFor } from "./take.js";
import { zoomable, removeButton, dimsLabel, sortable, moveItem } from "./material.js";
import { pickExisting } from "./picker.js";
import { t, tr } from "./i18n.js";
import { upscaleInfo, scaleRow, fitting, savedScale, fmtScale } from "./upscale.js";

const DRAFT_KEY = "tela.create.v1";
const ASPECT_NAME = { auto: t("跟随素材"), "9:16": t("竖屏 9:16"), "16:9": t("横屏 16:9"), "1:1": t("方形 1:1"),
  "3:4": "3:4", "4:3": "4:3", "21:9": t("宽银幕 21:9"), "2:3": "2:3", "3:2": "3:2", "4:5": "4:5", "5:4": "5:4" };
const QUALITY = { draft: t("草稿"), standard: t("标准"), fine: t("精细"), ultra: t("超清") };
// finishing passes after the take (Dasiwa-style): 二采 = light high-res re-render, 放大 = upscale model
const FINISH = { none: [t("直接出片"), []], refine: [t("二采"), ["refine"]], upscale: [t("模型放大"), ["upscale"]],
  both: [t("二采 + 放大"), ["refine", "upscale"]] };
const FINISH_HINT = { none: "", refine: t("出片后在更高分辨率下轻度重绘一遍，细节更足，约多一倍时间"),
  upscale: t("出片后自动放大，用能放这个倍数的最好的模型（SeedVR2 会补出细节，4 秒视频约 2 分钟）"),
  both: t("先二采，再模型放大，最清晰也最慢") };
const TYPE_TEXT = { image: t("图片"), video: t("视频"), audio: t("音频") };
const ACCEPT = { image: "image/png,image/jpeg,image/webp", video: "video/*", audio: "audio/*" };

function blank(recipe) {
  return { recipe: recipe.id, inputs: {}, idea: "", prompt: "", problems: null,
    aspect: recipe.slots.some((s) => s.type !== "audio") ? "auto" : "9:16", quality: "standard",
    seconds: 5, sound: recipe.sound_options ? "keep" : "generate", count: 1,
    seed: "", steps: "", cfg: "", negative: "", video_start: 0, finish: "none", upscale: savedScale() };
}

function loadDrafts() { try { return JSON.parse(localStorage.getItem(DRAFT_KEY)) || {}; } catch { return {}; } }

let upInfo = null;   // upscalers and factors, read once

export async function mount(root, query) {
  const spec = await recipes();
  const drafts = loadDrafts();
  let current = spec.recipes.find((r) => r.id === (query.get("r") || drafts._last)) || spec.recipes[0];
  let st = drafts[current.id] || blank(current);
  const save = () => { drafts[current.id] = st; drafts._last = current.id; localStorage.setItem(DRAFT_KEY, JSON.stringify(drafts)); };

  const list = h("nav.recipes", { "aria-label": t("配方") }, h("h1", t("创作")));
  const composer = h("section.composer");
  const trayTakes = h("div.takes");
  const tray = h("aside.tray", h("div.tray-head", h("h2", t("最近的结果")),
    h("a.btn.small.ghost", { href: "#/library" }, t("全部作品"))), trayTakes);
  root.append(h("div.create", list, composer, tray));

  let canDo = null;
  try { canDo = new Set((await api("api/engine")).about.recipes); } catch { /* engine info optional */ }
  for (const r of spec.recipes) {
    const off = canDo && !canDo.has(r.id);
    list.append(h("button.recipe" + (off ? ".off" : ""), { "data-id": r.id, onclick: () => switchTo(r),
      title: off ? t("「设置」里还没有配好这个玩法要用的模型") : null },
      h("b", r.name), h("span", off ? t("设置里没有配好它要用的模型") : r.blurb)));
  }
  function switchTo(r, state) {
    save();
    current = r;
    st = state || drafts[r.id] || blank(r);
    render();
    save();
  }

  // ------------------------------------------------------------ composer
  let goEl = null;
  const refreshGo = () => { if (goEl) goEl.replaceWith(goEl = goRow(current.kind === "video")); };
  function render() {
    list.querySelectorAll(".recipe").forEach((b) => b.classList.toggle("on", b.dataset.id === current.id));
    const isVideo = current.kind === "video";
    clear(composer,
      h("header", h("h1", current.name), h("p", current.blurb)),
      current.slots.length ? materialsBlock() : null,
      ideaBlock(),
      promptBlock(),
      paramsBlock(isVideo),
      goEl = goRow(isVideo));
  }

  function tags() {
    const n = { Picture: 0, Video: 0, Audio: 0 };
    const out = {};
    for (const s of current.slots) for (const m of st.inputs[s.key] || []) out[m.ref + s.key] = `<${s.tag} ${++n[s.tag]}>`;
    return out;
  }

  function materialsBlock() {
    const tg = tags();
    const wrap = h("div.slots");
    for (const slot of current.slots) {
      const items = st.inputs[slot.key] || [];
      items.forEach((m, i) => wrap.append(filledSlot(slot, m, i, tg[m.ref + slot.key])));
      if (items.length < slot.max) wrap.append(emptySlot(slot, items.length));
    }
    const guide = (st.inputs.video || [])[0];
    const cuts = guide && guide.cuts && current.id === "motion" ? guide.cuts : [];
    return h("div.block",
      h("div.block-head", h("h2", t("素材")), h("span.hint", t("提示词里用素材下方的标签来指代它们"))),
      wrap,
      current.id === "vedit" ? frameEditRow(guide) : null,
      cuts.length ? h("p.warn", { style: { margin: 0 } },
        t("动作视频在 {v}{v2}有剪辑切换，换镜头会让动作乱掉。", { v: cuts.slice(0, 4).map((c) => c.toFixed(1) + t(" 秒")).join(t("、")), v2: cuts.length > 4 ? t(" 等处") : " " }),
        t("最好只截一个连续镜头：在「高级设置」里调起点，或把时长缩到第一个切点之前。")) : null);
  }

  // 视频编辑 needs an edited first frame: repaint the video's first frame from the idea, then drop it in the slot
  function frameEditRow(guide) {
    const pending = st.pinJob && store.byId.get(st.pinJob);
    const running = pending && (pending.status === "queued" || pending.status === "running");
    const btn = h("button.btn", { disabled: !guide || !st.idea.trim() || running, onclick: async () => {
      try {
        const job = await busy(btn, t("提交中…"), () => api("api/frame-edit",
          { body: { video: guide.ref, at: +st.video_start || 0, idea: st.idea } }));
        st.pinJob = job.id; save(); refreshJobs();
        toast(t("正在改首帧，做好后会自动放进「改好的首帧」"));
        render();
      } catch (e) { toast(e.message, true); }
    } }, running ? t("正在改首帧… {v}", { v: pending.stage || "" }) : (st.inputs.pin || []).length ? t("AI 重新改首帧") : t("AI 改首帧"));
    return h("div.frame-edit", btn, h("span.hint",
      !guide ? t("先放原视频。") : !st.idea.trim() ? t("先在下面「想法」里写要怎么改，比如“把黑T恤换成红色卫衣”。")
        : t("截取原视频第一帧（从「高级设置」的起点算），按想法轻度重绘一张，约 1 分钟。不满意可以再点一次，或自己上传修好的图。")));
  }

  // A loaded material: click (or Enter) opens it large; × in the corner removes it; pixel size underneath;
  // with two or more in a slot, drag (or Alt+←/→) reorders them and the tags renumber.
  function filledSlot(slot, m, i, tag) {
    const visual = m.kind === "image" || m.kind === "video";
    const frame = h("div.frame.filled");
    let el;
    if (m.kind === "image") el = h("img", { src: m.url, alt: slot.label });
    else if (m.kind === "video") el = h("video", { src: m.url, muted: true, preload: "metadata", playsInline: true });
    else el = h("audio", { src: m.url, controls: true, preload: "none" });
    frame.append(el);
    if (m.kind === "video") frame.append(h("span.play", glyph("play"))); // it plays in the viewer
    if (m.duration) frame.append(h("span.dur.tc", timecode(m.duration)));
    if (visual) zoomable(frame, `${tag} ${slot.label}`, m.url, m.kind, slot.label);
    frame.append(removeButton(slot.label, () => {
      st.inputs[slot.key].splice(i, 1); st.problems = null; save(); render();
    }));
    const card = h("div.slot" + (m.kind !== "image" ? ".wide" : ""), frame,
      visual ? dimsLabel(el, m.width, m.height) : null,
      h("div.meta", h("span.tag", tag), h("span", slot.label)));
    sortable(card, { group: "slot-" + slot.key, index: i, count: (st.inputs[slot.key] || []).length, handle: frame,
      onMove: (from, to) => { if (moveItem(st.inputs[slot.key], from, to)) { st.problems = null; save(); render(); } } });
    return card;
  }

  function emptySlot(slot, have) {
    const input = h("input", { type: "file", accept: ACCEPT[slot.type], hidden: true, multiple: slot.max - have > 1 });
    const frame = h("div.frame", { tabindex: 0, role: "button", "aria-label": t("添加{label}", { label: slot.label }) },
      h("div.plus", h("b", "+"), slot.label + (slot.min ? "" : t("（可选）")), h("br"), h("span", slot.hint)));
    const take = async (files) => {
      for (const f of [...files].slice(0, slot.max - have)) {
        const note = frame.querySelector(".plus");
        try {
          const m = await upload(f, (p) => { note.textContent = t("上传中 {v}%", { v: Math.round(p * 100) }); });
          if (m.kind !== slot.type) throw new Error(t("{label}需要{v}，这是{v2}", { label: slot.label, v: TYPE_TEXT[slot.type], v2: TYPE_TEXT[m.kind] }));
          (st.inputs[slot.key] ||= []).push(m);
          if (slot.type === "video" && m.duration) st.seconds = Math.min(m.duration, 22);
        } catch (e) { toast(e.message, true); }
      }
      st.problems = null; save(); render();
    };
    input.onchange = () => take(input.files);
    frame.onclick = () => input.click();
    frame.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); input.click(); } };
    frame.ondragover = (e) => {
      if (![...e.dataTransfer.types].includes("Files")) return; // a card being reordered, not an upload
      e.preventDefault(); frame.classList.add("over");
    };
    frame.ondragleave = () => frame.classList.remove("over");
    frame.ondrop = (e) => {
      e.preventDefault(); frame.classList.remove("over");
      if (e.dataTransfer.files.length) take(e.dataTransfer.files);
    };
    const pickBtn = h("button.btn.small.ghost", { title: t("从上传过的素材或生成的作品里选"), onclick: () => pickFromLibrary(slot) }, t("从已有选"));
    return h("div.slot" + (slot.type !== "image" ? ".wide" : ""), frame, input, h("div.meta", pickBtn));
  }

  // 从已有选: earlier uploads (素材) or finished takes (作品) of the kind this slot takes
  function pickFromLibrary(slot) {
    const have = (st.inputs[slot.key] || []).length;
    pickExisting({ title: t("选{label}", { label: slot.label }), kinds: [slot.type], room: slot.max - have, onPick: async (list) => {
      for (const it of list) {
        try {
          const m = await api(`api/media?ref=${encodeURIComponent(it.ref)}`);
          if (m.kind !== slot.type) throw new Error(t("{label}需要{v}", { label: slot.label, v: TYPE_TEXT[slot.type] }));
          (st.inputs[slot.key] ||= []).push(m);
          if (slot.type === "video" && m.duration) st.seconds = Math.min(m.duration, 22);
        } catch (e) { toast(e.message, true); }
      }
      st.problems = null; save(); render();
    } });
  }

  function ideaBlock() {
    const ta = h("textarea", { rows: 3, placeholder: current.idea_hint, value: st.idea,
      oninput: () => { st.idea = ta.value; save(); } });
    const btn = h("button.btn.go", { onclick: () => writePrompt(btn) }, t("AI 写提示词"));
    if (current.id === "vedit") ta.addEventListener("change", () => render()); // the frame-edit button needs the idea
    return h("div.block",
      h("div.block-head", h("h2", t("想法")), h("span.hint", t("用中文写就行，AI 会看着素材写成 MiniMax H3 的格式"))),
      h("div.idea-row", ta, btn));
  }

  async function writePrompt(btn) {
    const body = { recipe: current.id, idea: st.idea, inputs: refsOf(st.inputs), seconds: st.seconds, sound: st.sound,
      video_start: +st.video_start || 0, aspect: current.aspect_lock ? "auto" : st.aspect };
    try {
      const res = await busy(btn, t("AI 正在写…"), (label) =>
        runTask(api("api/prompt", { body }), (s) => label(t("AI 正在写… {v} 秒", { v: Math.round(s) }))));
      st.prompt = res.prompt; st.problems = res.problems;
      // 画幅「自动 / 跟随素材」: take the canvas the AI chose for this picture
      const picked = res.aspect && st.aspect === "auto" && !current.aspect_lock ? res.aspect : null;
      if (picked) st.aspect = picked;
      save(); render();
      toast((res.problems.length ? t("写好了，但格式有问题，请看提示") : t("提示词写好了，可以直接生成，也可以先改"))
        + (picked ? t("；画幅按 AI 的建议改成了 {v}", { v: ASPECT_NAME[picked] || picked }) : ""));
    } catch (e) { toast(e.message, true); }
  }

  function promptBlock() {
    const ta = h("textarea.code", { value: st.prompt, spellcheck: false,
      placeholder: t("点上面的「AI 写提示词」，或者直接在这里写英文提示词。"),
      oninput: () => { st.prompt = ta.value; st.problems = null; save(); checkLine.replaceChildren(); refreshGo(); } });
    const checkLine = h("div.check");
    if (st.problems) {
      if (!st.problems.length) checkLine.append(h("span.ok", t("格式检查通过")));
      else st.problems.forEach((p) => checkLine.append(h("span.warn", tr(p))));
    }
    return h("div.block.prompt-box",
      h("div.block-head", h("h2", t("提示词")),
        current.guide ? h("button.btn.small.ghost", { onclick: showGuide }, t("提示词怎么写")) : null,
        st.prompt ? h("button.btn.small.ghost", { onclick: () => {
        st.prompt = ""; st.problems = null; save(); render(); } }, t("清空")) : null),
      ta, checkLine);
  }

  function showGuide() {
    const g = current.guide;
    dialog(t("{name}：提示词怎么写", { name: current.name }), [
      h("p", { style: { margin: 0 } }, g.intro),
      h("pre", { style: { whiteSpace: "pre-wrap", font: "12.5px/1.6 var(--mono)", background: "var(--well)", padding: "12px",
        borderRadius: "4px", margin: 0 } }, g.skeleton),
      h("ul", { style: { margin: 0, paddingLeft: "20px", display: "flex", flexDirection: "column", gap: "6px" } },
        g.tips.map((tip) => h("li", tip))),
    ]).style.maxWidth = "760px";
  }

  function paramsBlock(isVideo) {
    const grid = h("div.params");
    const aspects = ["auto", ...(current.aspects || spec.aspects)].filter((a) => a !== "auto" || current.slots.some((s) => s.type !== "audio"));
    // a still with no pictures: 「自动」 = the ratio the AI picks when it writes the prompt (else 9:16)
    const hasPics = current.slots.some((s) => s.type !== "audio" && (st.inputs[s.key] || []).length);
    const needsPic = current.slots.some((s) => s.type === "image" && s.min > 0);
    const autoName = current.kind === "image" && !hasPics && !needsPic ? t("自动（AI 选）") : ASPECT_NAME.auto;
    if (!current.aspect_lock) grid.append(field(t("画幅"), seg(aspects.map((a) => [a, a === "auto" ? autoName : ASPECT_NAME[a]]), st.aspect, (v) => { st.aspect = v; })));
    const mp = current.mp || (isVideo ? spec.video_mp : spec.image_mp);
    const levels = Object.keys(QUALITY).filter((q) => q !== "ultra" || current.lift);
    if (st.quality === "ultra" && !current.lift) st.quality = "standard";
    if (!current.fixed_size) grid.append(field(t("画质"), h("div", seg(levels.map((q) => [q, QUALITY[q], sizeText(q, mp)]), st.quality, (v) => { st.quality = v; }),
      st.quality === "ultra" ? h("div.hint", t("先按标准尺寸采样，最后两步在潜空间放大 2 倍再采，细节是真画出来的，不是插值。用时约标准的 2.5 倍")) : null)));
    if (isVideo && current.whole_video) {   // 配音: the whole video, nothing to choose
      const guide = (st.inputs.video || [])[0];
      const len = guide ? Math.min(22, Math.max(0, (guide.duration || 0) - (+st.video_start || 0))) : 0;
      grid.append(field(t("时长"), h("div.hint", { style: { margin: "6px 0 0" } }, guide
        ? t("整段配音：{v}。画面原样保留，只换声音（最长 22 秒，起点在「高级设置」里调）", { v: timecode(len) })
        : t("整段配音，最长 22 秒。画面原样保留，只换声音"))));
    } else if (isVideo) {
      const guide = current.extend ? null : (st.inputs.video || [])[0];
      const max = guide ? Math.max(1, Math.min(22, (guide.duration || 5) - (st.video_start || 0))) : current.extend ? 20 : 15;
      if (st.seconds > max) st.seconds = max;
      const tc = h("div.tc");
      const showTc = () => {
        const fr = clipFrames();
        clear(tc, timecode(fr / 24)); tc.title = t("{fr} 帧 · 24 fps", { fr });
      };
      const range = h("input", { type: "range", min: 1, max, step: 0.5, value: st.seconds, "aria-label": t("时长"),
        oninput: () => { st.seconds = +range.value; showTc(); save(); refreshGo(); } });
      showTc();
      const vslot = current.slots.find((s) => s.key === "video");
      grid.append(field(current.extend ? t("往后接多长") : guide ? t("时长（从{label}里截取）", { label: vslot.label }) : t("时长"), h("div", h("div.duration", range, tc),
        current.extend ? h("div.hint", t("从原视频最后 1.6 秒接着往下拍，动作和声音都连着。成片 = 原视频 + 新拍的这一段")) : null,
        guide && guide.duration > 22 ? h("div.hint", t("单段最长 22 秒，再长画面会重复。更长的视频可以调「高级设置」里的起点分几段做，或用导演台。")) : null)));
    }
    if (isVideo) {
      const opts = current.sound_options || ["generate", "none"];
      if (opts.length > 1) grid.append(field(t("声音"), seg(opts.map((o) => [o, spec.sound_label[o]]), st.sound, (v) => { st.sound = v; })));
    }
    if (current.control) {   // 结构控制: how the structure video becomes the control signal, and how closely to follow it
      grid.append(field(t("结构怎么取"), h("div", seg(Object.entries(spec.control_modes).map(([k, v]) => [k, v]), st.control_mode || "canny",
        (v) => { st.control_mode = v; }),
        h("div.hint", (st.control_mode || "canny") === "canny"
          ? t("从视频里自动描出轮廓线，人物、物体的外形和位置都会照着来，颜色和材质不受影响")
          : t("视频本身就是深度图、骨架图或线稿时选这个，原样交给模型")))));
      grid.append(field(t("跟随程度"), h("div", seg([["loose", t("松")], ["medium", t("中")], ["strict", t("紧")]],
        st.control_strength || "medium", (v) => { st.control_strength = v; }),
        h("div.hint", { loose: t("只借大致的构图和动作，画面自由度最大"), medium: t("轮廓和动作都跟着走，细节由提示词决定"),
          strict: t("尽量贴着结构视频，一直跟到最后几步") }[st.control_strength || "medium"]))));
    }
    grid.append(field(t("一次出几条"), seg([1, 2, 3, 4].map((n) => [n, t("{n} 条", { n })]), st.count, (v) => { st.count = v; })));
    const allowed = (current.finish || Object.keys(FINISH)).filter((k) => st.quality !== "ultra" || !FINISH[k][1].includes("refine"));
    const fin = allowed.includes(st.finish) ? st.finish : "none";
    if (allowed.length > 1) grid.append(field(t("出片后"), h("div", seg(allowed.map((k) => [k, FINISH[k][0]]), fin, (v) => { st.finish = v; }),
      FINISH_HINT[fin] ? h("div.hint", FINISH_HINT[fin]) : null)));
    if (FINISH[fin][1].includes("upscale")) grid.append(field(t("放大倍数"), upscaleRow(fin)));
    const adv = h("details.adv", h("summary", t("高级设置")), h("div.adv-grid",
      num(t("种子"), "seed", t("留空 = 随机")), num(t("步数"), "steps", t("留空 = 设置里的步数")),
      current.family === "ideogram" ? null : num("CFG", "cfg", t("默认 1.0")),
      current.guide_video || current.whole_video ? num(t("{v}起点（秒）", { v: current.slots.find((s) => s.key === "video").label }), "video_start", "0") : null,
      current.family === "ideogram" ? h("p.hint", { style: { gridColumn: "1 / -1", margin: 0 } },
        t("Ideogram 4.6 不用 CFG，也没有负面提示词：在提示词里只写想要的内容。"))
      : h("div.field", { style: { gridColumn: "1 / -1" } }, h("label", t("不想要的内容（负面提示词，可选）")),
        h("input", { value: st.negative, oninput: (e) => { st.negative = e.target.value; save(); } })),
      isVideo && !current.remake ? h("div.field", { style: { gridColumn: "1 / -1" } },
        h("label", t("引导增强（只在 CFG 大于 1 时生效，适合不带加速 LoRA 的原生模型）")),
        h("div.checks", check("guidance", t("稳住画面"), t("减少 CFG 调高后的过饱和、发灰和崩坏（zero-star + tcfg）")),
          current.control ? null : check("slg", t("结构更稳"), t("跳过几层再对比一次，人体和物体结构更稳（SLG）")))) : null,
      spec.dials && spec.dials.length ? dialsField() : null));
    return h("div.block", h("h2", t("参数")), grid, adv);
  }

  // 出片后放大: the factor, with the size it gives (after 二采 the size isn't known yet, so no sizes then)
  function upscaleRow(fin) {
    if (!upInfo) {
      upscaleInfo().then((i) => { upInfo = i; render(); }).catch(() => {});
      return h("p.hint", t("读取放大模型…"));
    }
    const [w, ht] = fin === "upscale" ? sizeText(st.quality, current.mp).split("×").map(Number) : [0, 0];
    const take = w ? { width: w, height: ht, kind: current.kind } : null;
    const ok = fitting(upInfo, take);
    if (!ok.includes(+st.upscale)) st.upscale = ok.filter((x) => x <= st.upscale).pop() ?? ok[0] ?? 2;
    return h("div", scaleRow(upInfo, take, +st.upscale, (v) => { st.upscale = v; save(); render(); }),
      fin === "both" ? h("div.hint", t("二采后的尺寸再乘这个倍数；超过 4K 时自动改成不超过 4K 的最大倍数")) : null);
  }

  function sizeText(q, mp) {
    const [aw, ah] = (st.aspect === "auto" || current.aspect_lock ? autoAspect() : st.aspect.split(":").map(Number));
    if (q === "ultra") return sizeFor(aw, ah, mp.standard, current.max_side).map((v) => v * 2).join("×");
    return sizeFor(aw, ah, mp[q], current.max_side).join("×");
  }
  function autoAspect() {
    for (const s of current.slots) {
      if (current.aspect_from && s.key !== current.aspect_from) continue;
      const m = (st.inputs[s.key] || [])[0];
      if (m && m.width) return [m.width, m.height];
    }
    for (const s of current.slots) { const m = (st.inputs[s.key] || [])[0]; if (m && m.width) return [m.width, m.height]; }
    return [9, 16];
  }

  // motion transfer can't run past the end of its guide video, so it rounds down; everything else rounds up
  function clipFrames() {
    if (current.extend) { const total = framesFor((39 + framesFor(st.seconds)) / 24); return total - 39; }
    if ((st.inputs.video || [])[0]) return Math.max(22, Math.floor((st.seconds * 24 - 5) / 17) * 17 + 5);
    return framesFor(st.seconds);
  }
  function field(label, control) { return h("div.field", h("label", label), control); }
  function seg(options, value, set) {
    const s = h("div.seg", { role: "group" });
    for (const [v, text, small] of options) {
      s.append(h("button" + (String(v) === String(value) ? ".on" : ""), { type: "button", "aria-pressed": String(v) === String(value),
        onclick: () => { set(v); save(); render(); } }, text, small ? h("small", small) : null));
    }
    return s;
  }
  function check(key, label, title) {
    return h("label.check", { title }, h("input", { type: "checkbox", checked: !!st[key],
      onchange: (e) => { st[key] = e.target.checked; save(); } }), label);
  }
  // steering vectors (models/dials): tick to use, the number is how hard it pushes
  function dialsField() {
    st.dials = (st.dials || []).filter((d) => spec.dials.includes(d.name));
    return h("div.field", { style: { gridColumn: "1 / -1" } }, h("label", t("旋钮（dials/ 里的方向向量，勾上就用，数字是力度）")),
      h("div.checks", spec.dials.map((name) => {
        const on = st.dials.find((d) => d.name === name);
        const str = h("input.dial-strength", { type: "number", step: 0.1, min: -3, max: 3, value: on ? on.strength : 1,
          "aria-label": t("{name} 的力度", { name }),
          oninput: () => { const d = st.dials.find((x) => x.name === name); if (d) { d.strength = +str.value || 0; save(); } } });
        return h("label.check", h("input", { type: "checkbox", checked: !!on, onchange: (e) => {
          st.dials = st.dials.filter((d) => d.name !== name);
          if (e.target.checked) st.dials.push({ name, strength: +str.value || 1 });
          save();
        } }), name, str);
      })));
  }
  function num(label, key, ph) {
    return h("div.field", h("label", label), h("input", { type: "number", value: st[key], placeholder: ph,
      oninput: (e) => { st[key] = e.target.value; save(); } }));
  }

  function goRow(isVideo) {
    const missing = current.slots.filter((s) => (st.inputs[s.key] || []).length < s.min).map((s) => s.label);
    const btn = h("button.btn.go.big", { onclick: () => generate(btn) }, st.count > 1 ? t("生成 {count} 条", { count: st.count }) : t("生成"));
    const why = missing.length ? t("还差：{v}", { v: missing.join(t("、")) }) : !st.prompt.trim() ? t("先写提示词（可以让 AI 写）") : "";
    btn.disabled = !!why;
    const fin = (current.finish || []).includes(st.finish) && st.finish !== "none"
      ? ` · ${FINISH[st.finish][0]}` + (FINISH[st.finish][1].includes("upscale") ? ` ${fmtScale(+st.upscale || 2)}` : "") : "";
    const summary = (current.whole_video ? t("整段配音")
      : current.extend ? t("{v}画质 · 往后接 {v2}", { v: QUALITY[st.quality], v2: timecode(clipFrames() / 24) })
      : isVideo ? t("{v}画质 · {v2}", { v: QUALITY[st.quality], v2: timecode(clipFrames() / 24) }) : t("{v}画质", { v: QUALITY[st.quality] })) + fin;
    return h("div.go-row", btn, h("span.summary", why || summary));
  }

  async function generate(btn) {
    const body = { recipe: current.id, prompt: st.prompt, idea: st.idea, inputs: refsOf(st.inputs),
      aspect: st.aspect, quality: st.quality, seconds: st.seconds, sound: st.sound, count: st.count,
      video_start: +st.video_start || 0, negative: st.negative,
      after: ((current.finish || []).includes(st.finish) ? FINISH[st.finish] : FINISH.none)[1],
      upscale_scale: +st.upscale || 2,
      control_mode: st.control_mode || "canny", control_strength: st.control_strength || "medium",
      guidance: !!st.guidance, slg: !!st.slg, dials: st.dials || [],
      seed: st.seed === "" ? -1 : +st.seed, steps: st.steps === "" ? null : +st.steps, cfg: st.cfg === "" ? null : +st.cfg };
    try {
      await busy(btn, t("提交中…"), () => api("api/jobs", { body }));
      toast(st.count > 1 ? t("已加入队列：{count} 条", { count: st.count }) : t("已加入队列"));
      refreshJobs();
    } catch (e) { toast(e.message, true); }
  }

  // ------------------------------------------------------------ tray
  async function reuse(job) {
    const r = spec.recipes.find((x) => x.id === job.recipe);
    if (!r) return;
    const p = job.params || {};
    const next = { ...blank(r), idea: p.idea || "", prompt: p.prompt || "", aspect: p.aspect || "auto",
      quality: p.quality || "standard", seconds: p.seconds || 5, sound: p.sound || "generate",
      seed: job.tela_request && job.tela_request.seed >= 0 ? job.tela_request.seed : "",
      steps: p.steps ?? "", cfg: p.cfg ?? "", negative: p.negative || "", video_start: p.video_start || 0 };
    try {
      for (const [k, refs] of Object.entries(p.inputs || {})) {
        next.inputs[k] = await Promise.all(refs.map((ref) => api(`api/media?ref=${encodeURIComponent(ref)}`)));
      }
    } catch (e) { toast(t("有素材已经被删除了：") + e.message, true); }
    switchTo(r, next);
    toast(t("已填回这次的素材和参数（种子也固定了）"));
    composer.scrollTop = 0;
  }

  const empty = h("p.empty-note", t("生成的图片和视频会出现在这里。"), h("br"), t("渲染时这里会显示计时和进度。"));
  const off = onJobs((all) => {
    for (const [rid, d] of Object.entries(drafts)) { // AI 改首帧 finished: put it into that draft's slot
      const j = d && d.pinJob && store.byId.get(d.pinJob);
      if (!j || j.status === "queued" || j.status === "running") continue;
      d.pinJob = null;
      if (j.status === "done") {
        d.inputs.pin = [{ ref: j.ref, url: j.url, kind: "image", width: j.width, height: j.height }];
        d.problems = null;
        toast(t("首帧改好了，已放进「改好的首帧」"));
      } else if (j.status === "failed") toast(t("改首帧失败：") + (j.error || ""), true);
      if (rid === current.id) { st = d; render(); }
      save();
    }
    const mine = all.filter((j) => !j.project && j.kind !== "film").slice(0, 16);
    syncTakes(trayTakes, mine, { onReuse: reuse }, empty);
  });
  const onReuse = (e) => reuse(e.detail);
  window.addEventListener("reuse", onReuse);
  // 续拍 / 重新配音 from a take's menu: that recipe, the take in its video slot, a fresh prompt
  async function useTake() {
    let want = null;
    try { want = JSON.parse(sessionStorage.getItem("tela.use") || "null"); } catch { /* ignore */ }
    sessionStorage.removeItem("tela.use");
    const r = want && spec.recipes.find((x) => x.id === want.recipe);
    if (!r) return;
    const next = { ...(drafts[r.id] || blank(r)), prompt: "", problems: null };
    try { next.inputs = { ...next.inputs, video: [await api(`api/media?ref=${encodeURIComponent(want.ref)}`)] }; }
    catch (e) { toast(e.message, true); return; }
    switchTo(r, next);
    composer.scrollTop = 0;
    toast(t("已放进「{name}」，写一句想法就能生成", { name: r.name }));
  }
  window.addEventListener("tela-use", useTake);
  render();
  useTake();
  refreshJobs();
  return () => { off(); window.removeEventListener("reuse", onReuse); window.removeEventListener("tela-use", useTake); };
}

function refsOf(inputs) {
  const out = {};
  for (const [k, v] of Object.entries(inputs)) out[k] = (v || []).map((m) => m.ref);
  return out;
}
