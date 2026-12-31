<script setup lang="ts">
// 关于和更新: this version, the latest release, its notes; install it in place and restart; the daily check.
import { ask } from "../../dialogs/confirm";
import { computed, onBeforeUnmount, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import RepoLink from "../RepoLink.vue";
import { api } from "../../lib/api";
import { ago, bytes } from "../../lib/format";
import { t, tr } from "../../lib/i18n";
import { REPO, TELA_REPO } from "../../lib/repos";
import { toast } from "../../lib/toast";
import { loadUpdate, updateInfo, type UpdateInfo } from "../../lib/update";

const u = updateInfo;
const phase = ref<"" | "restarting" | "timeout">("");
let timer: ReturnType<typeof setTimeout> | undefined;
let gone = false;
let startedFrom = ""; // the version running when the install was started here
onBeforeUnmount(() => { gone = true; clearTimeout(timer); });

if (!u.value) loadUpdate().catch(() => {});

async function check() {
  const r = await loadUpdate(true);
  if (r.error) toast(String(tr(r.error)), true);
  else if (!r.release) toast(t("还没有发布版本"));
  else if (!r.newer) toast(t("已经是最新版本"));
}

async function setAuto(e: Event) {
  updateInfo.value = await api<UpdateInfo>("api/update", { body: { action: "auto", on: (e.target as HTMLInputElement).checked } });
}

// after the install: the page goes away while it restarts; wait for it to come back with the new version
async function waitRestart(tag: string) {
  phase.value = "restarting";
  const t0 = Date.now();
  for (;;) {
    if (gone) return;
    await new Promise((r) => { timer = setTimeout(r, 1500); });
    try {
      const st = await api<{ version: string }>("api/status");
      if (st.version === tag) { location.reload(); return; }
    } catch { /* restarting */ }
    if (Date.now() - t0 > 120000) { phase.value = "timeout"; return; }
  }
}

async function poll() {
  clearTimeout(timer);
  if (gone) return;
  const tag = u.value?.release?.tag || "";
  let r: UpdateInfo;
  try { r = await loadUpdate(); }
  catch { waitRestart(tag); return; } // the restart can stop the page before it reports the install done
  if (startedFrom && r.current !== startedFrom) { location.reload(); return; } // already back, as the new version
  if (r.job?.status === "running") { timer = setTimeout(poll, 1000); return; }
  if (r.job?.status === "failed") { toast(String(tr(r.job.error)), true); return; }
  if (r.restarting) waitRestart(r.installed || tag);
}

async function install() {
  const rel = u.value?.release;
  if (!rel || !(await ask(t("更新到 {v}？下载后会替换程序文件，然后自动重启工作台（大约半分钟）。作品和设置都不受影响，旧版本会保留，可以退回。", { v: rel.tag }), t("更新"), "go"))) return;
  startedFrom = u.value!.current;
  updateInfo.value = await api<UpdateInfo>("api/update", { body: { action: "install" } });
  poll();
}
if (u.value?.job?.status === "running") poll();

async function copyCmd(cmd: string) {
  try { await navigator.clipboard.writeText(cmd); toast(t("已复制")); }
  catch { toast(t("复制不了：请手动选中复制"), true); }
}

const date = (s: string) => (s ? new Date(s).toLocaleDateString() : "");
const jobText = computed(() => {
  const j = u.value?.job;
  if (!j || j.status !== "running") return "";
  return j.total ? t("下载中 {v} / {v2}", { v: bytes(j.done), v2: bytes(j.total) }) : t("下载中 {v}", { v: bytes(j.done) });
});
</script>

<template>
  <section class="panel update-panel">
    <h2>{{ t("关于和更新") }}</h2>
    <p v-if="!u" class="hint"><i class="spin"></i>{{ t("读取中…") }}</p>
    <template v-else>
      <div class="versions">
        <RepoLink :name="t('tela UI')" :href="REPO" /><b>{{ u.current }}</b>
        <p class="update-line"><span v-if="u.release && !u.newer && !u.source_build" class="update-ok">{{ t("已经是最新版本") }}</span>
          <span v-if="u.checked" class="hint">{{ t("上次检查：{v}", { v: ago(u.checked) }) }}</span></p>
        <RepoLink :name="t('tela 引擎')" :href="TELA_REPO" /><b>{{ u.tela?.current || t("没读到版本") }}</b>
        <p class="update-line"><span v-if="u.tela?.latest && !u.tela.newer && u.tela.current" class="update-ok">{{ t("已经是最新版本") }}</span>
          <template v-if="u.tela?.newer"><b class="tela-new">{{ t("新版本 {v}", { v: u.tela.latest }) }}</b>
            <a class="hint" :href="u.tela.url" target="_blank" rel="noopener">{{ t("发布页") }} ↗</a></template></p>
      </div>
      <p v-if="u.error" class="error" style="margin: 0">{{ tr(u.error) }}</p>
      <p v-else-if="u.checked && !u.release" class="hint" style="margin: 0">{{ t("还没有发布版本") }}</p>

      <div v-if="u.release && u.newer" class="update-new">
        <p class="update-line"><b>{{ t("新版本 {v}", { v: u.release.tag }) }}</b>
          <span class="hint">{{ date(u.release.published) }}</span>
          <a class="hint" :href="u.release.url" target="_blank" rel="noopener">{{ t("发布页") }} ↗</a></p>
        <pre v-if="u.release.notes" class="update-notes">{{ u.release.notes }}</pre>
        <p v-if="phase === 'restarting'" class="hint"><i class="spin"></i>{{ t("已安装 {v}，正在重启工作台…页面会自动刷新", { v: u.installed }) }}</p>
        <p v-else-if="phase === 'timeout'" class="error">{{ t("重启花的时间比平常长：稍后手动刷新页面；还打不开就运行 workbench start，或看 var/update.log") }}</p>
        <p v-else-if="u.installed && !u.restarting" class="hint">{{ t("已安装 {v}：重新打开工作台后生效（workbench restart）", { v: u.installed }) }}</p>
        <p v-else-if="u.problem" class="hint">{{ tr(u.problem) }}</p>
        <div v-else class="update-actions">
          <button class="btn go" type="button" :disabled="u.job?.status === 'running'" @click="install">{{ u.job?.status === "running" ? jobText || t("准备中…") : t("更新到 {v}", { v: u.release.tag }) }}</button>
        </div>
      </div>
      <p v-else-if="u.source_build" class="hint" style="margin: 0">{{ t("这是从源码构建的版本：用 git pull 和 make build 更新") }}</p>

      <div v-if="u.tela?.newer && u.tela.command" class="tela-line">
        <p class="hint" style="margin: 0">{{ t("更新 tela 引擎：等任务做完、在「渲染引擎」里停止引擎，再在终端里运行这条命令；装好后点「检查更新」，下一个任务就用新版本：") }}</p>
        <div class="cmd-row"><code class="cmd">{{ u.tela.command }}</code><button class="btn small ghost" type="button" @click="copyCmd(u.tela.command)">{{ t("复制") }}</button></div>
      </div>

      <div class="update-actions">
        <BusyButton class="btn small" :busy-label="t('检查中…')" :run="check">{{ t("检查更新") }}</BusyButton>
        <label v-if="u.auto_allowed" class="switch"><input type="checkbox" role="switch" :checked="u.auto" @change="setAuto" /><span class="switch-track" aria-hidden="true"></span><span>{{ t("每天自动检查一次") }}</span></label>
      </div>
      <p class="hint" style="margin: 0">{{ t("检查更新会访问 GitHub（只发送工作台的版本号）。") }}{{ t("命令行：") }}<code>workbench update</code>{{ t("；退回上一个版本：") }}<code>workbench update --rollback</code></p>
    </template>
  </section>
</template>
