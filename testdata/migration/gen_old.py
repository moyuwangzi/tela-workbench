"""Fill an empty old (Python) workbench with test data through its HTTP API, real renders included.

usage: python3 gen_old.py <base url> <media dir>     (media dir: img.png, voice.wav, clip.mp4)
Phase "setup" makes settings, uploads, library, a film; "render" submits jobs and waits for them.
"""
import json
import sys
import time
import urllib.request
import uuid

B = sys.argv[1].rstrip("/") + "/"
MEDIA = sys.argv[2]
phase = sys.argv[3] if len(sys.argv) > 3 else "all"


def api(path, body=None, method=None, raw=None, ctype="application/json"):
    data = raw if raw is not None else (None if body is None else json.dumps(body).encode())
    req = urllib.request.Request(B + path, data=data, method=method or ("POST" if data is not None else "GET"),
                                 headers={"content-type": ctype})
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            return json.loads(r.read() or b"null")
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{method or 'POST'} {path}: {e.code} {e.read()[:300]!r}")


def upload(name):
    b = "----wb" + uuid.uuid4().hex
    data = open(f"{MEDIA}/{name}", "rb").read()
    body = (f"--{b}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{name}\"\r\n"
            f"Content-Type: application/octet-stream\r\n\r\n").encode() + data + f"\r\n--{b}--\r\n".encode()
    return api("api/upload", raw=body, ctype=f"multipart/form-data; boundary={b}")


def wait(ids, limit=3600):
    t0 = time.time()
    while time.time() - t0 < limit:
        jobs = {j["id"]: j for j in api("api/jobs")}
        left = [i for i in ids if jobs[i]["status"] in ("queued", "running")]
        if not left:
            for i in ids:
                j = jobs[i]
                print(f"  {j['recipe']:8} {j['status']:9} {j.get('output') or ''} {j.get('error') or ''}"[:200], flush=True)
            return jobs
        time.sleep(5)
    raise SystemExit(f"timeout waiting for {ids}")


state_file = f"{MEDIA}/state.json"
st = json.load(open(state_file)) if phase == "render" else {}

if phase in ("all", "setup"):
    # engine: public models only
    api("api/engine", {"action": "save",
        "fl2va": {"checkpoint": "minimax_h3_fl2va_pruned_int8_convrot.safetensors", "lora": "minimax/pika_h3_flex_fl2va_v1_bf16.safetensors", "styles": []},
        "ref2va": {"checkpoint": "minimax_h3_ref2va_pruned_int8_convrot.safetensors", "lora": "minimax/pika_h3_flex_ref2va_v1_bf16.safetensors", "styles": []},
        "image": {"checkpoint": "ideogram/ideogram_4.6_int8_convrot.safetensors", "lora": "none", "styles": []}})
    # AI providers: one custom with a fake key, active stays the local one
    api("api/settings/llm", {"id": None, "provider": "custom", "name": "测试接口", "base_url": "http://127.0.0.1:9/v1",
                             "api_key": "sk-fake-key-for-migration-test", "model": "test-model", "temperature": 0.5,
                             "max_tokens": 4096, "activate": False})
    img, voice, clip = upload("img.png"), upload("voice.wav"), upload("clip.mp4")
    print("uploads", img["ref"], voice["ref"], clip["ref"])
    lily = api("api/library/actor", {"name": "Lily", "note": "短发，黄色雨衣", "items": [{"src": img["ref"], "label": "正面"}, {"src": voice["ref"], "label": "声音"}]})
    alley = api("api/library/scene", {"name": "雨后小巷", "note": "", "items": [{"src": img["ref"], "label": ""}]})
    api("api/library/prop", {"name": "纸船", "note": "红色", "items": [{"src": img["ref"], "label": ""}]})
    p = api("api/projects", {"title": "迁移测试短片"})
    doc = api(f"api/projects/{p['id']}")
    doc.update({"story": "女孩在雨后的小巷放下一只纸船，看它漂远。", "style": "真人电影感", "aspect": "16:9", "quality": "draft"})
    doc["cast"] = {"actor": [lily["id"]], "scene": [alley["id"]], "prop": []}
    doc["cards"] = [{"id": "c1", "type": "audio", "src": voice["ref"], "name": "配乐", "role": "music", "note": "轻柔钢琴"},
                    {"id": "c2", "type": "image", "src": img["ref"], "name": "画风", "role": "style", "note": ""}]
    doc["music"] = {"card": "c1", "volume": 0.4}
    doc["shots"] = [
        {"id": "s1", "title": "放船", "seconds": 2, "text": "中景，女孩蹲下把红色纸船放进水洼", "dialogue": "", "cards": [],
         "refs": [], "link": "cut", "chosen": None,
         "prompt": "A girl in a yellow raincoat crouches in a wet alley and places a red paper boat into a puddle. Medium shot, soft overcast light."},
        {"id": "s2", "title": "漂远", "seconds": 2, "text": "特写，纸船漂远", "dialogue": "", "cards": [], "refs": [],
         "link": "chain", "chosen": None,
         "prompt": "Close-up: the red paper boat drifts slowly away across the puddle, ripples spreading. The camera stays low."},
        {"id": "s3", "title": "没有提示词", "seconds": 2, "text": "远景，小巷", "dialogue": "", "cards": [],
         "refs": [{"id": alley["id"], "items": [alley["items"][0]["id"]]}], "link": "cut", "chosen": None, "prompt": ""},
    ]
    api(f"api/projects/{p['id']}", doc, method="PUT")
    st = {"img": img["ref"], "voice": voice["ref"], "clip": clip["ref"], "pid": p["id"], "lily": lily["id"]}
    json.dump(st, open(state_file, "w"))
    print("setup done", st)

if phase in ("all", "render"):
    base = {"quality": "draft", "seed": 7}
    pic = api("api/jobs", {"recipe": "image", "prompt": 'A poster with the headline "TELA TEST", a red paper boat on a puddle', "aspect": "16:9", **base})[0]
    vid = api("api/jobs", {"recipe": "t2v", "prompt": "A red paper boat floats on a rainy puddle, raindrops make ripples. Low angle.", "seconds": 2, "aspect": "16:9", **base})[0]
    print("waiting: image, t2v", flush=True)
    jobs = wait([pic["id"], vid["id"]])
    i2v = api("api/jobs", {"recipe": "i2v", "prompt": "The boat slowly turns and drifts to the left.", "seconds": 2,
                           "inputs": {"first": ["o:" + jobs[pic["id"]]["output"]]}, **base})[0]
    up = api(f"api/jobs/{vid['id']}/upscale", {"model": "tela:relayvsr", "scale": 2})
    gone = api("api/jobs", {"recipe": "t2v", "prompt": "Queued and then cancelled.", "seconds": 2, **base})[0]
    api(f"api/jobs/{gone['id']}/cancel", {})
    api(f"api/jobs/{vid['id']}/star", {"starred": True})
    print("waiting: i2v, upscale", flush=True)
    wait([i2v["id"], up["id"]])
    shots = api(f"api/projects/{st['pid']}/render", {"shots": ["s1", "s2", "s3"], "count": 1})
    print("waiting: film shots", flush=True)
    wait([j["id"] for j in shots])
    film = api(f"api/projects/{st['pid']}/assemble", {})
    print("waiting: film", flush=True)
    wait([film["id"]])
    print("render done")
