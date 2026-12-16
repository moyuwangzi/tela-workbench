<script setup lang="ts">
// 体检: what this machine still needs (GPU, tela, ffmpeg, models, engine slots, the prompt AI, guides, disk,
// memory), each with its fix: a button the server runs (download ffmpeg / guides / a starter set of models,
// fill the engine slots), a command to copy, a link or a page. Opened by itself the first time something fails.
import { computed, onBeforeUnmount, ref } from "vue";
import BusyButton from "../components/BusyButton.vue";
import Glyph from "../components/Glyph.vue";
import { api, download, errText } from "../lib/api";
import { t, tr } from "../lib/i18n";
import { toast } from "../lib/toast";
import { checkupSeen } from "../lib/checkup";

interface Fix { kind: "action" | "command" | "link" | "page"; label: string; action?: string; command?: string; url?: string }
interface Check { id: string; title: string; status: "ok" | "warn" | "fail"; detail: string; lines?: string[]; fixes?: Fix[] }
interface FileState { repo: string; path: string; size: number; url: string; found: string }
interface Group { id: string; name: string; required: boolean; note?: string; files: FileState[]; complete: boolean; missing_bytes: number }
interface Job { id: string; status: string; done: number; total: number; error: string }
interface Report { checks: Check[]; groups: Group[]; counts: Record<string, number>; models_dir: string; models_free: number; jobs: Job[] }
interface Download { id: string; url: string; name?: string; folder?: string; status: string; bytes: number; total?: number; rate?: number; error?: string }

const rep = ref<Report | null>(null);
const downloads = ref<Download[]>([]);
const loadError = ref("");
let timer: ReturnType<typeof setTimeout> | undefined;
let gone = false;
onBeforeUnmount(() => { gone = true; clearTimeout(timer); });

async function load(fresh = false) {
  clearTimeout(timer);
  try {
    const [r, d] = await Promise.all([api<Report>(`api/checkup${fresh ? "?fresh=1" : ""}`), api<{ items: Download[] }>("api/downloads")]);
    const wasRunning = rep.value?.jobs.some((j) => j.status === "running") || downloads.value.some((x) => x.status === "running");
    rep.value = r;
    downloads.value = d.items;
    loadError.value = "";
    checkupSeen(r);
    const running = r.jobs.some((j) => j.status === "running") || d.items.some((x) => x.status === "running");
    if (wasRunning && !running && !fresh) return load(true); // something just finished: look again for real
    if (!gone && running) timer = setTimeout(() => load(), 2000);
  } catch (e) {
    loadError.value = errText(e);
  }
}
load();

const summary = computed(() => {
  const c = rep.value?.counts || {};
  if (!rep.value) return "";
  if (!c.fail && !c.warn) return t("一切就绪，可以开始创作了。");
  return t("{ok} 项正常，{warn} 项提醒，{fail} 项要处理", { ok: c.ok || 0, warn: c.warn || 0, fail: c.fail || 0 });
});

