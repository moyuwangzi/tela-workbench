"""导演台「导出 / 导入」: one short film as a self-contained zip, to share it or move it to another machine.

The package (stored zip, built while it downloads):
    manifest.json   format, version, title, which takes are in it, old ref -> file for every material file
    project.json    the film itself (story, shots, cards, music)
    library.json    the actors / scenes / props it imported, with their reference files
    takes.json      the finished takes (and the newest film) as cleaned job records
    media/<file>    every material file: card files, library reference files
    takes/<file>    the takes' videos / pictures and their posters

Nothing machine-specific goes out: job records keep a whitelist of fields (prompt, seed, steps, model name …),
never the request sent to tela, which holds absolute paths.

Import makes a new film and never overwrites anything: material files become uploads (content-addressed,
so a file already here is stored once), each actor / scene / prop either joins an identical one already in
the library (same kind, name and files) or is added as a new entry, and takes get new ids."""
from __future__ import annotations

import json
import os
import re
import shutil
import time
import uuid
import zipfile
from pathlib import Path
from typing import Any

from . import config, director, jobs, library, media, recipes, uploads

FORMAT = "tela-workbench/film"
VERSION = 1
MAX_TOTAL = 40 << 30          # unpacked size an import may claim
MAX_JSON = 32 << 20
MEMBER = re.compile(r"^(media|takes)/[A-Za-z0-9][A-Za-z0-9._-]{0,120}$")
JSON_FILES = ("manifest.json", "project.json", "library.json", "takes.json")

# what a take keeps on the way out (job records hold absolute paths elsewhere, e.g. in tela_request)
KEEP_JOB = ("id", "recipe", "kind", "title", "width", "height", "duration", "created", "started", "finished",
            "shot", "parent", "loras", "slot", "output", "poster")
KEEP_PARAMS = ("prompt", "idea", "negative", "seconds", "aspect", "quality", "sound", "seed", "steps", "cfg",
               "title", "prompt_auto", "upscale_scale")
KEEP_REQUEST = ("model", "seed", "steps", "cfg", "sampler", "size", "frames", "upscaler", "upscale_model", "scale")


class ShareError(ValueError):
    pass


# ------------------------------------------------------------------ export
def _cast_entries(doc: dict[str, Any]) -> dict[str, list[dict[str, Any]]]:
    lib = library._read()  # noqa: SLF001
    cast = doc.get("cast") or {}
    return {k: [e for e in lib[k] if e["id"] in set(cast.get(k) or [])] for k in library.KINDS}


def _takes(pid: str, doc: dict[str, Any], everything: bool) -> list[dict[str, Any]]:
    done = [j for j in jobs.listing(pid, 100000) if j["status"] == "done" and j.get("output")
            and (config.OUTPUTS / j["output"]).is_file()]
    if everything:
        return done
    keep: dict[str, dict[str, Any]] = {}
    for shot in doc["shots"]:
        take = director.current_take(pid, shot)
        if take:
            keep[take["id"]] = take
    films = [j for j in done if j["kind"] == "film"]   # newest first
    if films:
        keep[films[0]["id"]] = films[0]
    return list(keep.values())


def _clean_job(j: dict[str, Any], media_refs: set[str], kept: set[str]) -> dict[str, Any]:
    out = {k: j.get(k) for k in KEEP_JOB}
    if out["parent"] not in kept:
        out["parent"] = None
    p = j.get("params") or {}
    params = {k: p[k] for k in KEEP_PARAMS if k in p}
    inputs = {k: [r for r in v if r in media_refs] for k, v in (p.get("inputs") or {}).items() if isinstance(v, list)}
    if any(inputs.values()):
        params["inputs"] = {k: v for k, v in inputs.items() if v}
    out["params"] = params
    req = j.get("tela_request") or {}
    clean = {k: req[k] for k in KEEP_REQUEST if k in req and not isinstance(req[k], (list, dict))}
    if isinstance(clean.get("model"), str):
        clean["model"] = os.path.basename(clean["model"])
    out["tela_request"] = clean
    return out


