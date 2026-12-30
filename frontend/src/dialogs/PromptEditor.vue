<script setup lang="ts">
// The prompt, large: the English on the left (what the models get), its translation on the right, to fine-tune
// it in one's own language. ← and → translate with the user's own LLM, only when pressed; a line under each
// side says when it has changes the other side lacks. 保存 hands the English back.
import { computed, onBeforeUnmount, reactive, ref, watch } from "vue";
import AppDialog from "../components/AppDialog.vue";
import Glyph from "../components/Glyph.vue";
import { ask } from "./confirm";
import { api, errText, runTask } from "../lib/api";
import { LANG, LANGS, t } from "../lib/i18n";
import { toast } from "../lib/toast";
import { draftPending, englishPending, losesEnglish, recall, remember, type Draft } from "../lib/translation";

const props = defineProps<{ prompt: string }>();
const emit = defineEmits<{ done: [prompt?: string] }>();

const LANG_KEY = "wb.translate.lang", OWN_KEY = "wb.translate.own";
const targets = LANGS.filter((l) => l.id !== "en"); // the left side is the English
const saved = localStorage.getItem(LANG_KEY) || LANG;
const lang = ref(targets.some((l) => l.id === saved) || saved === "own" ? saved : "own");
const own = ref(localStorage.getItem(OWN_KEY) || "");
const to = computed(() => (lang.value === "own" ? own.value.trim() : lang.value));
watch(lang, (v) => localStorage.setItem(LANG_KEY, v));
watch(own, (v) => localStorage.setItem(OWN_KEY, v.trim()));

const en = ref(props.prompt);
const drafts = reactive<Record<string, Draft>>({}); // one per language, so switching back loses nothing
watch([lang, to], ([l, k], [was, old]) => {
  // the name of the 自定义 language is still being typed: what was written by hand on the right stays there
  const x = l === "own" && was === "own" && old !== undefined ? drafts[old] : undefined;
  if (x && x.text && x.source === null && !drafts[k]?.text) { drafts[k] = x; delete drafts[old!]; }
  drafts[k] ||= recall(k, en.value);
}, { immediate: true, flush: "sync" });
const d = computed(() => drafts[to.value]);

const busy = ref<"" | "there" | "back">("");
const secs = ref(0);
const lost = reactive({ en: [] as string[], other: [] as string[] }); // labels an answer dropped
let closed = false;
onBeforeUnmount(() => { closed = true; });

async function translate(dir: "there" | "back") {
  if (busy.value) return;
  const x = d.value, k = to.value, there = dir === "there";
  if (there && draftPending(x) && !(await ask(t("覆盖右边的译文？\n译文里有还没转成英文的修改，重新翻译会盖掉它们。"), t("覆盖")))) return;
  if (!there && losesEnglish(en.value, x) && !(await ask(t("覆盖左边的英文？\n英文里有译文没有的内容，翻译回来会盖掉它们。"), t("覆盖")))) return;
  busy.value = dir;
  secs.value = 0;
  try {
    const body = there ? { text: en.value, to: k } : { text: x.text, to: "en", reference: x.source || "" };
    const res = await runTask<{ text: string; missing: string[] }>(api("api/translate", { body }), (s) => { secs.value = Math.round(s); });
    if (closed) return;
    if (there) x.text = res.text; else en.value = res.text;
    x.synced = x.text;
    x.source = en.value;
    remember(k, en.value, x.text);
    lost.en = there ? [] : res.missing;
    lost.other = there ? res.missing : [];
  } catch (e) { if (!closed) toast(errText(e), true); }
  finally { busy.value = ""; }
}

const edited = computed(() => Object.values(drafts).some(draftPending));
async function save() {
  if (draftPending(d.value) && !(await ask(t("译文的修改还没转成英文\n保存的是左边的英文，译文里的这些修改不会带过去。"), t("仍然保存")))) return;
  emit("done", en.value);
}
const mayClose = async () => (en.value === props.prompt && !edited.value && !busy.value)
  || ask(t("不保存就关闭？\n这里的修改会丢掉。"), t("不保存"));
</script>

<template>
  <AppDialog :title="t('编辑提示词')" wide :guard="mayClose" @close="emit('done')">
    <template #actions>
      <button class="btn go" type="button" :disabled="!!busy" @click="save">{{ t("保存") }}</button>
    </template>
    <div class="prompt-edit">
      <section>
        <div class="side-head"><label class="label" for="pe-en">{{ t("英文原文") }}</label><span class="hint">{{ t("模型用的是这一份") }}</span></div>
        <textarea id="pe-en" v-model="en" class="code" spellcheck="false" :readonly="!!busy" @input="lost.en = []"></textarea>
        <p class="state" role="status">
          <template v-if="busy === 'back'"><i class="spin"></i>{{ t("正在翻译… {v} 秒", { v: secs }) }}</template>
          <span v-else-if="englishPending(en, d)" class="due">{{ t("未转译，请点击") }}<Glyph name="arrow-right" /></span>
          <span v-else-if="en.trim()" class="ok">{{ t("已转译") }}</span>
          <span v-if="lost.en.length" class="warn">{{ t("检查一下，翻译后少了：{v}", { v: lost.en.join(t("、")) }) }}</span>
        </p>
      </section>
      <div class="swap">
        <button class="btn" type="button" :disabled="!!busy || !d.text.trim()" :title="t('把译文翻译回英文')" :aria-label="t('把译文翻译回英文')"
          @click="translate('back')"><Glyph name="arrow-left" /></button>
        <button class="btn" type="button" :disabled="!!busy || !en.trim() || !to" :title="t('把英文翻译成右边的语言')" :aria-label="t('把英文翻译成右边的语言')"
          @click="translate('there')"><Glyph name="arrow-right" /></button>
      </div>
      <section>
        <div class="side-head"><label class="label" for="pe-lang">{{ t("译文") }}</label>
          <select id="pe-lang" v-model="lang" :disabled="!!busy">
            <option v-for="l in targets" :key="l.id" :value="l.id" :lang="l.locale">{{ l.name }}</option>
            <option value="own">{{ t("自定义") }}</option>
          </select>
          <input v-if="lang === 'own'" v-model="own" type="text" maxlength="40" :disabled="!!busy" :aria-label="t('目标语言')"
            :placeholder="t('例如 日本語')" /></div>
        <textarea v-model="d.text" :aria-label="t('译文')" :readonly="!!busy" :disabled="!to" @input="lost.other = []"
          :placeholder="to ? t('点 → 把左边的英文翻译过来，或者直接在这里写，再点 ← 转成英文。') : t('先在上面填目标语言')"></textarea>
        <p class="state" role="status">
          <template v-if="busy === 'there'"><i class="spin"></i>{{ t("正在翻译… {v} 秒", { v: secs }) }}</template>
          <span v-else-if="draftPending(d)" class="due">{{ t("未转译，请点击") }}<Glyph name="arrow-left" /></span>
          <span v-else-if="d.text.trim() && en !== d.source">{{ t("英文改过了，这份译文是旧的") }}</span>
          <span v-else-if="d.text.trim()" class="ok">{{ t("已转译") }}</span>
          <span v-if="lost.other.length" class="warn">{{ t("检查一下，翻译后少了：{v}", { v: lost.other.join(t("、")) }) }}</span>
        </p>
      </section>
    </div>
  </AppDialog>
</template>
