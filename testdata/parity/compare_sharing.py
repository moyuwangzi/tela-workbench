"""Compare 导出 / 导入短片 between the old Python server and the new Go server, and cross-import.

  compare_sharing.py <py base url> <go base url> <media dir>

Run on the data of compare_jobs.py prep (film p1 with takes). Adds an actor with two files, a scene and
a style card to p1 on both servers, then:
  - exports p1 (all takes / chosen takes) from both and compares file lists and the JSON inside;
  - imports each server's export into both servers (old -> new, new -> old, new -> new, old -> old) and
    compares the new films, their takes and the library;
  - sends broken packages to both and compares the refusals.
"""
import io
import json
import re
import sys
import zipfile

import httpx

PY, GO, MEDIA = sys.argv[1], sys.argv[2], sys.argv[3]
IDS = re.compile(r"\b\d{6}-\d{6}-[0-9a-f]{4}\b|\b[0-9a-f]{8}\b|\b[0-9a-f]{16}\.(png|jpg|wav|mp4)\b")


def client(base):
    return httpx.Client(base_url=base, timeout=120)


def setup(c):
    with open(f"{MEDIA}/pic_916.png", "rb") as f:
        pic = c.post("/api/upload", files={"file": ("girl.png", f.read())}).json()["ref"]
    with open(f"{MEDIA}/voice.wav", "rb") as f:
        voice = c.post("/api/upload", files={"file": ("voice.wav", f.read())}).json()["ref"]
    with open(f"{MEDIA}/pic_169.jpg", "rb") as f:
        alley = c.post("/api/upload", files={"file": ("alley.jpg", f.read())}).json()["ref"]
    actor = c.post("/api/library/actor", json={"name": "Lily", "note": "red coat", "items": [
        {"src": pic, "label": "front"}, {"src": voice, "label": "voice"}]}).json()
    scene = c.post("/api/library/scene", json={"name": "Alley", "items": [{"src": alley}]}).json()
    c.post("/api/library/prop", json={"name": "Unused", "items": [{"src": alley}]})
    doc = c.get("/api/projects/p1").json()
    doc["cards"] = [{"id": "c1", "type": "image", "src": pic, "name": "Look", "role": "style", "note": "grain"}]
    doc["cast"] = {"actor": [actor["id"]], "scene": [scene["id"]], "prop": []}
    doc["shots"][0]["refs"] = [{"id": actor["id"], "items": [i["id"] for i in actor["items"]]}]
    doc["shots"][0]["chosen"] = "251201-100500-ffff"
    r = c.put("/api/projects/p1", json=doc)
    assert r.status_code == 200, r.text


def unzip(content):
    z = zipfile.ZipFile(io.BytesIO(content))
    out = {"names": sorted(z.namelist())}
    for n in ("manifest.json", "project.json", "library.json", "takes.json"):
        out[n] = json.loads(z.read(n))
    return out


def norm(v):
    if isinstance(v, dict):
        return {k: norm(x) for k, x in v.items() if k not in ("created", "updated", "exported", "started", "finished")}
    if isinstance(v, list):
        return [norm(x) for x in v]
    if isinstance(v, float) and v == int(v):
        return int(v)
    if isinstance(v, str):
        return IDS.sub("<id>", v)
    return v


bad = 0


def same(label, a, b):
    global bad
    a, b = norm(a), norm(b)
    if a != b:
        bad += 1
        print(f"--- {label}\n    py {json.dumps(a, ensure_ascii=False)[:900]}\n    go {json.dumps(b, ensure_ascii=False)[:900]}")


py, go = client(PY), client(GO)
setup(py)
setup(go)

exports = {}
for name, c in (("py", py), ("go", go)):
    for mode in (1, 0):
        r = c.get("/api/projects/p1/export", params={"all": mode})
        assert r.status_code == 200, (name, r.status_code, r.text)
        exports[name, mode] = (r.content, r.headers["content-disposition"])
for mode in (1, 0):
    (pz, pd), (gz, gd) = exports["py", mode], exports["go", mode]
    same(f"export all={mode} disposition", pd, gd)
    pu, gu = unzip(pz), unzip(gz)
    for k in pu:
        if k == "takes.json":   # same takes, any order
            pu[k] = sorted(pu[k], key=lambda j: j["id"])
            gu[k] = sorted(gu[k], key=lambda j: j["id"])
        same(f"export all={mode} {k}", pu[k], gu[k])
same("export missing project", py.get("/api/projects/zzzz/export").json(), go.get("/api/projects/zzzz/export").json())


def imported(c, content):
    r = c.post("/api/projects/import", files={"file": ("film.zip", content)})
    if r.status_code != 200:
        return {"status": r.status_code, "body": r.json()}
    row = r.json()
    doc = c.get(f"/api/projects/{row['id']}").json()
    takes = sorted(c.get("/api/jobs", params={"project": row["id"]}).json(), key=lambda j: (j["kind"], j["recipe"]))
    for j in takes:
        assert c.get("/" + j["url"]).status_code == 200, j["url"]
        j.pop("url"), j.pop("poster_url", None)
    lib = c.get("/api/library").json()
    for es in lib.values():
        for e in es:
            e.pop("used", None)
    return {"row": row, "doc": doc, "takes": takes, "library": lib}


for src in ("py", "go"):
    content = exports[src, 1][0]
    a, b = imported(py, content), imported(go, content)
    same(f"import {src} export (old server vs new server)", a, b)
# the chosen-takes export, imported twice: the second film gets 「（导入）」 and reuses the library entries
for _ in range(2):
    same("import chosen", imported(py, exports["go", 0][0]), imported(go, exports["py", 0][0]))


def mk(files):
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as z:
        for n, data in files.items():
            z.writestr(n, data if isinstance(data, (bytes, str)) else json.dumps(data))
    return buf.getvalue()


good = {"manifest.json": {"format": "tela-workbench/film", "version": 1}, "project.json": {"title": "x"},
        "library.json": {}, "takes.json": []}
broken = {
    "not a zip": b"hello",
    "missing takes": mk({k: v for k, v in good.items() if k != "takes.json"}),
    "stray file": mk({**good, "../evil.sh": "x"}),
    "wrong format": mk({**good, "manifest.json": {"format": "other"}}),
    "newer": mk({**good, "manifest.json": {"format": "tela-workbench/film", "version": 9}}),
    "minimal": mk(good),
    "bad entry": mk({**good, "library.json": {"actor": [{"name": "no id"}]}}),
}
for label, content in broken.items():
    a, b = imported(py, content), imported(go, content)
    if label == "bad entry":   # the old one showed Python's KeyError ('id'); the new one says what is missing
        a, b = a.get("status"), b.get("status")
    same(f"broken: {label}", a, b)
same("no file", py.post("/api/projects/import").json(), go.post("/api/projects/import").json())
print(f"done, {bad} differ")
