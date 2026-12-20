// API calls. URLs are always relative, so the page keeps working behind a path proxy (Jupyter).
import { t, tr, LANG } from "./i18n";

export const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

export interface ApiOptions { method?: string; body?: unknown; signal?: AbortSignal }

/** JSON request; a failed one throws an Error carrying the server's message (translated). */
export async function api<T = any>(path: string, { method, body, signal }: ApiOptions = {}): Promise<T> {
  const headers: Record<string, string> = { "X-UI-Lang": LANG };
  const opts: RequestInit = { method: method || (body !== undefined ? "POST" : "GET"), signal, headers };
  if (body instanceof Blob) { // a file as it is (局部重绘's mask)
    headers["Content-Type"] = body.type || "application/octet-stream";
    opts.body = body;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const r = await fetch(path.replace(/^\//, ""), opts);
  const text = await r.text();
  let data: any = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!r.ok) {
    let msg = data && data.detail ? data.detail : t("请求失败（{status}）", { status: r.status });
    if (Array.isArray(msg)) msg = msg.map((d: { msg: string }) => d.msg).join(t("；"));
    throw new Error(String(tr(msg)));
  }
  return data as T;
}

/** Long AI work runs as a server task; poll it so each request stays short. */
export async function runTask<T = any>(start: Promise<{ task: string }>, onTick?: (secs: number) => void): Promise<T> {
  const { task } = await start;
  const t0 = Date.now();
  for (;;) {
    await sleep(1500);
    const st = await api<{ status: string; result?: T; error?: string }>(`api/tasks/${task}`);
    onTick?.((Date.now() - t0) / 1000);
    if (st.status === "done") return st.result as T;
    if (st.status === "failed") throw new Error(String(tr(st.error)) || t("AI 任务失败"));
  }
}

// 「分块上传」 (Settings › 上传方式, kept in this browser): files over CHUNK go up in pieces, because a proxy
// in front (e.g. a JupyterHub site's gateway) may answer 413 to any single request above a few MB. Each piece
// is PUT in order (and retried), then the real endpoint is called with the pieces' id instead of the file.
// Off (the default), every file goes up in one request.
const CHUNK = 5 * 1024 * 1024;
const CHUNKED_KEY = "tela.chunkedUpload";
export const uploadSettings = {
  get chunked() { return localStorage.getItem(CHUNKED_KEY) === "1"; },
  set chunked(on: boolean) { localStorage.setItem(CHUNKED_KEY, on ? "1" : "0"); },
};

type UploadError = Error & { status: number };

function xhrSend<T>(method: string, url: string, body: XMLHttpRequestBodyInit, onProgress?: (loaded: number, total: number) => void): Promise<T> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, url);
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress?.(e.loaded, e.total); };
    xhr.onload = () => {
      let data: any = {};
      try { data = JSON.parse(xhr.responseText); } catch { /* not JSON */ }
      if (xhr.status >= 200 && xhr.status < 300) resolve(data);
      else {
        const err = new Error(String(tr(data.detail) || (xhr.status === 413
          ? t("文件太大，被网关拒绝（413）。到「设置 › 上传方式」打开「分块上传」再试。")
          : t("上传失败（{status}）", { status: xhr.status })))) as UploadError;
        err.status = xhr.status;
        reject(err);
      }
    };
    xhr.onerror = () => reject(Object.assign(new Error(t("上传中断，检查网络后再试")), { status: 0 }));
    xhr.send(body);
  });
}

/** Upload one file (progress 0…1); `url` is the endpoint that takes it (default: 素材). */
export async function upload<T = any>(file: File, onProgress?: (p: number) => void, url = "api/upload"): Promise<T> {
  const fd = new FormData();
  if (!uploadSettings.chunked || file.size <= CHUNK) {
    fd.append("file", file);
    return xhrSend<T>("POST", url, fd, (loaded, total) => onProgress?.(loaded / total));
  }
  const id = Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, "0")).join("");
  for (let offset = 0; offset < file.size; offset += CHUNK) {
    const piece = file.slice(offset, offset + CHUNK);
    for (let attempt = 1; ; attempt++) {
      try {
        await xhrSend("PUT", `api/chunks/${id}?offset=${offset}`, piece,
          (loaded) => onProgress?.(Math.min(0.999, (offset + loaded) / file.size)));
        break;
      } catch (e) {
        // a dropped connection or a busy gateway: try the same piece again (the server replaces it)
        const status = (e as UploadError).status;
        if (attempt >= 3 || (status >= 400 && status < 500 && status !== 408 && status !== 429)) throw e;
        await sleep(1000 * attempt);
      }
    }
  }
  onProgress?.(1);
  fd.append("chunks", id);
  fd.append("filename", file.name);
  return xhrSend<T>("POST", url, fd);
}

/** Start a browser download of `url` (same origin, so no pop-up blocker involved). */
export function download(url: string, filename = ""): void {
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.style.display = "none";
  document.body.append(a);
  a.click();
  a.remove();
}

/** The message of anything thrown. */
export const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));
