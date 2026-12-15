import { defineAsyncComponent } from "vue";
import { openDialog } from "../lib/dialogs";
import type { ConfirmAction, ConfirmLine } from "./ConfirmDialog.vue";

const ConfirmDialog = defineAsyncComponent(() => import("./ConfirmDialog.vue"));

/** resolves true when one of the actions ran and succeeded */
export const confirmDialog = (title: string, lines: (ConfirmLine | null | false)[], actions: (ConfirmAction | null | false)[], maxWidth?: string) =>
  openDialog<boolean>(ConfirmDialog, { title, lines: lines.filter(Boolean), actions: actions.filter(Boolean), maxWidth }).then((v) => !!v);
