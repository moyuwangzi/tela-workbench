// Router + engine tally light.
import { api, h, toast, store, refreshJobs } from "./core.js";
import { t, LANG, LANGS, setLang } from "./i18n.js";
import { popMenu } from "./material.js";

// ---------------------------------------------------------------- language: the rail's static words + the switcher
document.title = t("Tela 片场");
document.querySelectorAll("[data-t]").forEach((el) => { el.textContent = t(el.textContent.trim()); });
document.querySelectorAll("[data-t-label]").forEach((el) => el.setAttribute("aria-label", t(el.getAttribute("aria-label"))));
document.querySelector(".brand").title = t("Tela 片场");
document.getElementById("tally").title = t("引擎状态");
const langBtn = document.getElementById("lang");
const SHORT = { zh: "中文", en: "EN", es: "ES" };
document.getElementById("lang-text").textContent = SHORT[LANG];
langBtn.setAttribute("aria-label", `${t("界面语言")}: ${LANGS.find((l) => l.id === LANG).name}`);
langBtn.onclick = () => {
  langBtn.setAttribute("aria-expanded", "true");
  popMenu(langBtn, LANGS.map((l) => [l.name, () => setLang(l.id)]));
  const menu = document.querySelector(".popmenu");
  menu.classList.add("lang-menu");
  const r = langBtn.getBoundingClientRect();   // beside the rail, not over it
  if (innerWidth > 760) {
    menu.style.left = `${r.right + 8}px`;
    menu.style.top = `${Math.max(8, r.bottom - menu.offsetHeight)}px`;
  }
  [...menu.children].forEach((b, i) => {
    b.lang = LANGS[i].locale;
    if (LANGS[i].id === LANG) { b.classList.add("on"); b.setAttribute("aria-current", "true"); }
  });
};

const routes = {
  create: () => import("./create.js"),
  director: () => import("./director.js"),
  actors: () => import("./entries.js").then((m) => ({ mount: m.mountKind("actor") })),
  scenes: () => import("./entries.js").then((m) => ({ mount: m.mountKind("scene") })),
  props: () => import("./entries.js").then((m) => ({ mount: m.mountKind("prop") })),
  library: () => import("./library.js"),
  uploads: () => import("./uploads.js"),
  settings: () => import("./settings.js"),
};
const view = document.getElementById("view");
let unmount = null;
let seq = 0;

async function route() {
  const [path, qs] = (location.hash.replace(/^#\/?/, "") || "create").split("?");
  const [name, ...rest] = path.split("/");
  const key = routes[name] ? name : "create";
  document.querySelectorAll(".rail a").forEach((a) => a.classList.toggle("on", a.dataset.route === key));
  const my = ++seq;
  if (unmount) { try { unmount(); } catch { /* ignore */ } unmount = null; }
  view.replaceChildren();
  try {
    const mod = await routes[key]();
    if (my !== seq) return;
    const root = h("div");
    view.append(root);
    unmount = (await mod.mount(root, new URLSearchParams(qs || ""), rest)) || null;
  } catch (e) {
    view.append(h("div.page", h("p.error", t("页面加载失败：{message}", { message: e.message }))));
    console.error(e);
  }
  view.focus({ preventScroll: true });
}
window.addEventListener("hashchange", route);

// ---------------------------------------------------------------- theme: 浅色 / 深色 / 跟随系统 (index.html applies it before paint)
const THEMES = [
  { id: "light", name: t("浅色"), icon: '<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2m0 15v2M2.5 12h2m15 0h2M5.3 5.3l1.4 1.4m10.6 10.6 1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/>' },
  { id: "dark", name: t("深色"), icon: '<path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"/>' },
  { id: "system", name: t("跟随系统"), icon: '<circle cx="12" cy="12" r="8.5"/><path d="M12 3.5v17a8.5 8.5 0 0 0 0-17z" fill="currentColor"/>' },
];
const themeBtn = document.getElementById("theme");
const systemLight = matchMedia("(prefers-color-scheme: light)");
const themePick = () => (THEMES.some((x) => x.id === localStorage.getItem("tela.theme")) ? localStorage.getItem("tela.theme") : "dark");
function applyTheme() {
  const pick = themePick();
  const light = pick === "light" || (pick === "system" && systemLight.matches);
  document.documentElement.dataset.theme = light ? "light" : "dark";
  const th = THEMES.find((x) => x.id === pick);
  themeBtn.querySelector("svg").innerHTML = th.icon;
  document.getElementById("theme-text").textContent = pick === "system" ? t("自动") : th.name;
  themeBtn.title = `${t("主题")}: ${th.name}`;
  themeBtn.setAttribute("aria-label", themeBtn.title);
}
systemLight.addEventListener("change", () => { if (themePick() === "system") applyTheme(); });
window.addEventListener("storage", (e) => { if (e.key === "tela.theme") applyTheme(); });   // other tabs
themeBtn.onclick = () => {
  themeBtn.setAttribute("aria-expanded", "true");
  popMenu(themeBtn, THEMES.map((x) => [x.name, () => { localStorage.setItem("tela.theme", x.id); applyTheme(); }]));
  const menu = document.querySelector(".popmenu");
  [...menu.children].forEach((b, i) => {
    if (THEMES[i].id === themePick()) { b.classList.add("on"); b.setAttribute("aria-current", "true"); }
  });
  const r = themeBtn.getBoundingClientRect();
  if (innerWidth > 760) {
    menu.style.left = `${r.right + 8}px`;
    menu.style.top = `${Math.max(8, r.bottom - menu.offsetHeight)}px`;
  }
};
applyTheme();

// ---------------------------------------------------------------- tally light
const tally = document.getElementById("tally");
const tallyText = document.getElementById("tally-text");
tally.onclick = () => { location.hash = "#/settings"; };
let warned = false;
async function poll() {
  try {
    const s = await api("api/status");
    store.status = s;
    const e = s.engine;
    let cls = "", text = t("未启动");
    if (e.state === "ready") { cls = e.busy || s.queue ? "live" : "ready"; text = e.busy || s.queue ? t("渲染 {queue}", { queue: s.queue }) : t("就绪"); }
    else if (e.state === "loading" || e.state === "starting") { cls = "wait"; text = t("启动中"); }
    tally.className = "tally " + cls;
    tallyText.textContent = text;
    tally.title = (e.gpu ? t("渲染引擎：{text}（{gpu}）", { text, gpu: e.gpu }) : t("渲染引擎：{text}", { text }));
    if (e.state === "stopped" && !warned) {
      warned = true;
      toast(t("渲染引擎没有运行：在「设置」里点「启动引擎」"), true);
    }
    if (e.state === "ready") warned = false;
  } catch {
    tally.className = "tally";
    tallyText.textContent = t("离线");
  }
  setTimeout(poll, store.status && store.status.queue ? 3000 : 8000);
}

poll();
refreshJobs();
route();
