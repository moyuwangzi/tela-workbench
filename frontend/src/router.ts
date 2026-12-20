// Hash routes (#/create, #/director/<id>, …): the page works under any proxy path without server routes.
import { createRouter, createWebHashHistory } from "vue-router";
import { createPath, lastKind } from "./lib/createKind";

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    // 视频 and 图片: the create page, one kind each; #/create (old links, the logo) opens the one used last
    { path: "/video", name: "video", component: () => import("./pages/CreatePage.vue"), props: { kind: "video" } },
    { path: "/image", name: "image", component: () => import("./pages/CreatePage.vue"), props: { kind: "image" } },
    { path: "/create", name: "create", redirect: (to) => ({ path: createPath(lastKind()), query: to.query }) },
    { path: "/director", name: "director", component: () => import("./pages/DirectorList.vue") },
    { path: "/director/:pid", name: "studio", component: () => import("./pages/StudioPage.vue"), props: true },
    { path: "/actors", name: "actors", component: () => import("./pages/EntriesPage.vue"), props: { kind: "actor" } },
    { path: "/scenes", name: "scenes", component: () => import("./pages/EntriesPage.vue"), props: { kind: "scene" } },
    { path: "/props", name: "props", component: () => import("./pages/EntriesPage.vue"), props: { kind: "prop" } },
    { path: "/library", name: "library", component: () => import("./pages/LibraryPage.vue") },
    { path: "/uploads", name: "uploads", component: () => import("./pages/UploadsPage.vue") },
    { path: "/settings", name: "settings", component: () => import("./pages/SettingsPage.vue") },
    { path: "/checkup", name: "checkup", component: () => import("./pages/CheckupPage.vue") },
    { path: "/:rest(.*)*", redirect: () => createPath(lastKind()) },
  ],
});
