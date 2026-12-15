"""Tela Studio — FastAPI app.

Run:  scripts/run_ui.sh   (binds 127.0.0.1 only)
All browser URLs are relative so the UI also works behind a path proxy such as
https://jupyter.example.org/user/<you>/proxy/<port>/ (set WORKBENCH_PUBLIC_URL).
"""
from __future__ import annotations

import asyncio
import gzip
import hashlib
import json
import os
import re
import time
import uuid
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Any, Literal

from fastapi import FastAPI, File, Form, Header, HTTPException, Request, UploadFile
from fastapi.responses import FileResponse, JSONResponse, Response, StreamingResponse
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel, Field

from . import config, director, downloads, engine, jobs, library, llm, media, prompts, recipes, sharing, uploads, zipstream

# Host header allow-list: blocks DNS-rebinding from random web pages. A proxy such as
# jupyter-server-proxy forwards the browser's Host unchanged, so WORKBENCH_PUBLIC_URL's host is allowed too.
ALLOWED_HOSTS = {h.strip() for h in os.environ.get("WORKBENCH_ALLOWED_HOSTS", "127.0.0.1,localhost").split(",")
                 if h.strip()}
if config.PUBLIC_URL:
    ALLOWED_HOSTS.add(config.PUBLIC_URL.split("://", 1)[-1].split("/", 1)[0].rsplit(":", 1)[0])
LIMITS_MB = {"image": 30, "video": 500, "audio": 100}


@asynccontextmanager
async def lifespan(_app: FastAPI):
    jobs.load()
    jobs.start_worker()
    yield


app = FastAPI(title="Tela Studio", lifespan=lifespan)


@app.middleware("http")
async def check_host(request: Request, call_next):
    host = (request.headers.get("host") or "").rsplit(":", 1)[0].strip("[]")
    if host not in ALLOWED_HOSTS:
        return JSONResponse({"detail": f"host '{host}' not allowed"}, status_code=403)
    return await call_next(request)


@app.exception_handler(recipes.RecipeError)
@app.exception_handler(director.DirectorError)
@app.exception_handler(media.MediaError)
@app.exception_handler(uploads.UploadError)
@app.exception_handler(library.LibraryError)
@app.exception_handler(downloads.DownloadError)
@app.exception_handler(sharing.ShareError)
async def user_error(_req: Request, exc: Exception) -> JSONResponse:
    return JSONResponse({"detail": str(exc)}, status_code=400)


@app.middleware("http")
async def revalidate_frontend(request: Request, call_next):
    """The page's JS/CSS change while the UI runs. Without a Cache-Control header browsers keep them
    for a while on their own (ES modules too), so a plain reload shows the old page. no-cache makes the
    browser ask every time; an unchanged file costs a 304."""
    resp = await call_next(request)
    if request.url.path.startswith("/static/"):
        resp.headers["Cache-Control"] = "no-cache"
    return resp


app.mount("/static", StaticFiles(directory=config.FRONTEND), name="static")
app.mount("/files/outputs", StaticFiles(directory=config.OUTPUTS), name="outputs")
app.mount("/files/uploads", StaticFiles(directory=config.UPLOADS), name="uploads")
app.mount("/files/derived", StaticFiles(directory=config.DERIVED), name="derived")


@app.get("/")
def index() -> FileResponse:
    return FileResponse(config.FRONTEND / "index.html", headers={"Cache-Control": "no-cache"})


# ---------------------------------------------------------------- status + engine
@app.get("/api/status")
async def status() -> dict[str, Any]:
    active = [j for j in jobs.JOBS.values() if j["status"] in ("queued", "running")]
    # no LLM check here: this is polled, and every check is a request to the provider (with the key)
    return {"engine": await engine.status(), "guides_ready": prompts.guides_ready(), "queue": len(active)}


@app.get("/api/llm/status")
async def llm_status() -> dict[str, Any]:
    """Is the prompt AI reachable? Asked only when someone looks (settings page, 「重新检测」)."""
    return await llm.status()


@app.get("/api/recipes")
def recipe_list() -> dict[str, Any]:
    return recipes.public()


@app.get("/api/engine")
async def engine_info() -> dict[str, Any]:
    return {**await engine.status(), "available": {**engine.available(),
                                                       "upscalers": [media.upscaler_info(n) for n in media.upscalers()],
                                                       "upscale_scales": list(media.SCALES),
                                                       "upscale_max_side": media.MAX_SIDE}}


