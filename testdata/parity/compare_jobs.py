"""Compare the job endpoints of the old Python server and the new Go server on the same finished jobs.

  compare_jobs.py prep <old root> <new root> <media dir>   write the same jobs and files into both installs
                                                           (then run `workbench --root <new root> migrate`)
  compare_jobs.py run <py base url> <go base url>          drive both and print the differences

The old server's worker would try to render anything queued: run it with stub engine scripts
(scripts/tela_serve.sh, scripts/tela.sh that never start anything). New jobs are compared on the fields
the worker cannot have touched yet.
"""
import io
import json
import shutil
import sys
import zipfile
from pathlib import Path

T = 1765000000.0


def job(jid, **kw):
    t = T + int(jid[9:13])   # the HHMM of the id: each job a little later than the one before
    base = {"id": jid, "recipe": "t2v", "kind": "video", "title": "", "params": {"prompt": "p", "inputs": {}},
            "status": "done", "progress": 100.0, "stage": "完成", "error": "", "output": "", "poster": "",
            "width": None, "height": None, "duration": None, "created": t, "started": t, "finished": t + 5,
            "parent": None, "project": None, "shot": None, "starred": False}
    base.update(kw)
    return base


def prep(old, new, media):
    for root in (old, new):
        for d in ("var/uploads", "var/derived", "var/projects", "outputs"):
            (root / d).mkdir(parents=True, exist_ok=True)
        shutil.copy(media / "clip_5s.mp4", root / "outputs/251201-100000-aaaa.mp4")
        shutil.copy(media / "pic_916.png", root / "outputs/251201-100000-aaaa.jpg")
        shutil.copy(media / "pic_169.jpg", root / "outputs/251201-100100-bbbb.png")
        shutil.copy(media / "pic_916.png", root / "outputs/251201-100200-cccc.png")
        shutil.copy(media / "pic_916.png", root / "var/derived/251201-100200-cccc_frame.png")
        shutil.copy(media / "pic_916.png", root / "var/uploads/7d1a2b3c4d5e6f70.png")
        shutil.copy(media / "clip_silent.mp4", root / "outputs/251201-100400-eeee.mp4")
        shutil.copy(media / "clip_5s.mp4", root / "outputs/251201-100500-ffff.mp4")
        jobs = [
            job("251201-100000-aaaa", title="猫 / cat: 一只 * 猫在跑步 很长很长很长很长的标题", output="251201-100000-aaaa.mp4",
                poster="251201-100000-aaaa.jpg", width=320, height=576, duration=5.0, slot="fl2va",
                loras=[{"file": "pika_h3_6step.safetensors", "strength": 1.0}],
                tela_request={"prompt": "p", "seed": 5, "model": "x.safetensors"},
                params={"prompt": "p", "inputs": {"first": ["u:7d1a2b3c4d5e6f70.png", 3, "bad"]}, "quality": "standard",
                        "seed": 5, "after": []}),
            job("251201-100100-bbbb", recipe="imgedit", kind="image", title="改图", output="251201-100100-bbbb.png",
                width=640, height=360, slot="image", tela_request={"model": "ideogram/ideogram_4.6_int8_convrot.safetensors"},
                params={"prompt": "p", "inputs": {"source": ["u:7d1a2b3c4d5e6f70.png"]}}),
            job("251201-100200-cccc", recipe="image", kind="image", title="改首帧 · red", output="251201-100200-cccc.png",
                width=360, height=640, slot="fl2va", params={"prompt": "p", "inputs": {}, "frame_src": "u:x.mp4"},
                origin="frame_edit"),
            job("251201-100300-dddd", status="failed", stage="失败", error="tela 500: boom", title="坏了"),
            job("251201-100400-eeee", recipe="film", kind="film", title="短片 · 成片", output="251201-100400-eeee.mp4",
                width=576, height=320, duration=3.0, project="p1", params={"title": "短片 · 成片", "clips": []}),
            job("251201-100500-ffff", recipe="motion", title="动作", output="251201-100500-ffff.mp4", width=320,
                height=576, duration=5.0, parent="251201-100000-aaaa", project="p1", shot="s1", starred=True,
                params={"prompt": "p", "inputs": {}, "quality": "ultra"}),
            job("251201-100600-gggg", status="cancelled", stage="已取消", title="取消了"),
            job("251201-100700-hhhh", status="running", stage="渲染中", title="跑到一半"),
        ]
        (root / "var/jobs.json").write_text(json.dumps(jobs, ensure_ascii=False))
        (root / "var/uploads/7d1a2b3c4d5e6f70.png.json").write_text(json.dumps(
            {"kind": "image", "width": 360, "height": 640, "original": "a.png", "tela": None}))
        (root / "var/projects/p1.json").write_text(json.dumps(
            {"id": "p1", "title": "短片", "created": T, "updated": T, "rev": 1, "aspect": "9:16", "quality": "standard",
             "sound": "generate", "style": "", "story": "", "logline": "", "cards": [],
             "shots": [{"id": "s1", "title": "一", "seconds": 4, "text": "", "dialogue": "", "cards": [], "refs": [],
                        "link": "cut", "prompt": "", "chosen": None},
                       {"id": "s2", "title": "", "seconds": 4, "text": "", "dialogue": "", "cards": [], "refs": [],
                        "link": "chain", "prompt": "", "chosen": None}],
             "music": {"card": None, "volume": 0.35}, "library_migrated": True,
             "cast": {"actor": [], "scene": [], "prop": []}}, ensure_ascii=False))


