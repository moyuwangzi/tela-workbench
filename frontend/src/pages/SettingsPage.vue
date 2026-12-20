<script setup lang="ts">
// 设置: the render engine, the model folders, model downloads, the AI that writes prompts, how to open the page, upload mode,
// the version and updates.
import { ref } from "vue";
import DownloadsPanel from "../components/settings/DownloadsPanel.vue";
import EnginePanel from "../components/settings/EnginePanel.vue";
import LlmPanel from "../components/settings/LlmPanel.vue";
import ModelDirsPanel from "../components/settings/ModelDirsPanel.vue";
import OutputsPanel from "../components/settings/OutputsPanel.vue";
import SpeedPanel from "../components/settings/SpeedPanel.vue";
import UpdatePanel from "../components/settings/UpdatePanel.vue";
import { api, uploadSettings } from "../lib/api";
import { checkupFails } from "../lib/checkup";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";

const access = api<Record<string, string>>("api/access");
const acc = ref<Record<string, string> | null>(null);
access.then((a) => { acc.value = a; }).catch(() => {});
// 上传方式: one request per file (default), or 5 MB pieces for proxies that refuse big requests (413)
const chunked = ref(uploadSettings.chunked);
function setChunked() {
  uploadSettings.chunked = chunked.value;
  toast(chunked.value ? t("已打开分块上传") : t("已改回默认的整个文件上传"));
}
</script>

<template>
  <div class="page settings">
    <div class="page-head"><h1>{{ t("设置") }}</h1></div>
    <section class="panel checkup-link">
      <b>{{ t("体检") }}</b>
      <span class="hint">{{ t("显卡、tela、ffmpeg、模型、AI 是否都就绪；缺的大多能一键补上，也能下载诊断包。") }}</span>
      <a class="btn small" href="#/checkup">{{ checkupFails ? t("打开体检（{n} 项要处理）", { n: checkupFails }) : t("打开体检") }}</a>
    </section>
    <EnginePanel />
    <SpeedPanel />
    <ModelDirsPanel />
    <OutputsPanel />
    <DownloadsPanel />
    <LlmPanel :access="access" />
    <section class="panel">
      <template v-if="acc">
        <h2>{{ t("怎么访问") }}</h2>
        <p style="margin: 0">{{ t("在这台机器上打开 ") }}<code>{{ acc.local }}</code><template v-if="acc.public">{{ t("；在别的电脑上打开 ") }}<code>{{ acc.public }}</code>{{ t("（末尾的 / 不能少）。") }}</template><template v-else>{{ t("。") }}</template></p>
        <p class="hint" style="margin: 0">{{ t("网页和引擎都只监听 127.0.0.1，引擎由后台任务进程按需启动。重启电脑（或作业结束）后，用 ") }}<code>workbench start</code>{{ t(" 重新启动。")
          }}{{ t("这台机器的路径和设置写在 ") }}<code>local.env</code>{{ t("，可以照着 ") }}<code>local.env.example</code>{{ t(" 改。") }}</p>
      </template>
    </section>
    <section class="panel">
      <h2>{{ t("上传方式") }}</h2>
      <label class="switch"><input v-model="chunked" type="checkbox" role="switch" @change="setChunked" /><span class="switch-track" aria-hidden="true"></span><span>{{ t("分块上传") }}</span></label>
      <p class="hint" style="margin: 0">{{ t("默认关闭：每个文件一次传完。经 JupyterHub 之类的代理访问时，网关可能拒绝太大的请求（报 413，比如导入短片、上传大视频），")
        }}{{ t("打开后超过 5 MB 的文件会分成 5 MB 一块依次上传，到服务器再拼起来。这个设置只对这个浏览器有效。") }}</p>
    </section>
    <UpdatePanel />
  </div>
</template>
