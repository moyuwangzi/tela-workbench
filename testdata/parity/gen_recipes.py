"""Expected plans and tela payloads for internal/recipes, computed by the Python workbench this project replaces.

Run from a copy of the old repo, with ffmpeg on PATH:
    python3 gen_recipes.py <testdata/parity> > recipes.json
Makes the small test media in <testdata/parity>/media (once), builds the fake model folder of models.json,
then plans and builds the payload of each scenario under three engine setups. Paths in the output are
written as {u}/ {o}/ {d}/ (uploads, outputs, derived).
"""
import asyncio
import json
import shutil
import struct
import subprocess
import sys
import tempfile
from pathlib import Path

from backend import config, recipes

here = Path(sys.argv[1])
mdir = here / "media"
mdir.mkdir(exist_ok=True)


def ff(*args):
    subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", *args], check=True)


if not (mdir / "clip_long.mp4").exists():
    ff("-f", "lavfi", "-i", "testsrc2=size=360x640:rate=1", "-frames:v", "1", str(mdir / "pic_916.png"))
    ff("-f", "lavfi", "-i", "testsrc2=size=640x360:rate=1", "-frames:v", "1", str(mdir / "pic_169.jpg"))
    ff("-f", "lavfi", "-i", "testsrc2=size=320x576:rate=24:duration=5", "-f", "lavfi", "-i", "sine=frequency=440:duration=5",
       "-frames:v", "120", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "40", "-pix_fmt", "yuv420p", "-c:a", "aac",
       "-b:a", "32k", str(mdir / "clip_5s.mp4"))
    ff("-f", "lavfi", "-i", "testsrc2=size=576x320:rate=24:duration=3", "-frames:v", "72", "-c:v", "libx264",
       "-preset", "ultrafast", "-crf", "40", "-pix_fmt", "yuv420p", str(mdir / "clip_silent.mp4"))
    ff("-f", "lavfi", "-i", "testsrc2=size=160x288:rate=24:duration=25", "-f", "lavfi", "-i", "sine=frequency=220:duration=25",
       "-frames:v", "600", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "45", "-pix_fmt", "yuv420p", "-c:a", "aac",
       "-b:a", "16k", str(mdir / "clip_long.mp4"))
    ff("-f", "lavfi", "-i", "sine=frequency=330:duration=1", "-ar", "8000", "-ac", "1", str(mdir / "voice.wav"))

spec = json.load(open(here / "models.json"))
models = Path(tempfile.mkdtemp())
for f in spec["files"]:
    p = models / f["path"]
    p.parent.mkdir(parents=True, exist_ok=True)
    if f.get("empty"):
        p.write_bytes(b"")
    elif f.get("raw"):
        p.write_bytes(f["raw"].encode())
    else:
        hdr = json.dumps({"__metadata__": f["meta"]} if f.get("meta") else {}, separators=(",", ":")).encode()
        p.write_bytes(struct.pack("<Q", len(hdr)) + hdr)
config.MODELS = models
config.ENGINE_FILE = Path(tempfile.mkdtemp()) / "engine.json"

for d in (config.UPLOADS, config.OUTPUTS, config.DERIVED):
    for old in d.iterdir():
        if old.is_file():
            old.unlink()
for f in mdir.iterdir():
    shutil.copy(f, config.UPLOADS / f.name)
shutil.copy(mdir / "clip_5s.mp4", config.OUTPUTS / "take.mp4")
shutil.copy(mdir / "pic_916.png", config.DERIVED / "frame.png")
shutil.copy(mdir / "clip_5s.mp4", config.DERIVED / "tail.mp4")

ENGINES = {
    "user": {"fl2va": {"checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors",
                       "lora": "minimax/GENERICHERO_H3_V3-step00004500.safetensors", "styles": []},
             "ref2va": {"checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors",
                        "lora": "minimax/GENERICHERO_H3_V3-step00004500.safetensors", "styles": []},
             "image": {"checkpoint": "ideogram/ideogram_4.6_int8_convrot.safetensors", "lora": "none", "styles": []}},
    "native": {"fl2va": {"checkpoint": "minimax_h3_fl2va_int8.safetensors", "lora": "pika_h3_6step.safetensors", "styles": []},
               "ref2va": {"checkpoint": "minimax_h3_ref2va_int8.safetensors", "lora": "none", "styles": [], "steps": 30},
               "image": {"checkpoint": "minimax_h3_image_int8.safetensors", "lora": "none", "styles": []}},
    "video_only": {"fl2va": {"checkpoint": "MiniMax-H3_native_bf16.safetensors", "lora": "none", "styles": []},
                   "ref2va": {"checkpoint": "MiniMax-H3_native_bf16.safetensors", "lora": "none", "styles": []},
                   "image": {"checkpoint": "", "lora": "none", "styles": []}},
}

P, L, C5, CS, CL, V = "u:pic_916.png", "u:pic_169.jpg", "u:clip_5s.mp4", "u:clip_silent.mp4", "u:clip_long.mp4", "u:voice.wav"
base = {"prompt": "a test prompt", "idea": "", "aspect": "9:16", "quality": "standard", "seconds": 5.0, "sound": "generate",
        "video_start": 0, "seed": 7, "steps": None, "cfg": None, "negative": "", "inputs": {}}
