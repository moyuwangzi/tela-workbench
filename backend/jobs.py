"""Single-GPU render queue: jobs run one at a time against tela serve.

Job kinds
  image / video  a recipe render (also director shots and refine passes)
  film           assemble director shots into one video (ffmpeg only)
"""
from __future__ import annotations

import asyncio
import errno
import json
import os
import re
import shutil
import sys
import time
import traceback
import uuid
from pathlib import Path
from typing import Any, Awaitable, Callable

from . import config, engine, llm, media, recipes, tela_client

JOBS: dict[str, dict[str, Any]] = {}
_queue: asyncio.Queue[str] = asyncio.Queue()
_worker: asyncio.Task | None = None
_dirty = False

# Hooks the director registers: resolve a shot's prompt / first frame right before rendering.
PREPARE: dict[str, Callable[[dict[str, Any]], Awaitable[None]]] = {}
FILM: Callable[[dict[str, Any], Path], Awaitable[None]] | None = None

PUBLIC_FIELDS = ("id", "recipe", "kind", "title", "params", "status", "progress", "stage", "error",
                 "output", "poster", "width", "height", "duration", "created", "started", "finished",
                 "parent", "project", "shot", "starred", "tela_request", "slot", "loras")


_save_error = ""


def _save() -> None:
    """Write the job list. A failed write (disk quota, NFS hiccup) must never take the queue down:
    it is logged, the list stays dirty and the autosave retries every 5 s."""
    global _dirty, _save_error
    try:
        config.write_json_atomic(config.JOBS_FILE, list(JOBS.values()))
    except OSError as exc:
        _dirty = True
        msg = disk_error(exc) or str(exc)
        if msg != _save_error:
            print(f"[jobs] 保存任务记录失败：{msg}", flush=True)
        _save_error = msg
        return
    _dirty, _save_error = False, ""


def disk_error(exc: BaseException) -> str:
    """A readable reason for the two disk errors people actually hit, or ""."""
    if isinstance(exc, OSError) and exc.errno in (errno.EDQUOT, errno.ENOSPC):
        return "磁盘空间满了（home 配额用完）：清理一下再重新提交。用 quota -s 看用量"
    return ""


def load() -> None:
    if not config.JOBS_FILE.is_file():
        return
    try:
        for j in json.loads(config.JOBS_FILE.read_text("utf-8")):
            if j["status"] == "running":  # cut off when the studio restarted
                j["status"], j["error"] = "failed", "工作台重启，任务被中断，可以重新提交"
                j["stage"] = "失败"
            JOBS[j["id"]] = j
            if j["status"] == "queued":  # never started: keep its place in the queue
                j.pop("cancel", None)
                _queue.put_nowait(j["id"])
    except (OSError, ValueError, KeyError):
        pass


def _urls(refs: Any) -> Any:
    if isinstance(refs, list):
        return [recipes.url_of(r) for r in refs if isinstance(r, str) and ":" in r]
    return []


def public(job: dict[str, Any]) -> dict[str, Any]:
    out = {k: job.get(k) for k in PUBLIC_FIELDS}
    out["inputs_url"] = {k: _urls(v) for k, v in (job.get("params", {}).get("inputs") or {}).items()}
    if job.get("output"):
        out["url"] = recipes.url_of("o:" + job["output"])
        out["ref"] = "o:" + job["output"]
    if job.get("poster"):
        out["poster_url"] = recipes.url_of("o:" + job["poster"])
    if job["status"] == "done" and job["kind"] in ("image", "video"):
        out["can_refine"] = can_refine(job) is None
        out["can_upscale"] = max_scale(job) >= media.SCALES[0]
    src = edit_source(job)
    if src:
        out["edit_source"] = src
    return out