class StyleReq(BaseModel):
    file: str
    strength: float = 1.0


class SlotReq(BaseModel):
    checkpoint: str
    lora: str = "none"
    steps: int | None = Field(None, ge=1, le=config.MAX_STEPS)  # None = recommended for the model
    styles: list[StyleReq] = []  # extra LoRAs stacked on top, any number


class EngineReq(BaseModel):
    action: Literal["start", "stop", "restart", "free", "save"]
    fl2va: SlotReq | None = None
    ref2va: SlotReq | None = None
    image: SlotReq | None = None  # checkpoint "" = follow the video slots


@app.post("/api/engine")
async def engine_control(req: EngineReq) -> dict[str, Any]:
    if req.action == "save":
        avail = engine.available()
        slots = {}
        for name in config.ENGINE_SLOTS:
            sr: SlotReq | None = getattr(req, name)
            if sr is None:
                continue
            if not sr.checkpoint and name != "image":
                raise HTTPException(400, "请选择基模")
            if sr.checkpoint and sr.checkpoint not in avail["checkpoints"]:
                raise HTTPException(400, f"找不到模型文件 {sr.checkpoint}")
            if sr.lora != "none" and sr.lora not in avail["loras"]:
                raise HTTPException(400, f"找不到 LoRA 文件 {sr.lora}")
            bad = engine.slot_problem(name, sr.checkpoint, sr.lora)
            if bad:
                raise HTTPException(400, bad)
            styles = sr.styles if (sr.checkpoint or name != "image") else []  # styles need the native image model
            seen = {sr.lora}
            for st in styles:
                if st.file not in avail["loras"]:
                    raise HTTPException(400, f"找不到 LoRA 文件 {st.file}")
                if st.file in seen:
                    raise HTTPException(400, f"{st.file} 在这一栏里重复了")
                seen.add(st.file)
                if not -2.0 <= st.strength <= 2.0:
                    raise HTTPException(400, f"{st.file} 的强度要在 -2 到 2 之间")
                bad = engine.check_pair(sr.checkpoint, st.file)
                if bad:
                    raise HTTPException(400, f"{st.file}：{bad}")
            slots[name] = {"checkpoint": sr.checkpoint, "lora": "none" if name == "image" else sr.lora,
                           "styles": [{"file": st.file, "strength": round(st.strength, 3)} for st in styles],
                           "steps": sr.steps}
        config.save_engine(slots)
        return await engine.status()
    try:
        return await engine.control(req.action)
    except Exception as exc:  # noqa: BLE001
        raise HTTPException(502, f"引擎操作失败：{exc}") from exc


# ---------------------------------------------------------------- uploads
# Large files come in pieces: a proxy in front (e.g. a JupyterHub site's gateway) may refuse any single
# request above a few MB with 413, before it reaches this server. The browser PUTs each piece to
# /api/chunks/<id>?offset=<n> in order, then calls the real endpoint with chunks=<id> instead of a file.
CHUNKS = config.VAR / "tmp"
CHUNK_ID = re.compile(r"^[0-9a-f]{16,32}$")
CHUNK_MAX_TOTAL = 40 << 30
CHUNK_MAX_PIECE = 16 << 20


def _chunk_path(cid: str) -> Path:
    if not CHUNK_ID.match(cid or ""):
        raise HTTPException(400, "上传编号无效")
    return CHUNKS / f"chunk-{cid}.part"


@app.put("/api/chunks/{cid}")
async def upload_chunk(cid: str, offset: int, request: Request) -> dict[str, int]:
    path = _chunk_path(cid)
    CHUNKS.mkdir(parents=True, exist_ok=True)
    if offset == 0:   # a new upload: drop pieces of uploads abandoned more than a day ago
        for old in CHUNKS.glob("chunk-*.part"):
            if time.time() - old.stat().st_mtime > 86400:
                old.unlink(missing_ok=True)
    have = path.stat().st_size if path.exists() else 0
    if offset > have or offset < 0:
        raise HTTPException(409, f"上传顺序乱了（服务器已有 {have} 字节）")
    body = await request.body()
    if len(body) > CHUNK_MAX_PIECE or offset + len(body) > CHUNK_MAX_TOTAL:
        raise HTTPException(400, "文件太大")
    with path.open("r+b" if path.exists() else "wb") as f:
        f.truncate(offset)   # a piece sent again (its answer got lost) replaces what came before
        f.seek(offset)
        f.write(body)
    return {"size": offset + len(body)}


