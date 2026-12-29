<script setup lang="ts">
// 演员 / 场景 / 道具 pages: click a card to edit it; × deletes it; drag to reorder; 导出 / 导入 move cards
// between workbenches as a zip (library.json + their pictures and sounds).
import { ask } from "../dialogs/confirm";
import { ref } from "vue";
import BusyButton from "../components/BusyButton.vue";
import RemoveButton from "../components/RemoveButton.vue";
import { editEntry } from "../dialogs/entries";
import { vSortable } from "../directives/sortable";
import { api, download, errText, upload } from "../lib/api";
import { moveItem } from "../lib/format";
import { t } from "../lib/i18n";
import { KIND, LIB_KINDS, counts } from "../lib/kinds";
import { toast } from "../lib/toast";
import type { Entry, LibKind, Library } from "../lib/types";

const props = defineProps<{ kind: LibKind }>();
const K = KIND[props.kind];
const list = ref<Entry[]>([]);
const loaded = ref(false);

function replace(saved: Entry) {
  const i = list.value.findIndex((x) => x.id === saved.id);
  if (i >= 0) list.value[i] = { ...list.value[i], ...saved };
}
const coverOf = (e: Entry) => e.items.find((it) => it.type === "image");
const open = (e: Entry) => editEntry(props.kind, e, replace);

async function create() {
  const e = await api<Entry>(`api/library/${props.kind}`, { body: { name: K.fresh, note: "", items: [] } });
  list.value.push({ ...e, used: 0 });
  editEntry(props.kind, e, replace);
}

async function remove(e: Entry) {
  const warn = e.used ? t("\n导演台里有 {used} 个镜头勾选了它，删除后这些镜头不再参考它。", { used: e.used }) : "";
  if (!(await ask(t("删除{name}「{name2}」？上传的图片和声音仍留在「素材」里。{warn}", { name: K.name, name2: e.name, warn }), t("删除")))) return;
  try {
    await api(`api/library/${props.kind}/${e.id}`, { method: "DELETE" });
    list.value = list.value.filter((x) => x.id !== e.id);
  } catch (err) { toast(errText(err), true); }
}

async function move(from: number, to: number) {
  if (!moveItem(list.value, from, to)) return;
  try { await api(`api/library/${props.kind}/order`, { body: { ids: list.value.map((x) => x.id) } }); }
  catch (err) { toast(errText(err), true); }
}

// ------------------------------------------------------------------ 导出 / 导入
const exportAll = () => download(`api/library/${props.kind}/export`);
const zipIn = ref<HTMLInputElement>();
const importing = ref("");
async function importZip() {
  const file = zipIn.value?.files?.[0];
  if (zipIn.value) zipIn.value.value = "";
  if (!file) return;
  importing.value = t("导入中…");
  try {
    const r = await upload<{ added: Record<string, number>; skipped: number; problems: string[] }>(file,
      (p) => { importing.value = p < 1 ? t("上传 {p}%", { p: Math.round(p * 100) }) : t("导入中…"); }, "api/library/import");
    const parts = LIB_KINDS.filter((k) => r.added[k]).map((k) => t("{n} 个{name}", { n: r.added[k], name: KIND[k].name }));
    let msg = parts.length ? t("导入了 {list}", { list: parts.join(t("、")) }) : t("没有新的卡片");
    if (r.skipped) msg += t("；{n} 张已经有了，没有重复导入", { n: r.skipped });
    if (r.problems.length) msg += t("；有问题：{list}", { list: r.problems.slice(0, 3).join(t("；")) + (r.problems.length > 3 ? "…" : "") });
    toast(msg, r.problems.length > 0);
    await load();
  } catch (err) { toast(errText(err), true); }
  importing.value = "";
}

async function load() {
  try { list.value = (await api<Library>("api/library"))[props.kind]; } catch (err) { toast(errText(err), true); }
}
await load();
loaded.value = true;
</script>

<template>
  <div class="page entries-page">
    <div class="page-head">
      <h1>{{ K.name }}</h1>
      <span class="hint">{{ list.length ? t("{n} 个", { n: list.length }) : "" }}</span>
      <button class="btn" type="button" :disabled="!!importing" :title="t('导入别处导出的卡片（.zip）')" @click="zipIn!.click()">{{ importing || t("导入") }}</button>
      <button class="btn" type="button" :disabled="!list.length" :title="t('把这一页的卡片连同图片和声音打包成 .zip')" @click="exportAll">{{ t("导出全部") }}</button>
      <input ref="zipIn" type="file" accept=".zip,application/zip" hidden @change="importZip" />
      <BusyButton class="btn go" :busy-label="t('创建中…')" :run="create">{{ K.add }}</BusyButton>
    </div>
    <p class="hint" style="margin: 0; max-width: 72ch">{{ K.intro }}</p>
    <div class="grid entries">
      <p v-if="!list.length" class="empty-note" style="grid-column: 1/-1">
        {{ t("还没有{name}。点「新建{name}」，放上图片{v}。", { name: K.name, v: K.audio ? t("和声音") : "" }) }}</p>
      <div v-for="(e, i) in list" :key="e.id" v-sortable="{ group: `lib-${kind}`, index: i, count: list.length, onMove: move }"
        class="cell entry" tabindex="0" role="button" :aria-label="t('编辑{name}「{name2}」', { name: K.name, name2: e.name })"
        @click="(ev: MouseEvent) => { if (!(ev.target as HTMLElement).closest('.remove')) open(e); }"
        @keydown.self.enter.space.prevent="open(e)">
        <div :class="['frame', { audio: !coverOf(e) }]">
          <img v-if="coverOf(e)" :src="coverOf(e)!.url" :alt="e.name" loading="lazy" />
          <span v-else class="note">{{ e.items.length ? "♪" : t("＋") }}</span>
          <span v-if="coverOf(e) && e.items.some((it) => it.type === 'audio')" class="badge">{{ t("♪ 有声音") }}</span>
        </div>
        <div class="cap"><span class="t">{{ e.name }}</span>
          <span class="m"><span>{{ counts(e) }}</span><span v-if="e.used">{{ t("用在 {used} 个镜头", { used: e.used }) }}</span></span></div>
        <RemoveButton :label="t('{name}「{name2}」', { name: K.name, name2: e.name })" @remove="remove(e)" />
      </div>
    </div>
  </div>
</template>
