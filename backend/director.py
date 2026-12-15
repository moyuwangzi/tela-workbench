"""Director: storyboard projects made of cards (cast, places, voices, music) and shots.

A shot renders as an ordinary recipe job (full-reference when it uses picture cards),
so its takes show up in the library too. Takes are never stored in the project file:
they are the jobs tagged with project/shot, which keeps the browser's saves and the
render queue from overwriting each other.
"""
from __future__ import annotations

import time
import uuid
from pathlib import Path
from typing import Any

from . import config, engine, jobs, library, llm, media, prompts, recipes

ROLES_IMAGE = ("character", "scene", "prop", "style")
ROLES_AUDIO = ("voice", "music", "sound")
MAX_PICS, MAX_AUDIOS = 4, 2


class DirectorError(ValueError):
    pass


def _path(pid: str) -> Path:
    if not pid or not pid.replace("-", "").isalnum():
        raise DirectorError("项目编号无效")
    return config.PROJECTS / f"{pid}.json"


def new(title: str = "") -> dict[str, Any]:
    pid = uuid.uuid4().hex[:8]
    now = time.time()
    doc = {"id": pid, "title": title.strip() or "未命名短片", "created": now, "updated": now, "rev": 1,
           "aspect": "9:16", "quality": "standard", "sound": "generate", "style": "", "story": "",
           "logline": "", "cards": [], "shots": [], "music": {"card": None, "volume": 0.35},
           "library_migrated": True, "cast": {k: [] for k in library.KINDS}}
    config.write_json_atomic(_path(pid), doc)
    return doc


def load(pid: str) -> dict[str, Any]:
    p = _path(pid)
    if not p.is_file():
        raise DirectorError("项目不存在")
    import json
    raw = p.read_text("utf-8")
    doc = json.loads(raw)
    if not doc.get("library_migrated"):
        # one-time move of the project's character / scene / prop / voice cards into the shared library
        backup = p.with_name(p.name + ".before-library")
        if not backup.exists() and (doc.get("cards") or any(s.get("cards") for s in doc.get("shots", []))):
            backup.write_text(raw, "utf-8")
        library.migrate_project(doc)
        config.write_json_atomic(p, doc)
    if not isinstance(doc.get("cast"), dict):
        # which actors / scenes / props this film imported: the ones its shots already tick,
        # plus the ones that were moved out of its old cast cards
        doc["cast"] = library.project_cast(doc)
        config.write_json_atomic(p, doc)
    return doc


def listing() -> list[dict[str, Any]]:
    out = []
    for p in sorted(config.PROJECTS.glob("*.json"), key=lambda p: p.stat().st_mtime, reverse=True):
        try:
            d = load(p.stem)
        except (DirectorError, ValueError):
            continue
        takes = [j for j in jobs.listing(d["id"]) if j["status"] == "done" and j.get("poster")]
        out.append({"id": d["id"], "title": d["title"], "updated": d["updated"], "shots": len(d["shots"]),
                    "seconds": sum(float(s.get("seconds") or 0) for s in d["shots"]),
                    "cover": recipes.url_of("o:" + takes[-1]["poster"]) if takes else None})
    return out


def _clean_str(v: Any, n: int = 4000) -> str:
    return str(v or "")[:n]


def _num(v: Any, default: float, lo: float, hi: float) -> float:
    try:
        x = float(v)
    except (TypeError, ValueError):
        return default
    return max(lo, min(hi, x)) if x == x else default  # NaN → default