def edit_source(job: dict[str, Any]) -> dict[str, Any] | None:
    """The picture an image edit started from, for 「对比原图」: 改图's original, or the frame 「AI 改首帧」
    grabbed. Refine / upscale passes of an edit compare with their parent instead, so they get none.
    The size is read once (header only) and kept on the job; a deleted original just drops the button."""
    if job["kind"] != "image" or job["status"] != "done" or job.get("parent"):
        return None
    p = job.get("params") or {}
    if p.get("frame_src"):
        ref = f"d:{job['id']}_frame.png"
    elif job["recipe"] == "imgedit":
        ref = ((p.get("inputs") or {}).get("source") or [None])[0]
    else:
        return None
    try:
        path = recipes.resolve(ref) if ref else None
    except recipes.RecipeError:
        return None
    if not path:
        return None
    cached = job.get("edit_src") or {}
    if cached.get("ref") != ref:
        try:
            from PIL import Image
            with Image.open(path) as im:
                cached = {"ref": ref, "width": im.width, "height": im.height}
        except OSError:
            return None
        job["edit_src"] = cached
        mark_dirty()
    return {"url": recipes.url_of(ref), "width": cached["width"], "height": cached["height"], "kind": "image"}


def _prompt_title(prompt: str) -> str:
    """A readable title from an H3 prompt: skip alignment lines and section headers, prefer the summary."""
    m = re.search(r"^summary:\s*(.+)$", prompt, re.M)
    if m:
        return m.group(1)
    for line in prompt.splitlines():
        line = re.sub(r"^[a-z_]+:\s*", "", line.strip())
        line = re.sub(r"^\[Shot \d+\]\s*", "", line)
        if line and not line.startswith(("For the target video", "How the reference pictures", "<Subject")):
            return line
    return ""


