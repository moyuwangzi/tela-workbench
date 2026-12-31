<script setup lang="ts">
// 故事: the story in a few sentences, AI 拆分镜 (split it into shots), resolution and the film's look.
import { computed, onMounted, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import SplitPreview from "./SplitPreview.vue";
import { useStudio } from "../../composables/studio";
import { api, errText, runTask } from "../../lib/api";
import { openDialog } from "../../lib/dialogs";
import { uid } from "../../lib/format";
import { t, trDeep } from "../../lib/i18n";
import { toast } from "../../lib/toast";
import type { Shot, Skill } from "../../lib/types";

const s = useStudio();
const { doc } = s;
const total = ref(Math.round(s.totalSeconds.value) || 15);
const count = ref<number | "">("");

// the look the AI plans and writes by; 「补充」 adds the user's own words to it
const skills = ref<Skill[]>([]);
const skill = computed(() => skills.value.find((x) => x.id === doc.skill));
onMounted(async () => {
  try { skills.value = trDeep(await api<Skill[]>("api/skills")); } catch (e) { toast(errText(e), true); }
});

async function split(label: (x: string) => void) {
  if (!doc.story.trim()) { toast(t("先写几句故事"), true); return; }
  await s.flush();
  const res = await runTask<{ shots: Shot[]; logline?: string }>(api(`api/projects/${s.pid}/split`,
    { body: { story: doc.story, total: +total.value, count: count.value === "" ? null : +count.value } }),
    (secs) => label(t("AI 正在拆… {v} 秒", { v: Math.round(secs) })));
  const shots: Shot[] = res.shots.map((x) => ({ ...x, refs: x.refs || [], id: uid(), prompt: "", chosen: null }));
  const mode = await openDialog<"append" | "replace">(SplitPreview, { shots, logline: res.logline, existing: doc.shots.length,
    who: (x: Shot) => [...x.cards.map((id) => (s.cardById(id) || { name: "" }).name),
      ...(x.refs || []).map((r) => (s.entryOf(r.id)[1] || { name: "" }).name)].filter(Boolean).join(t("、")) });
  if (!mode) return;
  if (mode === "replace") doc.shots = shots; else doc.shots.push(...shots);
  if (res.logline) doc.logline = res.logline;
  if (doc.shots[0]) doc.shots[0].link = "cut";
  s.sel.value = shots[0].id;
}
</script>

<template>
  <div class="block">
    <div class="block-head"><h2>{{ t("故事") }}</h2></div>
    <div class="story">
      <textarea v-model="doc.story" rows="3" :placeholder="t('用几句话讲这个故事：谁、想要什么、发生了什么、结果怎样。')"></textarea>
      <div class="side">
        <div class="field"><label>{{ t("总时长（秒）") }}</label><input v-model.number="total" type="number" min="4" max="180" :aria-label="t('总时长（秒）')" /></div>
        <div class="field"><label>{{ t("镜头数") }}</label><input v-model.number="count" type="number" min="1" max="24" :placeholder="t('自动')" :aria-label="t('镜头数')" /></div>
        <BusyButton class="btn go" :busy-label="t('AI 正在拆…')" :run="split">{{ t("AI 拆分镜") }}</BusyButton>
      </div>
    </div>
    <div class="look-row">
      <div class="field res"><label>{{ t("分辨率") }}</label>
        <div class="res-box" aria-live="polite" :title="s.res.value?.title">
          <template v-if="s.res.value"><span class="px">{{ s.res.value.px }}</span><span class="sub">{{ s.res.value.mp }}</span></template>
          <span v-else class="px">…</span>
        </div></div>
      <div class="field look"><label for="film-look">{{ t("整片画风") }}</label>
        <select id="film-look" v-model="doc.skill">
          <option value="">{{ t("不指定") }}</option>
          <option v-for="x in skills" :key="x.id" :value="x.id">{{ x.name }}</option>
        </select></div>
      <div class="field look-more"><label for="film-style">{{ skill ? t("画风补充（可选）") : t("自己描述画风") }}</label>
        <input id="film-style" v-model="doc.style" :placeholder="skill ? t('例如 低饱和、黄昏的暖光') : t('画风：例如 真人电影感、日系动画、3D 卡通…')" /></div>
    </div>
    <p v-if="skill" class="hint look-about">{{ skill.about }} {{ t("AI 拆分镜和写提示词都会按这个画风来。") }}</p>
    <p v-if="doc.logline" class="logline">{{ doc.logline }}</p>
  </div>
</template>
