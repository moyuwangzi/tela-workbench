<script setup lang="ts">
// 作品文件夹: where finished works are kept. Changing it moves every work there (or links them), then the
// workbench restarts to use the new folder; the page reloads by itself.
import { computed, defineAsyncComponent, onBeforeUnmount, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import { api, errText } from "../../lib/api";
import { bytes } from "../../lib/format";
import { t } from "../../lib/i18n";
import { openDialog } from "../../lib/dialogs";

const FolderPicker = defineAsyncComponent(() => import("../../dialogs/FolderPicker.vue"));

interface Task { phase: string; mode: string; to: string; error: string; left: number; files: number; bytes: number; files_done: number; bytes_done: number }
interface View { path: string; default: string; custom: boolean; free: number; task: Task | null }
interface Plan { from: string; to: string; files: number; bytes: number; free: number }

const v = ref<View | null>(null);
const path = ref("");
const error = ref("");
const plan = ref<Plan | null>(null);
let timer = 0;

async function load() {
  try {
    v.value = await api<View>("api/settings/outputs");
    error.value = "";
    if (v.value.task && ["moving", "restarting"].includes(v.value.task.phase)) poll();
  } catch (err) { error.value = errText(err); }
}
load();
onBeforeUnmount(() => clearTimeout(timer));

// checks the folder and shows the two ways to get there
async function check(to: string) {
  plan.value = await api<Plan>("api/settings/outputs/plan", { body: { path: to } });
}
async function browse() {
  const start = path.value.trim() || v.value?.path || "";
  const p = await openDialog<string>(FolderPicker, { title: t("选择新的作品文件夹"), start, plain: true, check });
  if (p) path.value = p;
}

async function start(mode: "move" | "link") {
  v.value = await api<View>("api/settings/outputs", { body: { path: plan.value!.to, mode } });
  plan.value = null;
  path.value = "";
  poll();
}

// while it moves: progress; while it restarts: wait for the new page, then reload
function poll() {
  clearTimeout(timer);
  timer = window.setTimeout(async () => {
    const was = v.value?.task;
    try {
      const now = await api<View>("api/settings/outputs");
      if (was?.phase === "restarting" && !now.task) { location.reload(); return; } // back, with the new folder
      v.value = now;
    } catch { /* restarting */ }
    if (v.value?.task && ["moving", "restarting"].includes(v.value.task.phase)) poll();
  }, 700);
}

const task = computed(() => v.value?.task || null);
const busy = computed(() => !!task.value && ["moving", "restarting", "restart_needed"].includes(task.value.phase));
const pct = computed(() => {
  const k = task.value;
  if (!k) return 0;
  // by size when copying; by files when they only change folder (a rename moves a big file at once)
  const bySize = k.bytes ? k.bytes_done / k.bytes : 1;
  const byFiles = k.files ? k.files_done / k.files : 1;
  return Math.min(100, Math.round(Math.max(bySize, byFiles) * 100));
});
const short = computed(() => plan.value && plan.value.free >= 0 && plan.value.free < plan.value.bytes);
</script>

<template>
  <section class="panel outputs-dir">
    <h2>{{ t("作品文件夹") }}</h2>
    <p v-if="error" class="error" style="margin: 0">{{ error }}</p>
    <p v-else-if="!v" class="hint"><i class="spin"></i>{{ t("读取中…") }}</p>
    <template v-else>
      <div class="dir-line"><span class="label">{{ t("现在的位置") }}</span><code>{{ v.path }}</code>
        <span class="hint">{{ v.custom ? t("在这里选的") : t("默认") }}<template v-if="v.free >= 0"> · {{ t("剩余 {s}", { s: bytes(v.free) }) }}</template></span></div>

      <template v-if="task && task.phase === 'moving'">
        <p class="hint" style="margin: 0"><i class="spin"></i>{{ task.mode === "link" ? t("正在建软链接…") : t("正在迁移作品…") }}
          {{ pct }}% · {{ t("{a} / {b} 个文件", { a: task.files_done, b: task.files }) }} · {{ bytes(task.bytes_done) }} / {{ bytes(task.bytes) }}</p>
        <div class="bar"><i :style="{ width: pct + '%' }"></i></div>
        <p class="hint" style="margin: 0">{{ t("迁移时先别生成、删除或上传；完成后工作台会自动重启，页面自己刷新。") }}</p>
      </template>
      <p v-else-if="task && task.phase === 'restarting'" class="hint" style="margin: 0"><i class="spin"></i>{{ t("作品已经在 {p}，正在重启工作台…页面会自动刷新", { p: task.to }) }}</p>
      <p v-else-if="task && task.phase === 'restart_needed'" class="error" style="margin: 0">{{ t("作品已经在 {p}。这个工作台是手动运行的，请重启它（workbench restart）再刷新页面；重启前先别生成或删除作品。", { p: task.to }) }}</p>
      <p v-else-if="task && task.phase === 'failed'" class="error" style="margin: 0">{{ t("没有迁移：{e}。作品都还在原来的文件夹，什么也没变。", { e: task.error }) }}</p>

      <template v-if="!busy">
        <form class="dir-form" @submit.prevent>
          <input v-model="path" type="text" spellcheck="false" :placeholder="t('新的作品文件夹，比如 /data/works 或 D:\\TelaWorks')" @input="plan = null" />
          <button class="btn" type="button" @click="browse">{{ t("浏览…") }}</button>
          <BusyButton class="btn" :disabled="!path.trim()" :busy-label="t('检查中…')" :run="() => check(path.trim())">{{ t("换到这里") }}</BusyButton>
          <BusyButton v-if="v.custom" class="btn ghost" :busy-label="t('检查中…')" :run="() => check('')">{{ t("换回默认位置") }}</BusyButton>
        </form>
        <p v-if="!plan" class="hint" style="margin: 0">{{ t("生成的图片和视频都存在这里。换位置时会问你：把作品全部搬过去，还是用软链接。上传的素材和数据库不受影响。") }}</p>
      </template>

      <div v-if="plan && !busy" class="choice">
        <p style="margin: 0">{{ t("换到 ") }}<code>{{ plan.to }}</code>{{ t("：现在有 {n} 个文件，共 {s}。", { n: plan.files, s: bytes(plan.bytes) }) }}
          <template v-if="plan.free >= 0">{{ t("新位置剩余 {s}。", { s: bytes(plan.free) }) }}</template></p>
        <div class="ways">
          <div class="way">
            <b>{{ t("全部移动（推荐）") }}</b>
            <p class="hint">{{ t("作品文件真的搬到新文件夹，旧文件夹会清空，之后可以删掉。同一块硬盘上一下就好；换到另一块硬盘要复制，作品多时得等一会儿，新位置也要放得下。") }}</p>
            <p class="hint">{{ t("适合：换到更大的硬盘、整理文件，以后只认新位置。") }}</p>
            <p v-if="short" class="error" style="margin: 0">{{ t("如果新位置在另一块硬盘上，空间不够放下全部作品。") }}</p>
            <BusyButton class="btn go" :busy-label="t('开始…')" :run="() => start('move')">{{ t("全部移动") }}</BusyButton>
          </div>
          <div class="way">
            <b>{{ t("软链接") }}</b>
            <p class="hint">{{ t("旧作品留在原地不动，新文件夹里只放指向它们的「快捷方式」，几秒完成，也不占新位置的空间；以后新生成的作品才存进新文件夹。旧文件夹不能删、不能改名，那块硬盘也要一直接着，否则旧作品就打不开了。") }}</p>
            <p class="hint">{{ t("适合：作品太多一时不想搬，或者只是想让新作品存到别处。Windows 要先在系统设置里打开「开发者模式」。") }}</p>
            <BusyButton class="btn" :busy-label="t('开始…')" :run="() => start('link')">{{ t("用软链接") }}</BusyButton>
          </div>
        </div>
        <p class="hint" style="margin: 0">{{ t("两种都要先等正在渲染和排队的任务结束；完成后工作台自动重启。中途出错会全部撤回，作品还在原来的地方。") }}</p>
        <button class="btn ghost small" type="button" @click="plan = null">{{ t("取消") }}</button>
      </div>
    </template>
  </section>
</template>

<style scoped>
.outputs-dir { display: flex; flex-direction: column; gap: 10px; }
.dir-line { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px 10px; }
.dir-line .label { min-width: 7em; }
.dir-line code, .choice code { overflow-wrap: anywhere; }
.dir-form { display: flex; flex-wrap: wrap; gap: 8px; }
.dir-form input { flex: 1 1 320px; min-width: 0; }
.choice { display: flex; flex-direction: column; gap: 10px; align-items: flex-start; border: 1px solid var(--rule-soft);
  border-radius: var(--radius-m); padding: 12px; background: var(--well); }
.ways { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 10px; width: 100%; }
.way { display: flex; flex-direction: column; gap: 6px; align-items: flex-start; border: 1px solid var(--rule-soft);
  border-radius: var(--radius-m); padding: 10px 12px; }
.way p { margin: 0; }
.bar { height: 6px; border-radius: 3px; background: var(--well); overflow: hidden; }
.bar i { display: block; height: 100%; background: var(--ok); transition: width 0.3s; }
</style>
