// Material cards, shared by 创作 (materials) and 导演台 (演员、场景、道具): the corner ×, click-to-enlarge,
// the pixel-size label, and drag-to-reorder.
import { h, dialog, xIcon } from "./core.js";
import { t, tr } from "./i18n.js";

// Just the material, large: no info panel (that is for finished takes).
export function viewMaterial(title, url, kind) {
  const el = kind === "video" ? h("video", { src: url, controls: true, autoplay: true, playsInline: true })
    : kind === "audio" ? h("audio", { src: url, controls: true, autoplay: true })
    : h("img", { src: url, alt: title });
  const dlg = dialog(title, h("div.material-view", el));
  dlg.classList.add("wide-dialog");
  dlg.addEventListener("close", () => { if (el.pause) el.pause(); });
  return dlg;
}

// Make `frame` open the viewer on click / Enter / Space.
export function zoomable(frame, title, url, kind, label = title) {
  frame.classList.add("zoomable");
  frame.tabIndex = 0;
  frame.setAttribute("role", "button");
  frame.setAttribute("aria-label", t("放大查看{label}", { label }));
  frame.title ||= t("点击放大");
  const open = () => viewMaterial(title, url, kind);
  frame.addEventListener("click", open);
  frame.addEventListener("keydown", (e) => {
    if (e.target === frame && !e.altKey && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); open(); }
  });
}

// The round × in a card's top-right corner (red on hover).
export function removeButton(label, onRemove) {
  return h("button.remove", { type: "button", title: t("移除"), "aria-label": t("移除{label}", { label }), onclick: (e) => {
    e.stopPropagation();
    onRemove();
  } }, xIcon());
}

// "1920×1080" under a picture or clip, filled from the file itself when the record has no size.
export function dimsLabel(media, w, ht) {
  const el = h("span.dims");
  const show = (a, b) => { if (a && b) el.textContent = `${a}×${b}`; };
  show(w, ht);
  if (!el.textContent && media) {
    if (media.tagName === "IMG") {
      if (media.complete && media.naturalWidth) show(media.naturalWidth, media.naturalHeight);
      else media.addEventListener("load", () => show(media.naturalWidth, media.naturalHeight), { once: true });
    } else if (media.tagName === "VIDEO") {
      media.addEventListener("loadedmetadata", () => show(media.videoWidth, media.videoHeight), { once: true });
    }
  }
  return el;
}

// Drag-to-reorder within one group. The drag starts on `handle` (so text fields inside a card stay
// editable) and lands on another card of the same group; Alt+←/→ (or ↑/↓ in a vertical list) on the
// focused handle moves it one place. Files dragged in from the desktop are never treated as a move.
let dragging = null; // { group, index } while a card is being dragged
export function sortable(card, { group, index, count, handle = card, vertical = false, onMove }) {
  if (count < 2) return;
  card.classList.add("sortable");
  if (vertical) card.classList.add("vertical");
  card.dataset.group = group;
  handle.draggable = true;
  handle.title = (handle.classList.contains("zoomable") ? t("点击放大，") : "") + t("拖动调整顺序");
  handle.querySelectorAll("img, video").forEach((el) => { el.draggable = false; });
  handle.addEventListener("dragstart", (e) => {
    dragging = { group, index };
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("application/x-tela-material", `${group}:${index}`);
    if (handle !== card) e.dataTransfer.setDragImage(card, 20, 20);
    requestAnimationFrame(() => card.classList.add("dragging"));
  });
  handle.addEventListener("dragend", () => {
    dragging = null;
    document.querySelectorAll(".sortable.drop-before, .sortable.drop-after, .sortable.dragging")
      .forEach((el) => el.classList.remove("drop-before", "drop-after", "dragging"));
  });
  const ours = () => dragging && dragging.group === group && dragging.index !== index;
  card.addEventListener("dragover", (e) => {
    if (!ours()) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    card.classList.toggle("drop-before", dragging.index > index);
    card.classList.toggle("drop-after", dragging.index < index);
  });
  card.addEventListener("dragleave", (e) => {
    if (!card.contains(e.relatedTarget)) card.classList.remove("drop-before", "drop-after");
  });
  card.addEventListener("drop", (e) => {
    if (!ours()) return;
    e.preventDefault();
    const from = dragging.index;
    dragging = null;
    onMove(from, index);
  });
  const back = vertical ? "ArrowUp" : "ArrowLeft", fwd = vertical ? "ArrowDown" : "ArrowRight";
  handle.addEventListener("keydown", (e) => {
    if (!e.altKey || (e.key !== back && e.key !== fwd)) return;
    e.preventDefault();
    const to = index + (e.key === back ? -1 : 1);
    if (to < 0 || to >= count) return;
    onMove(index, to);
    // the list was redrawn: keep the keyboard on the card that moved
    const cards = document.querySelectorAll(`.sortable[data-group="${CSS.escape(group)}"]`);
    const el = cards[to] && (cards[to].querySelector("[draggable=true]") || cards[to]);
    if (el) el.focus();
  });
}

// Move item `from` to position `to` in place.
export function moveItem(arr, from, to) {
  if (from === to || to < 0 || to >= arr.length) return false;
  arr.splice(to, 0, arr.splice(from, 1)[0]);
  return true;
}

// A small menu under `anchor`: items are [label, action]. Closes on a pick, a click elsewhere or Esc.
export function popMenu(anchor, items) {
  const open = document.querySelector(".popmenu");
  if (open) {
    const same = open.anchor === anchor;   // a second click on the same + closes it
    open.dispatchEvent(new Event("close"));
    if (same) return;
  }
  const r = anchor.getBoundingClientRect();
  const menu = h("div.popmenu", { role: "menu" }, items.map(([label, fn], i) => h("button", { type: "button", role: "menuitem",
    tabindex: i ? -1 : 0, onclick: () => { close(); fn(); } }, label)));
  const outside = (e) => { if (!menu.contains(e.target) && e.target !== anchor && !anchor.contains(e.target)) close(); };
  const keys = (e) => {
    const btns = [...menu.querySelectorAll("button")];
    const i = btns.indexOf(document.activeElement);
    if (e.key === "Escape") { e.preventDefault(); close(); anchor.focus(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); btns[(i + 1) % btns.length].focus(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); btns[(i - 1 + btns.length) % btns.length].focus(); }
    else if (e.key === "Tab") close();
  };
  const close = () => {
    menu.remove();
    anchor.setAttribute("aria-expanded", "false");
    document.removeEventListener("pointerdown", outside, true);
    menu.removeEventListener("keydown", keys);
  };
  menu.anchor = anchor;
  menu.addEventListener("close", close);
  menu.addEventListener("keydown", keys);
  // inside a modal dialog the menu must live in the dialog too: a modal sits above everything else
  (anchor.closest("dialog[open]") || document.body).append(menu);
  const w = menu.offsetWidth, ht = menu.offsetHeight;
  menu.style.left = `${Math.max(8, Math.min(r.left, innerWidth - w - 8))}px`;
  menu.style.top = `${r.bottom + ht + 4 > innerHeight ? r.top - ht - 4 : r.bottom + 4}px`;
  anchor.setAttribute("aria-expanded", "true");
  document.addEventListener("pointerdown", outside, true);
  menu.querySelector("button")?.focus();
}
