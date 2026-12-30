<script setup lang="ts">
// 本片素材: a file tree. 演员 / 场景 / 道具 hold entries imported from the shared library (only those can be
// ticked in a shot's 出场); 其他 holds the film's own files: 配乐、画风参考、音效参考.
import { ask } from "../../dialogs/confirm";
import { reactive, ref } from "vue";
import { AUDIO_ROLES, ROLE, useStudio } from "../../composables/studio";
import Glyph from "../Glyph.vue";
import { editEntry } from "../../dialogs/entries";
import { pickExisting, viewMaterial } from "../../dialogs/open";
import { vSortable } from "../../directives/sortable";
import { api, errText, upload } from "../../lib/api";
import { openDialog } from "../../lib/dialogs";
import { moveItem, srcUrl, uid } from "../../lib/format";
import { t } from "../../lib/i18n";
import { KIND, LIB_KINDS } from "../../lib/kinds";
import { items, popMenu } from "../../lib/popmenu";
import { toast } from "../../lib/toast";
import type { Card, Entry, LibKind, Media } from "../../lib/types";
import EditCard from "./EditCard.vue";
import ImportEntries from "./ImportEntries.vue";

const s = useStudio();
const { doc, lib } = s;
type Group = LibKind | "other";
const GROUPS: Group[] = [...LIB_KINDS, "other"];
const GROUP_NAME: Record<Group, string> = { actor: t("演员"), scene: t("场景"), prop: t("道具"), other: t("其他") };
const ICON = { edit: '<path d="M10.5 2.5l3 3L6 13H3v-3z"/>', remove: '<path d="M4 4l8 8M12 4l-8 8"/>', plus: '<path d="M8 3v10M3 8h10"/>' };
const svg = (paths: string) => `<svg viewBox="0 0 16 16" aria-hidden="true">${paths}</svg>`;

const treeOpen = reactive<Record<string, boolean>>((() => { try { return JSON.parse(localStorage.getItem("tela.castTree") || "null") || {}; } catch { return {}; } })());
const groupOpen = (g: Group) => treeOpen[g] !== false;
function toggleGroup(g: Group) {
  treeOpen[g] = !groupOpen(g);
  localStorage.setItem("tela.castTree", JSON.stringify(treeOpen));
}
const entryOpen = reactive(new Set<string>());
const groupList = (g: Group) => (g === "other" ? doc.cards : s.castOf(g));
const coverOf = (e: Entry) => e.items.find((it) => it.type === "image");
const cardUrl = (c: Card) => c.url || srcUrl(c.src);

// ---------------------------------------------------------------- keyboard: ↑ ↓ move, → ← open / close, Enter / Space act
const tree = ref<HTMLElement>();
function keys(e: KeyboardEvent) {
  const row = e.target as HTMLElement;
  if (e.altKey || !row.classList || !row.classList.contains("tree-row")) return;
  const rows = [...tree.value!.querySelectorAll<HTMLElement>(".tree-row")];
  const i = rows.indexOf(row);
  const exp = row.getAttribute("aria-expanded");
  if (e.key === "ArrowDown") rows[i + 1]?.focus();
  else if (e.key === "ArrowUp") rows[i - 1]?.focus();
  else if (e.key === "ArrowRight" && exp === "false") row.click();
  else if (e.key === "ArrowLeft" && exp === "true") row.click();
  else if (e.key === "Enter" || e.key === " ") row.click();
  else return;
  e.preventDefault();
}