def export(pid: str, everything: bool = True) -> tuple[list[tuple[Path | bytes, str]], str]:
    """The zip entries for a film and the file name to offer."""
    doc = director.load(pid)
    cast = _cast_entries(doc)
    refs = [c["src"] for c in doc.get("cards") or []]
    refs += [it["src"] for es in cast.values() for e in es for it in e.get("items") or []]
    media_map: dict[str, str] = {}      # old ref -> path inside the zip
    files: dict[str, Path] = {}
    missing = []
    for ref in dict.fromkeys(refs):
        try:
            path = recipes.resolve(ref)
        except recipes.RecipeError:
            missing.append(ref)
            continue
        arc = f"media/{path.name}"
        media_map[ref], files[arc] = arc, path
    takes = _takes(pid, doc, everything)
    kept = {j["id"] for j in takes}
    records = []
    for j in takes:
        rec = _clean_job(j, set(media_map), kept)
        for key in ("output", "poster"):
            name = j.get(key)
            if name and (config.OUTPUTS / name).is_file():
                files[f"takes/{name}"] = config.OUTPUTS / name
            else:
                rec[key] = ""
        records.append(rec)
    manifest = {"format": FORMAT, "version": VERSION, "exported": time.time(), "title": doc["title"],
                "takes": "all" if everything else "chosen", "media": media_map, "missing": missing,
                "counts": {"shots": len(doc["shots"]), "takes": len(records),
                           "library": sum(len(v) for v in cast.values()), "media": len(media_map)}}
    dump = lambda v: json.dumps(v, ensure_ascii=False, indent=1).encode("utf-8")  # noqa: E731
    entries: list[tuple[Path | bytes, str]] = [
        (dump(manifest), "manifest.json"), (dump(doc), "project.json"), (dump(cast), "library.json"),
        (dump(records), "takes.json")]
    entries += [(path, arc) for arc, path in files.items()]
    return entries, f"{doc['title']}.tela-film.zip"


# ------------------------------------------------------------------ import
def _read_json(zf: zipfile.ZipFile, name: str) -> Any:
    info = zf.getinfo(name)
    if info.file_size > MAX_JSON:
        raise ShareError(f"{name} 太大，不像是导出的短片")
    return json.loads(zf.read(name).decode("utf-8"))


def _check(zf: zipfile.ZipFile) -> None:
    total = 0
    for info in zf.infolist():
        if info.is_dir():
            continue
        if info.filename not in JSON_FILES and not MEMBER.match(info.filename):
            raise ShareError(f"压缩包里有不认识的文件：{info.filename[:80]}")
        total += info.file_size
    if total > MAX_TOTAL:
        raise ShareError("压缩包解开后太大")
    for name in JSON_FILES:
        if name not in zf.namelist():
            raise ShareError(f"不是导出的短片：缺少 {name}")


def _same_entry(a: dict[str, Any], b: dict[str, Any]) -> bool:
    return a.get("name") == b.get("name") and \
        sorted(i["src"] for i in a.get("items") or []) == sorted(i["src"] for i in b.get("items") or [])


