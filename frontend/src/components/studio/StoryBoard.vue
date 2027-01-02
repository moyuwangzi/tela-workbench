<script setup lang="ts">
// 分镜草稿 of a film: one drawing with a few rough panels. AI 拆分镜 then plans one shot per panel.
import Glyph from "../Glyph.vue";
import RemoveButton from "../RemoveButton.vue";
import { useSketch } from "../../composables/sketch";
import { useStudio } from "../../composables/studio";
import { srcUrl } from "../../lib/format";
import { t } from "../../lib/i18n";

const { doc } = useStudio();
const { busy, over, changed, sources, dragover, drop, zoom } = useSketch(() => (ref) => { doc.board = ref; });
</script>

<template>
  <div :class="['sketch', { over }]" @dragover="dragover" @dragleave="over = false" @drop="drop">
    <div v-if="doc.board" class="sketch-pic">
      <div class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看分镜草稿')" @click="zoom(doc.board)" @keydown.self.enter.prevent="zoom(doc.board)">
        <img :src="srcUrl(doc.board)" alt="" />
        <button class="zoom" type="button" :title="t('换一张')" :aria-label="t('换一张分镜草稿')" :disabled="busy" @click.stop="sources"><Glyph name="more" /></button></div>
      <RemoveButton :label="t('分镜草稿')" @remove="doc.board = ''" />
    </div>
    <button v-else class="btn small" type="button" :disabled="busy" @click="sources">{{ busy ? t("上传中…") : t("+ 分镜草稿（可选）") }}</button>
    <p class="hint">{{ doc.board ? t("AI 会照草稿来拆：一格一个镜头，机位、站位和动作写进画面描述。故事里最好按格说明，例如「1，她撑伞走来。2，她蹲下看小猫」。")
      : t("在一张图里画几格简笔画，火柴人就行。AI 拆分镜时一格拆成一个镜头，最多 24 格。") }}</p>
    <input ref="sketch-file" type="file" hidden accept="image/png,image/jpeg,image/webp" @change="changed" />
  </div>
</template>
