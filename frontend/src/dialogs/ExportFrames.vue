<script setup lang="ts">
// 导出首帧 / 尾帧: download the frame, or keep it in 素材 to use right away (a new shot's first frame, …).
import { reactive } from "vue";
import AppDialog from "../components/AppDialog.vue";
import BusyButton from "../components/BusyButton.vue";
import { api } from "../lib/api";
import { t } from "../lib/i18n";
import { toast } from "../lib/toast";
import type { Job } from "../lib/types";

const props = defineProps<{ job: Job }>();
const emit = defineEmits<{ done: [] }>();
const panes = [{ which: "first", label: t("首帧"), file: t("首帧") }, { which: "last", label: t("尾帧"), file: t("尾帧") }];
const state = reactive<Record<string, { failed: boolean; saved: boolean }>>({ first: { failed: false, saved: false }, last: { failed: false, saved: false } });
const url = (which: string) => `api/jobs/${props.job.id}/frame/${which}`;
const ratio = props.job.width && props.job.height ? `${props.job.width}/${props.job.height}` : "9/16";
async function keep(which: string, label: string) {
  await api(`${url(which)}/save`, { body: {} });
  state[which].saved = true;
  toast(t("{label}已存到「素材」，在「从已有选」里能直接选到", { label }));
}
</script>

<template>
  <AppDialog :title="t('导出帧')" wide @close="emit('done')">
    <div class="frame-export">
      <figure v-for="p in panes" :key="p.which" class="frame-pane">
        <figcaption>{{ p.label }}</figcaption>
        <div class="frame" :style="{ aspectRatio: ratio }">
          <p v-if="state[p.which].failed" class="error">{{ t("取帧失败") }}</p>
          <img v-else :src="url(p.which)" :alt="p.label" @error="state[p.which].failed = true" />
        </div>
        <div class="btn-row">
          <a class="btn small" :href="url(p.which)" :download="`${job.id}_${p.file}.png`">{{ t("下载") }}</a>
          <BusyButton class="btn small" :busy-label="t('保存中…')" :disabled="state[p.which].failed || state[p.which].saved"
            :run="() => keep(p.which, p.label)">{{ state[p.which].saved ? t("已存到素材") : t("存到素材") }}</BusyButton>
        </div>
      </figure>
    </div>
  </AppDialog>
</template>
