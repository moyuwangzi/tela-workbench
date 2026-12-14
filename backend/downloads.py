"""设置 → 下载模型: paste a Hugging Face or Civitai link, the file lands in the right models/ folder.

tela serve never downloads over HTTP, so the workbench fetches the file itself. Only huggingface.co and
civitai.com links are accepted (their CDNs are reached by redirect). HF_TOKEN / CIVITAI_TOKEN from the
environment or local.env are sent to those two hosts only, for gated or members-only files."""
from __future__ import annotations

import asyncio
import os
import re
import shutil
import time
import uuid
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, unquote, urlparse

import httpx

from . import config


class DownloadError(Exception):
    pass


# where each kind of file goes (folder under the model root → what it is)
FOLDERS = {
    "diffusion_models": "基模",
    "loras": "LoRA",
    "vae": "VAE",
    "text_encoders": "文本编码器",
    "model_patches": "ControlNet",
    "latent_upscale_models": "潜空间放大",
    "upscale_models": "放大模型",
    "dials": "旋钮",
}
EXTS = (".safetensors", ".pth")
CIVITAI_TYPE = {"lora": "loras", "locon": "loras", "dora": "loras", "checkpoint": "diffusion_models",
                "vae": "vae", "controlnet": "model_patches", "upscaler": "upscale_models"}
NAME_RE = re.compile(r"^[\w.+\-()\[\] ]{1,200}$")
TASKS: dict[str, dict[str, Any]] = {}
_RUNNING: dict[str, asyncio.Task] = {}


def _token(host: str) -> str | None:
    if host.endswith("huggingface.co"):
        return os.environ.get("HF_TOKEN") or None
    if host.endswith("civitai.com"):
        return os.environ.get("CIVITAI_TOKEN") or None
    return None


def _guess_folder(path: str) -> str | None:
    low = path.lower()
    for folder in FOLDERS:
        if f"{folder}/" in low or f"/{folder}" in low:
            return folder
    name = low.rsplit("/", 1)[-1]
    if "lora" in name:
        return "loras"
    if "controlnet" in name:
        return "model_patches"
    if "latent_upscaler" in name:
        return "latent_upscale_models"
    if "vae" in name:
        return "vae"
    if any(k in name for k in ("t5", "umt5", "qwen", "clip", "text_encoder", "gemma")):
        return "text_encoders"
    if re.search(r"\d+x[_-]|x\d\b|esrgan|upscale", name):
        return "upscale_models"
    return None


async def _resolve(url: str, client: httpx.AsyncClient) -> dict[str, Any]:
    """A link as pasted → the URL to fetch, a file name (if known yet) and a folder guess."""
    url = url.strip()
    if url.startswith("hf://"):
        parts = url[5:].strip("/").split("/")
        if len(parts) < 3:
            raise DownloadError("hf:// 链接要写成 hf://作者/仓库/文件路径")
        repo, path = "/".join(parts[:2]), "/".join(parts[2:])
        return {"url": f"https://huggingface.co/{repo}/resolve/main/{path}", "name": parts[-1],
                "folder": _guess_folder(path)}
    u = urlparse(url)
    host = (u.hostname or "").lower()
    if u.scheme != "https":
        raise DownloadError("只支持 https 链接")
    if host in ("huggingface.co", "www.huggingface.co"):
        m = re.match(r"^/([^/]+/[^/]+)/(?:resolve|blob)/([^/]+)/(.+)$", u.path)
        if not m:
            raise DownloadError("Hugging Face 链接要指向具体文件（…/blob/main/xxx.safetensors 或 …/resolve/main/…）")
        repo, rev, path = m.groups()
        return {"url": f"https://huggingface.co/{repo}/resolve/{rev}/{path}", "name": unquote(path.rsplit("/", 1)[-1]),
                "folder": _guess_folder(path)}
    if host in ("civitai.com", "www.civitai.com"):
        m = re.match(r"^/api/download/models/(\d+)", u.path)
        version = m.group(1) if m else (parse_qs(u.query).get("modelVersionId") or [None])[0]
        info: dict[str, Any] = {}
        if not version:
            m = re.match(r"^/models/(\d+)", u.path)
            if not m:
                raise DownloadError("Civitai 链接要是模型页（civitai.com/models/…）或下载链接")
            r = await client.get(f"https://civitai.com/api/v1/models/{m.group(1)}")
            if r.status_code != 200:
                raise DownloadError(f"Civitai 找不到这个模型（HTTP {r.status_code}）")
            info = r.json()
            versions = info.get("modelVersions") or []
            if not versions:
                raise DownloadError("这个 Civitai 模型没有可下载的版本")
            version = str(versions[0]["id"])
        else:
            r = await client.get(f"https://civitai.com/api/v1/model-versions/{version}")
            if r.status_code == 200:
                info = r.json().get("model") or {}
        folder = CIVITAI_TYPE.get(str(info.get("type") or "").lower())
        return {"url": f"https://civitai.com/api/download/models/{version}", "name": None, "folder": folder}
    raise DownloadError("只支持 Hugging Face（huggingface.co 或 hf://）和 Civitai 的链接")


