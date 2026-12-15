// Short messages in the bottom-right corner (problems stay longer).
import { reactive } from "vue";

export interface Toast { id: number; text: string; bad: boolean }
export const toasts = reactive<Toast[]>([]);
let seq = 0;

export function toast(text: string, bad = false): void {
  const id = ++seq;
  toasts.push({ id, text, bad });
  setTimeout(() => {
    const i = toasts.findIndex((x) => x.id === id);
    if (i >= 0) toasts.splice(i, 1);
  }, bad ? 7000 : 3500);
}
