<script setup lang="ts">
// 下载模型: paste a Hugging Face / Civitai link; the workbench downloads it into the right models folder.
import { onBeforeUnmount, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import More from "./More.vue";
import Seg from "../Seg.vue";
import { api, errText } from "../../lib/api";
import { t, tr } from "../../lib/i18n";
import { toast } from "../../lib/toast";

interface Download { id: string; url: string; folder?: string; name?: string; status: string; bytes: number; total?: number; rate?: number; error?: string }
interface Downloads { root: string; main: string; comfy: string; to_comfy: boolean; folders: Record<string, string>; items: Download[]; hf_token: boolean; civitai_token: boolean }

const d = ref<Downloads | null>(null);
const url = ref("");
const folder = ref("");
const goBtn = ref<InstanceType<typeof BusyButton>>();
let timer: ReturnType<typeof setTimeout> | undefined;
let gone = false;
onBeforeUnmount(() => { gone = true; clearTimeout(timer); });

async function load() {
  clearTimeout(timer);
  try { d.value = await api<Downloads>("api/downloads"); } catch { return; }
  if (!gone && d.value.items.some((x) => x.status === "running")) timer = setTimeout(load, 1500);
}
async function start() {
  if (!url.value.trim()) return;
  await api("api/downloads", { body: { url: url.value.trim(), folder: folder.value || null } });
  url.value = "";
  load();
}
// 下载到: the main model folder or the ComfyUI one (same layout, only the root changes)
async function setTarget(to: "main" | "comfy") {
  try {
    const items = d.value?.items || [];
    d.value = { ...(await api<Downloads>("api/downloads/target", { body: { to } })), items };
  } catch (e) { toast(errText(e), true); }
}
window.addEventListener("models-changed", load); // a ComfyUI folder chosen or dropped above
onBeforeUnmount(() => window.removeEventListener("models-changed", load));
async function remove(x: Download) {
  try { await api(`api/downloads/${x.id}`, { method: "DELETE" }); load(); } catch (e) { toast(errText(e), true); }
}

// tela's own list of checkpoints (INT8 defaults, optional 4-bit)
const TELA_MODELS_URL = "https://github.com/sfumato-ai/tela#checkpoints-int8-defaults--optional-4-bit";

const gb = (n: number) => (n >= 2 ** 30 ? `${(n / 2 ** 30).toFixed(2)} GB` : `${(n / 2 ** 20).toFixed(0)} MB`);
const mins = (s: number) => (s < 90 ? t("{n} 秒", { n: Math.max(1, Math.round(s)) }) : t("{n} 分钟", { n: Math.round(s / 60) }));
function state(x: Download): string {
  if (x.status === "running") {
    return (x.total ? t("{v} / {v2}", { v: gb(x.bytes), v2: gb(x.total) }) : gb(x.bytes)) + (x.rate ? ` · ${gb(x.rate)}/s` : "")
      + (x.rate && x.total ? t(" · 还要 {v}", { v: mins((x.total - x.bytes) / x.rate) }) : "");
  }
  return ({ done: t("下载完成"), failed: String(tr(x.error)), cancelled: t("已取消") } as Record<string, string>)[x.status];
}
load();
</script>

<template>
  <section class="panel">
    <template v-if="d">
      <h2>{{ t("下载模型") }}</h2>
      <p class="hint" style="margin: 0">{{ t("引擎不会自己下载模型。贴一个链接，工作台把文件下到模型目录 {dir} 里对应的文件夹，下完在上面的「模型搭配」里就能选。", { dir: d.root }) }}</p>
      <div v-if="d.comfy" class="dl-target">
        <span class="label">{{ t("下载到") }}</span>
        <Seg :model-value="d.to_comfy ? 'comfy' : 'main'" :label="t('下载到')"
          :options="[['main', t('tela 的模型文件夹')], ['comfy', t('ComfyUI 的模型文件夹')]]" @update:model-value="setTarget" />
      </div>
      <form class="dl-form" @submit.prevent="goBtn?.click()">
        <input v-model="url" type="url" :placeholder="t('粘贴 Hugging Face 或 Civitai 链接，或 hf://作者/仓库/文件')" :aria-label="t('模型链接')" style="flex: 1 1 320px" />
        <select v-model="folder" :aria-label="t('放到哪个文件夹')">
          <option value="">{{ t("自动判断文件夹") }}</option>
          <option v-for="(v, k) in d.folders" :key="k" :value="k">{{ `${tr(v)} · ${k}/` }}</option>
        </select>
        <BusyButton ref="goBtn" class="btn go" type="submit" :busy-label="t('解析链接…')" :run="start">{{ t("下载") }}</BusyButton>
      </form>
      <div class="more-row">
        <More :summary="t('要登录或同意许可的模型怎么办？')">{{ t("有些模型（比如 Ideogram 4.6）要先在 Hugging Face 网页上同意许可，Civitai 上有的要登录。同意以后，在 local.env 里写上 ")
          }}<code>HF_TOKEN=…</code>{{ t(" 或 ") }}<code>CIVITAI_TOKEN=…</code>{{ t("，再重启网页。")
          }}{{ t("现在：Hugging Face {v}，Civitai {v2}。", { v: d.hf_token ? t("已配置 token") : t("没有 token"), v2: d.civitai_token ? t("已配置 token") : t("没有 token") }) }}</More>
        <More :summary="t('tela 现在能用哪些模型？')">{{ t("tela 支持的基模和量化版本（默认 INT8，可选 4-bit）以它自己的列表为准，新版本会加新模型：")
          }}<a :href="TELA_MODELS_URL" target="_blank" rel="noopener">{{ t("tela 的模型列表") }} ↗</a></More>
      </div>
      <div class="dl-list">
        <div v-for="x in d.items" :key="x.id" :class="['dl-row', x.status]">
          <div class="dl-name" :title="x.url">{{ x.folder ? `${x.folder}/${x.name || "…"}` : x.name || x.url }}</div>
          <div v-if="x.status === 'running'" class="dl-bar"><i :style="{ width: `${x.total ? Math.min(100, (x.bytes / x.total) * 100) : 0}%` }"></i></div>
          <div :class="['dl-state', { error: x.status === 'failed' }]">{{ state(x) }}</div>
          <button class="btn small ghost" type="button" @click="remove(x)">{{ x.status === "running" ? t("取消") : t("移除") }}</button>
        </div>
      </div>
    </template>
  </section>
</template>
