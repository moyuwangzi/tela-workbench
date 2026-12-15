// v-sortable: drag-to-reorder within one group. The drag starts on the handle (the card itself, or the
// element matching `handle` inside it, so text fields stay editable) and lands on another card of the same
// group; Alt+←/→ (or ↑/↓ in a vertical list) on the focused handle moves it one place. Files dragged in from
// the desktop are never treated as a move.
import { nextTick, type Directive } from "vue";
import { t } from "../lib/i18n";

export interface SortOptions {
  group: string;
  index: number;
  count: number;
  handle?: string; // selector inside the card
  vertical?: boolean;
  onMove: (from: number, to: number) => void;
}

type SortEl = HTMLElement & { _sort?: SortOptions; _sortOff?: () => void };
let dragging: { group: string; index: number } | null = null;

function handleOf(el: SortEl): HTMLElement {
  const sel = el._sort?.handle;
  return (sel && el.querySelector<HTMLElement>(sel)) || el;
}

function paint(el: SortEl) {
  const o = el._sort!;
  const on = o.count >= 2;
  el.classList.toggle("sortable", on);
  el.classList.toggle("vertical", on && !!o.vertical);
  el.dataset.group = o.group;
  const handle = handleOf(el);
  handle.draggable = on;
  if (on) {
    handle.title = (handle.classList.contains("zoomable") ? t("点击放大，") : "") + t("拖动调整顺序");
    handle.querySelectorAll("img, video").forEach((m) => { (m as HTMLElement).draggable = false; });
  }
}

function bind(el: SortEl) {
  const ours = () => !!dragging && dragging.group === el._sort!.group && dragging.index !== el._sort!.index;
  const onDragStart = (e: DragEvent) => {
    const o = el._sort!;
    if (o.count < 2 || !handleOf(el).contains(e.target as Node)) return;
    dragging = { group: o.group, index: o.index };
    e.dataTransfer!.effectAllowed = "move";
    e.dataTransfer!.setData("application/x-tela-material", `${o.group}:${o.index}`);
    if (handleOf(el) !== el) e.dataTransfer!.setDragImage(el, 20, 20);
    requestAnimationFrame(() => el.classList.add("dragging"));
  };
  const onDragEnd = () => {
    dragging = null;
    document.querySelectorAll(".sortable.drop-before, .sortable.drop-after, .sortable.dragging")
      .forEach((n) => n.classList.remove("drop-before", "drop-after", "dragging"));
  };
  const onDragOver = (e: DragEvent) => {
    if (!ours()) return;
    e.preventDefault();
    e.dataTransfer!.dropEffect = "move";
    el.classList.toggle("drop-before", dragging!.index > el._sort!.index);
    el.classList.toggle("drop-after", dragging!.index < el._sort!.index);
  };
  const onDragLeave = (e: DragEvent) => {
    if (!el.contains(e.relatedTarget as Node)) el.classList.remove("drop-before", "drop-after");
  };
  const onDrop = (e: DragEvent) => {
    if (!ours()) return;
    e.preventDefault();
    const from = dragging!.index;
    dragging = null;
    el.classList.remove("drop-before", "drop-after");
    el._sort!.onMove(from, el._sort!.index);
  };
  const onKey = (e: KeyboardEvent) => {
    const o = el._sort!;
    if (o.count < 2 || e.target !== handleOf(el)) return;
    const back = o.vertical ? "ArrowUp" : "ArrowLeft", fwd = o.vertical ? "ArrowDown" : "ArrowRight";
    if (!e.altKey || (e.key !== back && e.key !== fwd)) return;
    e.preventDefault();
    const to = o.index + (e.key === back ? -1 : 1);
    if (to < 0 || to >= o.count) return;
    o.onMove(o.index, to);
    // the list was redrawn: keep the keyboard on the card that moved
    nextTick(() => {
      const cards = document.querySelectorAll<SortEl>(`.sortable[data-group="${CSS.escape(o.group)}"]`);
      const card = cards[to];
      if (card) handleOf(card).focus();
    });
  };
  el.addEventListener("dragstart", onDragStart);
  el.addEventListener("dragend", onDragEnd);
  el.addEventListener("dragover", onDragOver);
  el.addEventListener("dragleave", onDragLeave);
  el.addEventListener("drop", onDrop);
  el.addEventListener("keydown", onKey);
  el._sortOff = () => {
    el.removeEventListener("dragstart", onDragStart);
    el.removeEventListener("dragend", onDragEnd);
    el.removeEventListener("dragover", onDragOver);
    el.removeEventListener("dragleave", onDragLeave);
    el.removeEventListener("drop", onDrop);
    el.removeEventListener("keydown", onKey);
  };
}

export const vSortable: Directive<SortEl, SortOptions> = {
  mounted(el, b) { el._sort = b.value; bind(el); paint(el); },
  updated(el, b) { el._sort = b.value; paint(el); },
  unmounted(el) { el._sortOff?.(); },
};