async def _incoming(file: UploadFile | None, chunks: str | None) -> tuple[Path | None, str]:
    """The assembled file of a piecewise upload (or None for an ordinary one) and the original name."""
    if chunks:
        path = _chunk_path(chunks)
        if not path.is_file():
            raise HTTPException(400, "上传没有完成，请重新选择文件")
        return path, ""
    if file is None:
        raise HTTPException(400, "没有收到文件")
    return None, file.filename or ""


async def _read_upload(file: UploadFile | None, part: Path | None):
    """The upload's bytes in 1 MB blocks, from the request or from the assembled pieces."""
    if part is None:
        while chunk := await file.read(1 << 20):
            yield chunk
        return
    with part.open("rb") as f:
        while chunk := f.read(1 << 20):
            yield chunk


@app.post("/api/upload")
async def upload(file: UploadFile | None = File(None), chunks: str | None = Form(None),
                 filename: str = Form("")) -> dict[str, Any]:
    part, original = await _incoming(file, chunks)
    original = original or filename
    try:
        return await _store_upload(file, part, original)
    finally:
        if part:
            part.unlink(missing_ok=True)


async def _store_upload(file: UploadFile | None, part: Path | None, original: str) -> dict[str, Any]:
    ext = os.path.splitext(original)[1].lower()
    ext = ".jpg" if ext == ".jpeg" else ext
    kind = media.kind_of(config.UPLOADS / f"x{ext}")
    if kind is None:
        raise HTTPException(400, "支持图片（png/jpg/webp）、视频（mp4/mov/webm）和音频（wav/mp3/flac/m4a）")
    limit = LIMITS_MB[kind] * 1024 * 1024
    tmp = config.UPLOADS / f".up-{uuid.uuid4().hex}{ext}"
    h, size = hashlib.sha256(), 0
    try:
        with tmp.open("wb") as f:
            async for chunk in _read_upload(file, part):
                size += len(chunk)
                if size > limit:
                    raise HTTPException(400, f"文件超过 {LIMITS_MB[kind]} MB")
                h.update(chunk)
                f.write(chunk)
        name = h.hexdigest()[:16] + ext
        dest = config.UPLOADS / name
        meta_path = config.UPLOADS / f"{name}.json"
        if dest.exists():  # content-addressed: the same file is stored once
            tmp.unlink()
        else:
            tmp.replace(dest)
        if meta_path.exists():
            info = json.loads(meta_path.read_text())
        else:
            try:
                info = await media.run(media.probe, dest)
            except Exception as exc:  # noqa: BLE001
                dest.unlink(missing_ok=True)
                raise HTTPException(400, f"读不了这个文件：{exc}") from exc
            info["original"] = original[:120]
            meta = await media.run(media.tela_meta, dest)   # rendered by tela: its settings ride along
            info["tela"] = media.tela_params(meta) if meta else None
            if kind == "video":
                try:
                    info["cuts"] = await media.run(media.scene_cuts, dest)
                except Exception:  # noqa: BLE001 - a hint only, never block the upload
                    info["cuts"] = []
            meta_path.write_text(json.dumps(info, ensure_ascii=False))
    finally:
        tmp.unlink(missing_ok=True)
    return {"ref": f"u:{name}", "url": f"files/uploads/{name}", **info}


# ---------------------------------------------------------------- 素材页
@app.get("/api/uploads")
def uploads_list() -> dict[str, Any]:
    return uploads.listing()


@app.delete("/api/uploads/{name}")
def uploads_delete(name: str) -> dict[str, Any]:
    return uploads.delete(name)


class UploadPick(BaseModel):
    names: list[str] = Field(..., max_length=5000)
    only_unused: bool = False


@app.post("/api/uploads/delete")
def uploads_delete_many(req: UploadPick) -> dict[str, Any]:
    return uploads.delete_many(req.names, req.only_unused)


