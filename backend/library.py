"""资料库: actors, scenes and props shared by every director project.

An entry is one person / place / object with any number of reference files, e.g. an actor with a
setting sheet per outfit plus a voice sample. A storyboard shot ticks the entries that appear in it
and, per entry, which of its files to send this time (shot["refs"] = [{"id", "items"}]).

Stored in var/library.json: {"actor": [entry, ...], "scene": [...], "prop": [...]}
entry = {id, name, note, items: [{id, type: image|audio, src, label}], created, updated}
"""
from __future__ import annotations

import json
import threading
import time
import uuid
from typing import Any

from . import config, media, recipes

KINDS = ("actor", "scene", "prop")
KIND_NAME = {"actor": "演员", "scene": "场景", "prop": "道具"}
# what a file of an entry is to the model (the director's card roles)
ROLE = {("actor", "image"): "character", ("actor", "audio"): "voice",
        ("scene", "image"): "scene", ("scene", "audio"): "sound",
        ("prop", "image"): "prop"}
MAX_ITEMS = 24

FILE = config.VAR / "library.json"
_lock = threading.Lock()


class LibraryError(ValueError):
    pass


def _uid() -> str:
    return uuid.uuid4().hex[:8]


def _read() -> dict[str, list[dict[str, Any]]]:
    try:
        data = json.loads(FILE.read_text("utf-8"))
    except (OSError, ValueError):
        data = {}
    return {k: list(data.get(k) or []) for k in KINDS}


def _write(data: dict[str, list[dict[str, Any]]]) -> None:
    config.write_json_atomic(FILE, data)


def _kind(kind: str) -> str:
    if kind not in KINDS:
        raise LibraryError("未知的资料类型")
    return kind


def _with_urls(e: dict[str, Any]) -> dict[str, Any]:
    items = []
    for it in e.get("items") or []:
        try:
            url = recipes.url_of(it["src"])
        except Exception:  # noqa: BLE001 - a file that went missing shows as broken, not as an error
            url = ""
        items.append({**it, "url": url})
    return {**e, "items": items}


def listing(kind: str | None = None) -> dict[str, Any]:
    data = _read()
    use = usage()
    out = {}
    for k in ([_kind(kind)] if kind else KINDS):
        out[k] = [{**_with_urls(e), "used": use.get(e["id"], 0)} for e in data[k]]
    return out


def get(eid: str) -> tuple[str, dict[str, Any]] | None:
    data = _read()
    for k in KINDS:
        for e in data[k]:
            if e["id"] == eid:
                return k, e
    return None


def _clean(kind: str, e: dict[str, Any], cur: dict[str, Any] | None) -> dict[str, Any]:
    items = []
    seen = set()
    for it in (e.get("items") or [])[:MAX_ITEMS]:
        src = str(it.get("src") or "")[:200]
        path = recipes.resolve(src)  # must point at an existing upload or result
        typ = media.kind_of(path)
        if (kind, typ) not in ROLE:
            raise LibraryError(f"{KIND_NAME[kind]}只能放" + ("图片或声音" if kind != "prop" else "图片"))
        iid = str(it.get("id") or "")[:16] or _uid()
        if iid in seen:
            iid = _uid()
        seen.add(iid)
        items.append({"id": iid, "type": typ, "src": src, "label": str(it.get("label") or "")[:30]})
    now = time.time()
    return {"id": (cur or {}).get("id") or _uid(),
            "name": str(e.get("name") or "").strip()[:30] or f"新{KIND_NAME[kind]}",
            "note": str(e.get("note") or "")[:600], "items": items,
            "created": (cur or {}).get("created") or now, "updated": now}


def create(kind: str, e: dict[str, Any]) -> dict[str, Any]:
    kind = _kind(kind)
    with _lock:
        data = _read()
        entry = _clean(kind, e, None)
        data[kind].append(entry)
        _write(data)
    return _with_urls(entry)


def save(kind: str, eid: str, e: dict[str, Any]) -> dict[str, Any]:
    kind = _kind(kind)
    with _lock:
        data = _read()
        for i, cur in enumerate(data[kind]):
            if cur["id"] == eid:
                data[kind][i] = _clean(kind, e, cur)
                _write(data)
                return _with_urls(data[kind][i])
    raise LibraryError(f"这个{KIND_NAME[kind]}不存在（可能已被删除）")


def reorder(kind: str, ids: list[str]) -> None:
    kind = _kind(kind)
    with _lock:
        data = _read()
        pos = {eid: i for i, eid in enumerate(ids)}
        data[kind].sort(key=lambda e: pos.get(e["id"], len(pos)))
        _write(data)


def delete(kind: str, eid: str) -> None:
    kind = _kind(kind)
    with _lock:
        data = _read()
        data[kind] = [e for e in data[kind] if e["id"] != eid]
        _write(data)
    # shots that ticked it simply lose it: refs to missing entries are dropped when a shot renders


def usage() -> dict[str, int]:
    """entry id -> number of storyboard shots that tick it"""
    use: dict[str, int] = {}
    for p in config.PROJECTS.glob("*.json"):
        try:
            doc = json.loads(p.read_text("utf-8"))
        except (OSError, ValueError):
            continue
        for s in doc.get("shots") or []:
            for r in s.get("refs") or []:
                use[r.get("id")] = use.get(r.get("id"), 0) + 1
    return use


