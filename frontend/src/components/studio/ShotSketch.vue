<script setup lang="ts">
// 分镜草稿 of one shot, in the 出场 row: a rough drawing of its framing, sent along as a reference. One panel is
// one framing; several panels are cuts inside this shot.
import Glyph from "../Glyph.vue";
import RemoveButton from "../RemoveButton.vue";
import { useSketch } from "../../composables/sketch";
import { srcUrl } from "../../lib/format";
import { t } from "../../lib/i18n";
import type { Shot } from "../../lib/types";

const props = defineProps<{ shot: Shot }>();
const { busy, over, changed, sources, dragover, drop, zoom } = useSketch(() => {
  const x = props.shot;
  return (ref) => { x.board = ref; };
});
</script>

<template>
  <div :class="['cast-group', 'shot-sketch', { over }]" @dragover="dragover" @dragleave="over = false" @drop="drop">
    <div class="cast-group-head"><b>{{ t("分镜草稿") }}</b></div>
    <div v-if="shot.board" class="sketch-tile">
      <div class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看分镜草稿')" @click="zoom(shot.board)" @keydown.self.enter.prevent="zoom(shot.board)">
        <img :src="srcUrl(shot.board)" alt="" />
        <button class="zoom" type="button" :title="t('换一张')" :aria-label="t('换一张分镜草稿')" :disabled="busy" @click.stop="sources"><Glyph name="more" /></button></div>
      <RemoveButton :label="t('分镜草稿')" @remove="shot.board = ''" />
    </div>
    <button v-else class="sketch-tile frame key-empty" type="button" :disabled="busy" @click="sources"
      :title="t('画几格简笔画，火柴人就行：定下这一镜的构图、站位和动作。一格是一个画面，几格就在这一镜里切换几次，最多 9 格。')"><span>{{ busy ? t("上传中…") : t("+ 草稿") }}</span></button>
    <input ref="sketch-file" type="file" hidden accept="image/png,image/jpeg,image/webp" @change="changed" />
  </div>
</template>