// ---------------------------------------------------------------- the + menu
const fileIn = ref<HTMLInputElement>();
function addMenu(g: Group, ev: MouseEvent) {
  popMenu(ev.currentTarget as HTMLElement, g === "other"
    ? items([[t("上传文件…"), () => fileIn.value!.click()], [t("从已有素材选…"), pickCards]])
    : items([[t("从资料库导入…"), () => importEntries(g)], [KIND[g].add, () => createEntry(g)]]));
}
async function onFiles() {
  for (const f of Array.from(fileIn.value!.files || [])) {
    try {
      const m = await upload<Media>(f);
      if (m.kind === "video") throw new Error(t("「其他」只收图片或音频"));
      doc.cards.push({ id: uid(), type: m.kind, src: m.ref, url: m.url, name: f.name.replace(/\.[^.]+$/, "").slice(0, 12),
        role: m.kind === "audio" ? "music" : "style", note: "" });
      treeOpen.other = true;
    } catch (e) { toast(errText(e), true); }
  }
  fileIn.value!.value = "";
}
// 从已有选: a picture or sound uploaded before, or a generated picture
async function pickCards() {
  const list = await pickExisting({ title: t("选配乐、画风参考或音效"), kinds: ["image", "audio"], room: 20 });
  for (const it of list) {
    const isAudio = it.kind === "audio";
    const name = it.from === "upload" ? it.name.replace(/\.[^.]+$/, "").slice(0, 12) : t("新素材");
    doc.cards.push({ id: uid(), type: it.kind as "image" | "audio", src: it.ref, url: it.url, name, role: isAudio ? "music" : "style", note: "" });
  }
  if (list.length) treeOpen.other = true;
}
async function importEntries(k: LibKind) {
  const ids = await openDialog<string[] | "new">(ImportEntries, { kind: k, entries: lib[k], have: doc.cast[k] || [] });
  if (ids === "new") { createEntry(k); return; }
  if (!ids || !ids.length) return;
  (doc.cast[k] ||= []).push(...ids);
  treeOpen[k] = true;
  toast(t("已导入 {n} 个{name}", { n: ids.length, name: KIND[k].name }));
}
async function createEntry(k: LibKind) {
  try {
    const e = await api<Entry>(`api/library/${k}`, { body: { name: KIND[k].fresh, note: "", items: [] } });
    lib[k].push({ ...e, used: 0 });
    (doc.cast[k] ||= []).push(e.id);
    treeOpen[k] = true;
    editLib(k, lib[k][lib[k].length - 1]);
  } catch (err) { toast(errText(err), true); }
}
function editLib(k: LibKind, e: Entry) {
  editEntry(k, e, (saved) => {
    const i = lib[k].findIndex((x) => x.id === saved.id);
    if (i >= 0) lib[k][i] = { ...lib[k][i], ...saved };
  });
}
function entryClick(k: LibKind, e: Entry, ev: MouseEvent) {
  if ((ev.target as HTMLElement).closest(".tree-act")) return;
  if (!e.items.length) { editLib(k, e); return; }
  if (entryOpen.has(e.id)) entryOpen.delete(e.id); else entryOpen.add(e.id);
}
async function removeFromFilm(k: LibKind, e: Entry) {
  const n = s.shotsUsing(e.id);
  if (n && !(await ask(t("把「{name}」移出本片？有 {n} 个镜头勾选了它，这些镜头会不再参考它。\n资料库里的{v}本身不会删除。", { name: e.name, n, v: KIND[k].name }), t("移出")))) return;
  doc.cast[k] = (doc.cast[k] || []).filter((id) => id !== e.id);
  doc.shots.forEach((x) => { x.refs = (x.refs || []).filter((r) => r.id !== e.id); });
}
async function removeCard(c: Card) {
  const n = doc.shots.filter((x) => x.cards.includes(c.id)).length;
  if (!(await ask(t("删除「{name}」？", { name: c.name }) + (n ? t("\n有 {n} 个镜头用到它，会一起去掉。", { n }) : "") + t("\n文件本身仍留在「素材」里。"), t("删除")))) return;
  doc.cards = doc.cards.filter((x) => x !== c);
  doc.shots.forEach((x) => { x.cards = x.cards.filter((id) => id !== c.id); });
  if (doc.music.card === c.id) doc.music.card = null;
}
const editCard = (c: Card) => openDialog(EditCard, { card: c, roles: c.type === "audio" ? AUDIO_ROLES : ["style"] });
const moveCast = (k: LibKind) => (from: number, to: number) => { moveItem(doc.cast[k] || [], from, to); };
const moveCard = (from: number, to: number) => { moveItem(doc.cards, from, to); };
</script>

