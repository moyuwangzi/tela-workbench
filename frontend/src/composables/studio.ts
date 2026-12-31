// The state of one film in the studio, shared by its parts (header, material tree, storyboard, inspector):
// the film document (saved shortly after every change), the library it draws on, its takes, the selected
// and ticked shots. Call createStudio from the page setup; the page calls dispose() when it unmounts.
import { computed, inject, nextTick, provide, reactive, ref, watch, type InjectionKey } from "vue";
import { api, errText, runTask } from "../lib/api";
import { framesFor, sizeFor, sizeShort, uid } from "../lib/format";
import { t } from "../lib/i18n";
import { LIB_KINDS } from "../lib/kinds";
import { toast } from "../lib/toast";
import type { Card, Entry, Job, LibKind, Library, Project, Shot } from "../lib/types";
import { useJobs } from "../stores/jobs";

export const LINK_NAME: Record<string, string> = { cut: t("硬切"), chain: t("接上一镜"), extend: t("无缝续拍") };
export const ROLE: Record<string, string> = { character: t("角色"), scene: t("场景"), prop: t("道具"), style: t("画风"),
  voice: t("人声"), music: t("配乐"), sound: t("音效参考") };
export const IMAGE_ROLES = ["style"];
export const AUDIO_ROLES = ["music", "sound"];
export const MAX_PICS = 4, MAX_AUDIOS = 2; // what one full-reference shot can take
export const ASPECTS = ["9:16", "16:9", "1:1", "4:3", "3:4", "21:9"];
export const QUALITY: Record<string, string> = { draft: t("草稿"), standard: t("标准"), fine: t("精细"), hd: t("768p"), "2k": t("2K 直出") };

const CAST_KEY = "wb.studio.cast";
function readFlag(key: string, def: boolean) {
  try { const v = localStorage.getItem(key); return v === null ? def : v === "1"; } catch { return def; }
}
function writeFlag(key: string, on: boolean) { try { localStorage.setItem(key, on ? "1" : "0"); } catch { /* private mode */ } }

