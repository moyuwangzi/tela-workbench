<script setup lang="ts">
// 用图片模型画关键帧: a description (the shot's text to start with), the shot's cast pictures as references if
// wanted, how many to draw. The pictures land under the shot's keyframes, to be used as its first, last or a
// frame in between.
import { ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import BusyButton from "../components/BusyButton.vue";
import { api, errText } from "../lib/api";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";

const props = defineProps<{ pid: string; sid: string; idea: string; cast: number }>();
const emit = defineEmits<{ done: [n?: number] }>();
const idea = ref(props.idea);
const useCast = ref(props.cast > 0);
const count = ref(2);
async function draw() {
  try {
    const out = await api<unknown[]>(`api/projects/${props.pid}/shots/${props.sid}/keyframe`,
      { body: { idea: idea.value, cast: useCast.value, count: count.value } });
    emit("done", out.length);
  } catch (e) { toast(errText(e), true); }
}
</script>

<template>
  <AppDialog :title="t('用图片模型画关键帧')" @close="emit('done')">
    <template #actions>
      <BusyButton class="btn go" :busy-label="t('提交中…')" :disabled="!idea.trim()" :run="draw">{{ t("开始画") }}</BusyButton>
    </template>
    <div class="draw-key">
      <label class="label" for="draw-idea">{{ t("这一帧的画面") }}</label>
      <textarea id="draw-idea" v-model="idea" rows="5" maxlength="2000"
        :placeholder="t('写清楚这一刻：谁在哪里、什么姿势和表情、景别和构图。可以用中文。')"></textarea>
      <label v-if="cast > 0" class="check"><input v-model="useCast" type="checkbox" />
        {{ t("用这一镜出场卡片的图当参考（最多 3 张），人物和场景更像") }}</label>
      <div class="field"><label>{{ t("画几张") }}</label>
        <div class="seg" role="group" :aria-label="t('画几张')">
          <button v-for="n in [1, 2, 4]" :key="n" type="button" :class="{ on: count === n }" @click="count = n">{{ n }}</button>
        </div></div>
      <p class="hint" style="margin: 0">{{ t("用「设置」里的出图模型，按这部短片的画幅画。画好的图在这一镜的「关键帧」下面，点一下选择用作首帧、尾帧或中间帧。") }}</p>
    </div>
  </AppDialog>
</template>
