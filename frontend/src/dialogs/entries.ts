import { defineAsyncComponent } from "vue";
import { openDialog } from "../lib/dialogs";
import type { Entry, LibKind } from "../lib/types";

const EntryEditor = defineAsyncComponent(() => import("./EntryEditor.vue"));
const ChooseItems = defineAsyncComponent(() => import("./ChooseItems.vue"));

/** edit one library entry; onSaved runs after every save (the page keeps its card in step) */
export const editEntry = (kind: LibKind, entry: Entry, onSaved?: (e: Entry) => void) =>
  openDialog(EntryEditor, { kind, entry, onSaved });

/** which files of an entry a shot uses: resolves with their ids ([] = not in this shot), undefined = closed */
export const chooseItems = (kind: LibKind, entry: Entry, chosen: string[]) =>
  openDialog<string[]>(ChooseItems, { kind, entry, chosen });
