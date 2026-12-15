"""Expected values for internal/engine, computed by the Python workbench this project replaces.

Run from a copy of the old repo:  python3 gen_engine.py models.json > engine.json
Builds the fake model folder of models.json, then asks engine.py about several slot setups.
"""
import json
import struct
import sys
import tempfile
from pathlib import Path

from backend import config, engine

spec = json.load(open(sys.argv[1]))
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
engine_file = Path(tempfile.mkdtemp()) / "engine.json"
config.ENGINE_FILE = engine_file

names = ["10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "minimax_h3_fl2va_int8.safetensors",
         "minimax_h3_ref2va_int8.safetensors", "minimax_h3_image_int8.safetensors", "MiniMax-H3-Image.safetensors",
         "ideogram/ideogram_4.6_int8_convrot.safetensors", "viggle_remake_swap_int8.safetensors",
         "viggle_remake_edit_int4.safetensors", "MiniMax-H3_native_bf16.safetensors", "h3_turbo.safetensors", ""]
loras = ["none", "", "minimax/GENERICHERO_H3_V3-step00004500.safetensors", "pika_h3_6step.safetensors",
         "h3_turbo_8steps.safetensors", "h3_fl2v_style.safetensors", "h3_ref2v_style.safetensors",
         "ideogram/ideogram_poster_style.safetensors", "quick/qwen3vl_style_h3.safetensors",
         "lightx2v_distill.safetensors", "h3_12-steps.safetensors"]
out = {"role": {}, "sampling": [], "pair": [], "slot_problem": [], "with_steps": [], "lora_mode": {}, "scenarios": []}
for n in names:
    out["role"][n] = engine.role_of(n)
    for l in loras:
        out["sampling"].append({"ck": n, "lora": l, "rec": engine.sampling_for(n, l)})
        out["pair"].append({"ck": n, "lora": l, "problem": engine.check_pair(n, l) or ""})
        for slot in ("fl2va", "ref2va", "image", "swap", "vedit"):
            if not n and slot in ("fl2va", "ref2va"):
                continue   # the old code raises KeyError here; the API never lets a video slot go empty
            out["slot_problem"].append({"slot": slot, "ck": n, "lora": l, "problem": engine.slot_problem(slot, n, l) or ""})
        if n:
            for st in (None, 0, 6, 8, 12, 25):
                rec = engine.sampling_for(n, l)
                out["with_steps"].append({"ck": n, "lora": l, "steps": st, "rec": engine.with_steps(rec, st, n, l)})
for l in loras + ["minimax/FilmLook_MiniMax_H3-video.safetensors", "minimax/FilmLook_MiniMax_H3-Image.safetensors",
                  "broken_h3.safetensors", "missing.safetensors"]:
    out["lora_mode"][l] = engine.lora_mode(l)

scenarios = {
    "default": {},
    "user": {"fl2va": {"checkpoint": names[0], "lora": loras[2], "styles": []},
             "ref2va": {"checkpoint": names[0], "lora": loras[2], "styles": []},
             "image": {"checkpoint": "ideogram/ideogram_4.6_int8_convrot.safetensors", "lora": "none", "styles": []}},
    "split": {"fl2va": {"checkpoint": names[1], "lora": loras[5], "styles": [{"file": loras[3], "strength": 0.8}], "steps": 8},
              "ref2va": {"checkpoint": names[2], "lora": "none", "styles": [], "steps": 12},
              "image": {"checkpoint": names[3], "lora": "none", "styles": [{"file": loras[2], "strength": 1}], "steps": 6}},
    "bad": {"fl2va": {"checkpoint": names[2], "lora": "none"},
            "ref2va": {"checkpoint": names[0], "lora": loras[5]},
            "image": {"checkpoint": names[0], "lora": "none"}},
    "pika": {"fl2va": {"checkpoint": names[8], "lora": loras[3], "styles": [], "steps": 6},
             "ref2va": {"checkpoint": names[8], "lora": loras[3], "styles": [], "steps": None},
             "image": {"checkpoint": "", "lora": "none"}},
}
recipes_ = ["t2v", "i2v", "fl2v", "extend", "dub", "ref", "motion", "swap", "vedit", "imgedit", "image", "control"]
inputs_ = [{}, {"refs": ["u:a.png"]}, {"refs": []}, {"first": ["u:a.png"]}]
for name, cfg in scenarios.items():
    engine_file.write_text(json.dumps(cfg))
    ec = config.load_engine()
    sc = {"name": name, "config": cfg, "engine": ec, "describe": engine.describe(ec), "profiles": {}, "slot_for": [], "supports": []}
    for slot in ("fl2va", "ref2va", "image", "swap", "vedit"):
        sc["profiles"][slot] = engine.profile(slot)
    for r in recipes_:
        for inp in inputs_:
            sc["slot_for"].append({"recipe": r, "inputs": inp, "slot": engine.slot_for(r, {"inputs": inp})})
            sc["supports"].append({"recipe": r, "inputs": inp, "ok": engine.supports(r, {"inputs": inp})})
    out["scenarios"].append(sc)

av = engine.available()
av["models_dir"] = ""
out["available"] = av
print(json.dumps(out, ensure_ascii=False))
