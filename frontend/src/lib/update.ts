// 更新: what the server knows about new releases, shared by the shell (a dot on 设置) and the settings panel.
import { ref } from "vue";
import { api } from "./api";

export interface Release { tag: string; name: string; notes: string; url: string; published: string }
export interface TelaInfo { current: string; latest: string; url: string; newer: boolean; command: string }
export interface Job { id: string; status: string; done: number; total: number; error: string }
export interface UpdateInfo {
  current: string; release: Release | null; checked: number; error: string; auto: boolean; auto_allowed: boolean;
  newer: boolean; problem: string; job: Job | null; installed: string; restarting: boolean; source_build?: boolean;
  tela?: TelaInfo;
}

export const updateInfo = ref<UpdateInfo | null>(null);

/** Ask the server (check: ask GitHub now; otherwise the server asks at most once a day, if allowed). */
export async function loadUpdate(check = false): Promise<UpdateInfo> {
  const u = await api<UpdateInfo>(`api/update${check ? "?check=1" : ""}`);
  updateInfo.value = u;
  return u;
}