def resolve_refs(refs: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """A shot's ticked entries as card-like materials, in tick order: {id, type, src, name, role, note}."""
    data = _read()
    by_id = {e["id"]: (k, e) for k in KINDS for e in data[k]}
    out = []
    for r in refs or []:
        hit = by_id.get(r.get("id"))
        if not hit:
            continue
        kind, e = hit
        items = {it["id"]: it for it in e["items"]}
        for iid in r.get("items") or []:
            it = items.get(iid)
            if not it:
                continue
            label = f"{e['name']}" + (f"（{it['label']}）" if it.get("label") else "")
            out.append({"id": f"{e['id']}/{it['id']}", "type": it["type"], "src": it["src"], "name": label,
                        "role": ROLE[(kind, it["type"])], "note": e.get("note") or "", "entry": e["id"]})
    return out


def default_items(e: dict[str, Any]) -> list[str]:
    """What ticking an entry selects before the user picks: its first picture (and first voice)."""
    pic = next((it["id"] for it in e["items"] if it["type"] == "image"), None)
    snd = next((it["id"] for it in e["items"] if it["type"] == "audio"), None)
    return [x for x in (pic, snd) if x]


def project_cast(doc: dict[str, Any]) -> dict[str, list[str]]:
    """For a project saved before films had their own cast: what its shots tick, and its migrated cards."""
    data = _read()
    ticked = {r.get("id") for s in doc.get("shots") or [] for r in s.get("refs") or []}
    return {k: [e["id"] for e in data[k] if e["id"] in ticked or e.get("from_project") == doc.get("id")] for k in KINDS}


def clean_cast(cast: Any) -> dict[str, list[str]]:
    """{kind: [entry id]} keeping only entries that still exist, in the order given."""
    data = _read()
    out: dict[str, list[str]] = {}
    for k in KINDS:
        have = {e["id"] for e in data[k]}
        got = cast.get(k) if isinstance(cast, dict) and isinstance(cast.get(k), list) else []
        seen: list[str] = []
        for eid in got:
            if isinstance(eid, str) and eid in have and eid not in seen:
                seen.append(eid)
        out[k] = seen
    return out


def _in_cast(cast: dict[str, list[str]] | None):
    allowed = None if cast is None else {eid for v in cast.values() for eid in v}
    return lambda e: allowed is None or e["id"] in allowed


def brief(cast: dict[str, list[str]] | None = None) -> str:
    """Entries for the storyboard writer: one line each (only the film's own cast when given)."""
    data = _read()
    ok = _in_cast(cast)
    lines = []
    for k in KINDS:
        for e in filter(ok, data[k]):
            kinds = sorted({it["type"] for it in e["items"]})
            lines.append(f"- {e['name']} ({ {'actor': 'character', 'scene': 'location', 'prop': 'prop'}[k] }"
                         f"{', has a voice sample' if 'audio' in kinds else ''}): {e.get('note') or 'no description'}")
    return "\n".join(lines)


def by_name(cast: dict[str, list[str]] | None = None) -> dict[str, dict[str, Any]]:
    data = _read()
    ok = _in_cast(cast)
    return {e["name"]: e for k in KINDS for e in data[k] if ok(e)}


# ------------------------------------------------------------------ migration of old project cards
OLD_ROLE_KIND = {"character": "actor", "voice": "actor", "scene": "scene", "prop": "prop"}


def migrate_project(doc: dict[str, Any]) -> bool:
    """Move a project's character / voice / scene / prop cards into the library (once).
    Shots that used them tick the new entries instead. Style, music and sound cards stay in the project."""
    if doc.get("library_migrated"):
        return False
    moving = [c for c in doc.get("cards") or [] if c.get("role") in OLD_ROLE_KIND]
    doc["library_migrated"] = True
    if not moving:
        return True
    with _lock:
        data = _read()
        mapping: dict[str, tuple[str, str]] = {}   # card id -> (entry id, item id)
        made: dict[tuple[str, str], dict[str, Any]] = {}   # (kind, name) -> entry, within this project only
        for c in moving:
            kind = OLD_ROLE_KIND[c["role"]]
            name = (c.get("name") or "").strip()[:30]
            iid = _uid()
            item = {"id": iid, "type": c.get("type") or "image", "src": c["src"], "label": ""}
            entry = made.get((kind, name)) if name else None
            if entry and len(entry["items"]) < MAX_ITEMS:   # 小雨's picture and 小雨's voice become one actor
                entry["items"].append(item)
                if not entry["note"] and c.get("note"):
                    entry["note"] = c["note"]
            else:
                entry = {"id": _uid(), "name": name or f"新{KIND_NAME[kind]}", "note": c.get("note") or "",
                         "items": [item], "created": time.time(), "updated": time.time(), "from_project": doc.get("id")}
                data[kind].append(entry)
                if name:
                    made[(kind, name)] = entry
            mapping[c["id"]] = (entry["id"], iid)
        for entry in made.values():   # pictures first, like the editor shows them
            entry["items"].sort(key=lambda it: it["type"] != "image")
        _write(data)
    for s in doc.get("shots") or []:
        refs = list(s.get("refs") or [])
        for cid in s.get("cards") or []:
            if cid in mapping:
                eid, iid = mapping[cid]
                ref = next((r for r in refs if r["id"] == eid), None)
                if ref is None:
                    refs.append({"id": eid, "items": [iid]})
                elif iid not in ref["items"]:
                    ref["items"].append(iid)
        s["refs"] = refs
        s["cards"] = [cid for cid in s.get("cards") or [] if cid not in mapping]
    doc["cards"] = [c for c in doc["cards"] if c["id"] not in mapping]
    return True


def shot_cards(doc: dict[str, Any], shot: dict[str, Any]) -> list[dict[str, Any]]:
    """Everything a shot uses, as cards: the project's own cards (style / sound / old ones), then library picks."""
    cards = {c["id"]: c for c in doc.get("cards") or []}
    own = [cards[i] for i in shot.get("cards") or [] if i in cards and cards[i].get("role") != "music"]
    return own + resolve_refs(shot.get("refs") or [])
