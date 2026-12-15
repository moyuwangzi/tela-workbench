// 演员 / 场景 / 道具: the shared library the director's shots pick from. One entry = one person, place or
// object with as many reference files as it needs (a setting sheet per outfit, a voice sample, …).
import { t } from "./i18n";
import type { Entry, LibKind } from "./types";

export interface KindInfo {
  name: string; fresh: string; add: string; route: string; audio: boolean; intro: string;
  imageLabel: string; audioLabel?: string; labelHint: string; note: string;
}

export const KIND: Record<LibKind, KindInfo> = {
  actor: { name: t("演员"), fresh: t("新演员"), add: t("新建演员"), route: "actors", audio: true,
    intro: t("每个演员可以放多张设定图（不同服装、发型各一张）和一段参考声音。导演台里勾选演员时，再挑这一镜用哪几张。"),
    imageLabel: t("设定图"), audioLabel: t("参考声音"), labelHint: t("比如 校服、便服、正面"),
    note: t("必须保持的特征：脸、发型、体型、标志性的服装或颜色…") },
  scene: { name: t("场景"), fresh: t("新场景"), add: t("新建场景"), route: "scenes", audio: true,
    intro: t("一个地点放几张不同角度或时段的图，也可以放一段环境声。"),
    imageLabel: t("场景图"), audioLabel: t("环境声"), labelHint: t("比如 白天、夜晚、远景"),
    note: t("这个地方的样子：布局、光线、季节、关键陈设…") },
  prop: { name: t("道具"), fresh: t("新道具"), add: t("新建道具"), route: "props", audio: false,
    intro: t("重要的物件：多放几个角度，镜头里会更认得出来。"),
    imageLabel: t("道具图"), labelHint: t("比如 正面、打开时"),
    note: t("必须保持的特征：形状、颜色、材质、上面的文字…") },
};
export const LIB_KINDS: LibKind[] = ["actor", "scene", "prop"];

/** a name nobody chose yet: the default one in any interface language (entries made before keep "新演员") */
export const unnamed = (name: string) => !name || /^新(演员|场景|道具)$/.test(name) || Object.values(KIND).some((k) => k.fresh === name);

export function counts(e: Entry): string {
  const pics = e.items.filter((i) => i.type === "image").length;
  const snd = e.items.filter((i) => i.type === "audio").length;
  return [pics ? t("{pics} 张图", { pics }) : "", snd ? t("{snd} 段声音", { snd }) : ""].filter(Boolean).join(" · ") || t("还没有放文件");
}