def submit(recipe: str, kind: str, params: dict[str, Any], **extra: Any) -> dict[str, Any]:
    jid = time.strftime("%y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:4]
    title = (params.get("title") or params.get("idea") or _prompt_title(params.get("prompt") or "")).strip()
    job = {
        "id": jid, "recipe": recipe, "kind": kind, "params": params,
        "title": title.splitlines()[0][:80] if title else "",
        "status": "queued", "progress": 0.0, "stage": "排队中", "error": "", "output": "", "poster": "",
        "created": time.time(), "started": None, "finished": None,
        "parent": None, "project": None, "shot": None, "starred": False, **extra,
    }
    JOBS[jid] = job
    _save()
    _queue.put_nowait(jid)
    start_worker()  # brings the worker back if anything ever stopped it
    return job


async def import_video(src: Path, title: str, **extra: Any) -> dict[str, Any]:
    """A finished video brought in from outside (导演台「导入视频」): recorded as a done take of recipe "import",
    so choosing it, 接上一镜 / 无缝续拍 from it, 合成成片 and 模型放大 all treat it like a rendered one.
    The take gets its own file: an MP4 is hard-linked (copied across file systems), anything else becomes an
    MP4 at 24 fps, so deleting the take never touches the original upload or work."""
    jid = time.strftime("%y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:4]
    out = config.OUTPUTS / f"{jid}.mp4"
    if src.suffix.lower() == ".mp4":
        try:
            os.link(src, out)
        except OSError:
            await asyncio.to_thread(shutil.copy2, src, out)
    else:
        info = await media.run(media.probe, src)
        await media.run(media.cut, src, 0.0, float(info.get("duration") or 0), out)
    now = time.time()
    job = {
        "id": jid, "recipe": "import", "kind": "video", "params": {"title": title, "source": extra.pop("source", "")},
        "title": title[:80], "status": "done", "progress": 100.0, "stage": "", "error": "", "output": out.name,
        "poster": "", "created": now, "started": now, "finished": now,
        "parent": None, "project": None, "shot": None, "starred": False, **extra,
    }
    try:
        await _finish(job)
    except Exception:
        out.unlink(missing_ok=True)
        raise
    JOBS[jid] = job
    _save()
    return job


def adopt(records: list[dict[str, Any]]) -> None:
    """Add finished takes brought in by 导入短片 (their files are already in outputs/)."""
    for job in records:
        JOBS[job["id"]] = {"parent": None, "project": None, "shot": None, "starred": False, "started": None,
                           "finished": None, "progress": 100.0, "stage": "", "error": "", **job}
    _save()


def forget(ids: list[str]) -> None:
    """Undo adopt(): drop the records and their files (an import that failed halfway)."""
    for jid in ids:
        if jid in JOBS:
            delete(jid)


# ------------------------------------------------------------------ finishing passes
# "二采": re-render the take at a higher resolution with a light denoise (tela canvas pass).
# "模型放大": run an upscale model (ESRGAN / RCAN … from models/upscale_models) over every frame.
# A take's params["after"] lists the passes still to run; each one is queued when the previous finishes.
REFINE_DENOISE = {"light": 0.3, "medium": 0.45, "strong": 0.6}
FINISH_STEPS = ("refine", "upscale")
_PASS_KEYS = ("canvas_ref", "canvas_frames", "denoise", "size_override", "chained_from", "prompt_auto",
              "upscale_src", "upscale_model", "after", "title", "frame_src", "frame_at", "strength",
              "extend_ref", "extend_frames", "extend_keep", "dub_ref")


def _pass_params(src: dict[str, Any]) -> dict[str, Any]:
    return {k: v for k, v in src["params"].items() if k not in _PASS_KEYS}


def can_refine(src: dict[str, Any]) -> str | None:
    """Why a take cannot get a 二采 pass (None = it can)."""
    if src["recipe"] == "import":
        return "导入的视频没有提示词，不能二采，可以用模型放大"
    recipe = recipes.BY_ID.get(src["recipe"]) or {}
    if recipe.get("refine") is False:
        return f"「{recipe['name']}」的结果不能二采，可以用模型放大"
    if src.get("slot") == "image" and engine.is_ideogram((src.get("tela_request") or {}).get("model") or ""):
        return "Ideogram 4.6 不支持二采，可以用模型放大"
    if src.get("slot") == "image":
        return "原生高清出图已经是 4–16 MP，不需要二采"
    if (src.get("params") or {}).get("quality") == "ultra":
        return "超清已经在大尺寸上采过一遍，不需要二采，可以用模型放大"
    return None


def refine_of(src: dict[str, Any], strength: str = "medium", after: list[str] | None = None) -> dict[str, Any]:
    why = can_refine(src)
    if why:
        raise media.MediaError(why)
    w, h = src.get("width") or 0, src.get("height") or 0
    mp = (w * h) / 1e6
    target = min(max(mp * 1.8, 0.92), 1.4) if src["kind"] == "video" else min(mp * 2, 8.0)
    tw, th = media.size_for(w, h, target)
    p = _pass_params(src)
    p.update(canvas_ref="o:" + src["output"], denoise=REFINE_DENOISE[strength], size_override=f"{tw}x{th}",
             title=f"精修 · {src.get('title') or ''}", after=list(after or []))
    if src.get("tela_request", {}).get("seed", -1) >= 0:
        p["seed"] = src["tela_request"]["seed"]
    return submit(src["recipe"], src["kind"], p, parent=src["id"], project=src.get("project"), shot=src.get("shot"))


def max_scale(src: dict[str, Any]) -> float:
    """The largest factor whose result still fits (4K for a video, 8K for a still)."""
    side = max(src.get("width") or 0, src.get("height") or 0) or 1
    return media.MAX_SIDE["image" if src["kind"] == "image" else "video"] / side


def upscale_of(src: dict[str, Any], model: str | None = None, after: list[str] | None = None,
               scale: float = 2.0, fit: bool = False) -> dict[str, Any]:
    """Queue an upscale of a finished take. `fit` (finishing passes queued ahead of time) lowers a factor
    that would overshoot to the largest one that fits, instead of refusing."""
    names = media.upscalers()
    if not names:
        raise media.MediaError("模型目录里没有放大模型")
    scale = float(scale or 2.0)
    if fit:
        can = media.upscaler_info(model)["scales"] if model in names else media.SCALES
        fitting = [s for s in can if s <= scale and s <= max_scale(src) + 1e-6]
        if not fitting:
            raise media.MediaError("已经够大了，不需要再放大")
        scale = fitting[-1]
    if scale not in media.SCALES:
        raise media.MediaError(f"不支持放大 {scale:g} 倍")
    if scale > max_scale(src) + 1e-6:
        tw, th = media.upscale_target(src.get("width") or 0, src.get("height") or 0, scale)
        limit = "4K" if src["kind"] != "image" else "8K"
        raise media.MediaError(f"放大 {scale:g} 倍会到 {tw}×{th}，超过 {limit}，选小一点的倍数")
    infos = {n: media.upscaler_info(n) for n in names}
    if model is None:  # the best one that can do this factor
        model = next((n for n in names if scale in infos[n]["scales"]), None)
        if model is None:
            raise media.MediaError(f"没有能放大 {scale:g} 倍的模型")
    if model not in infos:
        raise media.MediaError(f"找不到放大模型 {model}")
    if scale not in infos[model]["scales"]:
        can = " / ".join(f"{s:g}×" for s in infos[model]["scales"])
        raise media.MediaError(f"{infos[model]['label']} 只能放大 {can}")
    p = _pass_params(src)
    p.update(upscale_src="o:" + src["output"], upscale_model=model, upscale_scale=scale,
             title=f"放大 {scale:g}× · {src.get('title') or ''}", after=list(after or []))
    return submit(src["recipe"], src["kind"], p, parent=src["id"], project=src.get("project"), shot=src.get("shot"))


def _follow_up(job: dict[str, Any]) -> None:
    after = [a for a in job["params"].get("after") or [] if a in FINISH_STEPS]
    if not after or job["kind"] not in ("image", "video"):
        return
    try:
        if after[0] == "refine":
            refine_of(job, "light", after[1:])
        else:
            upscale_of(job, None, after[1:], job["params"].get("upscale_scale") or 2.0, fit=True)
    except Exception:  # noqa: BLE001 - the take itself is fine; just log
        traceback.print_exc()


async def _upscale(job: dict[str, Any]) -> None:
    job["stage"] = "停掉引擎，腾出内存"
    await engine.stop_for_upscale()
    await _upscale_run(job)


async def _upscale_run(job: dict[str, Any]) -> None:
    p = job["params"]
    src = recipes.resolve(p["upscale_src"])
    ext = "png" if job["kind"] == "image" else "mp4"
    out = config.OUTPUTS / f"{job['id']}.{ext}"
    name = p["upscale_model"]
    scale = float(p.get("upscale_scale") or 2.0)
    if name.startswith("tela:"):
        await _tela_upscale(job, media.tela_upscaler_spec(name, scale), name, src, out)
        return
    model = config.MODELS / "upscale_models" / name
    job["stage"] = "放大中"
    proc = await asyncio.create_subprocess_exec(
        *config.pinned([sys.executable, str(config.SCRIPTS / "upscale.py"), str(model), str(src), str(out),
                        "--scale", f"{scale:g}"]), stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE,
        env=config.child_env())
    result: dict[str, Any] = {}
    assert proc.stdout is not None
    async for raw in proc.stdout:
        if job.get("cancel"):
            proc.kill()
            await proc.wait()
            out.unlink(missing_ok=True)
            raise tela_client.Cancelled()
        try:
            msg = json.loads(raw)
        except ValueError:
            continue
        if "progress" in msg:
            job["progress"] = msg["progress"]
        else:
            result = msg
    err = (await proc.stderr.read()).decode(errors="replace") if proc.stderr else ""
    if await proc.wait() != 0 or "done" not in result:
        raise media.MediaError("放大失败：" + (result.get("error") or err.strip().splitlines()[-1:] or ["未知错误"])[-1])
    job["tela_request"] = {"upscale_model": p["upscale_model"], "scale": scale, "source": p["upscale_src"]}
    job["output"] = out.name


async def _tela_upscale(job: dict[str, Any], alias: str, name: str, src: Path, out: Path) -> None:
    """tela's native upscalers (SeedVR2 / RelayVSR) through the Apptainer wrapper; keeps fps and audio."""
    job["stage"] = f"放大中（{media.upscaler_info(name)['label']}）"
    proc = await asyncio.create_subprocess_exec(
        *config.pinned([str(config.TELA_WRAPPER), "render", "-i", str(src), "--upscaler", alias, "-o", str(out)]),
        stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.STDOUT, env=config.child_env())
    tail: list[str] = []
    assert proc.stdout is not None
    while True:
        try:
            raw = await asyncio.wait_for(proc.stdout.readline(), timeout=2)
        except asyncio.TimeoutError:
            raw = None
        if job.get("cancel"):
            proc.kill()
            await proc.wait()
            out.unlink(missing_ok=True)
            raise tela_client.Cancelled()
        if raw == b"":
            break
        if raw:
            tail = (tail + [raw.decode(errors="replace").strip()])[-20:]
    if await proc.wait() != 0 or not out.exists():
        msg = next((t for t in reversed(tail) if "error" in t.lower() or "not found" in t.lower()), tail[-1] if tail else "")
        raise media.MediaError("放大失败：" + msg)
    job["tela_request"] = {"upscaler": alias, "source": job["params"]["upscale_src"]}
    job["output"] = out.name


def listing(project: str | None = None, limit: int = 300) -> list[dict[str, Any]]:
    js = [j for j in JOBS.values() if project is None or j.get("project") == project]
    return sorted(js, key=lambda j: j["created"], reverse=True)[:limit]


def cancel(jid: str) -> dict[str, Any]:
    job = JOBS[jid]
    if job["status"] == "queued":
        job["status"], job["stage"], job["finished"] = "cancelled", "已取消", time.time()
    elif job["status"] == "running":
        job["cancel"] = True
        job["stage"] = "正在取消…"
    _save()
    return job


def delete(jid: str) -> None:
    job = JOBS.pop(jid)
    for name in (job.get("output"), job.get("poster")):
        if name:
            for p in (config.OUTPUTS / name, (config.OUTPUTS / name).with_suffix(".json")):
                p.unlink(missing_ok=True)
    for p in config.DERIVED.glob(f"{jid}_*"):
        p.unlink(missing_ok=True)
    _save()


def mark_dirty() -> None:
    global _dirty
    _dirty = True


# ------------------------------------------------------------------ running
async def _render(job: dict[str, Any]) -> None:
    if job["params"].get("upscale_src"):
        await _upscale(job)
        return
    prep = PREPARE.get(job.get("origin") or "")
    if prep:
        await prep(job)  # director: write the prompt / pick the previous shot's last frame
    def stage(text: str) -> None:
        job["stage"] = text

    def cancelled() -> bool:
        return bool(job.get("cancel"))

    # the slots may hold different models: restart the engine for another LoRA, or let the request
    # itself switch the checkpoint (then the first ≈1 min is tela loading weights)
    job["slot"] = engine.slot_for(job["recipe"], job["params"])
    switching = await engine.ensure(job["slot"], stage, cancelled)
    pair = engine.pair_of(job["slot"])  # the LoRAs live in the engine, not in the request: keep them on the job
    job["loras"] = ([{"file": pair["lora"], "strength": 1.0}] if pair.get("lora") not in (None, "none") else []) \
        + list(pair.get("styles") or [])
    job["stage"] = "准备素材"
    payload = await recipes.payload(job)
    job["tela_request"] = payload
    ext = "png" if job["kind"] == "image" else "mp4"
    out = config.OUTPUTS / f"{job['id']}.{ext}"

    if job["kind"] == "image":
        job["stage"] = "换模型并出图（约 1 分钟）" if switching else "出图中"
        res = await tela_client.generate_image(payload, out, cancelled)
    else:
        job["stage"] = "渲染中"

        def progress(pct: float, info: dict[str, Any]) -> None:
            job["progress"] = round(pct, 1)
            if info.get("status") == "queued":
                job["stage"] = "等待引擎"
            else:
                job["stage"] = "换模型（约 1 分钟）" if switching and pct <= 0 else "渲染中"

        res = await tela_client.generate_video(payload, out, progress, cancelled)
        if job["params"].get("extend_ref") or recipes.BY_ID[job["recipe"]].get("extend"):
            job["stage"] = "接上原视频"
            await _extend_finish(job, out)
        elif recipes.BY_ID[job["recipe"]].get("dub"):
            job["stage"] = "把新声音放回原视频"
            await _dub_finish(job, out)
        canvas = job["params"].get("canvas_ref")
        keep = job["params"].get("canvas_frames")
        if canvas and keep and job["kind"] == "video":   # the canvas was padded: back to the take's own length
            tmp = out.with_name(out.stem + "_long.mp4")
            out.rename(tmp)
            await media.run(media.trim, tmp, 0.0, int(keep), out)
            tmp.unlink(missing_ok=True)
        if canvas:  # refine pass renders silently: put the original sound back
            src = recipes.resolve(canvas)
            if (await media.run(media.probe, src)).get("has_audio"):
                tmp = out.with_name(out.stem + "_v.mp4")
                out.rename(tmp)
                await media.run(media.copy_audio, tmp, src, out)
                tmp.unlink(missing_ok=True)
    job["tela_response"] = {k: v for k, v in res.items() if k != "data"} if isinstance(res, dict) else {}
    job["output"] = out.name


async def _extend_finish(job: dict[str, Any], out: Path) -> None:
    """tela returns the locked 1.6 s of the old clip followed by the new part. A director shot keeps only
    the new part (it plays right after the previous shot); 续拍 joins the whole original in front."""
    p = job["params"]
    n = recipes.EXTEND_ANCHOR
    full = out.with_name(out.stem + "_full.mp4")
    out.rename(full)
    info = await media.run(media.probe, full)
    try:
        if p.get("extend_ref"):   # director 「无缝续拍」
            await media.run(media.cut, full, n / media.FPS, info["duration"], out)
        else:
            src = recipes.resolve(p["inputs"]["video"][0])
            head = config.DERIVED / f"{job['id']}_head.mp4"
            start = float(p.get("extend_from") or 0)
            if start > 0.05:   # the original up to where the locked part starts, then tela's clip as is
                await media.run(media.cut, src, 0, start, head)
                await media.run(media.assemble, [head, full], out, info["width"], info["height"])
                head.unlink(missing_ok=True)
            else:
                full.rename(out)
    finally:
        full.unlink(missing_ok=True)


async def _dub_finish(job: dict[str, Any], out: Path) -> None:
    """Put tela's new soundtrack under the untouched picture (an .mp4 source is not re-encoded at all)."""
    p = job["params"]
    src = recipes.resolve(p["inputs"]["video"][0])
    info = await media.run(media.probe, src)
    start = max(0.0, float(p.get("video_start") or 0))
    dubbed = out.with_name(out.stem + "_dub.mp4")
    out.rename(dubbed)
    part = src
    if start > 0.01 or info["duration"] - start > recipes.MAX_SECONDS + 0.01 or src.suffix.lower() != ".mp4":
        part = config.DERIVED / f"{job['id']}_part.mp4"
        await media.run(media.cut, src, start, min(info["duration"], start + recipes.MAX_SECONDS), part)
    try:
        await media.run(media.copy_audio, part, dubbed, out)
    finally:
        dubbed.unlink(missing_ok=True)
        if part != src:
            part.unlink(missing_ok=True)


async def _finish(job: dict[str, Any]) -> None:
    out = config.OUTPUTS / job["output"]
    info = await media.run(media.probe, out)
    job.update(width=info.get("width"), height=info.get("height"), duration=info.get("duration"))
    if job["kind"] in ("video", "film"):
        poster = config.OUTPUTS / f"{job['id']}.jpg"
        try:
            await media.run(media.poster, out, poster, min(0.6, (info.get("duration") or 1) / 3))
            job["poster"] = poster.name
        except media.MediaError:
            pass
    meta = {k: job.get(k) for k in ("id", "recipe", "kind", "title", "params", "parent", "project",
                                    "shot", "tela_request", "tela_response")}
    out.with_suffix(".json").write_text(json.dumps(meta, ensure_ascii=False, indent=2), "utf-8")


# ------------------------------------------------------------------ picking the next job
# Going from one slot to another whose LoRAs differ restarts tela (≈20 s with a warm disk cache, ≈1.5 min
# cold), and a checkpoint swap reloads weights. So when slots are mixed in the queue, the next job is
# the oldest one the loaded engine serves as it is. Upscales stop the engine (memory), so while it runs they
# wait for the renders it serves, and once it is stopped the remaining upscales go before anything that would
# start it again: like jobs run back to back. Order still holds where it matters:
#   - the oldest job goes first once it has been passed over MAX_BYPASS times
#   - shots of one director project keep their order (「接上一镜」 needs the previous shot first)
#   - a job that reads the output of a job still waiting never moves ahead of it
MAX_BYPASS = 3
BYPASSED_STAGE = "排队中 · 先跑同一套模型的任务"


def _switch_cost(job: dict[str, Any], loaded: dict[str, Any], engine_cfg: dict[str, Any], up: bool = True) -> int:
    """0 = runs as things are, 1 = the request swaps the checkpoint, 2 = the engine has to stop or (re)start."""
    if job["kind"] == "film":
        return 0  # no diffusion engine involved
    if job["params"].get("upscale_src"):
        return 2 if up else 0  # an upscale stops a running engine first
    if not up:
        return 2  # a render starts the engine anyway
    try:
        want = engine.pair_of(engine.slot_for(job["recipe"], job["params"]), engine_cfg)
    except Exception:  # noqa: BLE001 - unknown recipe or slot: let it run in order and fail there
        return 2
    if engine.lora_key(want) != engine.lora_key(loaded):
        return 2
    return 0 if want.get("checkpoint") == loaded.get("checkpoint") else 1


def _pick() -> dict[str, Any] | None:
    queued = sorted((j for j in JOBS.values() if j["status"] == "queued"), key=lambda j: j["created"])
    if not queued:
        return None
    head = queued[0]
    if len(queued) == 1 or head.get("bypassed", 0) >= MAX_BYPASS:
        return head
    loaded, engine_cfg, up = config.loaded_engine(), config.load_engine(), engine.is_running()
    best, best_cost = head, _switch_cost(head, loaded, engine_cfg, up)
    older_projects: set[str] = set()
    older_ids: list[str] = []
    for j in queued:
        blob = json.dumps(j["params"], ensure_ascii=False)
        blocked = (j.get("project") in older_projects) or any(f"o:{jid}." in blob for jid in older_ids)
        if j.get("project"):
            older_projects.add(j["project"])
        older_ids.append(j["id"])
        if j is head or blocked or best_cost == 0:
            continue
        cost = _switch_cost(j, loaded, engine_cfg, up)
        if cost < best_cost:
            best, best_cost = j, cost
    if best is not head:
        for j in queued:
            if j["created"] < best["created"]:
                j["bypassed"] = j.get("bypassed", 0) + 1
                j["stage"] = BYPASSED_STAGE
    return best


async def _worker_loop() -> None:
    while True:
        await _queue.get()  # one wake-up per submitted job; which job runs is decided here
        job = _pick()
        if job is None:
            continue
        try:
            await _run(job)
        except Exception:  # noqa: BLE001 - the loop itself must survive anything one job does
            traceback.print_exc()


async def _run(job: dict[str, Any]) -> None:
    job["status"], job["started"], job["stage"] = "running", time.time(), "开始"
    _save()
    try:
        if job["kind"] == "film":
            if FILM is None:
                raise RuntimeError("导演台没有加载")
            out = config.OUTPUTS / f"{job['id']}.mp4"
            job["stage"] = "合成中"
            await FILM(job, out)
            job["output"] = out.name
        else:
            await _render(job)
        job["stage"] = "收尾"
        await _finish(job)
        job["status"], job["progress"], job["stage"] = "done", 100.0, "完成"
        _follow_up(job)
    except tela_client.Cancelled:
        job["status"], job["stage"] = "cancelled", "已取消"
    except (recipes.RecipeError, media.MediaError, tela_client.TelaError, llm.LLMError) as exc:
        job["status"], job["error"], job["stage"] = "failed", str(exc), "失败"
    except Exception as exc:  # noqa: BLE001 - surface any failure to the UI
        job["status"], job["error"], job["stage"] = "failed", disk_error(exc) or f"{type(exc).__name__}: {exc}", "失败"
        if not disk_error(exc):
            traceback.print_exc()
    job.pop("cancel", None)
    job["finished"] = time.time()
    _save()


async def _autosave() -> None:
    while True:
        await asyncio.sleep(5)
        if _dirty:
            _save()


_autosaver: asyncio.Task | None = None


def start_worker() -> None:
    global _worker, _autosaver
    if _worker is None or _worker.done():
        _worker = asyncio.create_task(_worker_loop())
    if _autosaver is None or _autosaver.done():
        _autosaver = asyncio.create_task(_autosave())


# ------------------------------------------------------------------ short LLM tasks
# Browser polls these, so every HTTP request stays short (the Jupyter proxy cuts at ~300 s).
TASKS: dict[str, dict[str, Any]] = {}


def spawn_task(coro: Awaitable[Any]) -> str:
    tid = uuid.uuid4().hex[:10]
    TASKS[tid] = {"id": tid, "status": "running", "result": None, "error": "", "created": time.time()}

    async def runner() -> None:
        try:
            TASKS[tid]["result"] = await coro
            TASKS[tid]["status"] = "done"
        except Exception as exc:  # noqa: BLE001
            TASKS[tid]["status"], TASKS[tid]["error"] = "failed", str(exc)
            if not isinstance(exc, (llm.LLMError, recipes.RecipeError, media.MediaError)):
                traceback.print_exc()

    asyncio.create_task(runner())
    for k in [k for k, t in TASKS.items() if time.time() - t["created"] > 3600]:
        TASKS.pop(k, None)
    return tid