def _filename(resp: httpx.Response, fallback: str | None) -> str:
    cd = resp.headers.get("content-disposition") or ""
    m = re.search(r"filename\*=UTF-8''([^;]+)", cd) or re.search(r'filename="?([^";]+)"?', cd)
    name = unquote(m.group(1)) if m else fallback or unquote(urlparse(str(resp.url)).path.rsplit("/", 1)[-1])
    return name.strip().replace("/", "_")


async def _fetch(task: dict[str, Any], target: dict[str, Any]) -> None:
    root = config.MODELS
    part: Path | None = None
    try:
        async with httpx.AsyncClient(follow_redirects=True, timeout=httpx.Timeout(30, read=120)) as client:
            host = urlparse(target["url"]).hostname or ""
            headers = {"User-Agent": "tela-workbench"}
            tok = _token(host)
            if tok:   # httpx drops Authorization when a redirect leaves this host (e.g. to the CDN)
                headers["Authorization"] = f"Bearer {tok}"
            async with client.stream("GET", target["url"], headers=headers) as resp:
                if resp.status_code in (401, 403):
                    site, var = ("Hugging Face", "HF_TOKEN") if "huggingface" in host else ("Civitai", "CIVITAI_TOKEN")
                    raise DownloadError(f"{site} 拒绝下载（HTTP {resp.status_code}）：这个模型可能要先在网页上同意许可或登录，"
                                        f"然后把 {var} 写进 local.env 并重启网页" + ("（已经带了 token，检查它有没有读取权限）" if tok else ""))
                if resp.status_code == 404:
                    raise DownloadError("文件不存在（HTTP 404），检查链接")
                if resp.status_code != 200:
                    raise DownloadError(f"下载失败（HTTP {resp.status_code}）")
                name = _filename(resp, target.get("name"))
                if not name.lower().endswith(EXTS) or not NAME_RE.match(name):
                    raise DownloadError(f"「{name}」不是模型文件，只接受 .safetensors 和 .pth")
                folder = task["folder"] or target.get("folder") or _guess_folder(name)
                if folder not in FOLDERS:
                    raise DownloadError(f"看不出「{name}」该放哪个文件夹，在下载框旁边选一个再试")
                dest = root / folder / name
                task.update(name=name, folder=folder)
                if dest.exists():
                    raise DownloadError(f"{folder}/{name} 已经有了")
                total = int(resp.headers.get("content-length") or 0)
                task["total"] = total
                dest.parent.mkdir(parents=True, exist_ok=True)
                free = shutil.disk_usage(dest.parent).free
                if total and total + (1 << 30) > free:
                    raise DownloadError(f"磁盘空间不够：要 {total / 2**30:.1f} GB，只剩 {free / 2**30:.1f} GB")
                part = dest.with_name(dest.name + ".part")
                with part.open("wb") as f:
                    t0, done0 = time.time(), 0
                    async for chunk in resp.aiter_bytes(1 << 20):
                        f.write(chunk)
                        task["bytes"] += len(chunk)
                        now = time.time()
                        if now - t0 >= 2:
                            task["rate"] = (task["bytes"] - done0) / (now - t0)
                            t0, done0 = now, task["bytes"]
                if total and task["bytes"] != total:
                    raise DownloadError("下载不完整，连接中途断了，再试一次")
                part.replace(dest)
                part = None
        task.update(status="done", rate=0)
    except asyncio.CancelledError:
        task.update(status="cancelled", rate=0)
    except DownloadError as exc:
        task.update(status="failed", error=str(exc), rate=0)
    except httpx.HTTPError as exc:
        task.update(status="failed", error=f"网络错误：{type(exc).__name__}", rate=0)
    finally:
        if part is not None:
            part.unlink(missing_ok=True)
        task["finished"] = time.time()
        _RUNNING.pop(task["id"], None)


async def start(url: str, folder: str | None) -> dict[str, Any]:
    if folder and folder not in FOLDERS:
        raise DownloadError("未知的文件夹")
    async with httpx.AsyncClient(follow_redirects=True, timeout=30) as client:
        try:
            target = await _resolve(url, client)
        except httpx.HTTPError as exc:
            raise DownloadError(f"网络错误：{type(exc).__name__}") from exc
    tid = uuid.uuid4().hex[:10]
    task = {"id": tid, "url": url.strip(), "name": target.get("name") or "", "folder": folder or target.get("folder"),
            "status": "running", "bytes": 0, "total": 0, "rate": 0, "error": "", "started": time.time(), "finished": None}
    TASKS[tid] = task
    _RUNNING[tid] = asyncio.create_task(_fetch(task, target))
    return task


def cancel(tid: str) -> dict[str, Any]:
    task = TASKS.get(tid)
    if not task:
        raise DownloadError("没有这个下载")
    run = _RUNNING.get(tid)
    if run:
        run.cancel()
    else:
        TASKS.pop(tid, None)   # finished: just take it off the list
    return task


def listing() -> list[dict[str, Any]]:
    return sorted(TASKS.values(), key=lambda t: t["started"], reverse=True)


def folders() -> dict[str, Any]:
    return {"folders": FOLDERS, "hf_token": bool(os.environ.get("HF_TOKEN")),
            "civitai_token": bool(os.environ.get("CIVITAI_TOKEN")), "root": str(config.MODELS)}
