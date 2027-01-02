// Choosing a 分镜草稿 picture (upload, drop, 作品 / 素材), for the film's sketch and for a single shot's.
import { ref, useTemplateRef } from "vue";
import { pickExisting, viewMaterial } from "../dialogs/open";
import { errText, upload } from "../lib/api";
import { srcUrl } from "../lib/format";
import { t } from "../lib/i18n";
import { items, popMenu } from "../lib/popmenu";
import { toast } from "../lib/toast";
import type { Media } from "../lib/types";

/** `target` is asked before the picture is chosen: it returns what stores it, so an upload that ends late still
 *  goes to the shot it was meant for. */
export function useSketch(target: () => (ref: string) => void) {
  const input = useTemplateRef<HTMLInputElement>("sketch-file"); // the component's hidden file input
  const busy = ref(false);
  const over = ref(false);
  let put: ((ref: string) => void) | null = null;

  async function take(f: File | undefined, store: (ref: string) => void) {
    if (!f || busy.value) return;
    busy.value = true;
    try {
      const m = await upload<Media>(f);
      if (m.kind !== "image") throw new Error(t("分镜草稿要是一张图片"));
      store(m.ref);
    } catch (e) { toast(errText(e), true); }
    finally { busy.value = false; }
  }
  function changed() {
    const f = input.value!.files?.[0];
    input.value!.value = "";
    take(f, put || target());
  }
  function sources(e: MouseEvent) {
    const store = target();
    popMenu(e.currentTarget as HTMLElement, items([
      [t("上传图片…"), () => { put = store; input.value!.click(); }],
      [t("从作品或素材选…"), async () => {
        const [it] = await pickExisting({ title: t("选一张分镜草稿"), kinds: ["image"], room: 1 });
        if (it) store(it.ref);
      }],
    ]));
  }
  function dragover(e: DragEvent) {
    if (![...(e.dataTransfer?.types || [])].includes("Files")) return;
    e.preventDefault();
    over.value = true;
  }
  function drop(e: DragEvent) {
    e.preventDefault();
    over.value = false;
    take(e.dataTransfer?.files?.[0], target());
  }
  const zoom = (src: string) => viewMaterial(t("分镜草稿"), srcUrl(src), "image");
  return { busy, over, changed, sources, dragover, drop, zoom };
}
