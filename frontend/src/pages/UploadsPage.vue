<script setup lang="ts">
// 素材: every file ever uploaded (pictures, clips, sounds). Click to enlarge, × to delete the file; pick
// several (tick box, Shift-click) to download them as one zip or delete them. Deleting removes the file
// itself, not just one use of it.
import { computed, onMounted, ref, watch } from "vue";
import Glyph from "../components/Glyph.vue";
import PickBox from "../components/PickBox.vue";
import RemoveButton from "../components/RemoveButton.vue";
import SelectBar from "../components/SelectBar.vue";
import Seg from "../components/Seg.vue";
import { useSelection } from "../composables/selection";
import { ask, confirmDialog } from "../dialogs/confirm";
import { telaSpec } from "../dialogs/open";
import { vZoom } from "../directives/zoom";
import { api, download, errText } from "../lib/api";
import { forgetInDrafts } from "../lib/drafts";
import { ago, bytes, timecode } from "../lib/format";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { UploadItem } from "../lib/types";

const FILTERS: [string, string][] = [["all", t("全部")], ["image", t("图片")], ["video", t("视频")], ["audio", t("音频")], ["unused", t("没在用")]];
const used = (it: UploadItem) => it.jobs > 0 || it.projects.length > 0;
function useText(it: UploadItem): string {
  const parts: string[] = [];
  if (it.jobs) parts.push(t("{jobs} 个作品", { jobs: it.jobs }));
  if (it.projects.length) parts.push(t("导演台项目「{v}」{v2}", { v: it.projects.slice(0, 2).join(t("」「")),
    v2: it.projects.length > 2 ? t(" 等 {n} 个", { n: it.projects.length }) : "" }));
  return parts.join(t("、"));
}

const filter = ref("all");
const data = ref<{ items: UploadItem[]; bytes: number }>({ items: [], bytes: 0 });
const loaded = ref(false);
const error = ref("");
const shown = computed(() => data.value.items.filter((it) => filter.value === "all"
  || (filter.value === "unused" ? !used(it) : it.kind === filter.value)));
const sel = useSelection(() => shown.value.map((it) => it.name));
watch(shown, () => sel.prune());
const picked = () => data.value.items.filter((it) => sel.has(it.name));

async function load() {
  try { data.value = await api("api/uploads"); error.value = ""; }
  catch (e) { error.value = errText(e); }
  loaded.value = true;
}
onMounted(load);

// while picking, a click on the picture picks it instead of enlarging it
const intercept = (it: UploadItem) => (e: MouseEvent) => {
  if (sel.size.value || e.shiftKey || e.ctrlKey || e.metaKey) { sel.toggle(it.name, e.shiftKey); return true; }
  return false;
};

async function removeOne(it: UploadItem) {
  if (it.active) { toast(t("有排队中或正在渲染的任务在用它，等任务完成后再删"), true); return; }
  if (used(it) && !(await ask(t("「{v}」被{v2}用到。\n删除后这些作品的「复用参数」「对比原版」会缺这个素材，导演台的卡片会显示不出来。\n\n确定删除？",
    { v: it.original || it.name, v2: useText(it) }), t("删除")))) return;
  try {
    const r = await api<{ deleted: string[]; bytes: number }>(`api/uploads/${encodeURIComponent(it.name)}`, { method: "DELETE" });
    forgetInDrafts(r.deleted);
    toast(t("已删除，释放 {v}", { v: bytes(r.bytes) }));
    await load();
  } catch (e) { toast(errText(e), true); }
}

function downloadPicked() {
  const list = picked();
  if (!list.length) return;
  if (list.length === 1) download(list[0].url, list[0].original || list[0].name);
  else download(`api/uploads/zip?names=${list.map((it) => it.name).join(",")}`);
  toast(list.length === 1 ? t("开始下载") : t("正在打包 {n} 个素材下载", { n: list.length }));
}

