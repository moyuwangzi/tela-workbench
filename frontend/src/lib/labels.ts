// Names shown for server ids. Built when first imported, which is after the dictionary is in (main.ts).
import { t } from "./i18n";

export const STATUS_TEXT: Record<string, string> = { queued: t("排队中"), running: t("渲染中"), done: t("完成"),
  failed: t("失败"), cancelled: t("已取消") };
export const RECIPE_NAME: Record<string, string> = { image: t("出图"), t2v: t("文生视频"), i2v: t("图生视频"),
  fl2v: t("首尾帧"), ref: t("全能参考"), board: t("分镜草稿"), motion: t("动作迁移"), swap: t("视频换人"), vedit: t("视频编辑"),
  imgedit: t("改图"), inpaint: t("局部重绘"), extend: t("续拍"), dub: t("配音"), control: t("结构控制"),
  film: t("成片"), import: t("导入的视频") };
export const KIND_TEXT: Record<string, string> = { image: t("图片"), video: t("视频"), audio: t("声音") };
