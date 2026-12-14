"""素材页: what has been uploaded, where each file is used, and removing files.

Uploads are content-addressed (var/uploads/<sha256[:16]><ext>, with <name>.json beside it), so a file
is shared by every draft, take and project that picked it. A file a queued or running job reads is
never removed, since the render would fail halfway. Anything else can go: finished takes keep their
outputs, only 复用参数 / 对比原版 lose that material, and project cards show it missing."""
from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any

from . import config, jobs, library, media

NAME_RE = re.compile(r"^[0-9a-f]{16}\.[a-z0-9]{2,5}$")


class UploadError(ValueError):
    pass


def _files() -> list[Path]:
    return [p for p in config.UPLOADS.iterdir()
            if p.is_file() and NAME_RE.match(p.name) and media.kind_of(p)]


def _usage() -> dict[str, dict[str, Any]]:
    """name -> {"jobs": n, "active": n, "projects": [title, ...]}"""
    use: dict[str, dict[str, Any]] = {}
    found = re.compile(r"u:([0-9a-f]{16}\.[a-z0-9]{2,5})")

    def slot(name: str) -> dict[str, Any]:
        return use.setdefault(name, {"jobs": 0, "active": 0, "projects": []})

    for j in list(jobs.JOBS.values()):
        blob = json.dumps(j.get("params") or {}, ensure_ascii=False) + json.dumps(j.get("tela_request") or {})
        for name in set(found.findall(blob)):
            s = slot(name)
            s["jobs"] += 1
            if j.get("status") in ("queued", "running"):
                s["active"] += 1
    for p in config.PROJECTS.glob("*.json"):
        try:
            doc = json.loads(p.read_text("utf-8"))
        except (OSError, ValueError):
            continue
        for name in set(found.findall(json.dumps(doc.get("cards") or [], ensure_ascii=False))):
            slot(name)["projects"].append(doc.get("title") or p.stem)
    lib = library.listing()
    for kind, entries in lib.items():
        for e in entries:
            for name in set(found.findall(json.dumps(e.get("items") or [], ensure_ascii=False))):
                slot(name)["projects"].append(f"{library.KIND_NAME[kind]}「{e['name']}」")
    return use


def listing() -> dict[str, Any]:
    use = _usage()
    items = []
    for p in _files():
        info: dict[str, Any] = {}
        meta = p.with_name(p.name + ".json")
        if meta.exists():
            try:
                info = json.loads(meta.read_text())
            except ValueError:
                info = {}
            if "tela" not in info:   # uploaded before the workbench read tela's settings: look once, remember
                tm = media.tela_meta(p)
                info["tela"] = media.tela_params(tm) if tm else None
                meta.write_text(json.dumps(info, ensure_ascii=False))
        st = p.stat()
        u = use.get(p.name, {"jobs": 0, "active": 0, "projects": []})
        items.append({"name": p.name, "ref": f"u:{p.name}", "url": f"files/uploads/{p.name}",
                      "kind": media.kind_of(p), "bytes": st.st_size, "uploaded": st.st_mtime,
                      "width": info.get("width"), "height": info.get("height"), "duration": info.get("duration"),
                      "original": info.get("original") or "", "tela": info.get("tela"), **u})
    items.sort(key=lambda x: x["uploaded"], reverse=True)
    return {"items": items, "bytes": sum(x["bytes"] for x in items)}


def _remove(p: Path) -> int:
    size = p.stat().st_size
    p.unlink(missing_ok=True)
    p.with_name(p.name + ".json").unlink(missing_ok=True)
    return size


def delete(name: str) -> dict[str, Any]:
    if not NAME_RE.match(name):
        raise UploadError("文件名无效")
    p = config.UPLOADS / name
    if not p.is_file():
        raise UploadError("这个素材已经不在了")
    if _usage().get(name, {}).get("active"):
        raise UploadError("有排队中或正在渲染的任务在用这个素材，等它完成后再删")
    return {"deleted": [name], "bytes": _remove(p), "kept": []}


def delete_many(names: list[str], only_unused: bool = False) -> dict[str, Any]:
    """Delete the chosen files. Kept: files a queued/running job reads, and (only_unused) files in use."""
    use = _usage()
    deleted, kept, freed = [], [], 0
    for name in dict.fromkeys(names):
        p = config.UPLOADS / name
        if not NAME_RE.match(name) or not p.is_file():
            continue
        u = use.get(name, {})
        if u.get("active") or (only_unused and (u.get("jobs") or u.get("projects"))):
            kept.append(name)
            continue
        freed += _remove(p)
        deleted.append(name)
    return {"deleted": deleted, "bytes": freed, "kept": kept}


def zip_entries(names: list[str]) -> list[tuple[Path, str]]:
    """(file, name in the zip): the name it was uploaded with, when known."""
    from .zipstream import safe_name, unique
    files = []
    for name in dict.fromkeys(names):
        p = config.UPLOADS / name
        if not NAME_RE.match(name) or not p.is_file():
            continue
        original = ""
        meta = p.with_name(p.name + ".json")
        if meta.exists():
            try:
                original = json.loads(meta.read_text()).get("original") or ""
            except ValueError:
                pass
        stem = Path(original).stem if original else ""
        files.append((p, safe_name(stem, p.stem) + p.suffix))
    if not files:
        raise UploadError("选中的素材都不在了")
    return list(zip([f for f, _ in files], unique([n for _, n in files])))


def store_file(src: Path, original: str) -> dict[str, Any]:
    """Keep a file the app made (e.g. an exported frame) as an upload, content-addressed like /api/upload."""
    import hashlib
    import shutil
    h = hashlib.sha256()
    with src.open("rb") as f:
        while chunk := f.read(1 << 20):
            h.update(chunk)
    ext = src.suffix.lower()
    name = h.hexdigest()[:16] + ext
    dest = config.UPLOADS / name
    meta_path = config.UPLOADS / f"{name}.json"
    if not dest.exists():
        tmp = config.UPLOADS / f".up-{name}"
        shutil.copyfile(src, tmp)
        tmp.replace(dest)
    if meta_path.exists():
        info = json.loads(meta_path.read_text())
    else:
        info = media.probe(dest)
        info["original"] = original[:120]
        meta_path.write_text(json.dumps(info, ensure_ascii=False))
    return {"ref": f"u:{name}", "url": f"files/uploads/{name}", "name": name, **info}
