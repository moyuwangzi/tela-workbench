// 视频 and 图片 are two create pages (#/video, #/image) on the same component; #/create goes to the one used
// last. Work handed over from elsewhere (复用参数, 续拍, a tela file) opens the page of its kind.
export type CreateKind = "video" | "image";

const KEY = "workbench.createKind";
const IMAGE_RECIPES = new Set(["image", "imgedit", "inpaint"]);

export function lastKind(): CreateKind {
  try { return localStorage.getItem(KEY) === "image" ? "image" : "video"; } catch { return "video"; }
}
export function rememberKind(k: CreateKind): void {
  try { localStorage.setItem(KEY, k); } catch { /* private mode */ }
}
/** the page a recipe (or a take of that kind) belongs on */
export function kindOf(recipe: string | undefined, jobKind?: string): CreateKind {
  if (jobKind === "image" || jobKind === "video") return jobKind;
  return recipe && IMAGE_RECIPES.has(recipe) ? "image" : "video";
}
export const createPath = (k: CreateKind) => `/${k}`;
