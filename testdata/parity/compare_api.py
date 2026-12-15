"""Drive the same API calls against the old Python server and the new Go server and compare the answers.

usage: compare_api.py <py base url> <go base url> <media dir>
Random ids are matched up (each id seen on one side must always pair with the same id on the other);
timestamps are ignored.
"""
import io
import json
import re
import sys
import zipfile

import httpx

PY, GO, MEDIA = sys.argv[1], sys.argv[2], sys.argv[3]
IDRE = re.compile(r"^p?[0-9a-f]{6,12}$")
TIMES = {"created", "updated", "uploaded"}


def run(base):
    out = []
    c = httpx.Client(base_url=base, timeout=120)

    def rec(label, r):
        ct = r.headers.get("content-type", "")
        if "json" in ct:
            body = r.json()
        elif "zip" in ct:
            body = {"zip": sorted(zipfile.ZipFile(io.BytesIO(r.content)).namelist()),
                    "disposition": r.headers.get("content-disposition")}
        else:
            body = {"bytes": len(r.content), "type": ct.split(";")[0]}
        out.append((label, r.status_code, body))
        return body

    def up(name, field="file", filename=None):
        with open(f"{MEDIA}/{name}", "rb") as f:
            return rec(f"upload {name}", c.post("/api/upload", files={field: (filename or name, f.read())}))

    rec("status", c.get("/api/status"))
    rec("recipes", c.get("/api/recipes"))
    rec("engine", c.get("/api/engine"))
    split = {"action": "save",
             "fl2va": {"checkpoint": "minimax_h3_fl2va_int8.safetensors", "lora": "pika_h3_6step.safetensors"},
             "ref2va": {"checkpoint": "minimax_h3_ref2va_int8.safetensors", "lora": "none", "steps": 30},
             "image": {"checkpoint": "ideogram/ideogram_4.6_int8_convrot.safetensors", "lora": "x"}}
    rec("engine save split", c.post("/api/engine", json=split))
    rec("engine save bad ck", c.post("/api/engine", json={"action": "save", "fl2va": {"checkpoint": "nope.safetensors"}}))
    rec("engine save empty ck", c.post("/api/engine", json={"action": "save", "ref2va": {"checkpoint": ""}}))
    rec("engine save bad lora", c.post("/api/engine", json={"action": "save", "fl2va": {
        "checkpoint": "minimax_h3_fl2va_int8.safetensors", "lora": "missing.safetensors"}}))
    rec("engine save style dup", c.post("/api/engine", json={"action": "save", "fl2va": {
        "checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "lora": "none",
        "styles": [{"file": "minimax/GENERICHERO_H3_V3-step00004500.safetensors", "strength": 0.81234},
                   {"file": "minimax/GENERICHERO_H3_V3-step00004500.safetensors"}]}}))
    rec("engine save style ok", c.post("/api/engine", json={"action": "save", "fl2va": {
        "checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "lora": "none",
        "styles": [{"file": "minimax/GENERICHERO_H3_V3-step00004500.safetensors", "strength": 0.81234}]}}))
    rec("engine save strength", c.post("/api/engine", json={"action": "save", "fl2va": {
        "checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors",
        "styles": [{"file": "minimax/GENERICHERO_H3_V3-step00004500.safetensors", "strength": 2.5}]}}))
    rec("engine after", c.get("/api/engine"))
    rec("recipes after", c.get("/api/recipes"))

    pic = up("pic_916.png")
    up("pic_169.jpg", filename="Photo One.JPEG")
    clip = up("clip_5s.mp4")
    voice = up("voice.wav")
    up("pic_916.png", filename="again.png")
    rec("upload bad ext", c.post("/api/upload", files={"file": ("notes.txt", b"hello")}))
    rec("upload nothing", c.post("/api/upload", data={"filename": "x.png"}))
    # piecewise
    data = open(f"{MEDIA}/clip_silent.mp4", "rb").read()
    cid = "0123456789abcdef0123"
    rec("chunk bad id", c.put("/api/chunks/xyz?offset=0", content=b"x"))
    rec("chunk 0", c.put(f"/api/chunks/{cid}?offset=0", content=data[:50000]))
    rec("chunk gap", c.put(f"/api/chunks/{cid}?offset=90000", content=data[50000:60000]))
    rec("chunk 1", c.put(f"/api/chunks/{cid}?offset=50000", content=data[50000:100000]))
    rec("chunk 1 again", c.put(f"/api/chunks/{cid}?offset=50000", content=data[50000:100000]))
    rec("chunk 2", c.put(f"/api/chunks/{cid}?offset=100000", content=data[100000:]))
    rec("upload chunks", c.post("/api/upload", data={"chunks": cid, "filename": "silent clip.mp4"}))
    rec("upload chunks gone", c.post("/api/upload", data={"chunks": cid, "filename": "silent clip.mp4"}))

    rec("media upload", c.get("/api/media", params={"ref": clip["ref"]}))
    rec("media missing", c.get("/api/media", params={"ref": "u:0000000000000000.png"}))
    rec("media bad", c.get("/api/media", params={"ref": "x:../etc"}))
    rec("file", c.get(f"/files/uploads/{pic['ref'][2:]}"))
    rec("file range", c.get(f"/files/uploads/{clip['ref'][2:]}", headers={"Range": "bytes=0-99"}))
    rec("file missing", c.get("/files/uploads/nothing.png"))
    rec("file dir", c.get("/files/uploads/"))

    actor = rec("lib actor", c.post("/api/library/actor", json={"name": " 小雨 ", "note": "girl", "items": [
        {"src": pic["ref"], "label": "正面"}, {"src": voice["ref"]}, {"src": pic["ref"], "id": "dup"},
        {"src": pic["ref"], "id": "dup"}]}))
    rec("lib prop audio", c.post("/api/library/prop", json={"name": "cup", "items": [{"src": voice["ref"]}]}))
    rec("lib bad kind", c.post("/api/library/dragon", json={"name": "x"}))
    rec("lib missing file", c.post("/api/library/scene", json={"items": [{"src": "u:0000000000000000.png"}]}))
    scene = rec("lib scene", c.post("/api/library/scene", json={"name": "", "items": [{"src": clip["ref"]}]}))
    scene = rec("lib scene2", c.post("/api/library/scene", json={"items": []}))
    scene2 = rec("lib scene3", c.post("/api/library/scene", json={"name": "Park", "items": [{"src": voice["ref"]}]}))
    rec("lib save", c.put(f"/api/library/actor/{actor['id']}", json={"name": "小雨2", "note": "n" * 700,
                                                                    "items": actor["items"][:2]}))
    rec("lib save missing", c.put("/api/library/actor/zzzz", json={"name": "x"}))
    rec("lib order", c.post("/api/library/scene/order", json={"ids": [scene2["id"], "nope"]}))
    rec("lib all", c.get("/api/library"))

    p = rec("project new", c.post("/api/projects", json={"title": "  "}))
    p2 = rec("project new2", c.post("/api/projects", json={"title": "Second"}))
    pid = p["id"]
    doc = dict(p)
    lib = c.get("/api/library").json()
    a = lib["actor"][0]
    doc.update({"title": "浴室", "aspect": "16:9", "quality": "fine", "sound": "keep", "style": "film",
                "cast": {"actor": [a["id"], "ghost", a["id"]], "scene": [scene2["id"]], "prop": "x"},
                "cards": [{"type": "audio", "src": voice["ref"], "name": "", "role": "music"},
                          {"id": "c1", "src": pic["ref"], "role": "weird", "note": "x"}],
                "music": {"card": "c1", "volume": "0.5"},
                "shots": [{"id": "s1", "title": "one", "seconds": 30, "link": "chain", "cards": ["c1", "zz", 5],
                           "refs": [{"id": a["id"], "items": [a["items"][0]["id"], "", None, 7]},
                                    {"id": "ghost", "items": ["x"]}, {"id": a["id"], "items": ["y"]}],
                           "chosen": 12, "prompt": "p"},
                          {"seconds": "abc", "link": "extend", "refs": [{"id": scene2["id"], "items": []}]},
                          {"id": "s3", "seconds": 0.2, "link": "cut", "dialogue": "hi", "chosen": ""}]})
    saved = rec("project save", c.put(f"/api/projects/{pid}", json=doc))
    rec("project save bad card", c.put(f"/api/projects/{pid}", json={"cards": [{"src": "u:nope.png"}]}))
    rec("project get", c.get(f"/api/projects/{pid}"))
    rec("project get bad", c.get("/api/projects/a.b"))
    rec("project get missing", c.get("/api/projects/abcdef12"))
    rec("projects", c.get("/api/projects"))
    rec("lib all used", c.get("/api/library"))
    rec("uploads", c.get("/api/uploads"))
    rec("uploads zip", c.get("/api/uploads/zip", params={"names": ",".join(
        x["name"] for x in c.get("/api/uploads").json()["items"]) + ",bogus"}))
    rec("uploads zip none", c.get("/api/uploads/zip", params={"names": "bogus"}))
    rec("uploads delete many unused", c.post("/api/uploads/delete", json={
        "names": [x["name"] for x in c.get("/api/uploads").json()["items"]], "only_unused": True}))
    rec("uploads delete bad", c.delete("/api/uploads/nope"))
    rec("uploads delete one", c.delete(f"/api/uploads/{clip['ref'][2:]}"))
    rec("uploads delete gone", c.delete(f"/api/uploads/{clip['ref'][2:]}"))
    rec("uploads after", c.get("/api/uploads"))
    rec("project delete", c.delete(f"/api/projects/{p2['id']}"))
    rec("lib delete", c.delete(f"/api/library/scene/{scene['id']}"))
    rec("lib after delete", c.get("/api/library"))

    rec("settings", c.get("/api/settings"))
    rec("access", c.get("/api/access"))
    rec("llm bad url", c.post("/api/settings/llm", json={"base_url": "ftp://x"}))
    s1 = rec("llm new", c.post("/api/settings/llm", json={"base_url": " https://api.example.com/v1/ ", "api_key": "k",
                                                          "model": "m", "temperature": 0.3, "activate": False}))
    rec("llm update", c.post("/api/settings/llm", json={"id": s1["saved"], "name": "Mine", "api_key": ""}))
    rec("llm local new", c.post("/api/settings/llm", json={"provider": "local_llama"}))
    rec("llm local edit", c.post("/api/settings/llm", json={"id": "local", "provider": "local_llama", "model": "q"}))
    rec("llm bad temp", c.post("/api/settings/llm", json={"temperature": 5}))
    rec("llm activate", c.post(f"/api/settings/llm/{s1['saved']}/activate"))
    rec("llm activate missing", c.post("/api/settings/llm/nope/activate"))
    rec("llm delete local", c.delete("/api/settings/llm/local"))
    rec("llm delete", c.delete(f"/api/settings/llm/{s1['saved']}"))
    rec("host", c.get("/api/status", headers={"Host": "evil.example.com"}))
    rec("status end", c.get("/api/status"))
    return out