@app.get("/api/uploads/zip")
def uploads_zip(names: str) -> StreamingResponse:
    entries = uploads.zip_entries([n for n in names.split(",") if n])
    return StreamingResponse(zipstream.stream(entries), media_type="application/zip",
                             headers={"Content-Disposition": zipstream.disposition(f"素材_{len(entries)}个.zip")})


@app.get("/api/media")
async def media_info(ref: str) -> dict[str, Any]:
    path = recipes.resolve(ref)
    meta = path.with_name(path.name + ".json")
    if path.parent == config.UPLOADS and meta.exists():
        info = json.loads(meta.read_text())
    else:
        info = await media.run(media.probe, path)
    return {"ref": ref, "url": recipes.url_of(ref), **info}


# ---------------------------------------------------------------- prompt assistant
class PromptReq(BaseModel):
    recipe: str
    idea: str = ""
    inputs: dict[str, list[str]] = {}
    seconds: float = Field(5.0, ge=1, le=22)
    sound: Literal["generate", "none", "keep"] = "generate"
    video_start: float = Field(0, ge=0)
    aspect: str = "auto"   # 出图 / 改图: "auto" lets the expander pick (or keep) the canvas


@app.post("/api/prompt")
async def make_prompt(req: PromptReq) -> dict[str, str]:
    if not req.idea.strip() and not any(req.inputs.values()):
        raise HTTPException(400, "先写一句想法，或者放上素材")
    return {"task": jobs.spawn_task(prompts.for_recipe(req.recipe, req.idea, req.inputs, req.seconds, req.sound,
                                                         video_start=req.video_start, aspect=req.aspect))}


# ---------------------------------------------------------------- model downloads
class DownloadReq(BaseModel):
    url: str = Field(..., min_length=8, max_length=2000)
    folder: str | None = None


@app.get("/api/downloads")
def downloads_list() -> dict[str, Any]:
    return {**downloads.folders(), "items": downloads.listing()}


@app.post("/api/downloads")
async def downloads_start(req: DownloadReq) -> dict[str, Any]:
    return await downloads.start(req.url, req.folder or None)


@app.delete("/api/downloads/{tid}")
def downloads_cancel(tid: str) -> dict[str, Any]:
    return downloads.cancel(tid)


@app.get("/api/tasks/{tid}")
def task(tid: str) -> dict[str, Any]:
    t = jobs.TASKS.get(tid)
    if not t:
        raise HTTPException(404, "任务已过期，请重新发起")
    return t


# ---------------------------------------------------------------- render jobs
class DialReq(BaseModel):
    name: str
    strength: float = Field(1.0, ge=-3, le=3)


class JobReq(BaseModel):
    recipe: str
    prompt: str = Field(..., min_length=1, max_length=40000)
    idea: str = ""
    inputs: dict[str, list[str]] = {}
    aspect: str = "auto"
    quality: Literal["draft", "standard", "fine", "ultra"] = "standard"
    seconds: float = Field(5.0, ge=0.5, le=22)
    sound: Literal["generate", "none", "keep"] = "generate"
    video_start: float = Field(0, ge=0)
    seed: int = -1
    steps: int | None = Field(None, ge=1, le=60)
    cfg: float | None = Field(None, ge=0, le=15)
    negative: str = ""
    count: int = Field(1, ge=1, le=4)
    after: list[Literal["refine", "upscale"]] = []  # finishing passes: 二采, then model upscale
    upscale_scale: float = Field(2.0, ge=1.0, le=4.0)
    control_mode: Literal["canny", "raw"] = "canny"              # 结构控制
    control_strength: Literal["loose", "medium", "strict"] = "medium"
    guidance: bool = False   # CFG > 1 only: zero-star + tcfg
    slg: bool = False        # CFG > 1 only: skip-layer guidance
    dials: list[DialReq] = Field([], max_length=4)


