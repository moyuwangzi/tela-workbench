// A small menu under (or beside) a button: items are labels with an action. Closes on a pick, a click
// elsewhere or Esc. A second click on the same button closes it. Rendered by <PopMenu> in the app shell.
import { shallowRef } from "vue";

export interface MenuItem { label: string; run: () => void; on?: boolean; lang?: string }
export interface Menu { anchor: HTMLElement; items: MenuItem[]; beside?: boolean; cls?: string }
export const menu = shallowRef<Menu | null>(null);

export function popMenu(anchor: HTMLElement, items: MenuItem[], opts: { beside?: boolean; cls?: string } = {}): void {
  if (menu.value) {
    const same = menu.value.anchor === anchor;
    closeMenu();
    if (same) return;
  }
  anchor.setAttribute("aria-expanded", "true");
  menu.value = { anchor, items, ...opts };
}

export function closeMenu(focusAnchor = false): void {
  const m = menu.value;
  if (!m) return;
  m.anchor.setAttribute("aria-expanded", "false");
  menu.value = null;
  if (focusAnchor) m.anchor.focus();
}

/** shorthand: [label, action] pairs */
export const items = (list: [string, () => void][]): MenuItem[] => list.map(([label, run]) => ({ label, run }));
