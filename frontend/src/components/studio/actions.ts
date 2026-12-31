// Studio actions used from more than one place.
import type { Studio } from "../../composables/studio";
import { api } from "../../lib/api";
import { t } from "../../lib/i18n";
import { toast } from "../../lib/toast";

/** queue `count` takes of each shot (the AI writes a prompt first for shots without one) */
export async function renderShots(s: Studio, ids: string[], count: number): Promise<void> {
  if (!ids.length) { toast(t("还没有镜头"), true); return; }
  const empty = ids.map((id) => s.doc.shots[s.shotIndex(id)]).filter((x) => !x.text.trim() && !x.prompt.trim());
  if (empty.length) { toast(t("有镜头还没写「画面」，先写一句再渲染"), true); return; }
  if (ids.some((id) => !s.doc.shots[s.shotIndex(id)].prompt.trim())) await s.pickLook(); // the AI will write for it
  await s.flush();
  const res = await api<unknown[]>(`api/projects/${s.pid}/render`, { body: { shots: ids, count } });
  toast(t("已加入队列：{n} 条。AI 会先为每个镜头写提示词，再渲染", { n: res.length }));
  s.refresh();
}
