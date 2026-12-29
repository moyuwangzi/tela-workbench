<script setup lang="ts">
// 渲染引擎: its state and controls, and which models / LoRAs each engine slot loads.
import { computed, onBeforeUnmount, reactive, ref } from "vue";
import BusyButton from "../BusyButton.vue";
import More from "./More.vue";
import Seg from "../Seg.vue";
import StepsField, { readSteps } from "./StepsField.vue";
import StyleEditor, { type StyleRow } from "./StyleEditor.vue";
import { api, errText } from "../../lib/api";
import { t, trDeep } from "../../lib/i18n";
import { toast } from "../../lib/toast";
import { useJobs } from "../../stores/jobs";

interface SlotInfo { checkpoint: string; lora: string; styles?: StyleRow[]; steps?: number | null; default_steps?: number;
  default_sampling?: string; curve?: boolean; sampling: string; text: string }
interface Form { ckpt: string; lora: string; styles: StyleRow[]; steps: string | number }

const STATE: Record<string, [string, string]> = { ready: ["ready", t("就绪")], loading: ["wait", t("正在加载模型")],
  starting: ["wait", t("正在启动（约 1 分钟）")], stopped: ["", t("没有运行")],
  freed: ["", t("显存已释放，下次生成时自动加载")] };
const ROLE_LABEL: Record<string, string> = { fl2va: "FL2VA", ref2va: "Ref2VA", t2va: "T2VA", i2va: "I2VA", image: t("H3-Image（出图模型）") };
const ACCEL = /pika|lightx|turbo|distill|\d+[-_]?steps?\b/i; // speed LoRAs (not "…-step00004500" checkpoints)
const isIdeo = (c: string | null | undefined) => /ideogram/i.test(c || "");
const sameStyles = (a: StyleRow[], b: StyleRow[]) => JSON.stringify(a) === JSON.stringify(b);
const rounded = (rows: StyleRow[]) => rows.map((r) => ({ file: r.file, strength: Math.round(+r.strength * 1000) / 1000 }));

const jobs = useJobs();
const e = ref<any>(null);
const error = ref("");
const forms = reactive<Record<string, Form>>({});
let timer: ReturnType<typeof setTimeout> | undefined;
window.addEventListener("models-changed", load); // a ComfyUI folder chosen below: new models to list
onBeforeUnmount(() => { clearTimeout(timer); window.removeEventListener("models-changed", load); });

async function load() {
  clearTimeout(timer);
  try { e.value = trDeep(await api("api/engine")); error.value = ""; }
  catch (err) { error.value = errText(err); return; }
  for (const slot of ["fl2va", "ref2va", "image"]) {
    const cur: SlotInfo = e.value.about.slots[slot];
    forms[slot] = { ckpt: cur.checkpoint || "", lora: cur.lora || "none", styles: (cur.styles || []).map((s) => ({ ...s })), steps: cur.steps ?? "" };
  }
  if (!["ready", "stopped", "freed"].includes(e.value.state)) timer = setTimeout(load, 4000);
}

const ck = computed<string[]>(() => e.value?.available.checkpoints || []);
const lo = computed<string[]>(() => e.value?.available.loras || []);
const modes = computed<Record<string, string>>(() => e.value?.available.lora_modes || {});
const role = (name: string) => e.value.available.roles[name] || "all";
const cur = (slot: string): SlotInfo => e.value.about.slots[slot];
const inUse = (slot: string) => e.value.state === "ready" && (e.value.loaded_slots || []).includes(slot);
const lamp = computed(() => (STATE[e.value?.state] || ["", e.value?.state])[0]);
const stateText = computed(() => (STATE[e.value?.state] || ["", e.value?.state])[1]);

async function act(action: string) {
  await api("api/engine", { body: { action } });
  load();
}

// ---------------------------------------------------------------- 空闲后释放显存
const idle = computed<{ minutes: number; choices: number[]; needs: string; has: boolean } | null>(() => e.value?.idle_free || null);
// the running engine was started with another setting: it takes the new one at its next start
const idleLater = computed(() => !!idle.value?.has && e.value.state !== "stopped" && e.value.state !== "starting"
  && typeof e.value.idle_unload === "number" && e.value.idle_unload !== idle.value.minutes * 60);
async function setIdle(minutes: number) {
  try { await api("api/engine", { body: { action: "idle", minutes } }); }
  catch (err) { toast(errText(err)); }
  load();
}

// ---------------------------------------------------------------- the two video slots
const ckptsFor = (slot: string) => ck.value.filter((c) => [slot, "all"].includes(role(c)));
const lorasFor = (slot: string) => lo.value.filter((c) => [slot, "all"].includes(role(c)));
// LoRAs named for the other video model are refused on save; accelerators go last
const fitsFor = (slot: string) => lo.value.filter((c) => !(slot === "fl2va" ? /ref2v/i : /fl2v/i).test(c))
  .sort((a, b) => (Number(ACCEL.test(a)) - Number(ACCEL.test(b))) || a.localeCompare(b));
