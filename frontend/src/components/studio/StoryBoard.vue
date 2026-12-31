<script setup lang="ts">
// 分镜草稿 of a film: one drawing with a few rough panels. AI 拆分镜 then plans one shot per panel.
import { ref } from "vue";
import Glyph from "../Glyph.vue";
import RemoveButton from "../RemoveButton.vue";
import { useStudio } from "../../composables/studio";
import { pickExisting, viewMaterial } from "../../dialogs/open";
import { errText, upload } from "../../lib/api";
import { srcUrl } from "../../lib/format";
import { t } from "../../lib/i18n";
import { items, popMenu } from "../../lib/popmenu";
import { toast } from "../../lib/toast";
import type { Media } from "../../lib/types";

const { doc } = useStudio();
const input = ref<HTMLInputElement>();
const busy = ref(false);
const over = ref(false);

async function take(f?: File) {
  if (!f || busy.value) return;
  busy.value = true;
  try {
    const m = await upload<Media>(f);
    if (m.kind !== "image") throw new Error(t("分镜草稿要是一张图片"));
    doc.board = m.ref;
  } catch (e) { toast(errText(e), true); }
  finally { busy.value = false; }
}
function changed() {
  const f = input.value!.files?.[0];
  input.value!.value = "";
  take(f);
}
function sources(e: MouseEvent) {
  popMenu(e.currentTarget as HTMLElement, items([
    [t("上传图片…"), () => input.value!.click()],
    [t("从作品或素材选…"), async () => {
      const [it] = await pickExisting({ title: t("选一张分镜草稿"), kinds: ["image"], room: 1 });
      if (it) doc.board = it.ref;
    }],
  ]));
}
function dragover(e: DragEvent) {
  if (![...(e.dataTransfer?.types || [])].includes("Files")) return;
  e.preventDefault();
  over.value = true;
}
function drop(e: DragEvent) {
  e.preventDefault();
  over.value = false;
  take(e.dataTransfer?.files?.[0]);
}
const zoom = () => viewMaterial(t("分镜草稿"), srcUrl(doc.board!), "image");
</script>

<template>
  <div :class="['sketch', { over }]" @dragover="dragover" @dragleave="over = false" @drop="drop">
    <div v-if="doc.board" class="sketch-pic">
      <div class="frame zoomable" tabindex="0" role="button" :aria-label="t('放大查看分镜草稿')" @click="zoom" @keydown.self.enter.prevent="zoom">
        <img :src="srcUrl(doc.board)" alt="" />
        <button class="zoom" type="button" :title="t('换一张')" :aria-label="t('换一张分镜草稿')" :disabled="busy" @click.stop="sources"><Glyph name="more" /></button></div>
      <RemoveButton :label="t('分镜草稿')" @remove="doc.board = ''" />
    </div>
    <button v-else class="btn small" type="button" :disabled="busy" @click="sources">{{ busy ? t("上传中…") : t("+ 分镜草稿（可选）") }}</button>
    <p class="hint">{{ doc.board ? t("AI 会照草稿来拆：一格一个镜头，机位、站位和动作写进画面描述。故事里最好按格说明，例如「1，她撑伞走来。2，她蹲下看小猫」。")
      : t("在一张图里画几格简笔画，火柴人就行。AI 拆分镜时一格拆成一个镜头，最多 24 格。") }}</p>
    <input ref="input" type="file" hidden accept="image/png,image/jpeg,image/webp" @change="changed" />
  </div>
</template>
