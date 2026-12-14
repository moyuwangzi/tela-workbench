// Multi-select for card grids (作品, 素材). A tick box sits in each card's top-left corner (shown on
// hover, always once anything is picked). While something is picked, clicking a card toggles it instead
// of opening it; Shift-click picks a run, Ctrl/⌘-click toggles one, Esc clears. A sticky bar at the
// bottom right carries 全选 / 反选 / 全不选, the count, and the page's actions (下载, 删除).
import { h } from "./core.js";
import { t, tr } from "./i18n.js";

export function selection({ grid, visible, onChange }) {
  const picked = new Set();
  let last = null;

  function paint() {
    grid.classList.toggle("selecting", picked.size > 0);
    for (const el of grid.querySelectorAll("[data-id]")) {
      const on = picked.has(el.dataset.id);
      el.classList.toggle("picked", on);
      const box = el.querySelector(".pick");
      if (box) box.setAttribute("aria-pressed", on ? "true" : "false");
    }
    onChange && onChange();
  }
  const api = {
    picked,
    get size() { return picked.size; },
    has: (id) => picked.has(id),
    toggle(id, range = false) {
      const ids = visible();
      if (range && last && ids.includes(last) && ids.includes(id)) {
        const [a, b] = [ids.indexOf(last), ids.indexOf(id)].sort((x, y) => x - y);
        ids.slice(a, b + 1).forEach((x) => picked.add(x));
      } else if (picked.has(id)) picked.delete(id);
      else picked.add(id);
      last = id;
      paint();
    },
    all() { visible().forEach((id) => picked.add(id)); paint(); },
    invert() { visible().forEach((id) => (picked.has(id) ? picked.delete(id) : picked.add(id))); paint(); },
    none() { picked.clear(); last = null; paint(); },
    // after a filter change or a reload: forget what is no longer shown
    prune() { const ids = new Set(visible()); [...picked].forEach((id) => { if (!ids.has(id)) picked.delete(id); }); paint(); },
    paint,
    // the tick box for one card
    box(id, label) {
      return h("button.pick", { type: "button", "aria-label": t("选择{v}", { v: label || "" }), "aria-pressed": picked.has(id) ? "true" : "false",
        title: t("选择（Shift 连选）"), onclick: (e) => { e.stopPropagation(); api.toggle(id, e.shiftKey); } });
    },
    // what a click on the card itself should do
    click(e, id, open) {
      if (picked.size || e.shiftKey || e.ctrlKey || e.metaKey) { e.preventDefault(); api.toggle(id, e.shiftKey); }
      else open();
    },
  };
  // Esc clears the selection (a dialog handles its own Esc first)
  const onKey = (e) => {
    if (e.key === "Escape" && picked.size && !document.querySelector("dialog[open]")) api.none();
  };
  document.addEventListener("keydown", onKey);
  api.destroy = () => document.removeEventListener("keydown", onKey);
  return api;
}

// The bottom bar: selection controls on the left, the page's actions on the right.
export function selectBar(sel, { info, actions }) {
  const count = h("span.sel-count");
  const allB = h("button.btn.small.ghost", { type: "button", onclick: () => sel.all() }, t("全选"));
  const invB = h("button.btn.small.ghost", { type: "button", onclick: () => sel.invert() }, t("反选"));
  const noneB = h("button.btn.small.ghost", { type: "button", onclick: () => sel.none() }, t("全不选"));
  const el = h("div.page-foot.selbar",
    h("div.sel-ops", allB, invB, noneB, count),
    h("span.spacer"), info, ...actions);
  return {
    el,
    update(shown) {
      count.textContent = sel.size ? t("已选 {n} 个", { n: sel.size }) : "";
      allB.disabled = !shown;
      invB.disabled = !shown;
      noneB.disabled = !sel.size;
      for (const a of actions) a.disabled = !sel.size;
    },
  };
}

// Start a browser download of `url` (same origin, so no pop-up blocker involved).
export function download(url, filename = "") {
  const a = h("a", { href: url, download: filename, style: { display: "none" } });
  document.body.append(a);
  a.click();
  a.remove();
}