const sameModel = (slot: string) => forms[slot].ckpt === cur(slot).checkpoint && forms[slot].lora === cur(slot).lora;
const loraChanged = (slot: string) => !(forms[slot].lora === cur(slot).lora && sameStyles(rounded(forms[slot].styles), cur(slot).styles || []));
const videoNote = (slot: string) => (file: string) => {
  const m = modes.value[file];
  return m && m !== slot && ROLE_LABEL[m] ? t("在 {v} 上训练的，放在这一栏效果可能打折扣", { v: ROLE_LABEL[m] }) : "";
};

// ---------------------------------------------------------------- the image slot
// H3-Image is already a 6-step model: speed LoRAs made for the video models are left out (and refused on
// save); LoRAs trained on H3-Image itself come first. Ideogram 4.6 takes only LoRAs made for it.
const imageFits = computed(() => (isIdeo(forms.image?.ckpt) ? lo.value.filter((x) => isIdeo(x))
  : lo.value.filter((x) => !ACCEL.test(x) && !isIdeo(x))
    .sort((a, b) => (Number(modes.value[b] === "image") - Number(modes.value[a] === "image")) || a.localeCompare(b))));
function imageCkptChanged(before: string) {
  // the LoRA list depends on the model family: switching family starts again from the saved list (or none)
  if (isIdeo(before) === isIdeo(forms.image.ckpt)) return;
  forms.image.styles = isIdeo(forms.image.ckpt) === isIdeo(cur("image").checkpoint) ? (cur("image").styles || []).map((s) => ({ ...s })) : [];
}
const imageNote = (file: string) => {
  const m = modes.value[file];
  return m === "image" ? t("给 MiniMax-H3-Image 训练的") : m && ROLE_LABEL[m]
    ? t("在视频模型 {v} 上训练的：H3-Image 和它同一套结构，多数能用，效果先用一张草稿试", { v: ROLE_LABEL[m] })
    : isIdeo(forms.image.ckpt) ? t("给 Ideogram 4.6 训练的") : t("不确定是给哪个模型训练的，先用一张草稿试");
};

// ---------------------------------------------------------------- presets
const pick = (list: string[], ...words: string[]) => list.find((c) => words.every((w) => c.toLowerCase().includes(w))) || null;
function preset(label: string, map: Record<string, [string | null | undefined, string | null]>) {
  for (const [slot, [c, l]] of Object.entries(map)) {
    if (!c) { toast(t("模型目录里没有找到需要的文件"), true); return; }
    forms[slot].ckpt = c;
    forms[slot].lora = l || "none";
  }
  toast(t("已填好「{label}」，点保存生效", { label }));
}
const fusedMap = () => { const f = pick(ck.value, "eros") || ck.value.find((c) => role(c) === "all"); return { fl2va: [f, "none"], ref2va: [f, "none"] } as Record<string, [string | undefined, string]>; };
const officialMap = () => ({ fl2va: [pick(ck.value, "fl2va"), pick(lo.value, "pika", "fl2va")],
  ref2va: [pick(ck.value, "ref2va"), pick(lo.value, "pika", "ref2va")] }) as Record<string, [string | null, string | null]>;

async function save() {
  const visible = ["fl2va", "ref2va", ...(forms.image.ckpt ? ["image"] : [])];
  if (visible.some((s) => Number.isNaN(readSteps(forms[s].steps)))) {
    toast(t("采样步数要填 1 到 100 之间的整数，或者留空"), true);
    (document.querySelector('input.steps-input[aria-invalid="true"]') as HTMLInputElement | null)?.focus();
    return;
  }
  const body: Record<string, unknown> = { action: "save" };
  for (const slot of ["fl2va", "ref2va", "image"]) {
    const f = forms[slot], img = slot === "image";
    body[slot] = { checkpoint: f.ckpt, lora: img ? "none" : f.lora, styles: img && !f.ckpt ? [] : rounded(f.styles),
      steps: img && !f.ckpt ? null : readSteps(f.steps) };
  }
  await api("api/engine", { body });
  jobs.forgetRecipes(); // quality sizes depend on the models
  toast(t("已保存。下一条任务开始前会自动换上对应的模型"));
  load();
}
await load();
</script>

