import { defineAsyncComponent } from "vue";
import { openDialog } from "../lib/dialogs";
import type { ConfirmAction, ConfirmLine } from "./ConfirmDialog.vue";

const ConfirmDialog = defineAsyncComponent(() => import("./ConfirmDialog.vue"));

/** resolves true when one of the actions ran and succeeded */
export const confirmDialog = (title: string, lines: (ConfirmLine | null | false)[], actions: (ConfirmAction | null | false)[], maxWidth?: string) =>
  openDialog<boolean>(ConfirmDialog, { title, lines: lines.filter(Boolean), actions: actions.filter(Boolean), maxWidth }).then((v) => !!v);

/** A drop-in for window.confirm, which a browser can silently block (it then answers "cancel" and nothing
 *  happens): the message's first line is the question, the rest its explanation; true when `ok` is pressed. */
export const ask = (message: string, ok: string, cls = "danger") => {
  const [title, ...rest] = message.split("\n").map((l) => l.trim()).filter(Boolean);
  return confirmDialog(title, rest.map((text) => ({ text })), [{ label: ok, cls, run: async () => {} }]);
};
