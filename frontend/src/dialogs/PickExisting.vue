<script lang="ts">
export interface PickedItem { ref: string; url: string; kind: string; name: string; from: "upload" | "job" }
</script>

<script setup lang="ts">
// 「从已有选」: pick material already on the server, from earlier uploads (素材) or finished takes (作品),
// instead of uploading it again. kinds: which media kinds fit; room: how many may still be added.
import { computed, onMounted, reactive, ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import JobMedia from "../components/JobMedia.vue";
import { api, errText } from "../lib/api";
import { ago, timecode } from "../lib/format";
import { LOCALE, t } from "../lib/i18n";
import { KIND_TEXT } from "../lib/labels";
import type { Job, UploadItem } from "../lib/types";
import { useJobs } from "../stores/jobs";

const props = withDefaults(defineProps<{ title: string; kinds: string[]; room?: number }>(), { room: 1 });
const emit = defineEmits<{ done: [list?: PickedItem[]] }>();
const jobs = useJobs();
const multi = props.room > 1;
const tab = ref<"uploads" | "works">("uploads");
const uploads = ref<UploadItem[] | null>(null);
const error = ref("");
const chosen = reactive(new Map<string, PickedItem>()); // insertion order = pick order

const works = computed(() => jobs.jobs.filter((j) => j.status === "done" && j.ref
  && props.kinds.includes(j.kind === "image" ? "image" : "video")).slice(0, 120));
const fromUpload = (it: UploadItem): PickedItem => ({ ref: it.ref, url: it.url, kind: it.kind, name: it.original || it.name, from: "upload" });
const fromJob = (j: Job): PickedItem => ({ ref: j.ref!, url: j.url!, kind: j.kind === "image" ? "image" : "video", name: j.title || j.id, from: "job" });

function finish(list: PickedItem[]) {
  if (list.length) emit("done", list);
}
function toggle(item: PickedItem) {
  if (!multi) { finish([item]); return; }
  if (chosen.has(item.ref)) chosen.delete(item.ref);
  else if (chosen.size < props.room) chosen.set(item.ref, item);
}
const kindsText = computed(() => props.kinds.map((k) => KIND_TEXT[k].toLocaleLowerCase(LOCALE)).join(t("或")));

onMounted(async () => {
  try {
    uploads.value = (await api<{ items: UploadItem[] }>("api/uploads")).items.filter((it) => props.kinds.includes(it.kind));
  } catch (e) {
    uploads.value = [];
    error.value = errText(e);
  }
  if (!uploads.value.length && works.value.length) tab.value = "works";
});
</script>

<template>
  <AppDialog :title="title" wide @close="emit('done')">
    <div class="picker">
      <div class="seg" role="group" :aria-label="t('来源')">
        <button type="button" :class="{ on: tab === 'uploads' }" @click="tab = 'uploads'">{{ t("上传的素材") }}<small>{{ uploads ? uploads.length : 0 }}</small></button>
        <button type="button" :class="{ on: tab === 'works' }" @click="tab = 'works'">{{ t("作品") }}<small>{{ works.length }}</small></button>
      </div>
      <div class="grid pick-grid">
        <p v-if="error" class="error">{{ error }}</p>
        <p v-else-if="!uploads" class="hint">{{ t("加载中…") }}</p>
        <template v-else-if="tab === 'uploads'">
          <p v-if="!uploads.length" class="empty-note" style="grid-column: 1/-1">{{ t("还没有上传过{v}。", { v: kindsText }) }}</p>
          <button v-for="it in uploads" :key="it.ref" :class="['cell', { picked: chosen.has(it.ref) }]" type="button"
            :title="it.original || it.name" @click="toggle(fromUpload(it))">
            <div class="frame">
              <img v-if="it.kind === 'image'" :src="it.url" alt="" loading="lazy" />
              <video v-else-if="it.kind === 'video'" :src="it.url + '#t=0.1'" muted preload="metadata"></video>
              <span v-else class="note">♪</span>
              <span v-if="it.duration && it.kind !== 'image'" class="badge tc dur">{{ timecode(it.duration) }}</span>
              <span v-if="multi" class="pick" aria-hidden="true"></span>
            </div>
            <div class="cap"><span class="t">{{ it.original || it.name }}</span>
              <span class="m"><span v-if="it.width">{{ it.width }}×{{ it.height }}</span><span>{{ ago(it.uploaded) }}</span></span></div>
          </button>
        </template>
        <template v-else>
          <p v-if="!works.length" class="empty-note" style="grid-column: 1/-1">{{ t("还没有可用的作品。") }}</p>
          <button v-for="j in works" :key="j.id" :class="['cell', { picked: chosen.has(j.ref!) }]" type="button"
            :title="j.title || j.id" @click="toggle(fromJob(j))">
            <div class="frame"><JobMedia :job="j" cover /><span v-if="multi" class="pick" aria-hidden="true"></span></div>
            <div class="cap"><span class="t">{{ j.title || j.id }}</span>
              <span class="m"><span>{{ ago(j.created) }}</span><span v-if="j.width">{{ j.width }}×{{ j.height }}</span></span></div>
          </button>
        </template>
      </div>
      <div v-if="multi" class="pick-foot">
        <span class="hint">{{ chosen.size ? t("已选 {n} 个（最多 {room} 个）", { n: chosen.size, room }) : t("可以选 {room} 个", { room }) }}</span>
        <span class="spacer"></span>
        <button class="btn go" type="button" :disabled="!chosen.size" @click="finish([...chosen.values()])">
          {{ chosen.size ? t("添加 {n} 个", { n: chosen.size }) : t("添加") }}</button>
      </div>
    </div>
  </AppDialog>
</template>
