<script setup lang="ts">
// The studio's header: back to the films, the title, running time, 画幅 / 画质 / 声音, save state,
// 渲染全部镜头 and 合成成片.
import BusyButton from "../BusyButton.vue";
import Glyph from "../Glyph.vue";
import Seg from "../Seg.vue";
import { ASPECTS, QUALITY, useStudio } from "../../composables/studio";
import { api } from "../../lib/api";
import { timecode } from "../../lib/format";
import { t } from "../../lib/i18n";
import { toast } from "../../lib/toast";
import { renderShots } from "./actions";

const s = useStudio();
const { doc } = s;

async function assemble() {
  const missing = doc.shots.map((x, i) => (s.currentTake(x) ? null : i + 1)).filter(Boolean);
  if (!doc.shots.length) { toast(t("还没有镜头"), true); return; }
  if (missing.length) { toast(t("第 {v} 镜还没有成片", { v: missing.join(t("、")) }), true); return; }
  await s.flush();
  await api(`api/projects/${s.pid}/assemble`, { body: {} });
  toast(t("开始合成，完成后在「成片」里"));
  s.refresh();
}
</script>

<template>
  <header class="studio-head">
    <a class="btn ghost small back-btn" href="#/director" :title="t('回到短片列表')"><Glyph name="back" />{{ t("返回") }}</a>
    <input v-model="doc.title" class="title" :aria-label="t('短片名')" />
    <div class="tc runtime">{{ timecode(s.totalSeconds.value) }}<small>{{ t("{n} 个镜头", { n: doc.shots.length }) }}</small></div>
    <Seg v-model="doc.aspect" :options="ASPECTS.map((a) => [a, a] as [string, string])" />
    <label class="quality-pick" :title="t('画质：越高越清楚，也越慢；2K 直出要大显存')"><span>{{ t("画质") }}</span>
      <select v-model="doc.quality"><option v-for="(label, q) in QUALITY" :key="q" :value="q">{{ label }}</option></select></label>
    <Seg v-model="doc.sound" :options="[['generate', t('生成声音')], ['none', t('静音')]]" />
    <span class="spacer"></span>
    <span class="saved">{{ s.saved.value }}</span>
    <BusyButton class="btn" :busy-label="t('提交中…')" :run="() => renderShots(s, doc.shots.map((x) => x.id), 1)">{{ t("渲染全部镜头") }}</BusyButton>
    <BusyButton class="btn go" :busy-label="t('提交中…')" :run="assemble">{{ t("合成成片") }}</BusyButton>
  </header>
</template>