def import_zip(path: Path) -> dict[str, Any]:
    """Make a new film from an exported package. Returns the new project's listing row."""
    try:
        zf = zipfile.ZipFile(path)
    except zipfile.BadZipFile as exc:
        raise ShareError("不是有效的 zip 文件") from exc
    work = config.VAR / "tmp" / f"import-{uuid.uuid4().hex[:8]}"
    work.mkdir(parents=True, exist_ok=True)
    pid = None
    added: list[dict[str, Any]] = []
    try:
        with zf:
            _check(zf)
            manifest = _read_json(zf, "manifest.json")
            if manifest.get("format") != FORMAT:
                raise ShareError("不是导出的短片（格式不对）")
            if int(manifest.get("version") or 0) > VERSION:
                raise ShareError("这个短片是用更新版本的片场导出的，请先更新")
            doc = _read_json(zf, "project.json")
            cast = _read_json(zf, "library.json")
            records = _read_json(zf, "takes.json")
            names = set(zf.namelist())

            def extract(arc: str) -> Path | None:
                if arc not in names or not MEMBER.match(arc):
                    return None
                dest = work / arc.replace("/", "__")
                with zf.open(arc) as src, dest.open("wb") as out:
                    shutil.copyfileobj(src, out, 1 << 20)
                return dest

            # material files -> uploads (content-addressed: a file already here is not stored twice)
            ref_map: dict[str, str] = {}
            for old, arc in (manifest.get("media") or {}).items():
                f = extract(str(arc))
                if f and media.kind_of(f):
                    ref_map[old] = uploads.store_file(f, Path(str(arc)).name)["ref"]
                    f.unlink(missing_ok=True)

            # actors / scenes / props: reuse an identical entry, otherwise add a new one
            entry_map: dict[str, str] = {}
            item_map: dict[str, dict[str, str]] = {}
            with library._lock:  # noqa: SLF001
                lib = library._read()  # noqa: SLF001
                for kind in library.KINDS:
                    for e in (cast.get(kind) or []) if isinstance(cast, dict) else []:
                        items = [{**it, "src": ref_map[it["src"]]} for it in e.get("items") or []
                                 if isinstance(it, dict) and it.get("src") in ref_map]
                        cand = {**e, "items": items}
                        same = next((x for x in lib[kind] if _same_entry(x, cand)), None)
                        if same:
                            by_src = {it["src"]: it["id"] for it in same.get("items") or []}
                            item_map[e["id"]] = {it["id"]: by_src.get(it["src"], it["id"]) for it in items}
                            entry_map[e["id"]] = same["id"]
                            continue
                        new_id = uuid.uuid4().hex[:8]
                        now = time.time()
                        lib[kind].append({"id": new_id, "name": str(e.get("name") or "未命名")[:30],
                                          "note": str(e.get("note") or "")[:600], "items": items,
                                          "created": now, "updated": now})
                        entry_map[e["id"]] = new_id
                        item_map[e["id"]] = {it["id"]: it["id"] for it in items}
                library._write(lib)  # noqa: SLF001

            # the film itself: a new id, every reference pointed at what was just stored
            pid = director.new(doc.get("title") or "")["id"]
            titles = {p["title"] for p in director.listing() if p["id"] != pid}
            title = str(doc.get("title") or "未命名短片")[:70]
            if title in titles:
                title += "（导入）"
            cards = [{**c, "src": ref_map[c["src"]]} for c in doc.get("cards") or []
                     if isinstance(c, dict) and c.get("src") in ref_map]
            new_cast = {k: [entry_map[i] for i in (doc.get("cast") or {}).get(k) or [] if i in entry_map]
                        for k in library.KINDS}
            shots = []
            for s in doc.get("shots") or []:
                refs = [{"id": entry_map[r["id"]], "items": [item_map[r["id"]].get(i, i) for i in r.get("items") or []]}
                        for r in s.get("refs") or [] if isinstance(r, dict) and r.get("id") in entry_map]
                shots.append({**s, "refs": refs})

            # takes: new ids, their files copied into outputs/
            job_map = {r["id"]: time.strftime("%y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:4]
                       for r in records if isinstance(r, dict) and r.get("id")}
            for r in records:
                if not isinstance(r, dict) or r.get("id") not in job_map or not r.get("output"):
                    continue
                jid = job_map[r["id"]]
                out = config.OUTPUTS / (jid + Path(r["output"]).suffix.lower())
                src = extract(f"takes/{r['output']}")
                if not src or not media.kind_of(src):
                    continue
                src.replace(out)
                poster = ""
                if r.get("poster"):
                    pf = extract(f"takes/{r['poster']}")
                    if pf:
                        pf.replace(config.OUTPUTS / f"{jid}.jpg")
                        poster = f"{jid}.jpg"
                params = dict(r.get("params") or {})
                if isinstance(params.get("inputs"), dict):
                    params["inputs"] = {k: [ref_map[x] for x in v if x in ref_map]
                                        for k, v in params["inputs"].items() if isinstance(v, list)}
                job = {k: r.get(k) for k in jobs.PUBLIC_FIELDS if k in r}
                job.update({"id": jid, "recipe": str(r.get("recipe") or "import"),
                            "kind": r.get("kind") if r.get("kind") in ("image", "video", "film") else "video",
                            "params": params, "status": "done", "progress": 100.0, "stage": "", "error": "",
                            "output": out.name, "poster": poster, "project": pid,
                            "shot": r.get("shot") if r.get("kind") != "film" else None,
                            "parent": job_map.get(r.get("parent") or ""), "starred": False,
                            "tela_request": r.get("tela_request") or {}, "origin": "import",
                            "created": float(r.get("created") or time.time())})
                added.append(job)
            jobs.adopt(added)
            for s in shots:
                s["chosen"] = job_map.get(s.get("chosen") or "")
            cur = director.load(pid)
            director.save(pid, {**cur, **{k: doc[k] for k in ("aspect", "quality", "sound", "style", "story", "logline")
                                          if k in doc},
                                "title": title, "cards": cards, "cast": new_cast, "shots": shots,
                                "music": doc.get("music") or {}})
    except Exception as exc:
        # leave nothing half-made behind: the empty film and the takes' files
        if pid:
            jobs.forget([j["id"] for j in added])
            director.delete(pid)
        if isinstance(exc, ShareError):
            raise
        if isinstance(exc, (KeyError, TypeError, ValueError, AttributeError)):
            raise ShareError(f"压缩包内容不完整：{exc}") from exc
        raise
    finally:
        shutil.rmtree(work, ignore_errors=True)
    return next(p for p in director.listing() if p["id"] == pid)
