// Opening the shared dialogs. They load on first use (and this keeps the card ↔ viewer imports one-way).
import { defineAsyncComponent } from "vue";
import { openDialog } from "../lib/dialogs";
import type { Job, Media, TelaMeta } from "../lib/types";
import type { TakeCtx } from "../components/TakeCard.vue";
import type { PickedItem } from "./PickExisting.vue";

const MaterialViewer = defineAsyncComponent(() => import("./MaterialViewer.vue"));
const TakeViewer = defineAsyncComponent(() => import("./TakeViewer.vue"));
const CompareDialog = defineAsyncComponent(() => import("./CompareDialog.vue"));
const ExportFrames = defineAsyncComponent(() => import("./ExportFrames.vue"));
const RefineDialog = defineAsyncComponent(() => import("./RefineDialog.vue"));
const PickExisting = defineAsyncComponent(() => import("./PickExisting.vue"));

/** just the material, large: no info panel (that is for finished takes) */
export const viewMaterial = (title: string, url: string, kind: string) => openDialog(MaterialViewer, { title, url, kind });

export type ViewItem = { title: string; url: string; kind: string };
export type ViewPick = { has: (i: number) => boolean; toggle: (i: number) => void };
/** several materials, large, starting at index: ← / → page through them; pick adds a tick box for the one shown */
export const viewGallery = (items: ViewItem[], index: number, pick?: ViewPick) =>
  openDialog(MaterialViewer, { title: items[index]?.title || "", url: items[index]?.url || "", kind: items[index]?.kind || "image", items, index, pick });

/** the enlarged view of one take with how it was made; ctx keeps the card's buttons working inside */
export const openViewer = (job: Job, ctx: TakeCtx = {}) => openDialog(TakeViewer, { job, ctx });

type Sized = { url?: string; width?: number; height?: number; kind?: string };
/** wipe comparison: before on the left of the divider, after on the right (mode "edit": 改图 / AI 改首帧) */
export const compare = (before: Sized, after: Sized, mode: "refine" | "edit" = "refine") =>
  openDialog(CompareDialog, { before, after, mode });

/** 导出首帧 / 尾帧 */
export const exportFrames = (job: Job) => openDialog(ExportFrames, { job });

/** 提升画质: 二采 or an upscaler */
export const refineDialog = (job: Job) => openDialog(RefineDialog, { job });

/** 从已有选: material already on the server (素材 or 作品); resolves with what was picked (in pick order) */
export const pickExisting = (opts: { title: string; kinds: string[]; room?: number }) =>
  openDialog<PickedItem[]>(PickExisting, opts).then((list) => list || []);

const TelaSpec = defineAsyncComponent(() => import("./TelaSpec.vue"));
/** the settings a tela-made file carries */
export const telaSpec = (meta: TelaMeta) => openDialog(TelaSpec, { meta });

const PromptEditor = defineAsyncComponent(() => import("./PromptEditor.vue"));
/** a prompt, large, with its translation beside it; resolves with the English (undefined when closed unsaved) */
export const editPrompt = (prompt: string) => openDialog<string>(PromptEditor, { prompt });

const MaskEditor = defineAsyncComponent(() => import("./MaskEditor.vue"));
/** 局部重绘: paint where the original is redrawn; resolves with the saved mask (undefined when closed) */
export const paintMask = (src: string, width: number, height: number, mask?: string | null) =>
  openDialog<Media>(MaskEditor, { src, width, height, mask });