def same(a, b, ids, path):
    if isinstance(a, dict) and isinstance(b, dict):
        diffs = []
        for k in sorted(set(a) | set(b)):
            if k in TIMES:
                continue
            if k not in a or k not in b:
                diffs.append(f"{path}.{k}: only in {'py' if k in a else 'go'} ({a.get(k, b.get(k))!r:.80})")
                continue
            diffs += same(a[k], b[k], ids, f"{path}.{k}")
        return diffs
    if isinstance(a, list) and isinstance(b, list):
        if len(a) != len(b):
            return [f"{path}: {len(a)} items vs {len(b)}"]
        return [d for i, (x, y) in enumerate(zip(a, b)) for d in same(x, y, ids, f"{path}[{i}]")]
    if isinstance(a, str) and isinstance(b, str) and IDRE.match(a) and IDRE.match(b) and a != b:
        if ids.setdefault(("py", a), b) != b or ids.setdefault(("go", b), a) != a:
            return [f"{path}: id {a} vs {b} (paired differently before)"]
        return []
    if isinstance(a, str) and isinstance(b, str):
        for (side, x), y in ids.items():   # ids inside strings (urls, labels)
            if side == "py" and x in a:
                a = a.replace(x, y)
    if isinstance(a, (int, float)) and isinstance(b, (int, float)) and not isinstance(a, bool) and not isinstance(b, bool):
        return [] if abs(a - b) < 1e-9 else [f"{path}: {a!r} vs {b!r}"]
    return [] if a == b else [f"{path}: {a!r:.120} vs {b!r:.120}"]


py, go = run(PY), run(GO)
ids, bad = {}, 0
for (label, ps, pb), (_, gs, gb) in zip(py, go):
    if ps == gs == 422:   # FastAPI lists validation errors; the Go server says it in one sentence
        pb, gb = {}, {}
    d = ([f"status {ps} vs {gs}"] if ps != gs else []) + same(pb, gb, ids, "")
    if d:
        bad += 1
        print(f"--- {label}")
        for x in d[:12]:
            print("   ", x)
print(f"{len(py)} calls, {bad} differ")
