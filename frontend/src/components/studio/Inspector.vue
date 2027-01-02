<script setup lang="ts">
// The selected shot: title, length, what happens, dialogue, who / what appears (出场), how it follows the
// shot before, its prompt, render / import, and its takes.
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import AdvancedSettings from "../AdvancedSettings.vue";
import BusyButton from "../BusyButton.vue";
import TakeList from "../TakeList.vue";
import { LINK_NAME, MAX_AUDIOS, MAX_PICS, ROLE, useStudio } from "../../composables/studio";
import { chooseItems } from "../../dialogs/entries";
import { editPrompt, pickExisting } from "../../dialogs/open";
import { compact, type Adv } from "../../lib/advanced";
import { api, errText, runTask, upload } from "../../lib/api";
import { framesFor, srcUrl, timecode, two } from "../../lib/format";
import { t, tr } from "../../lib/i18n";
import { KIND, LIB_KINDS } from "../../lib/kinds";
import { items, menu, popMenu } from "../../lib/popmenu";
import { toast } from "../../lib/toast";
import { useJobs } from "../../stores/jobs";
import type { Entry, Job, LibKind, Media, Shot } from "../../lib/types";
import { renderShots } from "./actions";
import Glyph from "../Glyph.vue";
import ShotKeys from "./ShotKeys.vue";
import ShotSketch from "./ShotSketch.vue";
import DubShot from "../../dialogs/DubShot.vue";
import { openDialog } from "../../lib/dialogs";

const s = useStudio();
const { doc } = s;
const shot = s.shot;
const i = computed(() => s.shotIndex(s.sel.value));
const LINK_HINT: Record<string, string> = { cut: t("换一个角度或场景，直接切过去。"),
  chain: t("从上一镜选中那条的最后一帧继续拍，画面接得上，动作和声音重新开始。"),
  extend: t("把上一镜最后 1.6 秒的画面和声音锁住接着拍，动作、运镜和声音都连着，像一个长镜头。") };

// ---------------------------------------------------------------- 出场: tick entries; click a tile to choose its files
const refOf = (x: Shot, id: string) => (x.refs || []).find((r) => r.id === id);
function setItems(x: Shot, e: Entry, ids: string[]) {
  x.refs = x.refs || [];
  const r = refOf(x, e.id);
  if (!ids.length) x.refs = x.refs.filter((y) => y.id !== e.id);
  else if (r) r.items = ids;
  else x.refs.push({ id: e.id, items: ids });
}
const defaults = (e: Entry) => [e.items.find((it) => it.type === "image"), e.items.find((it) => it.type === "audio")]
  .filter(Boolean).map((it) => it!.id);
function tick(k: LibKind, x: Shot, e: Entry) {
  if (refOf(x, e.id)) setItems(x, e, []);
  else if (defaults(e).length) setItems(x, e, defaults(e));
  else toast(t("「{name}」还没有文件，去「{v}」页面添加", { name: e.name, v: KIND[k].name }), true);
}
async function choose(k: LibKind, x: Shot, e: Entry) {
  const r = refOf(x, e.id);
  const ids = await chooseItems(k, e, r ? r.items : defaults(e));
  if (ids) setItems(x, e, ids);
}
// counts against what one shot can take
const usage = computed(() => {
  const x = shot.value;
  let pics = 0, snds = 0;
  if (!x) return { pics, snds };
  for (const id of x.cards) { const c = s.cardById(id); if (c && c.role !== "music") { if (c.type === "image") pics++; else snds++; } }
  for (const r of x.refs || []) {
    const [, e] = s.entryOf(r.id);
    if (!e) continue;
    for (const it of e.items) if (r.items.includes(it.id)) { if (it.type === "image") pics++; else snds++; }
  }
  return { pics, snds };
});
// frames in between share the picture slots with the cast (无缝续拍 sends no keyframes)
const midKeys = computed(() => (shot.value && shot.value.link !== "extend" ? (shot.value.keys || []).filter((k) => k.pos === "mid").length : 0));
const sketch = computed(() => (shot.value?.board ? 1 : 0)); // so does the shot's 分镜草稿
const sent = computed(() => usage.value.pics + sketch.value + midKeys.value);
const over = computed(() => sent.value > MAX_PICS || usage.value.snds > MAX_AUDIOS);
const groups = computed(() => LIB_KINDS.filter((k) => s.castOf(k).length));
const own = computed(() => doc.cards.filter((c) => c.role !== "music"));
function tile(x: Shot, e: Entry) {
  const r = refOf(x, e.id);
  const used = r ? e.items.filter((it) => r.items.includes(it.id)) : [];
  const cover = used.find((it) => it.type === "image") || e.items.find((it) => it.type === "image");
  const more = r && used.length ? `${used.length}/${e.items.length}` : e.items.length > 1 ? t("{n} 个", { n: e.items.length }) : "";
  return { on: !!r, cover, more };
}
function toggleCard(x: Shot, id: string) { x.cards = x.cards.includes(id) ? x.cards.filter((y) => y !== id) : [...x.cards, id]; }

