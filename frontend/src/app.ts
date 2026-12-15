import { createApp } from "vue";
import { createPinia } from "pinia";
import App from "./App.vue";
import { router } from "./router";
import { t } from "./lib/i18n";

export function start(): void {
  document.title = t("Tela 片场");
  createApp(App).use(createPinia()).use(router).mount("#app");
}