@app.post("/api/jobs")
def create_job(req: JobReq) -> list[dict[str, Any]]:
    params = req.model_dump(exclude={"count"})
    pl = recipes.plan(req.recipe, params)  # validate now, so mistakes show before queueing
    known = set(recipes.dials())
    bad = [d.name for d in req.dials if d.name not in known]
    if bad:
        raise HTTPException(400, f"找不到旋钮 {bad[0]}")
    if "upscale" in req.after and not media.upscalers():
        raise HTTPException(400, "没有可用的放大模型")
    after = [s for s in jobs.FINISH_STEPS if s in req.after]
    if pl["recipe"].get("refine") is False or engine.slot_for(req.recipe, params) == "image" or pl.get("lift"):
        after = [s for s in after if s != "refine"]  # 二采 makes no sense here; keep the upscale
    params["after"] = after
    out = []
    for i in range(req.count):
        p = dict(params, seed=(req.seed + i if req.seed >= 0 else -1))
        out.append(jobs.public(jobs.submit(req.recipe, pl["recipe"]["kind"], p)))
    return out


class RefineReq(BaseModel):
    strength: Literal["light", "medium", "strong"] = "medium"


@app.post("/api/jobs/{jid}/refine")
def refine(jid: str, req: RefineReq) -> dict[str, Any]:
    src = jobs.JOBS.get(jid)
    if not src or src["status"] != "done" or src["kind"] not in ("image", "video"):
        raise HTTPException(400, "只能精修已经完成的图片或视频")
    return jobs.public(jobs.refine_of(src, req.strength))  # MediaError → 400 with the reason


class FrameEditReq(BaseModel):
    video: str
    at: float = Field(0, ge=0)
    idea: str = Field(..., min_length=1, max_length=2000)
    strength: Literal["light", "medium", "strong"] = "medium"


@app.post("/api/frame-edit")
def frame_edit(req: FrameEditReq) -> dict[str, Any]:
    """AI 改首帧: repaint the video's first frame with the edit, as an ordinary image job."""
    if media.kind_of(recipes.resolve(req.video)) != "video":
        raise HTTPException(400, "需要一个视频")
    if not engine.supports("image"):
        raise HTTPException(400, "「设置」里的出图模型不可用")
    params = {"inputs": {}, "prompt": "", "idea": req.idea, "aspect": "auto", "quality": "standard",
              "frame_src": req.video, "frame_at": req.at, "strength": req.strength,
              "seed": -1, "title": f"改首帧 · {req.idea}"}
    return jobs.public(jobs.submit("image", "image", params, origin="frame_edit"))


class UpscaleReq(BaseModel):
    model: str | None = None
    scale: float = Field(2.0, ge=1.0, le=4.0)


@app.post("/api/jobs/{jid}/upscale")
def upscale(jid: str, req: UpscaleReq) -> dict[str, Any]:
    src = jobs.JOBS.get(jid)
    if not src or src["status"] != "done" or src["kind"] not in ("image", "video"):
        raise HTTPException(400, "只能放大已经完成的图片或视频")
    try:
        return jobs.public(jobs.upscale_of(src, req.model, scale=req.scale))
    except media.MediaError as exc:
        raise HTTPException(400, str(exc)) from exc


@app.get("/api/jobs")
def list_jobs(request: Request, project: str | None = None, limit: int = 300) -> Response:
    # polled every 1.5 s while something renders, through the Jupyter proxy: gzip cuts it ~8x
    # (only this JSON; a global gzip middleware would also wrap video files and break seeking)
    body = json.dumps([jobs.public(j) for j in jobs.listing(project, limit)], ensure_ascii=False).encode()
    if "gzip" in request.headers.get("accept-encoding", "") and len(body) > 2048:
        return Response(gzip.compress(body, 5), media_type="application/json",
                        headers={"Content-Encoding": "gzip", "Vary": "Accept-Encoding"})
    return Response(body, media_type="application/json")


def _job(jid: str) -> dict[str, Any]:
    if jid not in jobs.JOBS:
        raise HTTPException(404, "找不到这个作品")
    return jobs.JOBS[jid]


@app.post("/api/jobs/{jid}/cancel")
def cancel_job(jid: str) -> dict[str, Any]:
    _job(jid)
    return jobs.public(jobs.cancel(jid))


@app.post("/api/jobs/{jid}/star")
def star_job(jid: str) -> dict[str, Any]:
    j = _job(jid)
    j["starred"] = not j.get("starred")
    jobs.mark_dirty()
    return jobs.public(j)


class JobPick(BaseModel):
    ids: list[str] = Field(..., max_length=5000)