function confirmDelete() {
  const items = picked();
  const active = items.filter((it) => it.active);
  const inUse = items.filter((it) => !it.active && used(it));
  const free = items.filter((it) => !used(it));
  const run = (onlyUnused: boolean) => async () => {
    const r = await api<{ deleted: string[]; kept: string[]; bytes: number }>("api/uploads/delete",
      { body: { names: items.map((it) => it.name), only_unused: onlyUnused } });
    forgetInDrafts(r.deleted);
    sel.none();
    toast(t("已删除 {n} 个，释放 {v}", { n: r.deleted.length, v: bytes(r.bytes) }) + (r.kept.length ? t("；保留 {n} 个", { n: r.kept.length }) : ""));
    await load();
  };
  const n = items.length - active.length;
  confirmDialog(t("删除选中的 {n} 个素材？", { n: items.length }), [
    { text: t("将删除选中的 {n} 个文件，共 {v}。删除后无法恢复，需要时得重新上传。",
      { n, v: bytes(items.filter((it) => !it.active).reduce((a, it) => a + it.bytes, 0)) }) },
    inUse.length > 0 && { text: t("其中 {n} 个被作品或导演台项目用到：删除后那些作品的「复用参数」「对比原版」会缺素材，导演台的卡片会显示不出来。", { n: inUse.length }), cls: "warn" },
    active.length > 0 && { text: t("{n} 个正被排队或渲染中的任务使用，会保留。", { n: active.length }), cls: "hint" },
  ], [
    inUse.length > 0 && free.length > 0 && { label: t("只删没在用的（{n} 个）", { n: free.length }), run: run(true) },
    { label: t("删除 {n} 个", { n }), cls: "danger", disabled: !n, run: run(false) },
  ]);
}
</script>

<template>
  <div class="page uploads-page">
    <div class="page-head">
      <h1>{{ t("素材") }}</h1>
      <span class="hint">{{ t("{n} 个", { n: shown.length }) }}</span>
      <Seg v-model="filter" :options="FILTERS" :label="t('筛选')" />
    </div>
    <div :class="['grid', 'uploads', { selecting: sel.size.value > 0 }]">
      <p v-if="error" class="error">{{ error }}</p>
      <p v-else-if="loaded && !shown.length" class="empty-note" style="grid-column: 1/-1">
        {{ data.items.length ? t("这个分类里没有素材。") : t("还没有上传过素材。在「创作」或「导演」里添加的图片、视频、声音都会出现在这里。") }}</p>
      <div v-for="it in shown" :key="it.name" :class="['cell', 'upload', { picked: sel.has(it.name) }]" :title="it.original || it.name"
        :data-id="it.name" @click="(e: MouseEvent) => { if (!(e.target as HTMLElement).closest('.frame')) sel.click(e, it.name, () => {}); }">
        <div v-zoom="{ title: it.original || it.name, url: it.url, kind: it.kind, intercept: intercept(it) }"
          :class="['frame', { audio: it.kind === 'audio' }]">
          <img v-if="it.kind === 'image'" :src="it.url" :alt="it.original || it.name" loading="lazy" />
          <template v-else-if="it.kind === 'video'">
            <video :src="it.url + '#t=0.1'" muted preload="metadata" playsinline></video>
            <span class="play"><Glyph name="play" /></span>
          </template>
          <span v-else class="note">♪</span>
          <span v-if="it.duration && it.kind !== 'image'" class="dur tc">{{ timecode(it.duration) }}</span>
          <PickBox :on="sel.has(it.name)" :label="it.original || it.name" @toggle="(r) => sel.toggle(it.name, r)" />
          <RemoveButton :label="it.original || it.name" @remove="removeOne(it)" />
        </div>
        <div class="cap">
          <span class="m"><span v-if="it.width && it.height">{{ it.width }}×{{ it.height }}</span><span>{{ bytes(it.bytes) }}</span><span>{{ ago(it.uploaded) }}</span></span>
          <button v-if="it.tela" class="btn small ghost tela-meta" type="button" @click.stop="telaSpec(it.tela)">{{ t("tela 参数") }}</button>
        </div>
      </div>
    </div>
    <SelectBar :sel="sel" :shown="shown.length">
      <template #info><span class="hint">{{ data.items.length ? t("共 {n} 个文件，{v}", { n: data.items.length, v: bytes(data.bytes) }) : "" }}</span></template>
      <button class="btn" type="button" :disabled="!sel.size.value" @click="downloadPicked">{{ t("下载") }}</button>
      <button class="btn danger" type="button" :disabled="!sel.size.value" @click="confirmDelete">{{ t("删除") }}</button>
    </SelectBar>
  </div>
</template>
