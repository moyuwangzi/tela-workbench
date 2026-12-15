// Hash routes (#/create, #/director/<id>, …): the page works under any proxy path without server routes.
import { createRouter, createWebHashHistory } from "vue-router";

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: "/create", name: "create", component: () => import("./pages/CreatePage.vue") },
    { path: "/director", name: "director", component: () => import("./pages/DirectorList.vue") },
    { path: "/director/:pid", name: "studio", component: () => import("./pages/StudioPage.vue"), props: true },
    { path: "/actors", name: "actors", component: () => import("./pages/EntriesPage.vue"), props: { kind: "actor" } },
    { path: "/scenes", name: "scenes", component: () => import("./pages/EntriesPage.vue"), props: { kind: "scene" } },
    { path: "/props", name: "props", component: () => import("./pages/EntriesPage.vue"), props: { kind: "prop" } },
    { path: "/library", name: "library", component: () => import("./pages/LibraryPage.vue") },
    { path: "/uploads", name: "uploads", component: () => import("./pages/UploadsPage.vue") },
    { path: "/settings", name: "settings", component: () => import("./pages/SettingsPage.vue") },
    { path: "/checkup", name: "checkup", component: () => import("./pages/CheckupPage.vue") },
    { path: "/:rest(.*)*", redirect: "/create" },
  ],
});
