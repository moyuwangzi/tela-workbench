<script setup lang="ts">
// The shell: the rail (pages, theme, language, engine light), the page, toasts, dialogs and the pop-up menu.
import { computed, onBeforeUnmount, onErrorCaptured, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import PopMenu from "./components/PopMenu.vue";
import { api } from "./lib/api";
import { checkupFails, checkupShouldOpen } from "./lib/checkup";
import { loadUpdate, updateInfo } from "./lib/update";
import { closeDialog, openDialogs } from "./lib/dialogs";
import { LANG, LANGS, setLang, t } from "./lib/i18n";
import { popMenu } from "./lib/popmenu";
import { GITHUB_MARK, REPO } from "./lib/repos";
import { toast, toasts } from "./lib/toast";
import type { Status } from "./lib/types";
import { useJobs } from "./stores/jobs";

const route = useRoute();
const router = useRouter();
const jobs = useJobs();
const view = ref<HTMLElement>();

// the rail's sections; 演员 / 场景 / 道具 share one page
const PAGES: [string, string, string][] = [
  ["video", t("视频"), '<rect x="3" y="6" width="13" height="12" rx="2"/><path d="m16 10.5 5-3v9l-5-3z"/>'],
  ["image", t("图片"), '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="8.5" cy="9.5" r="1.8"/><path d="m4 18 5.5-5.5 4 4 2.5-2.5L20 18"/>'],
  ["director", t("导演"), '<rect x="3" y="9" width="18" height="11" rx="1.5"/><path d="M3 9l3-5h3l-3 5m3 0 3-5h3l-3 5m3 0 3-5h3"/>'],
  ["actors", t("演员"), '<circle cx="12" cy="8" r="3.5"/><path d="M5 20c.8-4 3.6-6 7-6s6.2 2 7 6"/>'],
  ["scenes", t("场景"), '<path d="M3 19 9 10l4 5 3-3.5L21 19z"/><circle cx="16.5" cy="6.5" r="1.8"/>'],
  ["props", t("道具"), '<path d="M12 3 20 7.5v9L12 21l-8-4.5v-9z"/><path d="M4 7.5 12 12l8-4.5M12 12v9"/>'],
  ["library", t("作品"), '<rect x="3" y="4" width="8" height="7" rx="1"/><rect x="13" y="4" width="8" height="7" rx="1"/><rect x="3" y="13" width="8" height="7" rx="1"/><rect x="13" y="13" width="8" height="7" rx="1"/>'],
  ["uploads", t("素材"), '<path d="M4 15v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4"/><path d="M12 15V4m-4.5 4.5L12 4l4.5 4.5"/>'],
  ["settings", t("设置"), '<circle cx="12" cy="12" r="3"/><path d="M12 2v3m0 14v3M2 12h3m14 0h3M4.9 4.9l2.1 2.1m10 10 2.1 2.1M4.9 19.1 7 17m10-10 2.1-2.1"/>'],
];
const section = computed(() => ({ studio: "director", checkup: "settings" } as Record<string, string>)[String(route.name)] || String(route.name || "video"));
const afterNav = () => view.value?.focus({ preventScroll: true });
// a page that fails to load says so in place of the page
const pageError = ref<string | null>(null);
watch(() => route.fullPath, () => { pageError.value = null; });
onErrorCaptured((e) => {
  pageError.value = e instanceof Error ? e.message : String(e);
  console.error(e);
  return false;
});

// ---------------------------------------------------------------- language
const SHORT: Record<string, string> = { zh: "中文", en: "EN", es: "ES" };
function langMenu(e: MouseEvent) {
  popMenu(e.currentTarget as HTMLElement, LANGS.map((l) => ({ label: l.name, run: () => setLang(l.id), on: l.id === LANG, lang: l.locale })),
    { beside: true, cls: "lang-menu" });
}

// ---------------------------------------------------------------- theme: 浅色 / 深色 / 跟随系统 (index.html applies it before paint)
const THEMES = [
  { id: "light", name: t("浅色"), icon: '<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2m0 15v2M2.5 12h2m15 0h2M5.3 5.3l1.4 1.4m10.6 10.6 1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/>' },
  { id: "dark", name: t("深色"), icon: '<path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"/>' },
  { id: "system", name: t("跟随系统"), icon: '<circle cx="12" cy="12" r="8.5"/><path d="M12 3.5v17a8.5 8.5 0 0 0 0-17z" fill="currentColor"/>' },
];
const systemLight = matchMedia("(prefers-color-scheme: light)");
const readTheme = () => (THEMES.some((x) => x.id === localStorage.getItem("tela.theme")) ? localStorage.getItem("tela.theme")! : "dark");
const theme = ref(readTheme());
const themeInfo = computed(() => THEMES.find((x) => x.id === theme.value)!);
function applyTheme() {
  theme.value = readTheme();
  const light = theme.value === "light" || (theme.value === "system" && systemLight.matches);
  document.documentElement.dataset.theme = light ? "light" : "dark";
}
const onSystem = () => { if (readTheme() === "system") applyTheme(); };
const onStorage = (e: StorageEvent) => { if (e.key === "tela.theme") applyTheme(); }; // other tabs
function themeMenu(e: MouseEvent) {
  popMenu(e.currentTarget as HTMLElement, THEMES.map((x) => ({ label: x.name, on: x.id === theme.value,
    run: () => { localStorage.setItem("tela.theme", x.id); applyTheme(); } })), { beside: true });
}

// ---------------------------------------------------------------- tally light
const tally = ref<{ cls: string; text: string; title: string }>({ cls: "", text: "…", title: t("引擎状态") });
let warned = false;
let pollTimer: ReturnType<typeof setTimeout> | undefined;
async function poll() {
  try {
    const s = await api<Status>("api/status");
    jobs.status = s;
    const e = s.engine;
    let cls = "", text = t("未启动");
    if (e.state === "ready") {
      cls = e.busy || s.queue ? "live" : "ready";
      text = e.busy || s.queue ? t("渲染 {queue}", { queue: s.queue }) : t("就绪");
    } else if (e.state === "loading" || e.state === "starting") { cls = "wait"; text = t("启动中"); }
    else if (e.state === "freed") text = s.queue ? t("加载模型") : t("显存已释放");
    tally.value = { cls, text, title: e.gpu ? t("渲染引擎：{text}（{gpu}）", { text, gpu: e.gpu }) : t("渲染引擎：{text}", { text }) };
    if (e.state === "stopped" && !warned) {
      warned = true;
      toast(t("渲染引擎没有运行：在「设置」里点「启动引擎」"), true);
    }
    if (e.state === "ready" || e.state === "freed") warned = false;
  } catch {
    tally.value = { cls: "", text: t("离线"), title: t("引擎状态") };
  }
  pollTimer = setTimeout(poll, jobs.status && jobs.status.queue ? 3000 : 8000);
}

onMounted(() => {
  applyTheme();
  systemLight.addEventListener("change", onSystem);
  window.addEventListener("storage", onStorage);
  poll();
  jobs.refresh();
  // 体检: open it by itself when something the workbench needs is missing (once per new problem), unless the
  // page was opened at a specific place
  Promise.all([api("api/checkup"), router.isReady()]).then(([r]) => {
    if (checkupShouldOpen(r) && ["/create", "/video", "/image"].includes(route.path)) router.replace("/checkup");
  }).catch(() => {});
  loadUpdate().catch(() => {}); // the server asks GitHub at most once a day, and only if allowed
});
onBeforeUnmount(() => {
  clearTimeout(pollTimer);
  systemLight.removeEventListener("change", onSystem);
  window.removeEventListener("storage", onStorage);
});
</script>

<template>
  <div class="shell">
    <nav class="rail" :aria-label="t('主导航')">
      <a class="brand" href="#/create" :title="t('Tela 片场')"><svg viewBox="0 0 32 32" aria-hidden="true"><path d="M5.5 12.5V5.5h7M19.5 5.5h7v7M26.5 19.5v7h-7M12.5 26.5h-7v-7" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/><path d="M13 11.2v9.6l8.2-4.8z" style="fill:var(--paper);stroke:var(--paper)" stroke-width="1.2" stroke-linejoin="round"/></svg><span>{{ t("片场") }}</span></a>
      <a v-for="[id, name, icon] in PAGES" :key="id" :href="`#/${id}`" :data-route="id" :class="{ on: section === id }"
        :aria-current="section === id ? 'page' : undefined"><svg viewBox="0 0 24 24" v-html="icon"></svg><span>{{ name }}</span><i
          v-if="id === 'settings' && checkupFails" class="rail-dot" :title="t('体检：{n} 项要处理', { n: checkupFails })"></i><i
          v-else-if="id === 'settings' && ((updateInfo?.newer && !updateInfo.problem) || updateInfo?.tela?.newer)" class="rail-dot new"
          :title="updateInfo?.newer ? t('有新版本 {v}', { v: updateInfo.release?.tag || '' }) : t('tela 有新版本 {v}', { v: updateInfo?.tela?.latest || '' })"></i></a>
      <div class="rail-foot">
        <button class="theme" type="button" aria-haspopup="menu" aria-expanded="false"
          :title="`${t('主题')}: ${themeInfo.name}`" :aria-label="`${t('主题')}: ${themeInfo.name}`" @click="themeMenu">
          <svg viewBox="0 0 24 24" aria-hidden="true" v-html="themeInfo.icon"></svg><span>{{ theme === "system" ? t("自动") : themeInfo.name }}</span>
        </button>
        <button class="lang" type="button" aria-haspopup="menu" aria-expanded="false" title="语言 · Language · Idioma"
          :aria-label="`${t('界面语言')}: ${LANGS.find((l) => l.id === LANG)!.name}`" @click="langMenu">
          <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.6 2.6 3.8 5.6 3.8 9s-1.2 6.4-3.8 9c-2.6-2.6-3.8-5.6-3.8-9S9.4 5.6 12 3z"/></svg>
          <span>{{ SHORT[LANG] }}</span>
        </button>
        <a class="github" :href="REPO" target="_blank" rel="noopener" :title="t('在 GitHub 上打开 {v}', { v: 'tela-workbench' })">
          <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="GITHUB_MARK" /></svg><span>GitHub</span>
        </a>
        <button :class="['tally', tally.cls]" type="button" :title="tally.title" @click="$router.push('/settings')">
          <i></i><span>{{ tally.text }}</span>
        </button>
      </div>
    </nav>
    <main id="view" ref="view" tabindex="-1">
      <div v-if="pageError" class="page"><p class="error">{{ t("页面加载失败：{message}", { message: pageError }) }}</p></div>
      <RouterView v-else v-slot="{ Component, route: r }">
        <Suspense @resolve="afterNav">
          <div :key="r.fullPath"><component :is="Component" /></div>
          <template #fallback><div class="page"><p class="hint">{{ t("加载中…") }}</p></div></template>
        </Suspense>
      </RouterView>
    </main>
  </div>
  <div id="toasts" aria-live="polite">
    <div v-for="m in toasts" :key="m.id" :class="['toast', { bad: m.bad }]">{{ m.text }}</div>
  </div>
  <component :is="d.comp" v-for="d in openDialogs" :key="d.id" v-bind="d.props" @done="(v: unknown) => closeDialog(d.id, v)" />
  <PopMenu />
</template>
