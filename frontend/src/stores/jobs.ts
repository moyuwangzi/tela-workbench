// One poller for the whole app: the job list (fast while something renders, slow when idle), the engine
// status, and the recipe spec. A job whose record did not change keeps its object, so the cards showing it
// are not redrawn (and a playing video is never reset).
import { defineStore } from "pinia";
import { computed, ref, shallowRef } from "vue";
import { api } from "../lib/api";
import { tr, trDeep } from "../lib/i18n";
import type { Job, RecipeSpec, Status } from "../lib/types";

export const isActive = (j: Job) => j.status === "queued" || j.status === "running";

export const useJobs = defineStore("jobs", () => {
  const jobs = shallowRef<Job[]>([]);
  const status = ref<Status | null>(null);
  const byId = computed(() => new Map(jobs.value.map((j) => [j.id, j])));
  let raw = new Map<string, string>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let recipeSpec: RecipeSpec | null = null;

  async function refresh(): Promise<void> {
    clearTimeout(timer);
    try {
      const list = await api<Job[]>("api/jobs?limit=400");
      const old = byId.value;
      const nextRaw = new Map<string, string>();
      const next = list.map((j) => {
        const sig = JSON.stringify(j);
        nextRaw.set(j.id, sig);
        const prev = old.get(j.id);
        if (prev && raw.get(j.id) === sig) return prev;
        return { ...j, stage: tr(j.stage) as string, error: tr(j.error) as string };
      });
      raw = nextRaw;
      if (next.length !== jobs.value.length || next.some((j, i) => j !== jobs.value[i])) jobs.value = next;
    } catch { /* server restarting: try again soon */ }
    timer = setTimeout(refresh, jobs.value.some(isActive) ? 1500 : 6000);
  }

  async function recipes(): Promise<RecipeSpec> {
    if (!recipeSpec) recipeSpec = trDeep(await api<RecipeSpec>("api/recipes"));
    return recipeSpec;
  }
  /** the quality sizes depend on the models: read again after the engine settings change */
  const forgetRecipes = () => { recipeSpec = null; };

  /** update one job in place (a star toggled in a dialog) without waiting for the next poll */
  function patch(id: string, fields: Partial<Job>): void {
    jobs.value = jobs.value.map((j) => (j.id === id ? { ...j, ...fields } : j));
  }

  return { jobs, status, byId, refresh, recipes, forgetRecipes, patch };
});