export async function createStudio(pid: string) {
  const store = useJobs();
  const doc = reactive(await api<Project>(`api/projects/${pid}`));
  const lib = reactive<Library>({ actor: [], scene: [], prop: [] });
  const sel = ref<string | null>(doc.shots[0] ? doc.shots[0].id : null);
  const picked = reactive(new Set<string>()); // shots ticked for 批量二采 / 放大
  const saved = ref("");

  async function loadLibrary() {
    try { Object.assign(lib, await api<Library>("api/library")); } catch (e) { toast(errText(e), true); }
  }
  function syncCast() { // drop entries deleted from the library meanwhile
    doc.cast = doc.cast || {};
    for (const k of LIB_KINDS) {
      const ids = (doc.cast[k] || []).filter((id) => lib[k].some((e) => e.id === id));
      if (JSON.stringify(ids) !== JSON.stringify(doc.cast[k])) doc.cast[k] = ids;
    }
  }

  // ---------------------------------------------------------- saving
  let timer: ReturnType<typeof setTimeout> | null = null;
  let saving: Promise<void> = Promise.resolve();
  function run(): Promise<void> {
    timer = null;
    saving = saving.then(async () => {
      try {
        saved.value = t("保存中…");
        const out = await api<{ rev: number }>(`api/projects/${pid}`, { method: "PUT", body: doc });
        doc.rev = out.rev;
        saved.value = t("已保存");
      } catch (e) { saved.value = t("保存失败"); toast(errText(e), true); }
    });
    return saving;
  }
  function save() {
    if (timer) clearTimeout(timer);
    saved.value = t("未保存");
    timer = setTimeout(run, 600);
  }
  /** wait until what was typed is on the server (before asking it to render, split, …) */
  const flush = () => (timer ? (clearTimeout(timer), run()) : saving);

  /** 「AI 自动选」 still open: have the AI choose the film's look now (before it writes the first prompt) */
  async function pickLook(onTick?: (secs: number) => void) {
    if (doc.skill !== "auto") return;
    await flush();
    const res = await runTask<{ skill: string; why: string }>(api(`api/projects/${pid}/look`, { body: {} }), onTick);
    if (doc.skill !== "auto") return; // the user chose one meanwhile
    doc.skill = res.skill;
    doc.skill_why = res.why;
    await nextTick();
    await flush();
  }

  await loadLibrary();
  syncCast();
  // every change to the film saves it (the revision the server hands back is not a change)
  const stopWatch = watch(() => JSON.stringify({ ...doc, rev: 0 }), save);
  const onFocus = async () => { await loadLibrary(); syncCast(); };
  const beforeUnload = () => { if (timer) run(); };
  window.addEventListener("focus", onFocus);
  window.addEventListener("beforeunload", beforeUnload);
  /** leaving the page: stop listening, save what is pending (the page calls it on unmount) */
  function dispose() {
    stopWatch();
    window.removeEventListener("focus", onFocus);
    window.removeEventListener("beforeunload", beforeUnload);
    if (timer) run();
  }

  // ---------------------------------------------------------- lookups
  const jobs = computed(() => store.jobs.filter((j) => j.project === pid));
  const shotIndex = (id: string | null) => doc.shots.findIndex((s) => s.id === id);
  const shotJobs = (id: string) => jobs.value.filter((j) => j.shot === id && j.kind !== "film");
  function currentTake(s: Shot): Job | null {
    const all = shotJobs(s.id);
    const done = all.filter((j) => j.status === "done" && !j.parent);
    const refined = all.filter((j) => j.status === "done");
    return refined.find((j) => j.id === s.chosen) || done[0] || null;
  }
  /** the prompt the AI wrote by itself for the shot's latest render (dubs and refine passes aside), if any */
  const autoPrompt = (s: Shot): string => {
    const j = shotJobs(s.id).filter((x) => !x.parent && x.params?.prompt_auto && x.params.prompt)
      .reduce<Job | null>((a, b) => (a && a.created >= b.created ? a : b), null);
    return String(j?.params?.prompt || "");
  };
  const totalSeconds = computed(() => doc.shots.reduce((a, s) => a + framesFor(s.seconds) / 24, 0));
  const cardById = (id: string): Card | undefined => doc.cards.find((c) => c.id === id);
  function entryOf(id: string): [LibKind | null, Entry | null] {
    for (const k of LIB_KINDS) { const e = lib[k].find((x) => x.id === id); if (e) return [k, e]; }
    return [null, null];
  }
  const castOf = (k: LibKind) => (doc.cast[k] || []).map((id) => lib[k].find((e) => e.id === id)).filter(Boolean) as Entry[];
  const shotsUsing = (eid: string) => doc.shots.filter((s) => (s.refs || []).some((r) => r.id === eid)).length;
  const shot = computed(() => doc.shots[shotIndex(sel.value)] || null);

  // the selected shot opens in a drawer over the storyboard; the material tree on the left folds away
  const drawer = ref(false);
  const castOpen = ref(readFlag(CAST_KEY, true));
  watch(castOpen, (v) => writeFlag(CAST_KEY, v));
  function openShot(id: string) { sel.value = id; drawer.value = true; }
  watch(() => shot.value, (x) => { if (!x) drawer.value = false; });
  /** a new shot after `at` (default: at the end), carrying that shot's cast; it opens in the drawer */
  function addShot(at = doc.shots.length - 1, link?: Shot["link"]): Shot {
    const x: Shot = { id: uid(), title: "", seconds: 4, text: "", dialogue: "", cards: [], refs: [], keys: [],
      link: link || (doc.shots.length ? "chain" : "cut"), prompt: "", chosen: null };
    const prev = doc.shots[at];
    if (prev) { x.cards = [...prev.cards]; x.refs = (prev.refs || []).map((r) => ({ id: r.id, items: [...r.items] })); }
    doc.shots.splice(at + 1, 0, x);
    if (doc.shots[0]) doc.shots[0].link = "cut";
    openShot(x.id);
    return x;
  }

  // the pixel size each shot renders at, from 画幅 + 画质 (the buttons only say "9:16" and "标准")
  const videoMP = ref<Record<string, number> | null>(null);
  const videoShort = ref<Record<string, number>>({});
  store.recipes().then((r) => { videoMP.value = r.video_mp; videoShort.value = r.video_short || {}; }).catch(() => {});
  const res = computed(() => {
    if (!videoMP.value || !videoMP.value[doc.quality]) return null;
    const [aw, ah] = doc.aspect.split(":").map(Number);
    const short = videoShort.value[doc.quality];
    const [w, h] = short ? sizeShort(aw, ah, short) : sizeFor(aw, ah, videoMP.value[doc.quality]);
    const mp = (w * h) / 1e6;
    const [rw, rh] = sizeFor(w, h, Math.min(Math.max(mp * 1.8, 0.92), 1.4)); // what 二采 renders (jobs.refine_of)
    const title = t("每个镜头按 {w}×{ht} 渲染（{aspect} · {v}，24 fps）", { w, ht: h, aspect: doc.aspect, v: QUALITY[doc.quality] })
      + (rw * rh > w * h ? t("\n二采后约 {rw}×{rh}；放大按所选放大模型的倍数", { rw, rh }) : "");
    return { px: `${w}×${h}`, mp: `${mp.toFixed(2)} MP`, title };
  });

  return { dispose, pid, doc, lib, sel, picked, saved, jobs, shot, res, totalSeconds, flush, pickLook, loadLibrary, syncCast,
    shotIndex, shotJobs, currentTake, autoPrompt, cardById, entryOf, castOf, shotsUsing, refresh: () => store.refresh(),
    drawer, castOpen, openShot, addShot };
}

export type Studio = Awaited<ReturnType<typeof createStudio>>;
const KEY: InjectionKey<Studio> = Symbol("studio");
export const provideStudio = (s: Studio) => provide(KEY, s);
export const useStudio = () => inject(KEY)!;
