/// <reference types="vitest/config" />
// Built into ../internal/webui/dist and embedded in the Go binary. Every URL is relative (base "./"), so the
// page also works behind a path proxy (…/proxy/7860/). `npm run dev` proxies the API to a running
// `workbench web` (WORKBENCH_DEV_API, default http://127.0.0.1:7860).
import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import { writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const outDir = fileURLToPath(new URL("../internal/webui/dist", import.meta.url));
const api = process.env.WORKBENCH_DEV_API || "http://127.0.0.1:7860";

export default defineConfig({
  base: "./",
  plugins: [
    vue(),
    // go:embed needs the folder to exist even before the first build: keep its placeholder
    { name: "keep-placeholder", closeBundle() { writeFileSync(`${outDir}/.gitkeep`, ""); } },
  ],
  build: { outDir, emptyOutDir: true, assetsDir: "static/assets", target: "es2022", chunkSizeWarningLimit: 800 },
  server: {
    proxy: {
      "/api": { target: api, changeOrigin: true },
      "/files": { target: api, changeOrigin: true },
    },
  },
  test: { environment: "jsdom", include: ["src/**/*.test.ts"] },
});