@app.post("/api/jobs/delete")
def delete_jobs(req: JobPick) -> dict[str, Any]:
    """Delete several finished/failed/cancelled jobs with their files; queued or running ones are skipped."""
    deleted, skipped = [], []
    for jid in dict.fromkeys(req.ids):
        job = jobs.JOBS.get(jid)
        if not job:
            continue
        if job["status"] in ("queued", "running"):
            skipped.append(jid)
            continue
        jobs.delete(jid)
        deleted.append(jid)
    return {"deleted": deleted, "skipped": skipped}


@app.get("/api/jobs/zip")
def jobs_zip(ids: str) -> StreamingResponse:
    """The chosen finished takes as one zip (stored, streamed). Named <title>_<id>.<ext>."""
    picked = [jobs.JOBS[j] for j in dict.fromkeys(ids.split(",")) if j in jobs.JOBS]
    files = [(config.OUTPUTS / j["output"], j) for j in picked
             if j["status"] == "done" and j.get("output") and (config.OUTPUTS / j["output"]).is_file()]
    if not files:
        raise HTTPException(400, "选中的作品里没有出好的文件")
    # titles are often the whole prompt: keep the first words, the id makes the name unique
    names = zipstream.unique([f"{j['id']}_{zipstream.safe_name((j.get('title') or '')[:24], '')}".rstrip("_") + p.suffix
                              for p, j in files])
    return StreamingResponse(zipstream.stream([(p, n) for (p, _), n in zip(files, names)]), media_type="application/zip",
                             headers={"Content-Disposition": zipstream.disposition(f"作品_{len(files)}个.zip")})


@app.delete("/api/jobs/{jid}")
def delete_job(jid: str) -> dict[str, str]:
    if _job(jid)["status"] in ("queued", "running"):
        raise HTTPException(400, "先取消这个任务再删除")
    jobs.delete(jid)
    return {"deleted": jid}


# ---------------------------------------------------------------- director
@app.get("/api/projects")
def projects() -> list[dict[str, Any]]:
    return director.listing()


class NewProject(BaseModel):
    title: str = ""


@app.post("/api/projects")
def project_new(req: NewProject) -> dict[str, Any]:
    return director.new(req.title)


@app.get("/api/projects/{pid}")
def project_get(pid: str) -> dict[str, Any]:
    return director.load(pid)


@app.put("/api/projects/{pid}")
def project_put(pid: str, doc: dict[str, Any]) -> dict[str, Any]:
    return director.save(pid, doc)


@app.delete("/api/projects/{pid}")
def project_delete(pid: str) -> dict[str, str]:
    director.delete(pid)
    return {"deleted": pid}


class SplitReq(BaseModel):
    story: str = Field(..., min_length=2)
    total: float = Field(20, ge=4, le=180)
    count: int | None = Field(None, ge=1, le=24)


@app.post("/api/projects/{pid}/split")
async def project_split(pid: str, req: SplitReq) -> dict[str, str]:
    doc = director.load(pid)
    return {"task": jobs.spawn_task(prompts.split_story(doc, req.story, req.total, req.count))}


class ImportReq(BaseModel):
    ref: str = Field(..., min_length=3, max_length=200)


@app.get("/api/projects/{pid}/export")
def project_export(pid: str, all: int = 1) -> StreamingResponse:  # noqa: A002 - the query parameter's name
    """导出短片: the film, its actors / scenes / props, their files and its takes as one zip, streamed."""
    entries, filename = sharing.export(pid, everything=bool(all))
    return StreamingResponse(zipstream.stream(entries), media_type="application/zip",
                             headers={"Content-Disposition": zipstream.disposition(filename)})


@app.post("/api/projects/import")
async def project_import(file: UploadFile | None = File(None), chunks: str | None = Form(None)) -> dict[str, Any]:
    """导入短片: a zip made by 导出 becomes a new film (nothing here is overwritten). Big ones arrive in pieces."""
    part, _ = await _incoming(file, chunks)
    if part:
        try:
            return await asyncio.to_thread(sharing.import_zip, part)
        finally:
            part.unlink(missing_ok=True)
    tmp = config.VAR / "tmp" / f"film-{uuid.uuid4().hex[:8]}.zip"
    tmp.parent.mkdir(parents=True, exist_ok=True)
    size = 0
    try:
        with tmp.open("wb") as f:
            while chunk := await file.read(1 << 20):
                size += len(chunk)
                if size > sharing.MAX_TOTAL:
                    raise HTTPException(400, "文件太大")
                f.write(chunk)
        return await asyncio.to_thread(sharing.import_zip, tmp)
    finally:
        tmp.unlink(missing_ok=True)