SCENARIOS = [
    ("t2v", {}),
    ("t2v", {"quality": "ultra", "seconds": 7.3, "negative": "blur", "cfg": 3.5, "guidance": True, "slg": True,
             "dials": [{"name": "smile", "strength": 0.5}, {"name": "sad", "strength": 1}]}),
    ("t2v", {"quality": "draft", "aspect": "16:9", "seconds": 22.5}),
    ("t2v", {"steps": 12, "seed": -1}),
    ("t2v", {"quality": "fine", "aspect": "21:9", "seconds": 0.5}),
    ("i2v", {"inputs": {"first": [P]}, "aspect": "auto"}),
    ("i2v", {"inputs": {"first": [P]}, "aspect": "auto", "quality": "ultra", "steps": 4}),
    ("fl2v", {"inputs": {"first": [P], "last": [L]}, "aspect": "auto"}),
    ("fl2v", {"inputs": {"first": [P]}}),
    ("ref", {"inputs": {"refs": [P, L], "audios": [V]}, "aspect": "auto", "quality": "fine"}),
    ("ref", {"inputs": {"refs": [C5]}}),
    ("motion", {"inputs": {"character": [P], "video": [C5]}, "sound": "keep", "seconds": 4, "video_start": 0.5}),
    ("motion", {"inputs": {"character": [P], "scene": [L], "video": [C5]}, "seconds": 0.6, "video_start": 4.5}),
    ("motion", {"inputs": {"character": [P], "video": [C5]}, "video_start": 4.8}),
    ("swap", {"inputs": {"video": [C5], "character": [P], "pin": [L]}, "sound": "keep", "seconds": 5}),
    ("vedit", {"inputs": {"video": [CS], "pin": [P]}, "sound": "keep", "seconds": 3}),
    ("extend", {"inputs": {"video": [C5]}, "seconds": 3}),
    ("extend", {"inputs": {"video": [C5]}, "seconds": 21}),
    ("dub", {"inputs": {"video": [CL]}, "video_start": 1.0}),
    ("dub", {"inputs": {"video": [C5]}, "video_start": 2.0}),
    ("control", {"inputs": {"video": [C5], "refs": [P]}, "control_mode": "canny", "control_strength": "strict", "seconds": 3}),
    ("control", {"inputs": {"video": [C5]}, "control_mode": "raw", "sound": "keep", "cfg": 2.0, "slg": True, "guidance": True}),
    ("image", {"aspect": "1:1", "quality": "fine"}),
    ("image", {"inputs": {"refs": [P]}, "aspect": "auto"}),
    ("imgedit", {"inputs": {"source": [P]}, "aspect": "auto"}),
    ("imgedit", {"inputs": {"source": [P], "refs": [L]}, "aspect": "auto"}),
    ("imgedit", {"inputs": {"source": [P]}, "aspect": "4:3"}),
    ("t2v", {"canvas_ref": "o:take.mp4", "denoise": 0.6, "size_override": "1024x1824", "seed": 9}),
    ("image", {"canvas_ref": "d:frame.png", "size_override": "640x1152", "denoise": 0.9}),
    ("ref", {"inputs": {"refs": [P]}, "first_frame_ref": "d:frame.png"}),
    ("t2v", {"extend_ref": "d:tail.mp4", "seconds": 4}),
    ("image", {"inputs": {"refs": ["d:frame.png"]}, "frame_src": C5, "aspect": "auto"}),
    ("nope", {}),
    ("i2v", {"inputs": {"first": ["u:missing.png"]}}),
    ("i2v", {"inputs": {"first": [C5]}}),
]

roots = {str(config.UPLOADS): "{u}", str(config.OUTPUTS): "{o}", str(config.DERIVED): "{d}"}


def norm(v):
    if isinstance(v, str):
        for k, r in roots.items():
            v = v.replace(k, r)
        return v
    if isinstance(v, list):
        return [norm(x) for x in v]
    if isinstance(v, tuple):
        return [norm(x) for x in v]
    if isinstance(v, dict):
        return {k: norm(x) for k, x in v.items()}
    return v


out = []
for ename, ecfg in ENGINES.items():
    config.ENGINE_FILE.write_text(json.dumps(ecfg))
    pub = recipes.public()
    out.append({"engine": ename, "config": ecfg, "public": pub})
    for i, (rid, extra) in enumerate(SCENARIOS):
        params = json.loads(json.dumps({**base, **extra}))
        case = {"engine": ename, "i": i, "recipe": rid, "params": json.loads(json.dumps(params))}
        try:
            pl = recipes.plan(rid, params)
            case["plan"] = norm({k: (v if k != "recipe" else v["id"]) for k, v in pl.items()
                                 if k not in ("materials",)})
            case["plan"]["materials"] = norm([{k: (str(x) if k == "path" else x) for k, x in m.items()} for m in pl["materials"]])
        except Exception as exc:  # noqa: BLE001
            case["plan_error"] = str(exc)
        job = {"id": f"J{i}", "recipe": rid, "params": params}
        try:
            body = asyncio.run(recipes.payload(job))
            if extra.get("seed", 7) < 0:
                assert 0 <= body["seed"] < 2**31
                body["seed"] = "random"
            case["payload"] = norm(body)
            case["params_after"] = norm(params)
        except Exception as exc:  # noqa: BLE001
            case["payload_error"] = str(exc)
        out.append(case)
print(json.dumps(out, ensure_ascii=False))