<template>
  <aside :class="['cast', { folded: !s.castOpen.value }]">
    <div class="cast-head">
      <h2 @click="s.castOpen.value || (s.castOpen.value = true)">{{ t("本片素材") }}</h2>
      <button class="btn ghost icon fold" type="button" :aria-expanded="s.castOpen.value ? 'true' : 'false'"
        :title="s.castOpen.value ? t('收起本片素材') : t('展开本片素材')" :aria-label="s.castOpen.value ? t('收起本片素材') : t('展开本片素材')"
        @click="s.castOpen.value = !s.castOpen.value"><Glyph name="sidebar" /></button>
    </div>
    <input ref="fileIn" type="file" hidden multiple accept="image/png,image/jpeg,image/webp,audio/*" @change="onFiles" />
    <div ref="tree" class="tree" role="tree" :aria-label="t('本片素材')" @keydown="keys">
      <div v-for="g in GROUPS" :key="g" class="tree-group">
        <div class="tree-row group" role="treeitem" tabindex="0" :data-key="`g-${g}`" :aria-expanded="groupOpen(g)" style="--lvl: 0" @click="toggleGroup(g)">
          <span class="chev"></span><span class="label">{{ GROUP_NAME[g] }}</span>
          <span v-if="groupList(g).length" class="count">{{ groupList(g).length }}</span>
          <button class="tree-act plus" type="button" aria-haspopup="menu"
            :title="g === 'other' ? t('添加配乐、画风参考或音效') : t('导入或新建{v}', { v: GROUP_NAME[g] })"
            :aria-label="g === 'other' ? t('添加到其他') : t('导入或新建{v}', { v: GROUP_NAME[g] })"
            @click.stop="(ev) => addMenu(g, ev)"><span class="svg" v-html="svg(ICON.plus)"></span></button>
        </div>
        <div v-if="groupOpen(g)" class="tree-children" role="group" style="--lvl: 1">
          <div v-if="!groupList(g).length" class="tree-empty">{{ g === "other" ? t("配乐、画风参考图、音效参考。点 + 添加。")
            : t("还没有{v}。点 + 从资料库导入或新建。", { v: GROUP_NAME[g] }) }}</div>
          <template v-if="g === 'other'">
            <div v-for="(c, i) in doc.cards" :key="c.id" v-sortable="{ group: 'tree-other', index: i, count: doc.cards.length, vertical: true, onMove: moveCard }"
              class="tree-row card-row" role="treeitem" tabindex="0" :data-key="`c-${c.id}`" style="--lvl: 1" :title="c.note || c.name"
              @click="(ev) => { if (!(ev.target as HTMLElement).closest('.tree-act')) editCard(c); }">
              <span class="chev none"></span>
              <img v-if="c.type === 'image'" class="ico" :src="cardUrl(c)" alt="" /><span v-else class="ico">♪</span>
              <span class="label">{{ c.name }}</span><span class="tag">{{ ROLE[c.role] || c.role }}</span>
              <button class="tree-act" type="button" :title="t('删除')" :aria-label="t('删除{name}', { name: c.name })"
                @click.stop="removeCard(c)"><span class="svg" v-html="svg(ICON.remove)"></span></button>
            </div>
          </template>
          <template v-else v-for="(e, i) in s.castOf(g)" :key="e.id">
            <div v-sortable="{ group: `tree-${g}`, index: i, count: s.castOf(g).length, vertical: true, onMove: moveCast(g) }"
              class="tree-row entry" role="treeitem" tabindex="0" :data-key="`e-${e.id}`" style="--lvl: 1" :title="e.note || e.name"
              :aria-expanded="e.items.length ? entryOpen.has(e.id) : undefined" @click="(ev) => entryClick(g, e, ev)">
              <span :class="['chev', { none: !e.items.length }]"></span>
              <img v-if="coverOf(e)" class="ico" :src="coverOf(e)!.url" alt="" /><span v-else class="ico">♪</span>
              <span class="label">{{ e.name }}</span>
              <span v-if="s.shotsUsing(e.id)" class="count" :title="t('{used} 个镜头用到', { used: s.shotsUsing(e.id) })">{{ s.shotsUsing(e.id) }}</span>
              <button class="tree-act" type="button" :title="t('编辑资料')" :aria-label="t('编辑{name}', { name: e.name })"
                @click.stop="editLib(g, e)"><span class="svg" v-html="svg(ICON.edit)"></span></button>
              <button class="tree-act" type="button" :title="t('移出本片')" :aria-label="t('把{name}移出本片', { name: e.name })"
                @click.stop="removeFromFilm(g, e)"><span class="svg" v-html="svg(ICON.remove)"></span></button>
            </div>
            <template v-if="entryOpen.has(e.id)">
              <div v-for="it in e.items" :key="it.id" class="tree-row item" role="treeitem" tabindex="0" :data-key="`i-${e.id}-${it.id}`"
                style="--lvl: 2" :title="t('点击放大')" @click="viewMaterial(`${e.name}${it.label ? ' · ' + it.label : ''}`, it.url, it.type)">
                <span class="chev none"></span>
                <img v-if="it.type === 'image'" class="ico" :src="it.url" alt="" /><span v-else class="ico">♪</span>
                <span class="label">{{ it.label || (it.type === "image" ? KIND[g].imageLabel : KIND[g].audioLabel) }}</span>
              </div>
            </template>
          </template>
        </div>
      </div>
    </div>
    <p class="hint tree-foot">{{ t("导入到这里的演员、场景、道具，才能在镜头的「出场」里勾选。改动演员资料会同步到所有用到它的短片。") }}</p>
  </aside>
</template>
