"""Compare the prompt-AI endpoints of the old Python server and the new Go server.

  compare_ai.py <py base url> <go base url> <fake AI port>

Starts a fake OpenAI-compatible AI on the given port, points both servers at it, drives the same calls
(prompt tasks, story split, shot prompt, card analysis, provider status and model list, validation errors)
and compares both the answers and what each server sent to the AI. Pictures are compared by count only
(two JPEG encoders never give the same bytes). Both servers need the same uploads (pic_916.png) and the
project made here.
"""
import json
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import httpx

PY, GO, PORT = sys.argv[1], sys.argv[2], int(sys.argv[3])
BASE = ("integrated_multimodal_description: A woman walks.\n\noverall_soundscape: rain.\n\n"
        "non_diegetic_music: N/A")
SPLIT = json.dumps({"logline": "L", "shots": [{"title": "One", "seconds": 4, "text": "t", "cards": ["Look"], "link": "cut"},
                                             {"title": "Two", "seconds": 5, "text": "u", "link": "chain"}]})
CARD = json.dumps({"name": "女孩", "role": "prop", "note": "红衣"})
seen: list = []


class FakeAI(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def reply(self, code, obj):
        b = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        auth = self.headers.get("Authorization")
        if self.path.startswith("/bad/"):
            return self.reply(401, {"error": "no"})
        if self.path.startswith("/text/"):
            b = b"hello"
            self.send_response(200)
            self.send_header("Content-Length", "5")
            self.end_headers()
            return self.wfile.write(b)
        self.reply(200, {"data": [{"id": "m-b"}, {"id": "m-a"}, {"name": "m-c"}, {"id": "m-a"}, "junk", {"x": 1}],
                         "auth": auth})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        msgs = body["messages"]
        system = msgs[0]["content"] if msgs[0]["role"] == "system" else ""
        content = msgs[-1]["content"]
        if isinstance(content, list):
            content = [x if x["type"] == "text" else {"type": "image_url"} for x in content]
        seen.append({"system": system, "content": content, "model": body.get("model"),
                     "temperature": body.get("temperature"), "max_tokens": body.get("max_tokens"),
                     "auth": self.headers.get("Authorization")})
        if "film director" in system:
            text = SPLIT
        elif "reusable card" in system:
            text = CARD
        elif "THINK" in json.dumps(content):
            return self.reply(200, {"choices": [{"message": {"content": "<think>long</think>"}, "finish_reason": "length"}]})
        else:
            text = "<think>hmm</think>\n" + BASE
        self.reply(200, {"choices": [{"message": {"content": text}, "finish_reason": "stop"}]})


srv = ThreadingHTTPServer(("127.0.0.1", PORT), FakeAI)
threading.Thread(target=srv.serve_forever, daemon=True).start()
AI = f"http://127.0.0.1:{PORT}/v1"


def drive(base):
    c = httpx.Client(base_url=base, timeout=60)
    out = []
    seen.clear()

    def rec(label, r):
        body = r.json() if "json" in r.headers.get("content-type", "") else r.text
        out.append((label, r.status_code, body))
        return body

    def wait(label, r):
        body = rec(label, r)
        if r.status_code != 200 or "task" not in body:
            return
        for _ in range(200):
            t = c.get(f"/api/tasks/{body['task']}").json()
            if t["status"] != "running":
                t.pop("created", None)
                t.pop("id", None)
                out.append((label + " → task", 200, t))
                return
            time.sleep(0.05)
        out.append((label + " → task", 0, "timeout"))

    rec("status before", c.get("/api/llm/status"))
    prof = rec("save provider", c.post("/api/settings/llm", json={"provider": "custom", "name": "fake", "base_url": AI + "/",
                                                                 "api_key": "k-123", "model": "", "temperature": 0.5,
                                                                 "max_tokens": 900, "activate": True}))
    pid = prof.get("llm_active") if isinstance(prof, dict) else None
    rec("status", c.get("/api/llm/status"))
    rec("models", c.post("/api/settings/llm/models", json={"provider": "custom", "base_url": AI, "api_key": "x"}))
    rec("models saved key", c.post("/api/settings/llm/models", json={"id": pid, "base_url": AI + "/"}))
    rec("models other address", c.post("/api/settings/llm/models", json={"id": pid, "base_url": AI + "x"}))
    rec("models bad url", c.post("/api/settings/llm/models", json={"base_url": "ftp://x"}))
    rec("models 401", c.post("/api/settings/llm/models", json={"base_url": f"http://127.0.0.1:{PORT}/bad"}))
    rec("models not json", c.post("/api/settings/llm/models", json={"base_url": f"http://127.0.0.1:{PORT}/text"}))
    rec("models down", c.post("/api/settings/llm/models", json={"base_url": "http://127.0.0.1:9/v1"}))
    rec("models provider", c.post("/api/settings/llm/models", json={"provider": "other"}))
    rec("models local", c.post("/api/settings/llm/models", json={"provider": "local_llama"}))

    wait("prompt t2v", c.post("/api/prompt", json={"recipe": "t2v", "idea": "雨中散步", "seconds": 6}))
    wait("prompt i2v", c.post("/api/prompt", json={"recipe": "i2v", "idea": "turn", "inputs": {"first": ["u:pic_916.png"]}}))
    wait("prompt think", c.post("/api/prompt", json={"recipe": "t2v", "idea": "THINK"}))
    wait("prompt missing input", c.post("/api/prompt", json={"recipe": "i2v", "idea": "x", "inputs": {"first": []}}))
    wait("prompt nope", c.post("/api/prompt", json={"recipe": "nope", "idea": "x"}))
    rec("prompt empty", c.post("/api/prompt", json={"recipe": "t2v", "idea": "  ", "inputs": {"first": []}}))
    rec("prompt no recipe", c.post("/api/prompt", json={"idea": "x"}))
    rec("prompt seconds", c.post("/api/prompt", json={"recipe": "t2v", "idea": "x", "seconds": 30}))
    rec("prompt sound", c.post("/api/prompt", json={"recipe": "t2v", "idea": "x", "sound": "loud"}))

    proj = rec("new project", c.post("/api/projects", json={"title": "AI 测试"}))
    fid = proj["id"]
    proj.update({"style": "noir", "logline": "A walk.",
                 "cards": [{"id": "c1", "type": "image", "src": "u:pic_916.png", "name": "Look", "role": "style", "note": "grain"}],
                 "shots": [{"id": "s1", "title": "", "seconds": 4, "text": "she walks", "cards": ["c1"], "link": "cut"},
                           {"id": "s2", "title": "", "seconds": 5, "text": "she stops", "dialogue": "A: 走", "link": "chain"},
                           {"id": "s3", "title": "", "seconds": 3, "text": "she looks", "link": "extend"}]})
    rec("save project", c.put(f"/api/projects/{fid}", json=proj))
    wait("split", c.post(f"/api/projects/{fid}/split", json={"story": "一个女孩在雨中", "total": 30, "count": 2}))
    rec("split short", c.post(f"/api/projects/{fid}/split", json={"story": "x"}))
    rec("split total", c.post(f"/api/projects/{fid}/split", json={"story": "xx", "total": 2}))
    rec("split missing project", c.post("/api/projects/zzzz/split", json={"story": "xx"}))
    for sid in ("s1", "s2", "s3"):
        wait(f"shot prompt {sid}", c.post(f"/api/projects/{fid}/shots/{sid}/prompt"))
    rec("shot prompt missing", c.post(f"/api/projects/{fid}/shots/nope/prompt"))
    wait("analyze", c.post("/api/cards/analyze", json={"ref": "u:pic_916.png"}, headers={"X-UI-Lang": "en"}))
    wait("analyze default lang", c.post("/api/cards/analyze", json={"ref": "u:pic_916.png"}))
    rec("analyze video", c.post("/api/cards/analyze", json={"ref": "u:clip_5s.mp4"}))
    rec("analyze missing", c.post("/api/cards/analyze", json={"ref": "u:nope.png"}))
    rec("task expired", c.get("/api/tasks/abc"))
    rec("delete project", c.delete(f"/api/projects/{fid}"))
    if pid:
        rec("delete provider", c.delete(f"/api/settings/llm/{pid}"))
    return out, list(seen)


def norm(v, ids):
    if isinstance(v, dict):
        return {k: ("<task>" if k == "task" else norm(x, ids)) for k, x in v.items() if k not in ("created", "updated")}
    if isinstance(v, list):
        return [norm(x, ids) for x in v]
    if isinstance(v, str):
        for a, b in ids.items():
            v = v.replace(a, b)
        if v.startswith("连不上 ") and "：" in v:   # the reason is worded by each HTTP library
            v = v.split("：")[0] + "：…"
    return v


(a, sa), (b, sb) = drive(PY), drive(GO)
ids = {}
for (la, _, ba), (lb, _, bb) in zip(a, b):
    if la in ("new project", "save provider") and isinstance(ba, dict) and isinstance(bb, dict):
        for k in ("id", "llm_active"):
            if ba.get(k) and bb.get(k):
                ids[bb[k]] = ba[k]
bad = 0
for (label, ps, pb), (_, gs, gb) in zip(a, b):
    if ps == gs == 422:
        pb = gb = None
    if label == "save provider":   # the profile list carries both servers' own ids
        pb = gb = None
    pb, gb = norm(pb, {}), norm(gb, ids)
    if (ps, pb) != (gs, gb):
        bad += 1
        print(f"--- {label}: {ps} vs {gs}\n    py {json.dumps(pb, ensure_ascii=False)[:600]}\n    go {json.dumps(gb, ensure_ascii=False)[:600]}")
print(f"{len(a)} calls, {bad} differ")
if len(sa) != len(sb):
    print(f"AI requests: {len(sa)} vs {len(sb)}")
diff_ai = 0
for i, (x, y) in enumerate(zip(sa, sb)):
    if x != y:
        diff_ai += 1
        for k in x:
            if x[k] != y.get(k):
                print(f"--- AI request {i} {k}:\n    py {json.dumps(x[k], ensure_ascii=False)[:400]}\n    go {json.dumps(y.get(k), ensure_ascii=False)[:400]}")
print(f"{len(sa)} AI requests, {diff_ai} differ")
