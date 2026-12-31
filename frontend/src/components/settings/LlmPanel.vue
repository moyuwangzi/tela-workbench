<script setup lang="ts">
// 写提示词的 AI: saved providers, each with its own address, key, model, temperature and length.
import { ask } from "../../dialogs/confirm";
import { computed, nextTick, reactive, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import { forgetEffort } from "../../lib/advanced";
import { api, errText } from "../../lib/api";
import { t, tr } from "../../lib/i18n";
import { toast } from "../../lib/toast";

interface Profile { id: string | null; provider: string; name: string; base_url: string; model: string; temperature: number;
  max_tokens: number; has_api_key: boolean }
interface FormState { name: string; base_url: string; api_key: string; model: string; manual: string; models: string[];
  temperature: number | string; max_tokens: number | string }

const props = defineProps<{ access: Promise<Record<string, string>> }>();
const NEW = "__new", MANUAL = "__manual";
const s = ref<{ profiles: Profile[]; active: string } | null>(null);
const error = ref("");
const cur = ref("");
const llamaUrl = ref("");
const drafts = new Map<string, FormState>(); // unsaved edits per provider, kept while switching back and forth
const f = reactive<FormState>({ name: "", base_url: "", api_key: "", model: "", manual: "", models: [], temperature: 0.7, max_tokens: 12288 });
const modelNote = ref("");
const manualIn = ref<HTMLInputElement>();
const lamp = reactive({ cls: "wait", text: t("检测中…"), note: "", busy: false });

const byId = computed(() => new Map((s.value?.profiles || []).map((p) => [p.id!, p])));
function profileOf(id: string): Profile {
  return id === NEW ? { id: null, provider: "custom", name: "", base_url: "", model: "", temperature: 0.7, max_tokens: 12288, has_api_key: false }
    : byId.value.get(id)!;
}
const p = computed(() => profileOf(cur.value));
const local = computed(() => p.value.provider === "local_llama");
const activeName = computed(() => (byId.value.get(s.value?.active || "") || { name: "" }).name);
const modelValue = () => (f.model === MANUAL ? f.manual.trim() : f.model);
const modelOptions = computed(() => [...new Set([...(f.model && f.model !== MANUAL ? [f.model] : []), ...f.models])]);

function setModels(list: string[], chosen: string) {
  f.models = list;
  f.model = chosen || "";
  f.manual = "";
}
function show(id: string) {
  cur.value = id;
  const pr = profileOf(id), d = drafts.get(id);
  f.name = d?.name ?? pr.name;
  f.base_url = d?.base_url ?? pr.base_url;
  f.api_key = d?.api_key ?? "";
  setModels(d?.models || [], d ? (d.model === MANUAL ? d.manual : d.model) : pr.model);
  f.temperature = d?.temperature ?? pr.temperature;
  f.max_tokens = d?.max_tokens ?? pr.max_tokens;
  modelNote.value = "";
  if (!drafts.get(id)?.models?.length) fetchModels(true);
}
function switchTo(id: string) {
  drafts.set(cur.value, { ...f, models: [...f.models] });
  show(id);
}
async function modelPicked() {
  if (f.model === MANUAL) { await nextTick(); manualIn.value?.focus(); }
}

async function fetchModels(quiet = false) {
  const pr = p.value;
  const body = { id: pr.id, provider: pr.provider, base_url: f.base_url, api_key: f.api_key };
  if (pr.provider !== "local_llama" && !/^https?:\/\//.test(f.base_url.trim())) {
    if (!quiet) toast(t("先填接口地址"), true);
    return;
  }
  if (pr.provider !== "local_llama" && !f.api_key && !pr.has_api_key && quiet) return;
  const want = modelValue();
  modelNote.value = t("正在获取…");
  try {
    const r = await api<{ models: string[] }>("api/settings/llm/models", { body });
    setModels(r.models, want);
    modelNote.value = r.models.length ? t("共 {n} 个模型", { n: r.models.length }) : t("接口没有返回模型列表，可以手动输入");
  } catch (e) {
    modelNote.value = t("没取到模型列表：") + errText(e);
    if (!quiet) toast(errText(e), true);
  }
}

async function load(selectId?: string) {
  forgetEffort(); // another AI has other thinking levels
  try { s.value = await api("api/settings"); error.value = ""; } catch (e) { error.value = errText(e); return; }
  drafts.clear();
  show(selectId && (byId.value.has(selectId) || selectId === NEW) ? selectId : s.value!.active);
  check();
}
async function save() {
  const pr = p.value;
  if (f.model === MANUAL && !f.manual.trim()) { toast(t("填一下模型名，或者选「服务端默认模型」"), true); return; }
  const body = { id: pr.id, provider: pr.provider, model: modelValue(), temperature: +f.temperature, max_tokens: +f.max_tokens,
    ...(pr.provider === "local_llama" ? {} : { name: f.name, base_url: f.base_url, api_key: f.api_key }) };
  const r = await api<{ saved: string; profiles: Profile[] }>("api/settings/llm", { body });
  toast(t("已保存，现在用「{v}」写提示词", { v: r.profiles.find((x) => x.id === r.saved)!.name }));
  load(r.saved);
}
async function clearKey() {
  const pr = p.value;
  try {
    await api("api/settings/llm", { body: { id: pr.id, provider: pr.provider, clear_api_key: true, activate: false } });
    toast(t("已清除 API key"));
    load(cur.value);
  } catch (e) { toast(errText(e), true); }
}
async function remove() {
  const pr = p.value;
  if (!(await ask(t("删除「{name}」？保存的地址和 key 都会删掉。", { name: pr.name }), t("删除")))) return;
  try { await api(`api/settings/llm/${pr.id}`, { method: "DELETE" }); toast(t("已删除")); load(); }
  catch (e) { toast(errText(e), true); }
}

// checked once when the page opens (and on demand), never polled: each check calls the provider
async function check() {
  Object.assign(lamp, { cls: "wait", text: t("检测中…"), note: t("正在使用「{activeName}」", { activeName: activeName.value }), busy: true });
  try {
    const llm = await api<{ ok: boolean; model?: string; error?: string }>("api/llm/status");
    lamp.cls = llm.ok ? "ready" : "";
    lamp.text = llm.ok ? t("已连接") : t("连不上");
    lamp.note = t("正在使用「{activeName}」", { activeName: activeName.value })
      + (llm.ok ? ` · ${(llm.model || "").split("/").pop()}` : t("：{v}", { v: String(tr(llm.error) || "") }));
  } catch (e) {
    lamp.cls = ""; lamp.text = t("连不上"); lamp.note = errText(e);
  } finally { lamp.busy = false; }
}

llamaUrl.value = (await props.access.catch(() => ({} as Record<string, string>))).llama || "";
await load();
</script>

<template>
  <section class="panel">
    <p v-if="error" class="error">{{ error }}</p>
    <template v-else-if="s">
      <h2>{{ t("写提示词的 AI") }}</h2>
      <div class="engine-state"><i :class="['lamp', lamp.cls]"></i><b>{{ lamp.text }}</b><span class="hint">{{ lamp.note }}</span>
        <button class="btn ghost" :disabled="lamp.busy" @click="check">{{ t("重新检测") }}</button></div>
      <div class="field"><label>{{ t("供应商") }}</label>
        <select :value="cur" @change="(e) => switchTo((e.target as HTMLSelectElement).value)">
          <option v-for="x in s.profiles" :key="x.id!" :value="x.id">{{ x.name + (x.provider === "local_llama" ? t("（本机模型服务）") : "")
            + (x.id === s.active ? t("  · 正在使用") : "") }}</option>
          <option :value="NEW">{{ t("+ 新建 OpenAI 兼容接口…") }}</option>
        </select></div>
      <p class="hint" style="margin: 0" :hidden="!local">{{ t("地址：{v}。本机跑 llama-server、Ollama 或 LM Studio 都行；要换地址，在 local.env 里设 LLAMA_URL。", { v: llamaUrl }) }}</p>
      <div style="display: flex; flex-direction: column; gap: 14px" :hidden="local">
        <div class="row">
          <div class="field"><label>{{ t("名称") }}</label><input v-model="f.name" :placeholder="t('比如 DeepSeek、OpenRouter')" /></div>
          <div class="field"><label>{{ t("接口地址（base URL）") }}</label><input v-model="f.base_url" placeholder="https://api.example.com/v1" /></div>
        </div>
        <div class="field"><label>API key</label>
          <input v-model="f.api_key" type="password" autocomplete="off" :placeholder="p.has_api_key ? t('已保存（留空则不变）') : 'API key'" /></div>
      </div>
      <div class="field"><label>{{ t("模型") }}</label>
        <div class="model-pick">
          <select v-model="f.model" @change="modelPicked">
            <option value="">{{ t("服务端默认模型") }}</option>
            <option v-for="m in modelOptions" :key="m" :value="m">{{ m }}</option>
            <option :value="MANUAL">{{ t("手动输入…") }}</option>
          </select>
          <button class="btn" @click="fetchModels(false)">{{ t("获取模型") }}</button>
        </div>
        <input ref="manualIn" v-model="f.manual" :hidden="f.model !== MANUAL" :placeholder="t('模型名，比如 deepseek-chat')" />
        <span class="hint">{{ modelNote }}</span>
      </div>
      <div class="row">
        <div class="field"><label>{{ t("温度") }}</label><input v-model="f.temperature" type="number" step="0.1" min="0" max="2" /></div>
        <div class="field"><label>{{ t("最大输出长度（token，思考型模型要留足）") }}</label><input v-model="f.max_tokens" type="number" step="512" min="256" max="131072" /></div>
      </div>
      <p class="hint" style="margin: 0">{{ t("每个供应商的地址、key、模型和参数分开保存，切换时不用重填。")
        }}{{ t("需要能看图的多模态模型，AI 才能看着素材写。API key 只保存在服务器上，浏览器里看不到。") }}</p>
      <div class="btn-row">
        <BusyButton class="btn go" :busy-label="t('保存中…')" :run="save">{{ cur === s.active ? t("保存") : t("保存并使用") }}</BusyButton>
        <button v-if="!local && p.has_api_key" class="btn ghost" @click="clearKey">{{ t("清除已保存的 key") }}</button>
        <button v-if="!local && cur !== NEW" class="btn ghost danger" @click="remove">{{ t("删除这个供应商") }}</button>
      </div>
    </template>
  </section>
</template>
