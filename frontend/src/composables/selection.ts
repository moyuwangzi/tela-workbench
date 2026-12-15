// Multi-select for card grids (作品, 素材). A tick box sits in each card's top-left corner (shown on hover,
// always once anything is picked). While something is picked, clicking a card toggles it instead of
// opening it; Shift-click picks a run, Ctrl/⌘-click toggles one, Esc clears.
import { computed, onBeforeUnmount, onMounted, reactive } from "vue";

export function useSelection(visible: () => string[]) {
  const picked = reactive(new Set<string>());
  let last: string | null = null;

  function toggle(id: string, range = false) {
    const ids = visible();
    if (range && last && ids.includes(last) && ids.includes(id)) {
      const [a, b] = [ids.indexOf(last), ids.indexOf(id)].sort((x, y) => x - y);
      ids.slice(a, b + 1).forEach((x) => picked.add(x));
    } else if (picked.has(id)) picked.delete(id);
    else picked.add(id);
    last = id;
  }
  const sel = {
    picked,
    size: computed(() => picked.size),
    has: (id: string) => picked.has(id),
    toggle,
    all() { visible().forEach((id) => picked.add(id)); },
    invert() { visible().forEach((id) => (picked.has(id) ? picked.delete(id) : picked.add(id))); },
    none() { picked.clear(); last = null; },
    /** after a filter change or a reload: forget what is no longer shown */
    prune() { const ids = new Set(visible()); [...picked].forEach((id) => { if (!ids.has(id)) picked.delete(id); }); },
    /** what a click on the card itself should do */
    click(e: MouseEvent, id: string, open: () => void) {
      if (picked.size || e.shiftKey || e.ctrlKey || e.metaKey) { e.preventDefault(); toggle(id, e.shiftKey); }
      else open();
    },
  };
  // Esc clears the selection (a dialog handles its own Esc first)
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape" && picked.size && !document.querySelector("dialog[open]")) sel.none();
  };
  onMounted(() => document.addEventListener("keydown", onKey));
  onBeforeUnmount(() => document.removeEventListener("keydown", onKey));
  return sel;
}
export type Selection = ReturnType<typeof useSelection>;
