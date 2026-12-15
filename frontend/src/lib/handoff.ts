// Work handed to the create page from elsewhere: 复用参数 (fill in a take's material and settings), or
// 续拍 / 重新配音 (that recipe with a take already in its video slot).
import { shallowRef } from "vue";
import type { Job } from "./types";

export type Handoff = { type: "reuse"; job: Partial<Job> & { recipe: string } } | { type: "use"; recipe: string; ref: string };
export const handoff = shallowRef<Handoff | null>(null);

/** take the pending handoff (once) */
export function takeHandoff(): Handoff | null {
  const h = handoff.value;
  handoff.value = null;
  return h;
}