@app.post("/api/projects/{pid}/shots/{sid}/import")
async def shot_import(pid: str, sid: str, req: ImportReq) -> dict[str, Any]:
    """「导入视频」: use a finished video (uploaded, or an earlier work) as one of this shot's takes."""
    return jobs.public(await director.import_take(pid, sid, req.ref))


@app.post("/api/projects/{pid}/shots/{sid}/prompt")
async def shot_prompt(pid: str, sid: str) -> dict[str, str]:
    doc = director.load(pid)
    idx = director._shot_index(doc, sid)  # noqa: SLF001
    shot = doc["shots"][idx]
    prev = doc["shots"][idx - 1] if idx else None
    chained = shot["link"] in ("chain", "extend") and prev is not None
    return {"task": jobs.spawn_task(prompts.shot_prompt(doc, shot, prev, chained,
                                                          extend=chained and shot["link"] == "extend"))}


class RenderReq(BaseModel):
    shots: list[str]
    count: int = Field(1, ge=1, le=4)


@app.post("/api/projects/{pid}/render")
def project_render(pid: str, req: RenderReq) -> list[dict[str, Any]]:
    return [jobs.public(j) for j in director.render(pid, req.shots, req.count)]


class FinishReq(BaseModel):
    shots: list[str] = Field(..., min_length=1, max_length=200)
    op: Literal["refine", "upscale", "both"]
    strength: Literal["light", "medium", "strong"] = "medium"
    model: str | None = None
    scale: float = Field(2.0, ge=1.0, le=4.0)


@app.post("/api/projects/{pid}/finish")
def project_finish(pid: str, req: FinishReq) -> dict[str, Any]:
    """二采 / 放大 the chosen take of each listed shot; the jobs queue up and render one after another."""
    return director.finish(pid, req.shots, req.op, req.strength, req.model, req.scale)


@app.post("/api/projects/{pid}/assemble")
def project_assemble(pid: str) -> dict[str, Any]:
    return jobs.public(director.assemble(pid))


class AnalyzeReq(BaseModel):
    ref: str


@app.post("/api/cards/analyze")
async def card_analyze(req: AnalyzeReq, x_ui_lang: str = Header("zh")) -> dict[str, str]:
    path = recipes.resolve(req.ref)
    if media.kind_of(path) != "image":
        raise HTTPException(400, "只能识别图片")
    return {"task": jobs.spawn_task(prompts.analyze_card(path, x_ui_lang))}


# ---------------------------------------------------------------- 资料库: actors / scenes / props
class LibItem(BaseModel):
    id: str | None = None
    src: str
    label: str = ""


class LibEntry(BaseModel):
    name: str = ""
    note: str = ""
    items: list[LibItem] = []


@app.get("/api/library")
def library_all() -> dict[str, Any]:
    return library.listing()


@app.post("/api/library/{kind}")
def library_create(kind: str, req: LibEntry) -> dict[str, Any]:
    return library.create(kind, req.model_dump())


@app.put("/api/library/{kind}/{eid}")
def library_save(kind: str, eid: str, req: LibEntry) -> dict[str, Any]:
    return library.save(kind, eid, req.model_dump())


class LibOrder(BaseModel):
    ids: list[str]


@app.post("/api/library/{kind}/order")
def library_order(kind: str, req: LibOrder) -> dict[str, bool]:
    library.reorder(kind, req.ids)
    return {"ok": True}


@app.delete("/api/library/{kind}/{eid}")
def library_delete(kind: str, eid: str) -> dict[str, bool]:
    library.delete(kind, eid)
    return {"ok": True}


# ---------------------------------------------------------------- 导出首帧 / 尾帧
def _video_frame(jid: str, which: str) -> tuple[dict[str, Any], Path]:
    job = jobs.JOBS.get(jid)
    if not job or job["status"] != "done" or job["kind"] == "image" or not job.get("output"):
        raise HTTPException(400, "只能从已经完成的视频里导出帧")
    if which not in ("first", "last"):
        raise HTTPException(404)
    out = config.DERIVED / f"frame_{jid}_{which}.png"
    if not out.exists():
        src = config.OUTPUTS / job["output"]
        tmp = out.with_name(".tmp_" + out.name)
        if which == "first":
            media.frame_at(src, 0.0, tmp)
        else:
            media.last_frame(src, tmp)
        tmp.replace(out)
    return job, out


