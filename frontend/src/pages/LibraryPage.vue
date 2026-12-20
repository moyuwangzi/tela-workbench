<script setup lang="ts">
// 作品: everything ever rendered, filterable; open one to see exactly how it was made. Pick several
// (tick box, Shift-click) to download them as one zip or delete them; × deletes one.
import { computed, ref, watch } from "vue";
import Glyph from "../components/Glyph.vue";
import JobMedia from "../components/JobMedia.vue";
import PickBox from "../components/PickBox.vue";
import RemoveButton from "../components/RemoveButton.vue";
import SelectBar from "../components/SelectBar.vue";
import Seg from "../components/Seg.vue";
import { useSelection } from "../composables/selection";
import { ask, confirmDialog } from "../dialogs/confirm";
import { openViewer } from "../dialogs/open";
import { api, download, errText } from "../lib/api";
import { ago, timecode } from "../lib/format";
import { createPath, kindOf } from "../lib/createKind";
import { handoff } from "../lib/handoff";
import { t } from "../lib/i18n";
import { RECIPE_NAME, STATUS_TEXT } from "../lib/labels";
import { toast } from "../lib/toast";
import type { Job } from "../lib/types";
import { router } from "../router";
import { isActive, useJobs } from "../stores/jobs";

const FILTERS: [string, string][] = [["all", t("全部")], ["image", t("图片")], ["video", t("视频")], ["film", t("成片")],
  ["star", t("收藏")], ["failed", t("失败")]];
const ext = (j: Job) => (j.kind === "image" ? "png" : "mp4");

const jobs = useJobs();
const filter = ref("all");
function pass(j: Job): boolean {
  switch (filter.value) {
    case "all": return j.status !== "cancelled";
    case "image": return j.kind === "image" && j.status === "done";
    case "video": return j.kind === "video" && j.status === "done";
    case "film": return j.kind === "film";
    case "star": return !!j.starred;
    default: return j.status === "failed";
  }
}
const shown = computed(() => jobs.jobs.filter(pass));
const sel = useSelection(() => shown.value.filter((j) => !isActive(j)).map((j) => j.id));
// a job deleted elsewhere (or that started running) can no longer be picked
watch(shown, () => sel.prune());
const picked = () => jobs.jobs.filter((j) => sel.has(j.id));

const open = (j: Job) => openViewer(j, { onReuse: (x) => { handoff.value = { type: "reuse", job: x }; router.push(createPath(kindOf(x.recipe, x.kind))); } });

async function removeOne(j: Job) {
  if (!(await ask(t("删除「{v}」？文件会一起删掉，无法恢复。", { v: j.title || j.id }), t("删除")))) return;
  try {
    await api(`api/jobs/${j.id}`, { method: "DELETE" });
    toast(t("已删除"));
    jobs.refresh();
  } catch (e) { toast(errText(e), true); }
}

function downloadPicked() {
  const list = picked();
  const ready = list.filter((j) => j.status === "done" && j.url);
  if (!ready.length) { toast(t("选中的作品还没有出好的文件"), true); return; }
  if (ready.length === 1) download(ready[0].url!, `${ready[0].id}.${ext(ready[0])}`);
  else download(`api/jobs/zip?ids=${ready.map((j) => j.id).join(",")}`);
  const skip = list.length - ready.length;
  toast(ready.length === 1 ? t("开始下载") : t("正在打包 {n} 个作品下载", { n: ready.length }) + (skip ? t("；{skip} 个失败或没有文件，跳过", { skip }) : ""));
}

function deletePicked() {
  const list = picked();
  const starred = list.filter((j) => j.starred).length;
  const shots = list.filter((j) => j.project).length;
  confirmDialog(t("删除选中的 {n} 个作品？", { n: list.length }), [
    { text: t("作品文件会一起删掉，无法恢复。") },
    starred > 0 && { text: t("其中 {starred} 个已收藏。", { starred }), cls: "warn" },
    shots > 0 && { text: t("其中 {shots} 个是导演台的镜头，删除后对应的镜头会没有画面。", { shots }), cls: "warn" },
  ], [{ label: t("删除 {n} 个", { n: list.length }), cls: "danger", run: async () => {
    const r = await api<{ deleted: string[]; skipped: string[] }>("api/jobs/delete", { body: { ids: list.map((j) => j.id) } });
    sel.none();
    toast(t("已删除 {n} 个", { n: r.deleted.length }) + (r.skipped.length ? t("；{n} 个正在排队或渲染，没有删", { n: r.skipped.length }) : ""));
    jobs.refresh();
  } }]);
}
jobs.refresh();
</script>

<template>
  <div class="page library-page">
    <div class="page-head">
      <h1>{{ t("作品") }}</h1>
      <span class="hint">{{ t("{n} 个", { n: shown.length }) }}</span>
      <Seg v-model="filter" :options="FILTERS" :label="t('筛选')" />
    </div>
    <div :class="['grid', { selecting: sel.size.value > 0 }]">
      <p v-if="!shown.length" class="empty-note" style="grid-column: 1/-1">
        {{ filter === "all" ? t("还没有作品。去「创作」生成第一个吧。") : t("这个分类里还没有内容。") }}</p>
      <div v-for="j in shown" :key="j.id" :class="['cell', { picked: sel.has(j.id) }]" tabindex="0" role="button" :data-id="j.id"
        @click="(e: MouseEvent) => (isActive(j) ? open(j) : sel.click(e, j.id, () => open(j)))"
        @keydown.self.enter.space.prevent="open(j)">
        <div :class="['frame', { empty: j.status !== 'done' }]">
          <JobMedia v-if="j.status === 'done'" :job="j" cover />
          <div v-else class="pending">{{ STATUS_TEXT[j.status] }}</div>
          <span class="badge"><b v-if="j.starred" class="fav"><Glyph name="starred" /></b>{{ RECIPE_NAME[j.recipe] || j.recipe }}</span>
          <span v-if="j.kind !== 'image' && j.duration" class="badge tc dur">{{ timecode(j.duration) }}</span>
          <template v-if="!isActive(j)">
            <PickBox :on="sel.has(j.id)" :label="j.title || j.id" @toggle="(r) => sel.toggle(j.id, r)" />
            <RemoveButton :label="j.title || t('这个作品')" @remove="removeOne(j)" />
          </template>
        </div>
        <div class="cap"><span class="t">{{ j.title || j.id }}</span>
          <span class="m"><span>{{ ago(j.created) }}</span><span v-if="j.width">{{ j.width }}×{{ j.height }}</span></span></div>
      </div>
    </div>
    <SelectBar :sel="sel" :shown="shown.length">
      <button class="btn" type="button" :disabled="!sel.size.value" @click="downloadPicked">{{ t("下载") }}</button>
      <button class="btn danger" type="button" :disabled="!sel.size.value" @click="deletePicked">{{ t("删除") }}</button>
    </SelectBar>
  </div>
</template>