const gb = (n: number) => (n >= 1e10 ? `${(n / 1e9).toFixed(0)} GB` : n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${(n / 1e6).toFixed(0)} MB`);
const job = (id?: string) => rep.value?.jobs.find((j) => j.id === id);
function jobText(j: Job): string {
  if (j.status === "running") return j.total ? t("下载中 {v} / {v2}", { v: gb(j.done), v2: gb(j.total) }) : t("下载中 {v}", { v: gb(j.done) });
  if (j.status === "failed") return t("没有成功：{v}", { v: String(tr(j.error)) });
  return t("完成");
}

async function runFix(f: Fix) {
  const res = await api<any>("api/checkup/fix", { body: { action: f.action } });
  if (f.action === "engine") {
    toast(res.changed?.length ? t("已经填好：{v}", { v: res.changed.join("、") }) : t("没有可以自动填的栏位"));
    await load(true);
  } else {
    await load();
  }
}
async function copy(text: string) {
  try { await navigator.clipboard.writeText(text); toast(t("已复制")); }
  catch { toast(t("复制不了：请手动选中复制"), true); }
}

// the downloads of one starter set, matched by link
const groupDownloads = (g: Group) => downloads.value.filter((d) => g.files.some((f) => f.url === d.url));
function dlText(x: Download): string {
  if (x.status === "running") {
    return (x.total ? t("{v} / {v2}", { v: gb(x.bytes), v2: gb(x.total) }) : gb(x.bytes)) + (x.rate ? ` · ${gb(x.rate)}/s` : "");
  }
  return ({ done: t("下载完成"), failed: String(tr(x.error)), cancelled: t("已取消") } as Record<string, string>)[x.status] || x.status;
}
async function downloadGroup(g: Group) {
  const res = await api<{ started: unknown[]; problems: string[] }>("api/checkup/fix", { body: { action: "models", group: g.id } });
  for (const p of res.problems || []) toast(String(tr(p)), true);
  await load();
}
function diagnostics() { download("api/checkup/diagnostics"); }

const ICON: Record<string, string> = {
  ok: '<path d="M5 12.5 10 17 19 7.5"/>',
  warn: '<path d="M12 7v6.5M12 17v.01"/>',
  fail: '<path d="M7 7l10 10M17 7 7 17"/>',
};
</script>

<template>
  <div class="page checkup">
    <div class="page-head">
      <a class="btn ghost small back-btn" href="#/settings" :title="t('回到设置')"><Glyph name="back" />{{ t("返回") }}</a>
      <h1>{{ t("体检") }}</h1>
      <div class="checkup-actions">
        <BusyButton class="btn small" :busy-label="t('检查中…')" :run="() => load(true)">{{ t("重新检查") }}</BusyButton>
        <button class="btn small ghost" type="button" @click="diagnostics">{{ t("下载诊断包") }}</button>
      </div>
    </div>
    <p class="hint checkup-intro">{{ t("看看这台电脑还缺什么，缺的大多能在这里一键补上。诊断包里是版本、设置、最近任务的报错和日志，不含密钥和提示词，遇到问题可以发给别人帮忙看。") }}</p>
    <p v-if="loadError" class="error">{{ loadError }}</p>
    <p v-else-if="!rep" class="hint"><i class="spin"></i>{{ t("检查中…") }}</p>
    <template v-else>
      <p :class="['checkup-summary', rep.counts.fail ? 'fail' : rep.counts.warn ? 'warn' : 'ok']">
        {{ summary }} <a v-if="!rep.counts.fail" href="#/create">{{ t("去创作") }}</a>
      </p>
      <section v-for="c in rep.checks" :key="c.id" :class="['panel', 'checkup-item', c.status]">
        <div class="check-head">
          <svg class="check-icon" viewBox="0 0 24 24" aria-hidden="true" v-html="ICON[c.status]"></svg>
          <h2>{{ tr(c.title) }}</h2>
          <span class="check-state">{{ { ok: t("正常"), warn: t("提醒"), fail: t("要处理") }[c.status] }}</span>
        </div>
        <p class="check-detail">{{ tr(c.detail) }}</p>
        <p v-for="(l, i) in c.lines" :key="i" class="hint check-line">{{ tr(l) }}</p>
        <div v-if="c.fixes?.length" class="check-fixes">
          <template v-for="(f, i) in c.fixes" :key="i">
            <div v-if="f.kind === 'action'" class="check-fix">
              <BusyButton class="btn go small" :busy-label="t('处理中…')" :disabled="job(f.action)?.status === 'running'" :run="() => runFix(f)">{{ tr(f.label) }}</BusyButton>
              <span v-if="job(f.action)" :class="['hint', { error: job(f.action)!.status === 'failed' }]">{{ jobText(job(f.action)!) }}</span>
            </div>
            <div v-else-if="f.kind === 'command'" class="check-fix command">
              <span class="hint">{{ tr(f.label) }}</span>
              <div class="command-row"><code>{{ f.command }}</code><button class="btn small" type="button" @click="copy(f.command!)">{{ t("复制") }}</button></div>
            </div>
            <a v-else-if="f.kind === 'link'" class="btn small ghost" :href="f.url" target="_blank" rel="noopener">{{ tr(f.label) }} ↗</a>
            <a v-else class="btn small ghost" :href="`#${f.url}`">{{ tr(f.label) }}</a>
          </template>
        </div>
        <div v-if="c.id === 'models'" class="dl-groups">
          <p class="hint" style="margin: 0">{{ t("模型目录 {dir}，还剩 {free}。可以只下一部分，缺什么就少什么功能；下载的进度在「设置 › 下载模型」里也能看到。", { dir: rep.models_dir, free: gb(rep.models_free) }) }}</p>
          <div v-for="g in rep.groups" :key="g.id" :class="['dl-group', { complete: g.complete }]">
            <div class="dl-group-head">
              <strong>{{ tr(g.name) }}</strong>
              <span v-if="g.complete" class="dl-group-ok">{{ t("已经有了") }}</span>
              <BusyButton v-else class="btn small" :busy-label="t('开始下载…')" :run="() => downloadGroup(g)">{{ t("下载（{v}）", { v: gb(g.missing_bytes) }) }}</BusyButton>
            </div>
            <p v-if="g.note" class="hint dl-group-note">{{ tr(g.note) }}<a v-if="g.id === 'ideogram'" href="https://huggingface.co/ideogram-ai/Ideogram-4.6-dev-Comfy" target="_blank" rel="noopener">{{ t("打开模型页") }} ↗</a></p>
            <ul class="dl-group-files">
              <li v-for="f in g.files" :key="f.path" :class="{ found: f.found }">
                <span>{{ f.found ? `✓ ${f.found}` : f.path }}</span><span class="hint">{{ f.found ? "" : gb(f.size) }}</span>
              </li>
            </ul>
            <div v-for="x in groupDownloads(g)" :key="x.id" :class="['dl-row', x.status]">
              <div class="dl-name">{{ x.folder ? `${x.folder}/${x.name || "…"}` : x.name || x.url }}</div>
              <div v-if="x.status === 'running'" class="dl-bar"><i :style="{ width: `${x.total ? Math.min(100, (x.bytes / x.total) * 100) : 0}%` }"></i></div>
              <div :class="['dl-state', { error: x.status === 'failed' }]">{{ dlText(x) }}</div>
            </div>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
