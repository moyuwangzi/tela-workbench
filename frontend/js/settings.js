// 设置：the render engine (tela serve) and the AI that writes prompts.
import { api, h, clear, toast, busy, store, xIcon, uploadSettings } from "./core.js";
import { t, tr, trDeep } from "./i18n.js";

// explanations stay one click away instead of filling the page
const more = (summary, ...text) => h("details.more", h("summary", summary), h("p.hint", { style: { margin: 0 } }, ...text));

const STATE = { ready: ["ready", t("就绪")], loading: ["wait", t("正在加载模型")], starting: ["wait", t("正在启动（约 1 分钟）")],
  stopped: ["", t("没有运行")] };

export function mount(root) {
  const enginePanel = h("section.panel");
  const llmPanel = h("section.panel");
  const accessPanel = h("section.panel");
  const access = api("api/access");
  access.then((a) => clear(accessPanel,
    h("h2", t("怎么访问")),
    h("p", { style: { margin: 0 } }, t("在这台机器上打开 "), h("code", a.local),
      ...(a.public ? [t("；在别的电脑上打开 "), h("code", a.public), t("（末尾的 / 不能少）。")] : [t("。")])),
    h("p.hint", { style: { margin: 0 } }, t("两个服务都只监听 127.0.0.1。重启电脑（或作业结束）后需要重新启动："),
      h("code", "scripts/tela_serve.sh start"), t(" 和 "), h("code", "scripts/run_ui.sh start"), t("。"),
      t("这台机器的路径和设置写在 "), h("code", "local.env"), t("，可以照着 "), h("code", "local.env.example"), t(" 改。"))))
    .catch(() => {});
  const dlPanel = h("section.panel");
  // 上传方式: one request per file (default), or 5 MB pieces for proxies that refuse big requests (413)
  const chunked = h("input", { type: "checkbox", role: "switch", checked: uploadSettings.chunked,
    onchange: () => {
      uploadSettings.chunked = chunked.checked;
      toast(chunked.checked ? t("已打开分块上传") : t("已改回默认的整个文件上传"));
    } });
  const uploadPanel = h("section.panel",
    h("h2", t("上传方式")),
    h("label.switch", chunked, h("span.switch-track", { "aria-hidden": "true" }), h("span", t("分块上传"))),
    h("p.hint", { style: { margin: 0 } },
      t("默认关闭：每个文件一次传完。经 JupyterHub 之类的代理访问时，网关可能拒绝太大的请求（报 413，比如导入短片、上传大视频），"),
      t("打开后超过 5 MB 的文件会分成 5 MB 一块依次上传，到服务器再拼起来。这个设置只对这个浏览器有效。")));
  root.append(h("div.page.settings", h("div.page-head", h("h1", t("设置"))), enginePanel, dlPanel, llmPanel, accessPanel, uploadPanel));
  queueMicrotask(drawDownloads);   // after the lets below are set

  // ------------------------------------------------------------ 下载模型
  let dlTimer, dlForm = null;
  async function drawDownloads() {
    clearTimeout(dlTimer);
    if (!dlPanel.isConnected && dlForm) return;   // left the page
    let d;
    try { d = await api("api/downloads"); } catch { return; }
    if (!dlForm) {
      const url = h("input", { type: "url", placeholder: t("粘贴 Hugging Face 或 Civitai 链接，或 hf://作者/仓库/文件"),
        "aria-label": t("模型链接"), style: { flex: "1 1 320px" } });
      const folder = h("select", { "aria-label": t("放到哪个文件夹") },
        h("option", { value: "" }, t("自动判断文件夹")),
        Object.entries(d.folders).map(([k, v]) => h("option", { value: k }, `${tr(v)} · ${k}/`)));
      const go = h("button.btn.go", { type: "submit" }, t("下载"));
      dlForm = h("form.dl-form", { onsubmit: async (e) => {
        e.preventDefault();
        if (!url.value.trim()) return;
        try {
          await busy(go, t("解析链接…"), () => api("api/downloads", { body: { url: url.value.trim(), folder: folder.value || null } }));
          url.value = "";
          drawDownloads();
        } catch (err) { toast(err.message, true); }
      } }, url, folder, go);
      dlList = h("div.dl-list");
    }
    clear(dlPanel,
      h("h2", t("下载模型")),
      h("p.hint", { style: { margin: 0 } }, t("引擎不会自己下载模型。贴一个链接，工作台把文件下到模型目录 {dir} 里对应的文件夹，下完在上面的「模型搭配」里就能选。", { dir: d.root })),
      dlForm,
      more(t("要登录或同意许可的模型怎么办？"),
        t("有些模型（比如 Ideogram 4.6）要先在 Hugging Face 网页上同意许可，Civitai 上有的要登录。同意以后，在 local.env 里写上 "),
        h("code", "HF_TOKEN=…"), t(" 或 "), h("code", "CIVITAI_TOKEN=…"), t("，再重启网页。"),
        t("现在：Hugging Face {v}，Civitai {v2}。", { v: d.hf_token ? t("已配置 token") : t("没有 token"), v2: d.civitai_token ? t("已配置 token") : t("没有 token") })),
      dlList);
    clear(dlList, d.items.map(dlRow));
    if (d.items.some((x) => x.status === "running")) dlTimer = setTimeout(drawDownloads, 1500);
  }
  let dlList;
  const gb = (n) => n >= 2 ** 30 ? `${(n / 2 ** 30).toFixed(2)} GB` : `${(n / 2 ** 20).toFixed(0)} MB`;
  function dlRow(x) {
    const pct = x.total ? Math.min(100, (x.bytes / x.total) * 100) : 0;
    const where = x.folder ? `${x.folder}/${x.name || "…"}` : x.name || x.url;
    const state = x.status === "running"
      ? (x.total ? t("{v} / {v2}", { v: gb(x.bytes), v2: gb(x.total) }) : gb(x.bytes)) + (x.rate ? ` · ${gb(x.rate)}/s` : "")
        + (x.rate && x.total ? t(" · 还要 {v}", { v: mins((x.total - x.bytes) / x.rate) }) : "")
      : { done: t("下载完成"), failed: tr(x.error), cancelled: t("已取消") }[x.status];
    return h("div.dl-row." + x.status,
      h("div.dl-name", { title: x.url }, where),
      x.status === "running" ? h("div.dl-bar", h("i", { style: { width: `${pct}%` } })) : null,
      h("div.dl-state" + (x.status === "failed" ? ".error" : ""), state),
      h("button.btn.small.ghost", { type: "button", onclick: async () => {
        try { await api(`api/downloads/${x.id}`, { method: "DELETE" }); drawDownloads(); } catch (err) { toast(err.message, true); }
      } }, x.status === "running" ? t("取消") : t("移除")));
  }
  const mins = (s) => s < 90 ? t("{n} 秒", { n: Math.max(1, Math.round(s)) }) : t("{n} 分钟", { n: Math.round(s / 60) });

  let timer;
  async function drawEngine() {
    clearTimeout(timer);
    let e;
    try { e = trDeep(await api("api/engine")); } catch (err) { clear(enginePanel, h("p.error", err.message)); return; }
    const [lamp, text] = STATE[e.state] || ["", e.state];
    const act = (action, label) => h("button.btn", { onclick: async (ev) => {
      try { await busy(ev.currentTarget, label, () => api("api/engine", { body: { action } })); drawEngine(); }
      catch (err) { toast(err.message, true); }
    } }, label);
    const about = e.about;
    const ck = e.available.checkpoints, lo = e.available.loras;
    const role = (name) => e.available.roles[name] || "all";
    const modes = e.available.lora_modes || {};
    const ROLE_LABEL = { fl2va: "FL2VA", ref2va: "Ref2VA", t2va: "T2VA", i2va: "I2VA", image: t("H3-Image（出图模型）") };
    const sameStyles = (a, b) => JSON.stringify(a) === JSON.stringify(b);
    const inUse = (slot) => e.state === "ready" && (e.loaded_slots || []).includes(slot);
    const slotUi = {};
    const ACCEL = /pika|lightx|turbo|distill|\d+[-_]?steps?\b/i;  // speed LoRAs (not "…-step00004500" checkpoints)
    // stacked LoRAs: any number of rows, each with its own strength and a remove button
    const styleEditor = (slot, cur, fits, usedElsewhere, mark, noteFor) => {
      const rows = [];
      const list = h("div.style-list");
      const read = () => rows.map((r) => ({ file: r.file.value, strength: Math.round(+r.strength.value * 1000) / 1000 }));
      const drawRows = () => {
        clear(list, rows.length ? rows.map((r) => r.node)
          : h("p.hint", { style: { margin: 0 } }, t("没有叠加。点下面的「+」加风格、角色或动作 LoRA，可以加多个。")));
        mark();
      };
      const addRow = (st) => {
        const file = h("select", (fits.includes(st.file) ? fits : [st.file, ...fits])
          .map((c) => h("option", { value: c, selected: c === st.file }, c)));
        const strength = h("input", { type: "number", step: 0.05, min: -2, max: 2, value: st.strength, title: t("强度：0 = 不起作用，1 = 训练时的强度") });
        const slider = h("input", { type: "range", step: 0.05, min: 0, max: 1.5, value: Math.min(1.5, Math.max(0, st.strength)) });
        const note = h("span.hint");
        const sync = () => { note.textContent = noteFor(modes[file.value], file.value); mark(); };
        slider.oninput = () => { strength.value = slider.value; mark(); };
        strength.oninput = () => { slider.value = Math.min(1.5, Math.max(0, +strength.value)); mark(); };
        file.onchange = sync;
        const r = { file, strength };
        const remove = h("button.btn.ghost.icon", { title: t("去掉这个 LoRA"), "aria-label": t("去掉这个 LoRA"),
          onclick: () => { rows.splice(rows.indexOf(r), 1); drawRows(); } }, xIcon());
        r.node = h("div.style-row", h("div.style-main", file, slider, strength, remove), note);
        rows.push(r);
        sync();
      };
      (cur.styles || []).forEach(addRow);
      const add = h("button.btn.ghost", { onclick: () => {
        const used = new Set([...usedElsewhere(), ...rows.map((r) => r.file.value)]);
        const next = fits.find((c) => !used.has(c));
        if (!next) { toast(t("模型目录里没有别的能用在这一栏的 LoRA 了"), true); return; }
        addRow({ file: next, strength: 1.0 }); drawRows();
      } }, t("+ 叠加 LoRA"));
      drawRows();
      return { list, add, read };
    };
    // 采样步数: empty = what the model calls for. Not everyone runs the same checkpoints and LoRAs.
    const stepsField = (cur, same) => {
      const input = h("input.steps-input", { type: "number", min: 1, max: 100, step: 1, inputmode: "numeric", value: cur.steps ?? "",
        "aria-label": t("采样步数"), style: { width: "170px" } });
      const note = h("p.hint", { style: { margin: 0 } });
      const read = () => { const n = Math.round(+input.value); return input.value === "" || !(n >= 1 && n <= 100) ? null : n; };
      const sync = () => {
        const rec = same() ? cur.default_steps : null;
        input.placeholder = rec ? t("自动（{rec} 步）", { rec }) : t("自动");
        const n = read();
        const bad = input.value !== "" && n === null;
        input.setAttribute("aria-invalid", String(bad));
        note.classList.toggle("warn", bad);
        const tail = t(" 改步数不用重启引擎，下一条任务就生效。");
        let text;
        if (bad) text = t("填 1 到 100 之间的整数，留空 = 自动");
        else if (n === null) text = (rec ? t("留空 = 按模型推荐：{default_sampling}。", { default_sampling: cur.default_sampling }) : t("留空 = 保存后按模型和 LoRA 自动配好。"))
          + t("加速过的模型或 LoRA 一般 4–8 步，没加速的原生模型一般 20–30 步。");
        else if (!rec) text = t("保存后这一栏固定用 {n} 步。", { n }) + tail;
        else if (n === rec) text = t("和推荐的一样。") + tail;
        else if (cur.curve) text = t("推荐的是带专用曲线的 {rec} 步，改成 {n} 步后不再用那条曲线，画面可能变糊或变慢，先用草稿试。", { rec, n }) + tail;
        else if (n < rec) text = t("比推荐的 {rec} 步少：更快，但细节可能变少、画面发糊。", { rec }) + tail;
        else text = t("比推荐的 {rec} 步多：更慢，加速模型多给步数不一定更好。", { rec }) + tail;
        note.textContent = text;
      };
      input.oninput = sync;
      sync();
      return { node: h("div.field", h("label", t("采样步数")), input, note), read, sync };
    };
    const slotBlock = (slot, title) => {
      const cur = about.slots[slot];
      const ckpt = h("select", ck.filter((c) => [slot, "all"].includes(role(c)))
        .map((c) => h("option", { value: c, selected: c === cur.checkpoint }, c)));
      const lora = h("select", [h("option", { value: "none", selected: cur.lora === "none" }, t("不用 LoRA")),
        ...lo.filter((c) => [slot, "all"].includes(role(c)))
          .map((c) => h("option", { value: c, selected: c === cur.lora }, c))]);
      const sampling = h("dd", cur.sampling);
      const changed = h("p.hint.warn", { hidden: true, style: { margin: 0 } }, t("LoRA 改了：保存后，下一条用到这一栏的任务会先重启引擎（半分钟到 1 分半）。"));
      let styles = null;
      const mark = () => {
        if (!styles) return;
        sampling.textContent = ckpt.value === cur.checkpoint && lora.value === cur.lora
          ? cur.sampling : t("保存后按模型和 LoRA 自动配好");
        changed.hidden = lora.value === cur.lora && sameStyles(styles.read(), cur.styles || []);
      };
      // LoRAs named for the other video model are refused on save; accelerators go last
      const other = slot === "fl2va" ? /ref2v/i : /fl2v/i;
      const fits = lo.filter((c) => !other.test(c))
        .sort((a, b) => (ACCEL.test(a) - ACCEL.test(b)) || a.localeCompare(b));
      styles = styleEditor(slot, cur, fits, () => [lora.value], mark,
        (m) => m && m !== slot && ROLE_LABEL[m] ? t("在 {v} 上训练的，放在这一栏效果可能打折扣", { v: ROLE_LABEL[m] }) : "");
      const { list, add, read } = styles;
      const steps = stepsField(cur, () => ckpt.value === cur.checkpoint && lora.value === cur.lora);
      mark();
      ckpt.onchange = lora.onchange = () => { mark(); steps.sync(); };
      slotUi[slot] = { ckpt, lora, styles: read, steps: steps.read };
      return h("div.engine-slot",
        h("div.engine-slot-head", h("b", title), inUse(slot) ? h("span.tag", t("正在使用")) : null),
        h("p.hint", { style: { margin: 0 } }, t("用在：") + cur.text),
        h("div.row", h("div.field", h("label", t("基模")), ckpt), h("div.field", h("label", t("加速 LoRA")), lora)),
        h("div.field", h("label", t("叠加的 LoRA（风格、角色、动作…）")), list, h("div", add)),
        changed,
        h("dl.kv", h("dt", t("采样")), h("dd", sampling)),
        steps.node);
    };
    const imageBlock = () => {
      const cur = about.slots.image;
      const isIdeo = (c) => /ideogram/i.test(c || "");
      const ckpt = h("select", [h("option", { value: "", selected: !cur.checkpoint }, t("跟着上面两栏（有参考图用 Ref2VA 栏，没有用 FL2VA 栏）")),
        ...ck.filter((c) => role(c) === "image").map((c) => h("option", { value: c, selected: c === cur.checkpoint }, c))]);
      const changed = h("p.hint.warn", { hidden: true, style: { margin: 0 } }, t("风格 LoRA 改了：保存后，下一条出图或改图任务会先重启引擎（半分钟到 1 分半）。"));
      // H3-Image is already a 6-step model: speed LoRAs made for the video models are left out (and refused on save);
      // LoRAs trained on H3-Image itself come first. Ideogram 4.6 takes only LoRAs made for it.
      const fitsFor = (c) => isIdeo(c) ? lo.filter((x) => isIdeo(x))
        : lo.filter((x) => !ACCEL.test(x) && !isIdeo(x)).sort((a, b) => ((modes[b] === "image") - (modes[a] === "image")) || a.localeCompare(b));
      const styleField = h("div.field");
      const about_ = h("p.hint", { style: { margin: 0 } });
      let styles = null;
      let family = null;
      const mark = () => {
        if (!styles) return;
        changed.hidden = sameStyles(styles.read(), cur.styles || []);
        styleField.hidden = !ckpt.value;
      };
      const build = () => {   // the LoRA list depends on which model family is picked
        family = isIdeo(ckpt.value);
        const keep = family === isIdeo(cur.checkpoint) ? cur : { ...cur, styles: [] };
        styles = styleEditor("image", keep, fitsFor(ckpt.value), () => [], mark, (m) => m === "image" ? t("给 MiniMax-H3-Image 训练的") : m && ROLE_LABEL[m]
          ? t("在视频模型 {v} 上训练的：H3-Image 和它同一套结构，多数能用，效果先用一张草稿试", { v: ROLE_LABEL[m] })
          : family ? t("给 Ideogram 4.6 训练的") : t("不确定是给哪个模型训练的，先用一张草稿试"));
        const none = family && !fitsFor(ckpt.value).length;   // nothing to stack: no point offering「+」
        clear(styleField, h("label", t("风格 LoRA（画风、角色、服装…）")), none ? null : styles.list, none ? null : h("div", styles.add),
          none ? h("p.hint", { style: { margin: 0 } },
            t("loras/ 里还没有给 Ideogram 4.6 训练的 LoRA（文件名带 ideogram 的才会列出来）。MiniMax-H3 的 LoRA 它用不了。")) : null);
        clear(about_, family
          ? [t("Ideogram 4.6（Ideogram AI 出品，非商用许可）：最擅长把字写对，海报、标志、排版、包装都行。草稿 1 MP、标准 2 MP、精细 4 MP，"),
             t("12 步，1024×1024 约 4 秒；可以带参考图，也能改图（只改你说的地方，其余像素原样贴回）。不用 CFG 和负面提示词，不能二采，可以模型放大。")]
          : [t("MiniMax-H3-Image 是只出图的原生高清模型：草稿 4 MP、标准 8 MP、精细 16 MP，"),
             t("6 步出图（8 MP 约 15 秒），可以带参考图，也能改图（创作页的「改图」）。选它之后出图不再用视频模型。")]);
        mark();
      };
      build();
      const steps = stepsField(cur, () => ckpt.value === cur.checkpoint);
      ckpt.onchange = () => { if (isIdeo(ckpt.value) !== family) build(); mark(); steps.sync(); steps.node.hidden = !ckpt.value; };
      steps.node.hidden = !ckpt.value;
      mark();
      slotUi.image = { ckpt, lora: { value: "none" }, styles: () => (ckpt.value ? styles.read() : []),
        steps: () => (ckpt.value ? steps.read() : null) };
      return h("div.engine-slot",
        h("div.engine-slot-head", h("b", t("出图栏")), inUse("image") ? h("span.tag", t("正在使用")) : null),
        about_,
        h("div.field", h("label", t("出图模型")), ckpt),
        styleField,
        changed,
        cur.checkpoint ? h("dl.kv", h("dt", t("采样")), h("dd", cur.sampling)) : null,
        steps.node);
    };
    const viggle = about.viggle || {};
    const viggleBlock = h("div.engine-slot",
      h("div.engine-slot-head", h("b", t("视频换人 · 视频编辑")), inUse("swap") || inUse("vedit") ? h("span.tag", t("正在使用")) : null),
      h("p.hint", { style: { margin: 0 } }, t("固定用 Viggle Remake 的两个模型（不配 LoRA，官方 6 步），不需要设置。")),
      h("dl.kv", h("dt", t("换人")), h("dd", viggle.swap || t("没有找到 viggle_remake_swap 模型")),
        h("dt", t("编辑")), h("dd", viggle.edit || t("没有找到 viggle_remake_edit 模型"))));
    const pick = (list, ...words) => list.find((c) => words.every((w) => c.toLowerCase().includes(w))) || null;
    const preset = (label, map) => h("button.btn", { onclick: () => {
      for (const [slot, [c, l]] of Object.entries(map)) {
        if (!c) { toast(t("模型目录里没有找到需要的文件"), true); return; }
        slotUi[slot].ckpt.value = c; slotUi[slot].lora.value = l || "none";
        slotUi[slot].ckpt.onchange();
      }
      toast(t("已填好「{label}」，点保存生效", { label }));
    } }, label);
    const fused = pick(ck, "eros") || ck.find((c) => role(c) === "all");
    const fusedMap = { fl2va: [fused, "none"], ref2va: [fused, "none"] };
    const officialMap = { fl2va: [pick(ck, "fl2va"), pick(lo, "pika", "fl2va")],
      ref2va: [pick(ck, "ref2va"), pick(lo, "pika", "ref2va")] };
    clear(enginePanel,
      h("h2", t("渲染引擎")),
      h("div.engine-state", h("i.lamp" + (lamp ? "." + lamp : "")), h("b", text),
        e.gpu ? h("span.hint", e.gpu) : null, e.busy ? h("span.hint", t("{busy} 个任务在跑", { busy: e.busy })) : null),
      e.message ? h("p.hint", { style: { margin: 0 } }, e.message) : null,
      ck.length ? null : h("p.error", { style: { margin: 0 } },
        t("在模型目录 {dir} 的 diffusion_models/ 里没找到 MiniMax-H3 基模。模型放在别处的话，在 local.env 里用 TELA_MODELS 指定，再重启网页和引擎。",
          { dir: e.available.models_dir || "" })),
      h("div.btn-row",
        e.state === "stopped" ? act("start", t("启动引擎")) : act("stop", t("停止引擎")),
        e.state === "ready" ? act("free", t("释放显存")) : null,
        e.state !== "stopped" ? act("restart", t("重启")) : null),
      more(t("释放显存和停止引擎有什么区别？"), t("引擎运行时会一直占用约 21 GB 显存。暂时把显卡让给别的程序时点「释放显存」（下次生成自动重新加载，第一条多等约 1 分钟），长时间不用就停止引擎。引擎停着时提交任务，会自动启动。")),
      h("h3", t("模型搭配")),
      h("div.btn-row", preset(t("全能融合"), fusedMap), preset(t("MiniMax 官方分工"), officialMap),
        h("span.hint", about.same ? t("现在两栏用同一个模型") : t("现在两栏分开用两个模型"))),
      more(t("这两种搭配有什么区别？"),
        t("全能融合：两栏都用 10Eros，一个模型包办所有玩法，从不切换。"),
        t("MiniMax 官方分工：文生、图生、首尾帧用 FL2VA 基模，参考类用 Ref2VA 基模，各配同名的 Pika LoRA（6 步）。"),
        t("换一类玩法时，第一条任务会先自动换模型：LoRA 一样（比如都不用 LoRA）只换权重，约 1 分钟；"),
        t("LoRA 不一样要重启引擎，半分钟到 1 分半。连着做同一类不用等。"),
        t("叠加的 LoRA 也只能在引擎启动时加载，所以改了它们，下一条任务会先重启引擎。")),
      slotBlock("fl2va", t("FL2VA 栏")),
      slotBlock("ref2va", t("Ref2VA 栏")),
      imageBlock(),
      viggleBlock,
      h("div.btn-row", h("button.btn.go", { onclick: async (ev) => {
        const bad = enginePanel.querySelector('input.steps-input[aria-invalid="true"]:not([hidden] *)');
        if (bad) { toast(t("采样步数要填 1 到 100 之间的整数，或者留空"), true); bad.focus(); return; }
        const body = { action: "save" };
        for (const slot of ["fl2va", "ref2va", "image"]) {
          body[slot] = { checkpoint: slotUi[slot].ckpt.value, lora: slotUi[slot].lora.value, styles: slotUi[slot].styles(),
            steps: slotUi[slot].steps() };
        }
        try {
          await busy(ev.currentTarget, t("保存中…"), () => api("api/engine", { body }));
          store.recipes = null; // quality sizes depend on the models
          toast(t("已保存。下一条任务开始前会自动换上对应的模型"));
          drawEngine();
        } catch (err) { toast(err.message, true); }
      } }, t("保存"))));
    if (e.state !== "ready" && e.state !== "stopped") timer = setTimeout(drawEngine, 4000);
  }

  // 写提示词的 AI：saved providers, each with its own address, key, model, temperature and length.
  async function drawLlm(selectId) {
    const s = await api("api/settings");
    const NEW = "__new";
    const byId = new Map(s.profiles.map((p) => [p.id, p]));
    const drafts = new Map(); // unsaved edits per provider, kept while switching back and forth
    let cur = selectId && (byId.has(selectId) || selectId === NEW) ? selectId : s.active;

    const source = h("select", [...s.profiles.map((p) => h("option", { value: p.id },
      p.name + (p.provider === "local_llama" ? t("（本机模型服务）") : "") + (p.id === s.active ? t("  · 正在使用") : ""))),
      h("option", { value: NEW }, t("+ 新建 OpenAI 兼容接口…"))]);
    const name = h("input", { placeholder: t("比如 DeepSeek、OpenRouter") });
    const base = h("input", { placeholder: "https://api.example.com/v1" });
    const key = h("input", { type: "password", autocomplete: "off" });
    const modelSel = h("select");
    const modelIn = h("input", { placeholder: t("模型名，比如 deepseek-chat") });
    const fetchBtn = h("button.btn", t("获取模型"));
    const modelNote = h("span.hint");
    const temp = h("input", { type: "number", step: 0.1, min: 0, max: 2 });
    const maxTok = h("input", { type: "number", step: 512, min: 256, max: 131072 });
    const acc = await access.catch(() => ({}));
    const localBox = h("p.hint", { style: { margin: 0 } }, t("地址：{v}。本机跑 llama-server、Ollama 或 LM Studio 都行；要换地址，在 local.env 里设 LLAMA_URL。", { v: acc.llama || "" }));
    const customBox = h("div", { style: { display: "flex", flexDirection: "column", gap: "14px" } },
      h("div.row", h("div.field", h("label", t("名称")), name), h("div.field", h("label", t("接口地址（base URL）")), base)),
      h("div.field", h("label", "API key"), key));
    const actions = h("div.btn-row");

    const MANUAL = "__manual";
    function setModels(list, chosen) {
      const ids = [...new Set([...(chosen ? [chosen] : []), ...list])];
      clear(modelSel, h("option", { value: "" }, t("服务端默认模型")),
        ...ids.map((m) => h("option", { value: m }, m)), h("option", { value: MANUAL }, t("手动输入…")));
      modelSel.value = chosen || "";
      modelIn.hidden = true;
    }
    modelSel.onchange = () => {
      modelIn.hidden = modelSel.value !== MANUAL;
      if (!modelIn.hidden) modelIn.focus();
    };
    const modelValue = () => (modelSel.value === MANUAL ? modelIn.value.trim() : modelSel.value);
    const profileOf = (id) => (id === NEW ? { id: null, provider: "custom", name: "", base_url: "", model: "",
      temperature: 0.7, max_tokens: 12288, has_api_key: false } : byId.get(id));
    const readForm = () => ({ name: name.value, base_url: base.value, api_key: key.value, model: modelValue(),
      models: [...modelSel.options].map((o) => o.value).filter((v) => v && v !== MANUAL),
      temperature: temp.value, max_tokens: maxTok.value });

    async function fetchModels(quiet = false) {
      const p = profileOf(cur);
      const body = { id: p.id, provider: p.provider, base_url: base.value, api_key: key.value };
      if (p.provider !== "local_llama" && !/^https?:\/\//.test(base.value.trim())) {
        if (!quiet) toast(t("先填接口地址"), true);
        return;
      }
      if (p.provider !== "local_llama" && !key.value && !p.has_api_key && quiet) return;
      const want = modelValue();
      modelNote.textContent = t("正在获取…");
      try {
        const r = await api("api/settings/llm/models", { body });
        setModels(r.models, want);
        modelNote.textContent = r.models.length ? t("共 {n} 个模型", { n: r.models.length }) : t("接口没有返回模型列表，可以手动输入");
      } catch (e) {
        modelNote.textContent = t("没取到模型列表：") + e.message;
        if (!quiet) toast(e.message, true);
      }
    }
    fetchBtn.onclick = () => fetchModels(false);

    function show(id) {
      cur = id;
      source.value = id;
      const p = profileOf(id), d = drafts.get(id) || {};
      const local = p.provider === "local_llama";
      customBox.hidden = local;
      localBox.hidden = !local;
      name.value = d.name ?? p.name;
      base.value = d.base_url ?? p.base_url;
      key.value = d.api_key ?? "";
      key.placeholder = p.has_api_key ? t("已保存（留空则不变）") : "API key";
      setModels(d.models || [], d.model ?? p.model);
      temp.value = d.temperature ?? p.temperature;
      maxTok.value = d.max_tokens ?? p.max_tokens;
      modelNote.textContent = "";
      clear(actions,
        h("button.btn.go", { onclick: save }, id === s.active ? t("保存") : t("保存并使用")),
        !local && p.has_api_key ? h("button.btn.ghost", { onclick: clearKey }, t("清除已保存的 key")) : null,
        !local && id !== NEW ? h("button.btn.ghost.danger", { onclick: remove }, t("删除这个供应商")) : null);
      if (!drafts.get(id)?.models?.length) fetchModels(true);
    }
    source.onchange = () => { drafts.set(cur, readForm()); show(source.value); };

    async function save(ev) {
      const p = profileOf(cur), f = readForm();
      if (modelSel.value === MANUAL && !f.model) { toast(t("填一下模型名，或者选「服务端默认模型」"), true); return; }
      const body = { id: p.id, provider: p.provider, model: f.model, temperature: +f.temperature, max_tokens: +f.max_tokens,
        ...(p.provider === "local_llama" ? {} : { name: f.name, base_url: f.base_url, api_key: f.api_key }) };
      try {
        const r = await busy(ev.currentTarget, t("保存中…"), () => api("api/settings/llm", { body }));
        drafts.delete(cur);
        toast(t("已保存，现在用「{v}」写提示词", { v: r.profiles.find((x) => x.id === r.saved).name }));
        drawLlm(r.saved);
      } catch (e) { toast(e.message, true); }
    }
    async function clearKey() {
      const p = profileOf(cur);
      try {
        await api("api/settings/llm", { body: { id: p.id, provider: p.provider, clear_api_key: true, activate: false } });
        toast(t("已清除 API key")); drawLlm(cur);
      } catch (e) { toast(e.message, true); }
    }
    async function remove() {
      const p = profileOf(cur);
      if (!confirm(t("删除「{name}」？保存的地址和 key 都会删掉。", { name: p.name }))) return;
      try { await api(`api/settings/llm/${p.id}`, { method: "DELETE" }); toast(t("已删除")); drawLlm(); }
      catch (e) { toast(e.message, true); }
    }

    // checked once when the page opens (and on demand), never polled: each check calls the provider
    const activeName = (byId.get(s.active) || {}).name || "";
    const lamp = h("i.lamp.wait"), lampText = h("b", t("检测中…")), lampNote = h("span.hint", t("正在使用「{activeName}」", { activeName }));
    const recheck = h("button.btn.ghost", { onclick: check }, t("重新检测"));
    async function check() {
      lamp.className = "lamp wait"; lampText.textContent = t("检测中…"); recheck.disabled = true;
      try {
        const llm = await api("api/llm/status");
        lamp.className = "lamp" + (llm.ok ? " ready" : "");
        lampText.textContent = llm.ok ? t("已连接") : t("连不上");
        lampNote.textContent = t("正在使用「{activeName}」", { activeName }) +
          (llm.ok ? ` · ${(llm.model || "").split("/").pop()}` : t("：{v}", { v: tr(llm.error) || "" }));
      } catch (e) {
        lamp.className = "lamp"; lampText.textContent = t("连不上"); lampNote.textContent = e.message;
      } finally { recheck.disabled = false; }
    }
    clear(llmPanel,
      h("h2", t("写提示词的 AI")),
      h("div.engine-state", lamp, lampText, lampNote, recheck),
      h("div.field", h("label", t("供应商")), source),
      localBox,
      customBox,
      h("div.field", h("label", t("模型")),
        h("div.model-pick", modelSel, fetchBtn), modelIn, modelNote),
      h("div.row", h("div.field", h("label", t("温度")), temp),
        h("div.field", h("label", t("最大输出长度（token，思考型模型要留足）")), maxTok)),
      h("p.hint", { style: { margin: 0 } }, t("每个供应商的地址、key、模型和参数分开保存，切换时不用重填。"),
        t("需要能看图的多模态模型，AI 才能看着素材写。API key 只保存在服务器上，浏览器里看不到。")),
      actions);
    show(cur);
    check();
  }

  drawEngine();
  drawLlm().catch((e) => clear(llmPanel, h("p.error", e.message)));
  return () => clearTimeout(timer);
}