// ---------------------------------------------------------------- 高级设置: kept with the shot, only what is set
const dials = ref<string[]>([]);
useJobs().recipes().then((r) => { dials.value = r.dials || []; }).catch(() => {});
// what the shot will be rendered as (the server decides the same way), for the defaults shown
const recipe = computed(() => {
  const x = shot.value;
  if (!x || usage.value.pics || usage.value.snds || sketch.value || midKeys.value) return "ref";
  if (x.link === "chain" || (x.link === "cut" && (x.keys || []).some((k) => k.pos === "first"))) return "i2v";
  return "t2v";
});
function patchAdv(p: Adv) { if (shot.value) shot.value.adv = compact({ ...shot.value.adv, ...p }); }
function advToAll() {
  const { seed: _own, ...rest } = shot.value!.adv || {};
  for (const x of doc.shots) if (x.id !== shot.value!.id) x.adv = compact(JSON.parse(JSON.stringify({ ...rest, seed: x.adv?.seed })));
  toast(t("已用到全部 {n} 个镜头（种子各用各的）", { n: doc.shots.length }));
}

// ---------------------------------------------------------------- prompt, render, import
async function writePrompt(label: (v: string) => void) {
  const x = shot.value!;
  await s.pickLook((secs) => label(t("AI 正在选画风… {v} 秒", { v: Math.round(secs) })));
  await s.flush();
  const res = await runTask<{ prompt: string; problems: string[] }>(api(`api/projects/${s.pid}/shots/${x.id}/prompt`, { body: {} }),
    (secs) => label(t("AI 正在写… {v} 秒", { v: Math.round(secs) })));
  x.prompt = res.prompt;
  toast(res.problems.length ? t("写好了，格式提示：") + res.problems.map((p) => tr(p)).join(t("；")) : t("写好了，渲染时会用这版"));
}
// the box: the shot's own prompt, else the one the AI wrote for the latest render. That one is only shown (the
// next render writes a new one, so changes to 画面 count) until it is edited or kept with 「固定这版」.
const emptied = ref(false); // emptied by hand: it does not refill under the cursor
const written = computed(() => (shot.value && !shot.value.prompt ? s.autoPrompt(shot.value) : ""));
const promptText = computed(() => shot.value?.prompt || (emptied.value ? "" : written.value));
function typePrompt(e: Event) {
  const v = (e.target as HTMLTextAreaElement).value;
  emptied.value = !v;
  shot.value!.prompt = v;
}
watch(() => s.sel.value, () => { emptied.value = false; });
async function openPrompt() {
  const x = shot.value!;
  const text = await editPrompt(promptText.value);
  if (text !== undefined) x.prompt = text;
}
const shotFileIn = ref<HTMLInputElement>();
const importing = ref<string | null>(null);
function importMenu(ev: MouseEvent) {
  const x = shot.value!;
  popMenu(ev.currentTarget as HTMLElement, items([
    [t("上传视频文件…"), () => shotFileIn.value!.click()],
    [t("从作品或素材选…"), async () => {
      const [it] = await pickExisting({ title: t("选一段视频作为这一镜"), kinds: ["video"], room: 1 });
      if (it) importTake(x, it.ref);
    }]]));
}
// 导入视频: a finished video becomes a take of this shot and is chosen right away (合成、接上一镜 use it)
async function importFile() {
  const f = shotFileIn.value!.files?.[0];
  shotFileIn.value!.value = "";
  if (!f) return;
  const x = shot.value!;
  importing.value = t("上传中…");
  try {
    const m = await upload<Media>(f);
    if (m.kind !== "video") throw new Error(t("只能导入视频"));
    await importTake(x, m.ref);
  } catch (e) { toast(errText(e), true); }
  finally { importing.value = null; }
}
async function importTake(x: Shot, ref: string) {
  await s.flush();
  importing.value = t("导入中…");
  try {
    const job = await api<Job>(`api/projects/${s.pid}/shots/${x.id}/import`, { body: { ref } });
    x.chosen = job.id;
    if (job.duration) x.seconds = Math.min(20, Math.max(1, Math.round(job.duration * 10) / 10));
    await s.refresh();
    toast(t("已导入，并选作这一镜"));
  } catch (e) { toast(errText(e), true); }
  finally { importing.value = null; }
}
// ---------------------------------------------------------------- the drawer: fold back to the storyboard, step on
const hasNext = computed(() => i.value >= 0 && i.value < doc.shots.length - 1);
function prev() { if (i.value > 0) s.openShot(doc.shots[i.value - 1].id); }
function next() { if (hasNext.value) s.openShot(doc.shots[i.value + 1].id); }
function fold() {
  s.drawer.value = false;
  requestAnimationFrame(() => (document.querySelector(".strip .shot.on") as HTMLElement | null)?.focus());
}
// another shot starts at the top of the drawer
const box = ref<HTMLElement>();
watch(() => s.sel.value, () => { if (box.value) box.value.scrollTop = 0; });
// Esc folds the drawer, except while typing, in a dialog or with a menu open
function esc(e: KeyboardEvent) {
  if (e.key !== "Escape" || !s.drawer.value || e.defaultPrevented || menu.value || document.querySelector("dialog[open]")) return;
  if ((e.target as HTMLElement).closest?.("textarea, input, select")) return;
  fold();
}
onMounted(() => window.addEventListener("keydown", esc));
onBeforeUnmount(() => window.removeEventListener("keydown", esc));
const chosenId = computed(() => (shot.value ? s.currentTake(shot.value)?.id : null));
// 续拍: this take becomes the shot's choice and a 无缝续拍 shot goes right after it; 重新配音: another take here
function extendFrom(j: Job) {
  const at = i.value, x = shot.value;
  if (!x) return;
  x.chosen = j.id;
  const after = doc.shots[at + 1];
  s.addShot(at, "extend");
  toast(after && after.link !== "cut"
    ? t("第 {n} 镜后面加了一个无缝续拍的镜头。原来的下一镜现在接在这个新镜头后面。", { n: at + 1 })
    : t("第 {n} 镜后面加了一个无缝续拍的镜头：写好接下来发生什么，再渲染。", { n: at + 1 }));
}
async function dubTake(j: Job) {
  const x = shot.value;
  if (!x) return;
  await s.flush();
  const idea = [x.dialogue ? t("台词（原话）：") + x.dialogue : "", x.text ? t("画面：") + x.text : ""].filter(Boolean).join("\n");
  const n = await openDialog<number>(DubShot, { pid: s.pid, sid: x.id, job: j, idea });
  if (n) { s.refresh(); toast(t("正在配音，配好后出现在这一镜的候选里")); }
}
const takeCtx = computed(() => ({ chosenId: chosenId.value, compact: false, onChoose: (j: Job) => { if (shot.value) shot.value.chosen = j.id; },
  onExtend: extendFrom, onDub: dubTake }));