def run(py, go):
    import httpx
    NEW_KEYS = ("recipe", "kind", "title", "params", "parent", "project", "shot", "starred", "inputs_url")

    def drive(base):
        c = httpx.Client(base_url=base, timeout=60)
        out = []

        def rec(label, r, keys=None):
            ct = r.headers.get("content-type", "")
            if "json" in ct:
                body = r.json()
                if keys:
                    strip = lambda j: {k: j.get(k) for k in keys}
                    body = [strip(j) for j in body] if isinstance(body, list) else strip(body)
            elif "zip" in ct:
                body = {"zip": sorted(zipfile.ZipFile(io.BytesIO(r.content)).namelist()),
                        "disposition": r.headers.get("content-disposition")}
            else:
                body = {"bytes": len(r.content) > 0, "type": ct.split(";")[0]}
            out.append((label, r.status_code, body))
            return body

        rec("jobs", c.get("/api/jobs"))
        rec("jobs project", c.get("/api/jobs", params={"project": "p1"}))
        rec("jobs limit", c.get("/api/jobs", params={"limit": 2}))
        rec("jobs gzip header", httpx.Response(200, json={"gzip": c.get("/api/jobs", headers={"Accept-Encoding": "gzip"}).headers.get("content-encoding")}))
        rec("star", c.post("/api/jobs/251201-100000-aaaa/star"))
        rec("star missing", c.post("/api/jobs/nope/star"))
        rec("cancel done", c.post("/api/jobs/251201-100300-dddd/cancel"))
        rec("frame first", c.get("/api/jobs/251201-100000-aaaa/frame/first"))
        rec("frame last save", c.post("/api/jobs/251201-100000-aaaa/frame/last/save"))
        rec("frame image", c.get("/api/jobs/251201-100100-bbbb/frame/first"))
        rec("frame which", c.get("/api/jobs/251201-100000-aaaa/frame/middle"))
        rec("zip", c.get("/api/jobs/zip", params={"ids": "251201-100000-aaaa,251201-100100-bbbb,251201-100300-dddd,x"}))
        rec("zip none", c.get("/api/jobs/zip", params={"ids": "251201-100300-dddd"}))
        rec("refine ideogram", c.post("/api/jobs/251201-100100-bbbb/refine", json={}))
        rec("refine ultra", c.post("/api/jobs/251201-100500-ffff/refine", json={"strength": "strong"}))
        rec("refine failed", c.post("/api/jobs/251201-100300-dddd/refine", json={}))
        rec("refine film", c.post("/api/jobs/251201-100400-eeee/refine", json={}))
        rec("upscale too big", c.post("/api/jobs/251201-100000-aaaa/upscale", json={"scale": 4, "model": "2x-AnimeSharpV4.safetensors"}))
        rec("upscale bad model", c.post("/api/jobs/251201-100000-aaaa/upscale", json={"model": "nope.pth"}))
        rec("upscale 3x", c.post("/api/jobs/251201-100000-aaaa/upscale", json={"scale": 3}), NEW_KEYS)
        rec("refine ok", c.post("/api/jobs/251201-100000-aaaa/refine", json={"strength": "light"}), NEW_KEYS)
        base_req = {"recipe": "t2v", "prompt": "summary: 走路\n其它", "seconds": 4, "count": 2, "seed": 10,
                    "after": ["upscale", "refine"], "dials": []}
        rec("create", c.post("/api/jobs", json=base_req), NEW_KEYS)
        rec("create ultra", c.post("/api/jobs", json={**base_req, "quality": "ultra", "count": 1, "seed": -1}), NEW_KEYS)
        rec("create no prompt", c.post("/api/jobs", json={"recipe": "t2v"}))
        rec("create bad quality", c.post("/api/jobs", json={**base_req, "quality": "max"}))
        rec("create count", c.post("/api/jobs", json={**base_req, "count": 5}))
        rec("create recipe", c.post("/api/jobs", json={**base_req, "recipe": "nope"}))
        rec("create plan", c.post("/api/jobs", json={**base_req, "recipe": "fl2v", "inputs": {"first": ["u:7d1a2b3c4d5e6f70.png"]}}))
        rec("create dial", c.post("/api/jobs", json={**base_req, "dials": [{"name": "ghost"}]}))
        rec("frame-edit image", c.post("/api/frame-edit", json={"video": "u:7d1a2b3c4d5e6f70.png", "idea": "x"}))
        rec("frame-edit missing", c.post("/api/frame-edit", json={"video": "u:nope.mp4", "idea": "x"}))
        rec("render missing shot", c.post("/api/projects/p1/render", json={"shots": ["zz"]}))
        rec("finish", c.post("/api/projects/p1/finish", json={"shots": ["s1", "s2"], "op": "upscale"}),
            None)
        rec("import image", c.post("/api/projects/p1/shots/s1/import", json={"ref": "u:7d1a2b3c4d5e6f70.png"}))
        rec("delete active", c.delete("/api/jobs/251201-100000-aaaa"))
        rec("delete many", c.post("/api/jobs/delete", json={"ids": ["251201-100300-dddd", "251201-100600-gggg", "x", "251201-100300-dddd"]}))
        rec("delete missing", c.delete("/api/jobs/251201-100300-dddd"))
        rec("jobs end", c.get("/api/jobs"), ("id", "status", "starred", "can_refine", "can_upscale", "edit_source", "error", "stage"))
        return out

    a, b = drive(py), drive(go)
    bad = 0
    for (label, ps, pb), (_, gs, gb) in zip(a, b):
        if label == "finish":   # new jobs inside: only the shape and the skipped reasons
            pb = {"n": len(pb.get("jobs", [])), "skipped": pb.get("skipped")} if isinstance(pb, dict) else pb
            gb = {"n": len(gb.get("jobs", [])), "skipped": gb.get("skipped")} if isinstance(gb, dict) else gb
        if ps == gs == 422:
            pb, gb = {}, {}
        if label == "jobs end":   # new jobs on each side have their own ids and states
            keep = lambda body: [j for j in body if j["id"].startswith("2512")]
            pb, gb = keep(pb), keep(gb)
        if (ps, norm(pb)) != (gs, norm(gb)):
            bad += 1
            print(f"--- {label}: {ps} vs {gs}")
            diff(norm(pb), norm(gb), "")
    print(f"{len(a)} calls, {bad} differ")


def norm(v):
    if isinstance(v, dict):
        return {k: norm(x) for k, x in v.items() if k not in ("created", "started", "finished", "uploaded")}
    if isinstance(v, list):
        return [norm(x) for x in v]
    if isinstance(v, float) and v == int(v):
        return int(v)
    return v


def diff(a, b, path):
    if isinstance(a, dict) and isinstance(b, dict):
        for k in sorted(set(a) | set(b)):
            if a.get(k, "<missing>") != b.get(k, "<missing>"):
                diff(a.get(k, "<missing>"), b.get(k, "<missing>"), f"{path}.{k}")
    elif isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
        for i, (x, y) in enumerate(zip(a, b)):
            if x != y:
                diff(x, y, f"{path}[{i}]")
    else:
        print(f"    {path}: {json.dumps(a, ensure_ascii=False)[:150]}  vs  {json.dumps(b, ensure_ascii=False)[:150]}")


if __name__ == "__main__":
    if sys.argv[1] == "prep":
        prep(Path(sys.argv[2]), Path(sys.argv[3]), Path(sys.argv[4]))
    else:
        run(sys.argv[2], sys.argv[3])
