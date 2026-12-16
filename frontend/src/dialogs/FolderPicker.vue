<script setup lang="ts">
// 浏览…: pick a folder on this computer. A page cannot learn a folder's path from the browser's own picker,
// so the workbench lists the folders (names only). Folders marked ✓ are, or hold, a ComfyUI models folder.
import { computed, nextTick, ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import Glyph from "../components/Glyph.vue";
import { api, errText } from "../lib/api";
import { t } from "../lib/i18n";

interface Dir { name: string; path: string; models: boolean }
interface Place { kind: string; label: string; path: string }
interface Listing { path: string; parent: string; up: boolean; models: boolean; dirs: Dir[]; places: Place[]; more: boolean }

// check: run on the chosen folder before closing; a failure keeps the dialog open with the reason
// plain: any folder (the works folder), without the ComfyUI marks and hints
const props = defineProps<{ title: string; start?: string; check?: (path: string) => Promise<unknown>; plain?: boolean }>();
const emit = defineEmits<{ done: [path?: string] }>();

const here = ref<Listing | null>(null);
const typed = ref("");
const hidden = ref(false);
const busy = ref(false);
const error = ref("");
const list = ref<HTMLElement>();

async function go(path: string | null) {
  busy.value = true;
  try {
    const q = new URLSearchParams();
    if (path !== null) q.set("path", path);
    if (hidden.value) q.set("hidden", "1");
    here.value = await api<Listing>(`api/fs/dirs?${q}`);
    typed.value = here.value.path;
    error.value = "";
    await nextTick();
    list.value?.scrollTo({ top: 0 });
  } catch (e) {
    error.value = errText(e);
    if (!here.value && path !== null) return go(null); // the starting folder is gone: start at home
  } finally { busy.value = false; }
}
go(props.start || null);

const marked = computed(() => (here.value?.dirs || []).filter((d) => d.models).length);
async function choose() {
  const p = here.value!.path;
  if (props.check) {
    busy.value = true;
    try { await props.check(p); }
    catch (e) { error.value = errText(e); return; }
    finally { busy.value = false; }
  }
  emit("done", p);
}
const placeName = (p: Place) => (p.kind === "home" ? t("主文件夹") : p.label);
</script>

<template>
  <AppDialog :title="title" max-width="760px" @close="emit('done')">
    <div class="fp">
      <div v-if="here" class="fp-places">
        <button v-for="p in here.places" :key="p.path" type="button" :class="['btn', 'small', 'ghost', { on: here.path === p.path }]"
          :title="p.path" @click="go(p.path)">{{ placeName(p) }}</button>
      </div>
      <form class="fp-bar" @submit.prevent="go(typed.trim())">
        <button class="btn icon-btn" type="button" :title="t('上一级')" :aria-label="t('上一级')"
          :disabled="!here || !here.up || busy" @click="go(here!.parent)"><Glyph name="up" /></button>
        <input v-model="typed" type="text" spellcheck="false" :aria-label="t('文件夹路径')" :placeholder="t('也可以直接粘贴路径，按回车打开')" />
      </form>
      <p v-if="error" class="error" style="margin: 0">{{ error }}</p>
      <div ref="list" class="fp-list" role="list" :aria-busy="busy">
        <p v-if="here && !here.dirs.length" class="hint fp-empty">{{ t("这里没有子文件夹。") }}</p>
        <button v-for="d in here?.dirs || []" :key="d.path" type="button" role="listitem" :class="['fp-row', { models: d.models }]"
          :title="d.path" @click="go(d.path)">
          <Glyph name="folder" /><span class="n">{{ d.name }}</span>
          <span v-if="d.models && !plain" class="fp-tag">{{ t("✓ 有 ComfyUI 模型") }}</span>
        </button>
        <p v-if="here?.more" class="hint fp-empty">{{ t("文件夹太多，只列出了一部分：可以在上面直接输入路径。") }}</p>
      </div>
      <div class="fp-foot">
        <label class="check"><input v-model="hidden" type="checkbox" @change="go(here ? here.path : null)" />{{ t("显示隐藏的文件夹") }}</label>
        <span v-if="plain" class="hint">{{ t("打开要用的文件夹再选；也可以选一个空文件夹") }}</span>
        <span v-else-if="here?.models" class="fp-ok">{{ t("✓ 这个文件夹可以用") }}</span>
        <span v-else-if="marked" class="hint">{{ t("打开带 ✓ 的文件夹，或者直接选它") }}</span>
        <span v-else class="hint">{{ t("找到 ComfyUI 的文件夹（或者它里面的 models）再选") }}</span>
        <button :class="['btn', { go: here?.models && !plain }]" type="button" :disabled="!here || !here.path || busy" @click="choose">{{ t("选这个文件夹") }}</button>
      </div>
    </div>
  </AppDialog>
</template>

<style scoped>
.fp { display: flex; flex-direction: column; gap: 10px; min-width: min(640px, 84vw); }
.fp-places { display: flex; flex-wrap: wrap; gap: 6px; }
.fp-places .on { background: var(--raised); color: var(--paper); }
.fp-bar { display: flex; gap: 8px; }
.fp-bar input { flex: 1; min-width: 0; font-family: var(--mono); font-size: 12.5px; }
.fp-bar .glyph { width: 15px; height: 15px; }
.fp-list { height: min(46vh, 420px); overflow: auto; border: 1px solid var(--rule-soft); border-radius: var(--radius-m);
  background: var(--well); padding: 4px; display: flex; flex-direction: column; }
.fp-row { display: flex; align-items: center; gap: 9px; width: 100%; text-align: left; padding: 6px 9px; border: 0;
  border-radius: var(--radius-s); background: none; color: var(--paper); font: inherit; font-size: 13px; cursor: pointer; }
.fp-row:hover, .fp-row:focus-visible { background: var(--hover); }
.fp-row .glyph { width: 16px; height: 16px; color: var(--dim); }
.fp-row.models .glyph { color: var(--ok); }
.fp-row .n { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-tag { font-size: 11.5px; color: var(--ok); flex: none; }
.fp-empty { padding: 10px; margin: 0; }
.fp-foot { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.fp-foot .hint, .fp-ok { flex: 1; font-size: 12.5px; }
.fp-ok { color: var(--ok); }
</style>