def save(pid: str, doc: dict[str, Any]) -> dict[str, Any]:
    cur = load(pid)
    cards = []
    for c in doc.get("cards") or []:
        typ = "audio" if c.get("type") == "audio" else "image"
        roles = ROLES_AUDIO if typ == "audio" else ROLES_IMAGE
        src = _clean_str(c.get("src"), 200)
        recipes.resolve(src)  # must point at an existing upload or result
        cards.append({"id": _clean_str(c.get("id"), 16) or uuid.uuid4().hex[:6], "type": typ, "src": src,
                      "name": _clean_str(c.get("name"), 30) or "未命名",
                      "role": c.get("role") if c.get("role") in roles else roles[0],
                      "note": _clean_str(c.get("note"), 600)})
    ids = {c["id"] for c in cards}
    cast = library.clean_cast(doc.get("cast") if isinstance(doc.get("cast"), dict) else cur.get("cast"))
    in_cast = {eid for v in cast.values() for eid in v}
    shots = []

    def clean_refs(refs: Any) -> list[dict[str, Any]]:
        out, seen = [], set()
        for r in refs if isinstance(refs, list) else []:
            eid = _clean_str((r or {}).get("id"), 16)
            items = [_clean_str(i, 16) for i in (r or {}).get("items") or [] if i][:library.MAX_ITEMS]
            if eid and eid in in_cast and eid not in seen and items:
                seen.add(eid)
                out.append({"id": eid, "items": items})
        return out
    for s in doc.get("shots") or []:
        shots.append({"id": _clean_str(s.get("id"), 16) or uuid.uuid4().hex[:6],
                      "title": _clean_str(s.get("title"), 60),
                      "seconds": _num(s.get("seconds"), 4.0, 1.0, 20.0),
                      "text": _clean_str(s.get("text")), "dialogue": _clean_str(s.get("dialogue"), 1000),
                      "cards": [i for i in (s.get("cards") or []) if i in ids],
                      "refs": clean_refs(s.get("refs")),
                      "link": s.get("link") if s.get("link") in ("chain", "extend") else "cut",
                      "prompt": _clean_str(s.get("prompt"), 20000),
                      "chosen": _clean_str(s.get("chosen"), 40) or None})
    if shots:
        shots[0]["link"] = "cut"
    music = doc.get("music") or {}
    out = {**cur,
           "title": _clean_str(doc.get("title"), 80) or cur["title"],
           "aspect": doc.get("aspect") if doc.get("aspect") in recipes.ASPECTS else cur["aspect"],
           "quality": doc.get("quality") if doc.get("quality") in recipes.VIDEO_MP else cur["quality"],
           "sound": doc.get("sound") if doc.get("sound") in ("generate", "none") else cur["sound"],
           "style": _clean_str(doc.get("style"), 1000), "story": _clean_str(doc.get("story")),
           "logline": _clean_str(doc.get("logline"), 600), "cards": cards, "shots": shots,
           "library_migrated": True, "cast": cast,
           "music": {"card": music.get("card") if music.get("card") in ids else None,
                     "volume": _num(music.get("volume"), 0.35, 0.0, 1.0)},
           "updated": time.time(), "rev": int(cur.get("rev", 0)) + 1}
    config.write_json_atomic(_path(pid), out)
    return out


def delete(pid: str) -> None:
    p = _path(pid)
    p.unlink(missing_ok=True)
    p.with_name(p.name + ".before-library").unlink(missing_ok=True)


# ------------------------------------------------------------------ takes
def takes(pid: str, sid: str) -> list[dict[str, Any]]:
    return [j for j in jobs.listing(pid) if j.get("shot") == sid]


def current_take(pid: str, shot: dict[str, Any]) -> dict[str, Any] | None:
    """The chosen take if it is done, else the newest plain take (as the storyboard shows it)."""
    done = [j for j in takes(pid, shot["id"]) if j["status"] == "done" and j.get("kind") != "film"]
    chosen = next((j for j in done if j["id"] == shot.get("chosen")), None)
    plain = [j for j in done if not j.get("parent")]
    return chosen or (plain[0] if plain else done[0] if done else None)  # listing() is newest first


async def import_take(pid: str, sid: str, ref: str) -> dict[str, Any]:
    """「导入视频」: a finished video (an upload or a work) becomes a take of this shot."""
    doc = load(pid)
    shot = doc["shots"][_shot_index(doc, sid)]
    src = recipes.resolve(ref)
    if media.kind_of(src) != "video":
        raise DirectorError("只能导入视频")
    info = await media.run(media.probe, src)
    if not info.get("duration") or not info.get("width"):
        raise DirectorError("读不出这个视频的尺寸或时长，文件可能坏了")
    name = shot.get("title") or f"第 {_shot_index(doc, sid) + 1} 镜"
    return await jobs.import_video(src, f"{doc['title']} · {name} · 导入", source=ref, project=pid, shot=sid,
                                   origin="director")


def _shot_index(doc: dict[str, Any], sid: str) -> int:
    for i, s in enumerate(doc["shots"]):
        if s["id"] == sid:
            return i
    raise DirectorError("镜头不存在（可能已被删除）")


def shot_materials(doc: dict[str, Any], shot: dict[str, Any]) -> tuple[list[dict], list[dict]]:
    used = library.shot_cards(doc, shot)
    pics = [c for c in used if c["type"] == "image"]
    voices = [c for c in used if c["type"] == "audio" and c["role"] in ("voice", "sound")]
    if len(pics) > MAX_PICS:
        raise DirectorError(f"「{shot.get('title') or '镜头'}」选了 {len(pics)} 张图，一个镜头最多 {MAX_PICS} 张："
                            "在出场里点开演员、场景或道具，少勾几张")
    if len(voices) > MAX_AUDIOS:
        raise DirectorError(f"「{shot.get('title') or '镜头'}」选了 {len(voices)} 段声音，一个镜头最多 {MAX_AUDIOS} 段")
    return pics, voices


