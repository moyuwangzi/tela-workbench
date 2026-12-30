<script setup lang="ts">
// Editing one 演员 / 场景 / 道具: name, the features the prompt must keep, pictures (the first is the cover
// and the default for a shot) and sounds. Every change saves itself shortly after.
import { computed, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import BusyButton from "../components/BusyButton.vue";
import Dims from "../components/Dims.vue";
import Glyph from "../components/Glyph.vue";
import RemoveButton from "../components/RemoveButton.vue";
import { pickExisting } from "./open";
import { vSortable } from "../directives/sortable";
import { vZoom } from "../directives/zoom";
import { api, download, errText, runTask, upload } from "../lib/api";
import { moveItem, uid } from "../lib/format";
import { t } from "../lib/i18n";
import { KIND, unnamed } from "../lib/kinds";
import { toast } from "../lib/toast";
import type { Entry, EntryItem, LibKind, Media } from "../lib/types";

type Item = Omit<EntryItem, "id"> & { id?: string; _k: string };
const props = defineProps<{ kind: LibKind; entry: Entry; onSaved?: (e: Entry) => void }>();
const emit = defineEmits<{ done: [] }>();
const K = KIND[props.kind];
const e = reactive({ id: props.entry.id, name: props.entry.name, note: props.entry.note,
  items: props.entry.items.map((it) => ({ ...it, _k: uid() })) as Item[] });
const pics = computed(() => e.items.filter((it) => it.type === "image"));
const snds = computed(() => e.items.filter((it) => it.type === "audio"));
const status = ref("");
const nameIn = ref<HTMLInputElement>();
const fileIn = ref<HTMLInputElement>();

// ------------------------------------------------------------------ saving
let timer: ReturnType<typeof setTimeout> | null = null;
let saving: Promise<void> = Promise.resolve();
function run(): Promise<void> {
  timer = null;
  saving = saving.then(async () => {
    try {
      status.value = t("保存中…");
      const out = await api<Entry>(`api/library/${props.kind}/${e.id}`, { method: "PUT",
        body: { name: e.name, note: e.note, items: e.items.map(({ id, src, label }) => ({ id, src, label })) } });
      // keep local item ids in step with the server (new items get theirs there)
      out.items.forEach((it, i) => { if (e.items[i]) Object.assign(e.items[i], { id: it.id, type: it.type, url: it.url }); });
      status.value = t("已保存");
      props.onSaved?.({ ...out, used: props.entry.used || 0 });
    } catch (err) { status.value = t("保存失败"); toast(errText(err), true); }
  });
  return saving;
}
function save() {
  if (timer) clearTimeout(timer);
  status.value = t("未保存");
  timer = setTimeout(run, 500);
}
const flush = () => (timer ? (clearTimeout(timer), run()) : saving);
onBeforeUnmount(() => { if (timer) { clearTimeout(timer); run(); } });
onMounted(() => { if (unnamed(e.name)) setTimeout(() => nameIn.value?.select(), 50); });

async function finish() { await flush(); emit("done"); }
// this card as a zip (library.json + its files), for another workbench's 导入
async function exportOne() { await flush(); download(`api/library/${props.kind}/export?ids=${encodeURIComponent(e.id)}`); }

// ------------------------------------------------------------------ files
async function onFiles() {
  for (const f of Array.from(fileIn.value!.files || [])) {
    try {
      const m = await upload<Media>(f);
      if (m.kind === "video" || (m.kind === "audio" && !K.audio)) throw new Error(t("{name}只能放图片{v}", { name: K.name, v: K.audio ? t("或声音") : "" }));
      e.items.push({ src: m.ref, url: m.url, type: m.kind, label: "", width: m.width, height: m.height, _k: uid() });
      save();
    } catch (err) { toast(errText(err), true); }
  }
  fileIn.value!.value = "";
}
async function pick() {
  const got = await pickExisting({ title: t("给「{v}」选文件", { v: e.name || K.name }), kinds: K.audio ? ["image", "audio"] : ["image"], room: 24 });
  if (!got.length) return;
  for (const it of got) e.items.push({ src: it.ref, url: it.url, type: it.kind as "image" | "audio", label: "", _k: uid() });
  save();
}
const picTitle = (it: Item) => `${e.name}${it.label ? " · " + it.label : ""}`;
const gallery = (i: number) => ({ items: pics.value.map((it) => ({ title: picTitle(it), url: it.url!, kind: "image" })), index: i });
function remove(it: Item) { e.items.splice(e.items.indexOf(it), 1); save(); }
function movePic(from: number, to: number) {
  // reorder among pictures only, then write them back before the sounds
  const p = [...pics.value];
  if (!moveItem(p, from, to)) return;
  e.items = [...p, ...snds.value];
  save();
}
async function analyze() {
  const pic = pics.value[0];
  if (!pic) { toast(t("先放一张图"), true); return; }
  const res = await runTask<{ note?: string; name?: string }>(api("api/cards/analyze", { body: { ref: pic.src } }));
  if (res.note) e.note = res.note;
  if (res.name && unnamed(e.name)) e.name = res.name;
  save();
}
</script>

<template>
  <AppDialog :title="t('编辑{name}', { name: K.name })" wide @close="emit('done')">
    <template #actions>
      <span class="hint">{{ status }}</span>
      <button class="btn" type="button" :title="t('把这张卡连同图片和声音打包成 .zip，可以在别的工作台导入')" @click="exportOne">{{ t("导出") }}</button>
      <button class="btn go" type="button" @click="finish">{{ t("完成") }}</button>
    </template>
    <div class="entry-edit">
      <div class="row">
        <div class="field" style="flex: 1"><label>{{ t("名字") }}</label>
          <input ref="nameIn" v-model="e.name" maxlength="30" :aria-label="t('名字')" @input="save" /></div>
      </div>
      <div class="field">
        <div class="block-head"><label class="label" style="flex: 1">{{ t("特征描述（写提示词时用）") }}</label>
          <BusyButton class="btn small" :busy-label="t('识别中…')" :run="analyze">{{ t("AI 识别") }}</BusyButton></div>
        <textarea v-model="e.note" rows="3" :placeholder="K.note" @input="save"></textarea>
      </div>
      <div class="field">
        <div class="block-head">
          <label class="label" style="flex: 1">{{ K.imageLabel + (K.audio ? t("与{audioLabel}", { audioLabel: K.audioLabel! }) : "") }}</label>
          <button class="btn small" type="button" @click="fileIn!.click()">{{ t("上传") }}</button>
          <button class="btn small ghost" type="button" @click="pick">{{ t("从已有选") }}</button>
        </div>
        <input ref="fileIn" type="file" hidden multiple :accept="'image/png,image/jpeg,image/webp' + (K.audio ? ',audio/*' : '')" @change="onFiles" />
        <div class="entry-items">
          <p v-if="!pics.length" class="hint" style="margin: 0">{{ t("还没有{imageLabel}。第一张会作为封面，也是导演台勾选时默认用的那张。", { imageLabel: K.imageLabel }) }}</p>
          <div v-for="(it, i) in pics" :key="it._k" v-sortable="{ group: 'entry-pics', index: i, count: pics.length, handle: '.frame', onMove: movePic }"
            class="entry-item">
            <div class="thumb">
              <div v-zoom="{ title: picTitle(it), url: it.url, kind: 'image', label: it.label || e.name, gallery: () => gallery(i) }" class="frame">
                <img :src="it.url" :alt="it.label || e.name" /></div>
              <Dims :w="it.width" :h="it.height" :src="it.url" kind="image" />
            </div>
            <input v-model="it.label" class="label" maxlength="30" :placeholder="K.labelHint" :aria-label="t('这个文件的说明')" @input="save" />
            <RemoveButton :label="it.label || t('这张图')" @remove="remove(it)" />
          </div>
        </div>
        <template v-if="K.audio">
          <label class="label" style="margin-top: 6px">{{ K.audioLabel }}</label>
          <div class="entry-sounds">
            <p v-if="!snds.length" class="hint" style="margin: 0">{{ kind === "actor"
              ? t("可选。几秒到十几秒清楚的说话声，镜头里会用这个音色说台词。") : t("可选。这个地方的环境声。") }}</p>
            <div v-for="it in snds" :key="it._k" class="entry-sound">
              <audio :src="it.url" controls preload="metadata"></audio>
              <input v-model="it.label" class="label" maxlength="30" :placeholder="K.labelHint" :aria-label="t('这个文件的说明')" @input="save" />
              <button class="btn ghost icon" type="button" :title="t('去掉这段声音')" :aria-label="t('去掉这段声音')" @click="remove(it)"><Glyph name="x" /></button>
            </div>
          </div>
        </template>
      </div>
    </div>
  </AppDialog>
</template>
