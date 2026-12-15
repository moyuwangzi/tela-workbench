<script setup lang="ts">
// 批量二采 / 放大: the ticked shots' chosen takes, queued one after another.
import { computed } from "vue";
import { useStudio } from "../../composables/studio";
import { api, errText } from "../../lib/api";
import { openDialog } from "../../lib/dialogs";
import { t, tr } from "../../lib/i18n";
import { toast } from "../../lib/toast";
import BatchFinish from "./BatchFinish.vue";
import SkippedList from "./SkippedList.vue";

const s = useStudio();
const { doc, picked } = s;
const ready = computed(() => [...picked].filter((id) => { const x = doc.shots[s.shotIndex(id)]; return x && s.currentTake(x); }));
const all = () => doc.shots.forEach((x) => picked.add(x.id));

async function finish(op: "refine" | "upscale" | "both") {
  const ids = doc.shots.filter((x) => picked.has(x.id) && s.currentTake(x)).map((x) => x.id);
  if (!ids.length) { toast(t("选中的镜头都还没有成片"), true); return; }
  const opts = await openDialog<{ strength: string; model: string | null; scale: number }>(BatchFinish, { op, n: ids.length });
  if (!opts) return;
  await s.flush();
  try {
    const res = await api<{ jobs: { shot: string; job: { id: string } }[]; skipped: { reason: string }[] }>(`api/projects/${s.pid}/finish`,
      { body: { shots: ids, op, ...opts } });
    // the new take becomes the chosen one as soon as it is done (until then the old one stays in use)
    for (const { shot, job } of res.jobs) { const x = doc.shots[s.shotIndex(shot)]; if (x) x.chosen = job.id; }
    picked.clear();
    toast(t("已排进队列：{n} 个镜头，一个接一个处理", { n: res.jobs.length }) + (res.skipped.length ? t("；跳过 {n} 个", { n: res.skipped.length }) : ""));
    if (res.skipped.length) openDialog(SkippedList, { reasons: res.skipped.map((x) => String(tr(x.reason))) });
    s.refresh();
  } catch (e) { toast(errText(e), true); }
}
</script>

<template>
  <div v-if="!picked.size" class="batch">
    <button v-if="doc.shots.length > 1" class="btn small ghost" type="button" @click="all">{{ t("全选镜头，批量提升画质") }}</button>
  </div>
  <div v-else class="batch on">
    <button class="btn small ghost" type="button" @click="all">{{ t("全选") }}</button>
    <button class="btn small ghost" type="button" @click="picked.clear()">{{ t("全不选") }}</button>
    <span class="sel-count">{{ t("已选 {n} 个镜头", { n: picked.size }) + (ready.length < picked.size ? t("（{v} 个还没有成片，会跳过）", { v: picked.size - ready.length }) : "") }}</span>
    <span class="spacer"></span>
    <button class="btn small go" type="button" :disabled="!ready.length" @click="finish('refine')">{{ t("二采") }}</button>
    <button class="btn small" type="button" :disabled="!ready.length" @click="finish('upscale')">{{ t("放大") }}</button>
    <button class="btn small" type="button" :disabled="!ready.length" @click="finish('both')">{{ t("二采 + 放大") }}</button>
  </div>
</template>