@app.get("/api/jobs/{jid}/frame/{which}")
async def job_frame(jid: str, which: str) -> FileResponse:
    _job, path = await media.run(_video_frame, jid, which)
    return FileResponse(path, media_type="image/png")


@app.post("/api/jobs/{jid}/frame/{which}/save")
async def job_frame_save(jid: str, which: str) -> dict[str, Any]:
    """Keep the frame in 素材, so it can go straight into a slot or a library entry."""
    job, path = await media.run(_video_frame, jid, which)
    title = re.sub(r"[\\/:*?\"<>|\s]+", "_", (job.get("title") or job["id"]).strip())[:24].strip("_") or job["id"]
    return await media.run(uploads.store_file, path, f"{title}_{'首帧' if which == 'first' else '尾帧'}.png")


# ---------------------------------------------------------------- settings
class LlmProfileReq(BaseModel):
    id: str | None = None  # none = a new OpenAI-compatible provider
    provider: Literal["local_llama", "custom"] = "custom"
    name: str | None = Field(None, max_length=60)
    base_url: str | None = Field(None, max_length=500)
    api_key: str | None = None  # empty = keep the saved key
    clear_api_key: bool = False
    model: str | None = Field(None, max_length=200)
    temperature: float | None = Field(None, ge=0, le=2)
    max_tokens: int | None = Field(None, ge=256, le=131072)
    activate: bool = True


class ModelsReq(BaseModel):
    id: str | None = None
    provider: Literal["local_llama", "custom"] = "custom"
    base_url: str = ""
    api_key: str = ""  # empty = the saved key of profile `id`, if its address is unchanged


@app.get("/api/settings")
def get_settings() -> dict[str, Any]:
    return config.public_settings()


@app.get("/api/access")
def access() -> dict[str, Any]:
    """Where the UI can be opened, and where the "local model" provider points, for the Settings page."""
    try:
        llama = llm.local_endpoint()[0]
    except llm.LLMError:
        llama = str(config.LLAMA_ENDPOINT_FILE)
    return {"local": f"http://127.0.0.1:{config.PORT}/", "public": config.PUBLIC_URL, "llama": llama}


@app.post("/api/settings/llm")
def save_llm(req: LlmProfileReq) -> dict[str, Any]:
    if req.provider == "custom" and req.base_url is not None and not re.match(r"^https?://", req.base_url.strip()):
        raise HTTPException(400, "接口地址要以 http:// 或 https:// 开头")
    try:
        pid = config.save_llm_profile(req.model_dump(), activate=req.activate)
    except ValueError as exc:
        raise HTTPException(400, str(exc)) from exc
    return {**config.public_settings(), "saved": pid}


@app.post("/api/settings/llm/{pid}/activate")
def activate_llm(pid: str) -> dict[str, Any]:
    try:
        config.activate_llm_profile(pid)
    except ValueError as exc:
        raise HTTPException(404, str(exc)) from exc
    return config.public_settings()


@app.delete("/api/settings/llm/{pid}")
def delete_llm(pid: str) -> dict[str, Any]:
    try:
        config.delete_llm_profile(pid)
    except ValueError as exc:
        raise HTTPException(400, str(exc)) from exc
    return config.public_settings()


@app.post("/api/settings/llm/models")
async def llm_models(req: ModelsReq) -> dict[str, Any]:
    """Ask a provider which models it has. The saved key is used only for the address it was saved with."""
    try:
        if req.provider == "local_llama":
            base, key = llm.local_endpoint()
        else:
            base = req.base_url.strip().rstrip("/")
            if not re.match(r"^https?://", base):
                raise HTTPException(400, "先填接口地址（http:// 或 https:// 开头）")
            key = req.api_key
            saved = config.llm_profile(req.id) if req.id else None
            if not key and saved and saved["base_url"].rstrip("/") == base:
                key = saved["api_key"]
        return {"models": await llm.list_models(base, key)}
    except llm.LLMError as exc:
        raise HTTPException(502, str(exc)) from exc
