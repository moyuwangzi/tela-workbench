// v-zoom: a click (or Enter / Space) on the element opens the material large. `intercept` may claim the
// click first (a grid that is picking cards toggles the pick instead).
import type { Directive } from "vue";
import { t } from "../lib/i18n";
import { viewMaterial } from "../dialogs/open";

export interface ZoomOptions { title: string; url: string; kind: string; label?: string; intercept?: (e: MouseEvent) => boolean }
type ZoomEl = HTMLElement & { _zoom?: ZoomOptions; _zoomOff?: () => void };

function paint(el: ZoomEl) {
  const o = el._zoom!;
  el.classList.add("zoomable");
  el.tabIndex = 0;
  el.setAttribute("role", "button");
  el.setAttribute("aria-label", t("放大查看{label}", { label: o.label ?? o.title }));
  if (!el.title) el.title = t("点击放大");
}

export const vZoom: Directive<ZoomEl, ZoomOptions> = {
  mounted(el, b) {
    el._zoom = b.value;
    paint(el);
    const click = (e: MouseEvent) => {
      if ((e.target as HTMLElement).closest(".remove, .pick")) return; // those buttons do their own thing
      if (el._zoom!.intercept?.(e)) return;
      viewMaterial(el._zoom!.title, el._zoom!.url, el._zoom!.kind);
    };
    const key = (e: KeyboardEvent) => {
      if (e.target === el && !e.altKey && (e.key === "Enter" || e.key === " ")) {
        e.preventDefault();
        viewMaterial(el._zoom!.title, el._zoom!.url, el._zoom!.kind);
      }
    };
    el.addEventListener("click", click);
    el.addEventListener("keydown", key);
    el._zoomOff = () => { el.removeEventListener("click", click); el.removeEventListener("keydown", key); };
  },
  updated(el, b) { el._zoom = b.value; paint(el); },
  unmounted(el) { el._zoomOff?.(); },
};
