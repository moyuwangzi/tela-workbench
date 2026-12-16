<script setup lang="ts">
// 模型文件夹: the main folder (downloads go there, TELA_MODELS) and a ComfyUI models folder read too, as tela
// itself reads it. Choosing it here only changes where models are looked for: nothing is moved or linked.
import { defineAsyncComponent, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import { api, errText } from "../../lib/api";
import { t } from "../../lib/i18n";
import { openDialog } from "../../lib/dialogs";
import { toast } from "../../lib/toast";

const FolderPicker = defineAsyncComponent(() => import("../../dialogs/FolderPicker.vue"));

interface Folder { path: string; exists: boolean; checkpoints: number; loras: number }
interface Dirs { main: Folder; comfy: Folder | null; source: string; setting: string; env: string; discovered: string; engine_running: boolean }

const d = ref<Dirs | null>(null);
const path = ref("");
const error = ref("");
const saved = ref(false);

async function load() {
  try { d.value = await api<Dirs>("api/settings/models"); error.value = ""; }
  catch (err) { error.value = errText(err); }
}
load();

async function save(comfy: string) {
  d.value = await api<Dirs>("api/settings/models", { body: { comfy } });
  saved.value = true;
  path.value = "";
  window.dispatchEvent(new Event("models-changed")); // the engine menus list the folder's models
  toast(comfy === "off" ? t("不再读取 ComfyUI 的模型") : d.value.comfy
    ? t("找到 {n} 个基模、{m} 个 LoRA", { n: d.value.comfy.checkpoints, m: d.value.comfy.loras }) : t("已保存"));
}

// 浏览…: pick the folder in a list instead of typing its path; it is used straight away (a folder that
// is not a ComfyUI models folder keeps the dialog open with the reason)
async function browse() {
  const start = path.value.trim() || d.value?.comfy?.path || d.value?.setting || d.value?.discovered || "";
  await openDialog<string>(FolderPicker, { title: t("选择 ComfyUI 的文件夹"), start: start === "off" ? "" : start, check: save });
}

const counts = (f: Folder) => (f.exists ? t("{n} 个基模、{m} 个 LoRA", { n: f.checkpoints, m: f.loras }) : t("还不存在（下载时自动建好）"));
const source: Record<string, string> = {
  setting: t("在这里选的"), env: t("来自 local.env 的 COMFYUI_MODELS"), auto: t("自动找到的"),
  off: t("不读取"), none: t("没有找到 ComfyUI"), same: t("就是主目录"),
};
</script>

<template>
  <section class="panel model-dirs">
    <h2>{{ t("模型文件夹") }}</h2>
    <p v-if="error" class="error" style="margin: 0">{{ error }}</p>
    <p v-else-if="!d" class="hint"><i class="spin"></i>{{ t("读取中…") }}</p>
    <template v-else>
      <div class="dir-line"><span class="label">{{ t("主目录") }}</span><code>{{ d.main.path }}</code><span class="hint">{{ counts(d.main) }}</span></div>
      <p class="hint" style="margin: 0">{{ t("新下载的模型默认放在这里。要换位置，在 local.env 里写 ") }}<code>TELA_MODELS=…</code>{{ t("，再重启工作台。") }}</p>

      <div class="dir-line"><span class="label">{{ t("ComfyUI 的模型") }}</span>
        <template v-if="d.comfy"><code>{{ d.comfy.path }}</code><span class="hint">{{ counts(d.comfy) }} · {{ source[d.source] || d.source }}</span></template>
        <span v-else class="hint">{{ source[d.source] || d.source }}</span></div>
      <form class="dir-form" @submit.prevent>
        <input v-model="path" type="text" spellcheck="false" :placeholder="t('ComfyUI 的文件夹，比如 /home/me/ComfyUI 或 D:\\ComfyUI_windows_portable')" />
        <button class="btn" type="button" @click="browse">{{ t("浏览…") }}</button>
        <BusyButton class="btn" :disabled="!path.trim()" :busy-label="t('检查中…')" :run="() => save(path.trim())">{{ t("使用这个文件夹") }}</BusyButton>
        <BusyButton v-if="d.source !== 'off'" class="btn ghost" :busy-label="t('不读取')" :run="() => save('off')">{{ t("不读取") }}</BusyButton>
        <BusyButton v-if="d.setting" class="btn ghost" :busy-label="t('恢复默认')" :run="() => save('')">{{ t("恢复默认") }}</BusyButton>
      </form>
      <p class="hint" style="margin: 0">{{ t("填 ComfyUI 的文件夹或它的 models 文件夹都行。两边的模型一起用，同名的文件用主目录里的；工作台不会移动、改动或删除这里已有的文件。新下载的模型放哪个文件夹，在下面的「下载模型」里选。") }}</p>
      <p v-if="saved && d.engine_running" class="hint" style="margin: 0">{{ t("引擎正在运行：新文件夹里的基模和 LoRA 现在就能在上面选；里面的文本编码器和 VAE 要等引擎下次启动才会用到。") }}</p>
    </template>
  </section>
</template>

<style scoped>
.model-dirs { display: flex; flex-direction: column; gap: 10px; }
.dir-line { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px 10px; }
.dir-line .label { min-width: 7em; }
.dir-line code { overflow-wrap: anywhere; }
.dir-form { display: flex; flex-wrap: wrap; gap: 8px; }
.dir-form input { flex: 1 1 320px; min-width: 0; }
</style>
