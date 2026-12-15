"""Read the same data through the old Python server and the new Go server (after `workbench migrate`) and compare.

usage: compare_state.py <old base url> <new base url>
Only GETs: listings, single records, files, frames, zips. Ids are the same on both sides (migrated, not remade).
"""
import io
import json
import sys
import zipfile

import httpx

OLD, NEW = sys.argv[1], sys.argv[2]
# values that legitimately differ between two running servers
VOLATILE = {("status", "engine", "state"), ("access", "local"), ("status", "engine", "message")}


def body(r):
    ct = r.headers.get("content-type", "")
    if "json" in ct:
        return r.json()
    if "zip" in ct:
        z = zipfile.ZipFile(io.BytesIO(r.content))
        return {"zip": sorted((i.filename, i.file_size) for i in z.infolist() if not i.filename.endswith("film.json")),
                "disposition": r.headers.get("content-disposition")}
    return {"bytes": len(r.content), "type": ct.split(";")[0]}


def calls(c):
    out = []

    def get(label, path):
        r = c.get(path)
        b = body(r)
        out.append((label, r.status_code, b))
        return b

    get("status", "/api/status")
    get("recipes", "/api/recipes")
    get("engine", "/api/engine")
    get("settings", "/api/settings")
    get("access", "/api/access")
    get("library", "/api/library")
    ups = get("uploads", "/api/uploads")["items"]
    for u in ups:
        get(f"media {u['ref']}", f"/api/media?ref={u['ref']}")
        get(f"file {u['name']}", f"/files/uploads/{u['name']}")
    jobs = get("jobs", "/api/jobs")
    for j in jobs:
        if j.get("output"):
            get(f"file {j['output']}", f"/files/outputs/{j['output']}")
        if j["status"] == "done" and j["kind"] == "video":
            get(f"frame first {j['id']}", f"/api/jobs/{j['id']}/frame/first")
            get(f"frame last {j['id']}", f"/api/jobs/{j['id']}/frame/last")
    projects = get("projects", "/api/projects")
    for p in projects:
        get(f"project {p['id']}", f"/api/projects/{p['id']}")
        get(f"project jobs {p['id']}", f"/api/jobs?project={p['id']}")
        get(f"export {p['id']}", f"/api/projects/{p['id']}/export")
    ids = ",".join(j["id"] for j in jobs if j.get("output"))
    get("jobs zip", f"/api/jobs/zip?ids={ids}")
    get("uploads zip", "/api/uploads/zip?names=" + ",".join(u["name"] for u in ups))
    get("missing job", "/api/jobs/nope/frame/first")
    return out


def diff(a, b, path, label, problems):
    if (label,) + path in VOLATILE or (label.split(" ")[0],) + path in VOLATILE:
        return
    if isinstance(a, dict) and isinstance(b, dict):
        for k in sorted(set(a) | set(b)):
            if k not in a or k not in b:
                problems.append(f"{label} {'/'.join(map(str, path + (k,)))}: only {'old' if k in a else 'new'} has it")
            else:
                diff(a[k], b[k], path + (k,), label, problems)
    elif isinstance(a, list) and isinstance(b, list):
        if len(a) != len(b):
            problems.append(f"{label} {'/'.join(map(str, path))}: {len(a)} vs {len(b)} items")
        for i, (x, y) in enumerate(zip(a, b)):
            diff(x, y, path + (i,), label, problems)
    elif a != b and not (isinstance(a, (int, float)) and isinstance(b, (int, float)) and abs(a - b) < 1e-6):
        problems.append(f"{label} {'/'.join(map(str, path))}: old {json.dumps(a, ensure_ascii=False)[:120]} new {json.dumps(b, ensure_ascii=False)[:120]}")


old, new = calls(httpx.Client(base_url=OLD, timeout=120)), calls(httpx.Client(base_url=NEW, timeout=120))
problems = []
if [x[0] for x in old] != [x[0] for x in new]:
    problems.append("different calls (listings differ): " + str(set(x[0] for x in old) ^ set(x[0] for x in new)))
for (label, sa, ba), (_, sb, bb) in zip(old, new):
    if sa != sb:
        problems.append(f"{label}: status {sa} vs {sb}")
    diff(ba, bb, (), label, problems)
for p in problems:
    print(p)
print(f"{len(old)} calls, {len(problems)} differences")
