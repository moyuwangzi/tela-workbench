<script setup lang="ts">
// 导演台 › 重新配音: new sound for one take of a shot, the picture untouched. The description starts from the
// shot's lines and text; the result is another take of the same shot, to compare and pick.
import { ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import BusyButton from "../components/BusyButton.vue";
import { api, errText } from "../lib/api";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { Job } from "../lib/types";

const props = defineProps<{ pid: string; sid: string; job: Job; idea: string }>();
const emit = defineEmits<{ done: [n?: number] }>();
const idea = ref(props.idea);
const count = ref(1);
async function dub() {
  try {
    const out = await api<unknown[]>(`api/projects/${props.pid}/shots/${props.sid}/dub`,
      { body: { take: props.job.id, idea: idea.value, count: count.value } });
    emit("done", out.length);
  } catch (e) { toast(errText(e), true); }
}
</script>

<template>
  <AppDialog :title="t('重新配音')" wide @close="emit('done')">
    <template #actions>
      <BusyButton class="btn go" :busy-label="t('提交中…')" :disabled="!idea.trim()" :run="dub">{{ t("开始配音") }}</BusyButton>
    </template>
    <div class="dub-shot">
      <video :src="job.url" :poster="job.poster_url || ''" controls playsinline preload="metadata"></video>
      <div class="dub-form">
        <label class="label" for="dub-idea">{{ t("声音怎么配") }}</label>
        <textarea id="dub-idea" v-model="idea" rows="7" maxlength="2000"
          :placeholder="t('写台词（谁说、原话）、环境声和动作声，要不要配乐。可以用中文。')"></textarea>
        <div class="field"><label>{{ t("配几条") }}</label>
          <div class="seg" role="group" :aria-label="t('配几条')">
            <button v-for="n in [1, 2]" :key="n" type="button" :class="{ on: count === n }" @click="count = n">{{ n }}</button>
          </div></div>
        <p class="hint" style="margin: 0">{{ t("画面一帧不改，只换声音。配好的视频出现在这一镜的候选里，听过满意再点「选这条」。") }}</p>
      </div>
    </div>
  </AppDialog>
</template>
