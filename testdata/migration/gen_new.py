"""Light real-GPU run on the new version, on the migrated data: render, input from a migrated take, upscale,
a chained shot in the migrated film, assemble. usage: gen_new.py <base url> <state.json>"""
import json
import sys
import time
import urllib.request

B = sys.argv[1].rstrip("/") + "/"
st = json.load(open(sys.argv[2]))
pid = st["pid"]


def api(path, body=None, method=None):
    req = urllib.request.Request(B + path, data=None if body is None else json.dumps(body).encode(),
                                 method=method or ("POST" if body is not None else "GET"), headers={"content-type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            return json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{path}: {e.code} {e.read()[:300]!r}")


def wait(ids):
    t0 = time.time()
    while time.time() - t0 < 3600:
        jobs = {j["id"]: j for j in api("api/jobs")}
        if all(jobs[i]["status"] not in ("queued", "running") for i in ids):
            for i in ids:
                j = jobs[i]
                print(f"  {j['recipe']:6} {j['status']:9} {j.get('width')}x{j.get('height')} {j.get('duration')}s {j.get('output') or ''} {j.get('error') or ''}"[:220], flush=True)
            return jobs
        time.sleep(4)
    raise SystemExit("timeout")


old = {j["recipe"]: j for j in reversed(api("api/jobs")) if j["status"] == "done"}   # oldest done of each recipe
base = {"quality": "draft", "seed": 11, "seconds": 2}
t2v = api("api/jobs", {"recipe": "t2v", "prompt": "Rain falls on a quiet alley at dusk; a lamp flickers on. Slow push in.", "aspect": "16:9", **base})[0]
i2v = api("api/jobs", {"recipe": "i2v", "prompt": "The paper boat drifts toward the camera.", "inputs": {"first": ["o:" + old["image"]["output"]]}, **base})[0]
print("waiting: t2v, i2v from the migrated picture", flush=True)
jobs = wait([t2v["id"], i2v["id"]])
up = api(f"api/jobs/{t2v['id']}/upscale", {"model": "tela:relayvsr", "scale": 2})
print("waiting: upscale", flush=True)
wait([up["id"]])
doc = api(f"api/projects/{pid}")
doc["shots"].append({"id": "s4", "title": "新镜头", "seconds": 2, "text": "接上一镜", "dialogue": "", "cards": [], "refs": [],
                     "link": "chain", "chosen": None, "prompt": "The ripples settle and the puddle reflects the grey sky."})
api(f"api/projects/{pid}", doc, method="PUT")
shot = api(f"api/projects/{pid}/render", {"shots": ["s4"], "count": 1})
print("waiting: chained shot (from the migrated take of shot 2)", flush=True)
jobs = wait([shot[0]["id"]])
print("  chained_from:", jobs[shot[0]["id"]]["params"].get("chained_from"))
film = api(f"api/projects/{pid}/assemble", {})
print("waiting: film", flush=True)
wait([film["id"]])
print("done")
