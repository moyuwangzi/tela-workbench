// Dialogs opened from anywhere: openDialog(Component, props) mounts it in the app's dialog host and
// resolves with what the dialog passes to its "done" event (undefined when simply closed).
// A dialog component wraps its content in <AppDialog> and emits "done" to close.
import { markRaw, shallowReactive, type Component } from "vue";

interface OpenDialog { id: number; comp: Component; props: Record<string, unknown>; resolve: (v: unknown) => void }
export const openDialogs = shallowReactive<OpenDialog[]>([]);
let seq = 0;

export function openDialog<T = unknown>(comp: Component, props: Record<string, unknown> = {}): Promise<T | undefined> {
  return new Promise((resolve) => {
    openDialogs.push({ id: ++seq, comp: markRaw(comp), props, resolve: resolve as (v: unknown) => void });
  });
}

export function closeDialog(id: number, value?: unknown): void {
  const i = openDialogs.findIndex((d) => d.id === id);
  if (i < 0) return;
  const [d] = openDialogs.splice(i, 1);
  d.resolve(value);
}

export function closeAllDialogs(): void {
  while (openDialogs.length) closeDialog(openDialogs[openDialogs.length - 1].id);
}