def render(pid: str, sids: list[str], count: int = 1) -> list[dict[str, Any]]:
    doc = load(pid)
    out = []
    for sid in sids:
        shot = doc["shots"][_shot_index(doc, sid)]
        pics, voices = shot_materials(doc, shot)
        if voices and not pics:
            raise DirectorError(f"「{shot.get('title') or '镜头'}」用了参考声音，还需要至少一张参考图")
        recipe = "ref" if pics or voices else ("i2v" if shot["link"] == "chain" else "t2v")
        if not engine.supports(recipe):
            raise DirectorError(f"「{shot.get('title') or '镜头'}」需要{recipes.BY_ID[recipe]['name']}，"
                                "「设置」里给它选的模型和 LoRA 不配套，去「设置」改一下")
        for _ in range(max(1, min(4, count))):
            params = {"inputs": {"refs": [c["src"] for c in pics], "audios": [c["src"] for c in voices]}
                      if recipe == "ref" else {},
                      "prompt": shot.get("prompt") or "", "aspect": doc["aspect"], "quality": doc["quality"],
                      "seconds": shot["seconds"], "sound": doc["sound"], "seed": -1,
                      "title": f"{doc['title']} · {shot.get('title') or '镜头'}"}
            out.append(jobs.submit(recipe, "video", params, project=pid, shot=sid, origin="director"))
    return out


async def prepare(job: dict[str, Any]) -> None:
    """Runs right before a shot renders: chain from the previous shot and write the prompt if needed."""
    doc = load(job["project"])
    idx = _shot_index(doc, job["shot"])
    shot = doc["shots"][idx]
    prev = doc["shots"][idx - 1] if idx > 0 else None
    chained = shot["link"] in ("chain", "extend") and prev is not None
    extend = chained and shot["link"] == "extend"
    p = job["params"]
    frame = None
    if chained:
        take = current_take(doc["id"], prev)
        if take is None:
            raise recipes.RecipeError(f"「{'无缝续拍' if extend else '接上一镜'}」需要上一镜先有成片：先渲染上一个镜头")
        frame = config.DERIVED / f"{job['id']}_first.png"
        job["stage"] = "取上一镜的结尾"
        src = config.OUTPUTS / take["output"]
        await media.run(media.last_frame, src, frame)
        if extend:   # lock the end of the previous take; the new take keeps only what comes after it
            tail = config.DERIVED / f"{job['id']}_tail.mp4"
            await media.run(media.tail_clip, src, recipes.EXTEND_ANCHOR, tail)
            p["extend_ref"] = "d:" + tail.name
        elif job["recipe"] == "i2v":
            p["inputs"] = {"first": ["d:" + frame.name]}
        else:
            p["first_frame_ref"] = "d:" + frame.name
        p["chained_from"] = take["id"]
    if not (p.get("prompt") or "").strip():
        job["stage"] = "AI 写 prompt"
        res = await prompts.shot_prompt(doc, shot, prev, chained, frame, extend=extend)
        if not res["prompt"]:
            raise llm.LLMError("AI 没写出这个镜头的 prompt")
        p["prompt"] = res["prompt"]
        p["prompt_auto"] = True


async def film(job: dict[str, Any], out: Path) -> None:
    doc = load(job["project"])
    clips = []
    missing = []
    for i, shot in enumerate(doc["shots"]):
        take = current_take(doc["id"], shot)
        if take is None:
            missing.append(f"第 {i + 1} 镜")
        else:
            clips.append(config.OUTPUTS / take["output"])
    if missing:
        raise recipes.RecipeError("这些镜头还没有成片：" + "、".join(missing))
    music = None
    mc = next((c for c in doc["cards"] if c["id"] == doc["music"].get("card")), None)
    if mc:
        music = recipes.resolve(mc["src"])
    first = await media.run(media.probe, clips[0])
    await media.run(media.assemble, clips, out, first["width"], first["height"], music,
                    doc["music"].get("volume", 0.35))
    job["params"]["clips"] = [c.name for c in clips]


def finish(pid: str, sids: list[str], op: str, strength: str = "medium", model: str | None = None,
           scale: float = 2.0) -> dict[str, Any]:
    """二采 / 放大 the current take of several shots. Each becomes an ordinary job in the queue (one at a time)."""
    doc = load(pid)
    out, skipped = [], []
    for sid in sids:
        shot = doc["shots"][_shot_index(doc, sid)]
        name = shot.get("title") or f"第 {_shot_index(doc, sid) + 1} 镜"
        take = current_take(pid, shot)
        if take is None:
            skipped.append({"shot": sid, "reason": f"{name}：还没有成片"})
            continue
        try:
            if op == "upscale":
                job = jobs.upscale_of(take, model, scale=scale, fit=True)
            else:
                job = jobs.refine_of(take, strength, ["upscale"] if op == "both" else [])
                if op == "both":  # the upscale after the 二采 uses the factor picked here
                    job["params"]["upscale_scale"] = scale
                    jobs.mark_dirty()
        except media.MediaError as exc:
            skipped.append({"shot": sid, "reason": f"{name}：{exc}"})
            continue
        out.append({"shot": sid, "job": jobs.public(job)})
    return {"jobs": out, "skipped": skipped}


def assemble(pid: str) -> dict[str, Any]:
    doc = load(pid)
    if not doc["shots"]:
        raise DirectorError("还没有镜头")
    return jobs.submit("film", "film", {"title": f"{doc['title']} · 成片"}, project=pid)


jobs.PREPARE["director"] = prepare
jobs.FILM = film
