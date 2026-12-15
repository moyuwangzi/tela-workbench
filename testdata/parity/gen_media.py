"""Expected values for internal/media, computed by the Python workbench this project replaces.

Run from a copy of the old repo (its backend/ next to this script's working directory), with no local.env:
    python3 gen_media.py > media.json
Kept so the fixture can be regenerated or extended while the old code is around.
"""
import json
import math
import random

from backend import media

random.seed(7)
out = {"frames": [], "size": [], "native": [], "upscale_target": [], "tela_params": [], "g": []}

for i in range(0, 600):
    s = i / 24.0
    out["frames"].append({"s": s, "for": media.frames_for(s), "within": media.frames_within(s)})
for s in (0.5, 1, 2.37, 4.999, 5, 5.0001, 14.375, 15, 22, 22.2):
    out["frames"].append({"s": s, "for": media.frames_for(s), "within": media.frames_within(s)})

aspects = [(9, 16), (16, 9), (1, 1), (3, 4), (4, 3), (21, 9), (2, 3), (3, 2), (4, 5), (5, 4),
           (1920, 1080), (1080, 1920), (3168, 1344), (713, 1001), (4000, 3000)]
mps = [0.38, 0.40, 0.57, 0.59, 0.92, 1.0, 2.0, 4.0, 8.0, 16.0, 1.4, 0.05]
for aw, ah in aspects:
    for mp in mps:
        for cap in (None, 4736, 4096, 1024):
            w, h = media.size_for(aw, ah, mp, cap)
            out["size"].append({"aw": aw, "ah": ah, "mp": mp, "cap": cap or 0, "w": w, "h": h})
for _ in range(300):
    aw, ah = random.randint(100, 5000), random.randint(100, 5000)
    mp = round(random.uniform(0.2, 16), 3)
    cap = random.choice([None, 4736, 4096])
    w, h = media.size_for(aw, ah, mp, cap)
    out["size"].append({"aw": aw, "ah": ah, "mp": mp, "cap": cap or 0, "w": w, "h": h})

for name in ["2x-AnimeSharpV4.safetensors", "4xNomos8k.pth", "RealESRGAN_x4plus.pth", "model_x2.safetensors",
             "x8_big.pt", "sub/1x-Clean.pth", "ab4x.pth", "4x4.pth", "x10.pth", "foo.pth", "9x-thing.pth",
             "Real-ESRGAN-x4.pth", "x2x4.pth", "the_4x_model_x2.pth"]:
    out["native"].append({"name": name, "scale": media.native_scale(name) or 0})

for w, h, s in [(576, 1024, 1.5), (576, 1024, 2), (705, 1253, 3), (1001, 777, 1.5), (1568, 896, 2)]:
    tw, th = media.upscale_target(w, h, s)
    out["upscale_target"].append({"w": w, "h": h, "s": s, "tw": tw, "th": th})

metas = [
    {"tela_version": "0.5.21", "prompt": "a cat", "seed": 42, "steps": 8, "cfg": 1.0, "frames": 125,
     "width": 576, "height": 1024, "model": "m.safetensors",
     "options": ["checkpoint=x", "knots=1,0.5,0", "lora=/a/b/style.safetensors:1", "prompt-neg=blur", "spark=on"]},
    {"tela_version": "0.5.21", "prompt": "edit", "frames": 1, "size": "1024x768", "refs": ["/x/a.png"]},
    {"tela_version": "0.5.21", "prompt": "", "frames": 100, "options": ["upscaler=seedvr2:x2", "input=/v.mp4"]},
    {"tela_version": "0.5.21", "prompt": "go", "frames": 200, "options": ["extend=/t.mp4:39", "steps=12"]},
    {"tela_version": "0.5.21", "prompt": "fl", "frames": 97, "options": ["first-frame=/a.png", "last-frame=/b.png"]},
    {"tela_version": "0.5.21", "prompt": "i2v", "frames": 97, "options": ["input=/a.png"], "seed": -1, "cfg": 0},
    {"tela_version": "0.5.21", "prompt": "t", "frames": 0, "prompt_neg": "ugly"},
]
for m in metas:
    out["tela_params"].append({"meta": m, "params": media.tela_params(m)})

for v in (1.0, 1.5, 0.333333333, 2.0, 0.45, 1e6, 123456789.0, 0.0001, 0.00001):
    out["g"].append({"v": v, "s": f"{v:g}"})

print(json.dumps(out, ensure_ascii=False))
