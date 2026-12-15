<script setup lang="ts">
// 导演: the films. 新建, 导入 (a zip made by 导出 here or elsewhere), 导出, 删除.
import { ref } from "vue";
import BusyButton from "../components/BusyButton.vue";
import { confirmDialog } from "../dialogs/confirm";
import { api, errText, upload } from "../lib/api";
import { ago, timecode } from "../lib/format";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { Job, ProjectSummary } from "../lib/types";
import { router } from "../router";
import { useJobs } from "../stores/jobs";

const jobs = useJobs();
const list = ref<ProjectSummary[]>(await api<ProjectSummary[]>("api/projects"));
const fileIn = ref<HTMLInputElement>();
const open = (id: string) => router.push(`/director/${id}`);

async function create() {
  const d = await api<{ id: string }>("api/projects", { body: { title: t("未命名短片") } });
  open(d.id);
}
// 导入短片: a zip made by 导出 here or on another machine becomes a new film
const importing = ref<string | null>(null);
async function importFilm() {
  const f = fileIn.value!.files?.[0];
  fileIn.value!.value = "";
  if (!f) return;
  importing.value = t("上传中…");
  try {
    const p = await upload<{ id: string; title: string }>(f, (x) => {
      importing.value = x < 1 ? t("上传中 {v}%", { v: Math.round(x * 100) }) : t("导入中…");
    }, "api/projects/import");
    toast(t("已导入「{title}」", { title: p.title }));
    open(p.id);
  } catch (e) { toast(errText(e), true); }
  finally { importing.value = null; }
}

// 删除短片: the film goes; its takes stay in 作品 unless ticked; never while any of its jobs is queued or rendering
async function deleteFilm(p: ProjectSummary) {
  let takes: Job[];
  try { takes = await api<Job[]>(`api/jobs?project=${p.id}&limit=100000`); } catch (e) { toast(errText(e), true); return; }
  const active = takes.filter((j) => j.status === "queued" || j.status === "running");
  if (active.length) {
    toast(t("「{title}」还有 {n} 个任务在排队或渲染，等它们完成或取消后再删除", { title: p.title, n: active.length }), true);
    return;
  }
  const withTakes = ref(false);
  const ok = await confirmDialog(t("删除短片「{title}」？", { title: p.title }), [
    { text: t("故事、分镜和本片的卡片会删除，不能恢复。演员、场景、道具在资料库里，不受影响。") },
    takes.length > 0 && { text: t("同时删除它的 {n} 条候选和成片（文件一起删掉）", { n: takes.length }), check: withTakes },
    takes.length > 0 && { text: t("不勾的话，候选和成片留在「作品」页里。"), cls: "hint" },
  ], [{ label: t("删除"), cls: "go", run: async () => {
    if (withTakes.value) for (const j of takes) await api(`api/jobs/${j.id}`, { method: "DELETE" });
    await api(`api/projects/${p.id}`, { method: "DELETE" });
  } }], "520px");
  if (!ok) return;
  list.value = list.value.filter((x) => x.id !== p.id);
  toast(t("已删除「{title}」", { title: p.title }));
  jobs.refresh();
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>{{ t("导演") }}</h1>
      <button class="btn" :disabled="!!importing" :title="t('导入别人分享或从别的电脑导出的短片（.zip）')" @click="fileIn!.click()">
        <template v-if="importing"><i class="spin"></i>{{ importing }}</template><template v-else>{{ t("导入短片") }}</template></button>
      <BusyButton class="btn go" :busy-label="t('创建中…')" :run="create">{{ t("新建短片") }}</BusyButton>
      <input ref="fileIn" type="file" hidden accept=".zip,application/zip" @change="importFilm" />
    </div>
    <p class="hint" style="margin: 0; max-width: 70ch">{{ t("把角色、场景、声音做成卡片，把故事拆成一个个镜头。每个镜头单独渲染、可以多抽几条挑最好的，最后一键合成成片。") }}</p>
    <div class="projects">
      <p v-if="!list.length" class="empty-note" style="grid-column: 1/-1">{{ t("还没有短片。点「新建短片」开始，或者「导入短片」。") }}</p>
      <div v-for="p in list" :key="p.id" class="project">
        <button class="project-open" type="button" @click="open(p.id)">
          <div :class="['frame', { empty: !p.cover }]"><img v-if="p.cover" :src="p.cover" alt="" /></div>
          <div class="cap"><b>{{ p.title }}</b><span class="tc">{{ timecode(p.seconds) }}</span></div>
        </button>
        <div class="project-foot">
          <span class="hint">{{ t("{shots} 个镜头 · {v}", { shots: p.shots, v: ago(p.updated) }) }}</span>
          <!-- 导出: one zip with the film, its actors / scenes / props and every file and take it needs -->
          <a class="btn small ghost" :href="`api/projects/${p.id}/export`" download=""
            :title="t('导出成一个 zip：短片、用到的演员 / 场景 / 道具、所有素材和候选，换电脑或分享给别人')"
            @click="toast(t('开始下载，视频多的话会比较大'))">{{ t("导出") }}</a>
          <button class="btn small ghost danger" type="button" :title="t('删除这个短片')" @click="deleteFilm(p)">{{ t("删除") }}</button>
        </div>
      </div>
    </div>
  </div>
</template>
