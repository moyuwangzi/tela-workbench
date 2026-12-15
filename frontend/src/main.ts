// Start-up: the dictionary first, then the app, so every string built while modules load is translated.
import "./styles/app.css";
import { loadDictionary } from "./lib/i18n";

await loadDictionary();
const { start } = await import("./app");
start();