<template>
  <section class="panel">
    <p v-if="error" class="error">{{ error }}</p>
    <template v-else-if="e">
      <h2>{{ t("渲染引擎") }}</h2>
      <div class="engine-state"><i :class="['lamp', lamp]"></i><b>{{ stateText }}</b>
        <span v-if="e.gpu" class="hint">{{ e.gpu }}</span><span v-if="e.busy" class="hint">{{ t("{busy} 个任务在跑", { busy: e.busy }) }}</span></div>
      <p v-if="e.message" class="hint" style="margin: 0">{{ e.message }}</p>
      <p v-if="!ck.length" class="error" style="margin: 0">{{ t("在模型目录 {dir} 的 diffusion_models/ 里没找到 MiniMax-H3 基模。已经有 ComfyUI 的模型的话，在下面的「模型文件夹」里选它的文件夹。",
        { dir: e.available.models_dir || "" }) }}</p>
      <div class="btn-row">
        <BusyButton v-if="e.state === 'stopped'" class="btn" :busy-label="t('启动引擎')" :run="() => act('start')">{{ t("启动引擎") }}</BusyButton>
        <BusyButton v-else class="btn" :busy-label="t('停止引擎')" :run="() => act('stop')">{{ t("停止引擎") }}</BusyButton>
        <BusyButton v-if="e.state === 'ready'" class="btn" :busy-label="t('释放显存')" :run="() => act('free')">{{ t("释放显存") }}</BusyButton>
        <BusyButton v-if="e.state !== 'stopped'" class="btn" :busy-label="t('重启')" :run="() => act('restart')">{{ t("重启") }}</BusyButton>
      </div>
      <div v-if="idle" class="idle-free"><b>{{ t("空闲后释放显存") }}</b>
        <Seg :model-value="idle.minutes" :label="t('空闲后释放显存')" :disabled-for="(v) => v !== 0 && !idle!.has"
          :options="idle.choices.map((m) => [m, m ? t('{m} 分钟', { m }) : t('不释放')] as [number, string])" @update:model-value="setIdle" />
        <p class="hint" style="margin: 0">{{ t("没有任务这么久之后，引擎自动把模型移出显存，把显卡让给别的程序；下次生成时自动重新加载，第一条会多等一会儿。") }}
          <span v-if="!idle.has" class="warn">{{ t("要 tela {v}", { v: idle.needs }) }}</span>
          <span v-else-if="idleLater" class="warn">{{ t("引擎下次启动时生效，想马上生效就点「重启」。") }}</span></p></div>
      <More :summary="t('释放显存和停止引擎有什么区别？')">{{ t("引擎运行时会占用约 21 GB 显存。暂时把显卡让给别的程序时点「释放显存」（下次生成自动重新加载，第一条多等约 1 分钟），长时间不用就停止引擎。引擎停着时提交任务，会自动启动。") }}</More>

      <h3>{{ t("模型搭配") }}</h3>
      <div class="btn-row">
        <button class="btn" @click="preset(t('全能融合'), fusedMap())">{{ t("全能融合") }}</button>
        <button class="btn" @click="preset(t('MiniMax 官方分工'), officialMap())">{{ t("MiniMax 官方分工") }}</button>
        <span class="hint">{{ e.about.same ? t("现在两栏用同一个模型") : t("现在两栏分开用两个模型") }}</span>
      </div>
      <More :summary="t('这两种搭配有什么区别？')">{{ t("全能融合：两栏都用 10Eros，一个模型包办所有玩法，从不切换。")
        }}{{ t("MiniMax 官方分工：文生、图生、首尾帧用 FL2VA 基模，参考类用 Ref2VA 基模，各配同名的 Pika LoRA（6 步）。")
        }}{{ t("换一类玩法时，第一条任务会先自动换模型：LoRA 一样（比如都不用 LoRA）只换权重，约 1 分钟；")
        }}{{ t("LoRA 不一样要重启引擎，半分钟到 1 分半。连着做同一类不用等。")
        }}{{ t("叠加的 LoRA 也只能在引擎启动时加载，所以改了它们，下一条任务会先重启引擎。") }}</More>

      <div v-for="[slot, title] in [['fl2va', t('FL2VA 栏')], ['ref2va', t('Ref2VA 栏')]]" :key="slot" class="engine-slot">
        <div class="engine-slot-head"><b>{{ title }}</b><span v-if="inUse(slot)" class="tag">{{ t("正在使用") }}</span></div>
        <p class="hint" style="margin: 0">{{ t("用在：") + cur(slot).text }}</p>
        <div class="row">
          <div class="field"><label>{{ t("基模") }}</label>
            <select v-model="forms[slot].ckpt"><option v-for="c in ckptsFor(slot)" :key="c" :value="c">{{ c }}</option></select></div>
          <div class="field"><label>{{ t("加速 LoRA") }}</label>
            <select v-model="forms[slot].lora"><option value="none">{{ t("不用 LoRA") }}</option>
              <option v-for="c in lorasFor(slot)" :key="c" :value="c">{{ c }}</option></select></div>
        </div>
        <div class="field"><label>{{ t("叠加的 LoRA（风格、角色、动作…）") }}</label>
          <StyleEditor :rows="forms[slot].styles" :fits="fitsFor(slot)" :used-elsewhere="[forms[slot].lora]" :note-for="videoNote(slot)" /></div>
        <p class="hint warn" :hidden="!loraChanged(slot)" style="margin: 0">{{ t("LoRA 改了：保存后，下一条用到这一栏的任务会先重启引擎（半分钟到 1 分半）。") }}</p>
        <dl class="kv"><dt>{{ t("采样") }}</dt><dd>{{ sameModel(slot) ? cur(slot).sampling : t("保存后按模型和 LoRA 自动配好") }}</dd></dl>
        <StepsField v-model="forms[slot].steps" :cur="cur(slot)" :same="sameModel(slot)" />
      </div>

      <div class="engine-slot">
        <div class="engine-slot-head"><b>{{ t("出图栏") }}</b><span v-if="inUse('image')" class="tag">{{ t("正在使用") }}</span></div>
        <p class="hint" style="margin: 0">
          <template v-if="isIdeo(forms.image.ckpt)">{{ t("Ideogram 4.6（Ideogram AI 出品，非商用许可）：最擅长把字写对，海报、标志、排版、包装都行。草稿 1 MP、标准 2 MP、精细 4 MP，")
            }}{{ t("12 步，1024×1024 约 4 秒；可以带参考图，也能改图（只改你说的地方，其余像素原样贴回）。不用 CFG 和负面提示词，不能二采，可以模型放大。") }}</template>
          <template v-else>{{ t("MiniMax-H3-Image 是只出图的原生高清模型：草稿 4 MP、标准 8 MP、精细 16 MP，")
            }}{{ t("6 步出图（8 MP 约 15 秒），可以带参考图，也能改图（创作页的「改图」）。选它之后出图不再用视频模型。") }}</template>
        </p>
        <div class="field"><label>{{ t("出图模型") }}</label>
          <select :value="forms.image.ckpt" @change="(ev) => { const before = forms.image.ckpt; forms.image.ckpt = (ev.target as HTMLSelectElement).value; imageCkptChanged(before); }">
            <option value="">{{ t("跟着上面两栏（有参考图用 Ref2VA 栏，没有用 FL2VA 栏）") }}</option>
            <option v-for="c in ck.filter((x) => role(x) === 'image')" :key="c" :value="c">{{ c }}</option>
          </select></div>
        <div class="field" :hidden="!forms.image.ckpt">
          <label>{{ t("风格 LoRA（画风、角色、服装…）") }}</label>
          <p v-if="isIdeo(forms.image.ckpt) && !imageFits.length" class="hint" style="margin: 0">
            {{ t("loras/ 里还没有给 Ideogram 4.6 训练的 LoRA（文件名带 ideogram 的才会列出来）。MiniMax-H3 的 LoRA 它用不了。") }}</p>
          <StyleEditor v-else :rows="forms.image.styles" :fits="imageFits" :used-elsewhere="[]" :note-for="imageNote" />
        </div>
        <p class="hint warn" :hidden="sameStyles(rounded(forms.image.styles), cur('image').styles || [])" style="margin: 0">
          {{ t("风格 LoRA 改了：保存后，下一条出图或改图任务会先重启引擎（半分钟到 1 分半）。") }}</p>
        <dl v-if="cur('image').checkpoint" class="kv"><dt>{{ t("采样") }}</dt><dd>{{ cur("image").sampling }}</dd></dl>
        <StepsField v-show="forms.image.ckpt" v-model="forms.image.steps" :cur="cur('image')" :same="forms.image.ckpt === cur('image').checkpoint" />
      </div>

      <div class="engine-slot">
        <div class="engine-slot-head"><b>{{ t("视频换人 · 视频编辑") }}</b><span v-if="inUse('swap') || inUse('vedit')" class="tag">{{ t("正在使用") }}</span></div>
        <p class="hint" style="margin: 0">{{ t("固定用 Viggle Remake 的两个模型（不配 LoRA，官方 6 步），不需要设置。") }}</p>
        <dl class="kv"><dt>{{ t("换人") }}</dt><dd>{{ (e.about.viggle || {}).swap || t("没有找到 viggle_remake_swap 模型") }}</dd>
          <dt>{{ t("编辑") }}</dt><dd>{{ (e.about.viggle || {}).edit || t("没有找到 viggle_remake_edit 模型") }}</dd></dl>
      </div>
      <div class="btn-row"><BusyButton class="btn go" :busy-label="t('保存中…')" :run="save">{{ t("保存") }}</BusyButton></div>
    </template>
  </section>
</template>