</script>

<template>
  <aside ref="box" :class="['inspector', { open: s.drawer.value }]" :inert="!s.drawer.value || undefined" :aria-hidden="s.drawer.value ? undefined : 'true'"
>
    <template v-if="shot">
      <div class="drawer-head">
        <button class="btn ghost icon fold" type="button" :title="t('收起，回到全部镜头')" :aria-label="t('收起，回到全部镜头')" @click="fold"><Glyph name="forward" /></button>
        <span class="num">{{ two(i + 1) }}</span><input v-model="shot.title" :placeholder="t('镜头标题')" :aria-label="t('镜头标题')" />
        <span class="of">{{ t("共 {n} 镜", { n: doc.shots.length }) }}</span>
        <div class="steps">
          <button class="btn" type="button" :title="t('在最后加一个镜头')" @click="s.addShot()">{{ t("增加镜头") }}</button>
          <button class="btn" type="button" :disabled="i <= 0" @click="prev">{{ t("上一镜头") }}</button>
          <button class="btn" type="button" :disabled="!hasNext" @click="next">{{ t("下一镜头") }}</button>
        </div>
      </div>
      <div class="drawer-cols">
        <div class="drawer-main">
          <div class="field"><label>{{ t("时长") }}</label>
            <div class="duration">
              <input v-model.number="shot.seconds" type="range" min="2" max="15" step="0.5" :aria-label="t('镜头时长')" style="flex: 1; accent-color: var(--marker)" />
              <span class="tc" style="font-size: 22px">{{ timecode(framesFor(shot.seconds) / 24) }}</span>
            </div></div>
          <div class="field"><label>{{ t("画面") }}</label>
            <textarea v-model="shot.text" rows="5" :placeholder="t('这一镜发生什么：先写景别（特写/中景/远景），再写动作和方向，最后一句写镜头怎么动。')"></textarea></div>
          <div class="field"><label>{{ t("台词") }}</label>
            <textarea v-model="shot.dialogue" rows="2" :placeholder="t('台词（可选），例如  小雨: 停了。')"></textarea></div>
          <div class="field">
            <div class="block-head"><label class="label" style="flex: 1">{{ t("出场") }}</label>
              <span :class="['hint', { warn: over }]" :title="over ? t('超出了一个镜头能参考的数量，点开出场的卡片少选几个') : ''">
                {{ t("参考图 {pics}/{MAX_PICS} · 声音 {snds}/{MAX_AUDIOS}", { pics: sent, MAX_PICS, snds: usage.snds, MAX_AUDIOS }) }}</span></div>
            <p v-if="!groups.length && !own.length" class="hint" style="margin: 0">{{ t("先在左边「本片素材」里点 + 导入演员、场景、道具，这里就能勾选。") }}</p>
            <div class="cast-pick">
              <div v-for="k in groups" :key="k" class="cast-group">
                <div class="cast-group-head"><b>{{ KIND[k].name }}</b></div>
                <div class="cast-tiles">
                  <div v-for="e in s.castOf(k)" :key="e.id" :class="['cast-tile', { on: tile(shot, e).on }]" tabindex="0" role="button"
                    :title="t('点开挑这一镜用哪些图和声音')" @click="choose(k, shot, e)" @keydown.self.enter.space.prevent="choose(k, shot, e)">
                    <div :class="['frame', { audio: !tile(shot, e).cover }]">
                      <img v-if="tile(shot, e).cover" :src="tile(shot, e).cover!.url" alt="" /><span v-else>♪</span></div>
                    <button class="pick" type="button" role="checkbox" :aria-checked="tile(shot, e).on ? 'true' : 'false'"
                      :aria-label="t('{v}勾选{v2}「{name}」', { v: tile(shot, e).on ? t('取消') : '', v2: KIND[k].name, name: e.name })"
                      :title="tile(shot, e).on ? t('不出场') : t('出场（默认用第一张图）')" @click.stop="tick(k, shot, e)"></button>
                    <span class="n">{{ e.name }}</span><span v-if="tile(shot, e).more" class="k">{{ tile(shot, e).more }}</span>
                  </div>
                </div>
              </div>
              <div v-if="own.length" class="cast-group">
                <div class="cast-group-head"><b>{{ t("其他") }}</b></div>
                <div class="chips">
                  <button v-for="c in own" :key="c.id" :class="['chip', { on: shot.cards.includes(c.id) }]" type="button"
                    :aria-pressed="shot.cards.includes(c.id)" @click="toggleCard(shot, c.id)">
                    <img v-if="c.type === 'image'" :src="c.url || srcUrl(c.src)" alt="" /><span v-else class="ico">♪</span>{{ `${c.name} · ${ROLE[c.role] || c.role}` }}</button>
                </div>
              </div>
              <ShotSketch :key="shot.id" :shot="shot" />
            </div>
            <span v-if="shot.board" class="hint">{{ t("这一镜照草稿的构图、站位和动作来拍，草稿的线条不会出现在画面里。画了几格，就在这一镜里切换几次，每格大约要 2 秒。「画面」里写清楚火柴人是谁，几格就按格写。") }}</span>
          </div>
          <div class="field"><label>{{ t("和上一镜的关系") }}</label>
            <div class="seg">
              <button v-for="(label, v) in LINK_NAME" :key="v" type="button" :class="{ on: shot.link === v }" :disabled="i === 0 && v !== 'cut'"
                @click="shot.link = v as Shot['link']">{{ label }}</button>
            </div>
            <span class="hint">{{ LINK_HINT[shot.link] || "" }}</span></div>
          <ShotKeys :key="shot.id" :pics="usage.pics" :sketch="sketch" />
        </div>
        <div class="drawer-side">
          <div class="field">
            <div class="block-head"><label class="label" style="flex: 1">{{ t("提示词") }}</label>
              <BusyButton class="btn small" :busy-label="t('AI 正在写…')" :run="writePrompt">{{ t("AI 先写出来") }}</BusyButton>
              <button class="btn small" type="button" :title="t('放大编辑，可以翻译成自己的语言来改')" @click="openPrompt">{{ t("编辑") }}</button>
              <button v-if="written" class="btn small ghost" type="button" :title="t('以后渲染都用这一版，不再重新写')" @click="shot.prompt = written">{{ t("固定这版") }}</button>
              <button v-if="shot.prompt" class="btn small ghost" @click="shot.prompt = ''">{{ t("改回自动") }}</button></div>
            <textarea :value="promptText" class="code" rows="8" spellcheck="false" :aria-label="t('提示词')" @input="typePrompt" @blur="emptied = false"
              :placeholder="t('留空：渲染时 AI 会根据画面描述和出场卡片自动写，写好后显示在这里；每次渲染都会重新写一版。\n想先看提示词，就点「AI 先写出来」。')"></textarea>
            <span v-if="written && promptText" class="hint">{{ t("AI 上次渲染时自动写的。再渲染会重新写一版；修改它，或点「固定这版」，以后就用这版。") }}</span>
          </div>
          <AdvancedSettings :adv="shot.adv || {}" :recipe="recipe" :dials="dials" @patch="patchAdv">
            <template #actions><button v-if="doc.shots.length > 1" class="btn small" type="button" :title="t('其他镜头的高级设置会改成和这一镜一样')" @click="advToAll">{{ t("用到所有镜头") }}</button></template>
          </AdvancedSettings>
          <div class="btn-row">
            <BusyButton class="btn go" :busy-label="t('提交中…')" :run="() => renderShots(s, [shot!.id], 1)">{{ t("渲染这一镜") }}</BusyButton>
            <BusyButton class="btn" :busy-label="t('提交中…')" :run="() => renderShots(s, [shot!.id], 2)">{{ t("再抽 2 条") }}</BusyButton>
            <button class="btn" :disabled="!!importing" :title="t('用一段做好的视频当这一镜，不用渲染')" @click="importMenu">
              <template v-if="importing"><i class="spin"></i>{{ importing }}</template><template v-else>{{ t("导入视频") }}</template></button>
            <input ref="shotFileIn" type="file" hidden accept="video/mp4,video/quicktime,video/webm" @change="importFile" />
          </div>
          <div class="block"><h2>{{ t("这一镜的候选") }}</h2>
            <TakeList :jobs="s.shotJobs(shot.id)" :ctx="takeCtx" :empty="t('还没有渲染。点「渲染这一镜」，或者「导入视频」。')" /></div>
        </div>
      </div>
    </template>
  </aside>
</template>
