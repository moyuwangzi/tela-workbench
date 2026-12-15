"""Expected AI requests for internal/prompts, recorded from the Python workbench this project replaces.

Run from a copy of the old repo, with ffmpeg on PATH and the media of gen_recipes.py in place:
    python3 gen_prompts.py <testdata/parity> > prompts.json
The AI is replaced by a fake that records every request (system prompt, text and pictures in order,
temperature) and answers from a fixed list, so the cleanup, the checks and the retry run too. Paths are
written as {u}/ {o}/ {d}/ {g}/ (uploads, outputs, derived, guides).
"""
import asyncio
import json
import shutil
import struct
import sys
import tempfile
from pathlib import Path

from backend import config, library, llm, prompts

here = Path(sys.argv[1])
mdir = here / "media"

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
shutil.copy(mdir / "pic_916.png", config.DERIVED / "frame.png")

guides = Path(tempfile.mkdtemp())
config.GUIDES = guides
prompts.PE_DIR = guides / "h3_image_pe"
GUIDE_FILES = {"SKILL.md": "SKILL TEXT", "base-en.txt": "BASE GUIDE", "ref-en.txt": "REF GUIDE"}
PE_FILES = {"t2i_system_prompt.txt": "  T2I SYSTEM  \n", "t2i_task_prompt.txt": "Expand {} please, keep {{braces}}.",
            "edit_task_prompt.txt": "EDIT TASK"}

library.FILE.write_text(json.dumps({
    "actor": [{"id": "a1", "name": "Lily", "note": "red coat", "created": 1, "updated": 1,
               "items": [{"id": "i1", "src": "u:pic_916.png", "type": "image", "label": "front"},
                         {"id": "i2", "src": "u:voice.wav", "type": "audio", "label": "voice"}]},
              {"id": "a2", "name": "Tom", "note": "", "created": 1, "updated": 1, "items": []}],
    "scene": [{"id": "s1", "name": "Alley", "note": "rainy night", "created": 1, "updated": 1,
               "items": [{"id": "i3", "src": "u:pic_169.jpg", "type": "image", "label": ""}]}],
    "prop": []}, ensure_ascii=False))

ENGINES = {
    "user": {"fl2va": {"checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "lora": "none", "styles": []},
             "ref2va": {"checkpoint": "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", "lora": "none", "styles": []},
             "image": {"checkpoint": "ideogram/ideogram_4.6_int8_convrot.safetensors", "lora": "none", "styles": []}},
    "native": {"fl2va": {"checkpoint": "minimax_h3_fl2va_int8.safetensors", "lora": "pika_h3_6step.safetensors", "styles": []},
               "ref2va": {"checkpoint": "minimax_h3_ref2va_int8.safetensors", "lora": "none", "styles": []},
               "image": {"checkpoint": "minimax_h3_image_int8.safetensors", "lora": "none", "styles": []}},
    "video_only": {"fl2va": {"checkpoint": "MiniMax-H3_native_bf16.safetensors", "lora": "none", "styles": []},
                   "ref2va": {"checkpoint": "MiniMax-H3_native_bf16.safetensors", "lora": "none", "styles": []},
                   "image": {"checkpoint": "", "lora": "none", "styles": []}},
}

BASE = ("integrated_multimodal_description: A woman walks.\n\noverall_soundscape: rain.\n\n"
        "non_diegetic_music: N/A")
CHATTY = "Sure, here it is:\n```text\n" + BASE + "\n\nLet me know if you want changes.\n```"
I2V = prompts.I2V_LINE + "\n\n" + BASE
WRONG_LINE = "Some other first line.\n\n" + BASE
REF = ("Here you go.\nsubject_definitions: <Picture 1> the woman; <Picture 2> the alley; <Video 1> the guide.\n\n"
       "summary: x\n\nretention_analysis: y\n\ndetailed_description: <Audio 1> speaks.\n\n"
       "overall_soundscape: z\n\nnon_diegetic_music: none\n\ntrailing chatter")
REF_SHORT = "subject_definitions: <Picture 1>\n\nsummary: s\n\nretention_analysis: r\n\ndetailed_description: d\n\noverall_soundscape: o"
IMAGE = "```\nA woman in a red coat, <Picture 1> style, <Picture 3> extra.\n```"
PE_T2I = 'Thinking...\n{"expanded_caption": "A wide view of a city", "aspect_ratio": "16:9"}'
PE_T2I_ODD = '{"expanded_caption": "A tall tower", "aspect_ratio": "7:3"}'
PE_EDIT = '{"expanded_caption": "Make <Picture 1> red", "target_aspect_ratio": "4:3"}'
PE_EDIT_SAME = '{"expanded_caption": "Make <Picture 1> blue", "target_aspect_ratio": "9:16"}'
PE_BAD = "no json here"
PE_BADTAG = '{"expanded_caption": "Mix <Picture 1> and <Picture 4>", "target_aspect_ratio": "1:1"}'

P, L, C5, CS, CL, V = "u:pic_916.png", "u:pic_169.jpg", "u:clip_5s.mp4", "u:clip_silent.mp4", "u:clip_long.mp4", "u:voice.wav"
# (recipe, idea, inputs, seconds, sound, video_start, aspect, answers)
RECIPE_CASES = [
    ("t2v", "一个女人在雨中走", {}, 5, "generate", 0, "auto", [BASE]),
    ("t2v", "", {}, 12, "none", 0, "auto", [CHATTY]),
    ("t2v", "cut please", {}, 15.5, "keep", 0, "auto", ["bad answer", BASE]),
    ("t2v", "x", {}, 4, "generate", 0, "auto", [BASE.replace("A woman", "<Picture 1> woman")]),
    ("i2v", "she turns", {"first": [P]}, 5, "generate", 0, "auto", [I2V]),
    ("i2v", "she turns", {"first": [P]}, 5, "generate", 0, "auto", [WRONG_LINE]),
    ("i2v", "she turns", {"first": [P]}, 5, "generate", 0, "auto", ["no fields at all", "still nothing"]),
    ("fl2v", "path", {"first": [P], "last": [L]}, 6, "generate", 0, "auto", [BASE]),
    ("ref", "both", {"refs": [P, L], "audios": [V]}, 8, "generate", 0, "auto", [REF]),
    ("ref", "both", {"refs": [P, L]}, 8, "generate", 0, "auto", [REF_SHORT, REF_SHORT]),
    ("motion", "dance", {"character": [P], "video": [C5]}, 4, "keep", 0.5, "auto", [REF]),
    ("motion", "dance", {"character": [P], "scene": [L], "video": [C5]}, 3, "generate", 1, "auto", [REF]),
    ("swap", "swap her", {"video": [C5], "character": [P], "pin": [L]}, 5, "keep", 0, "auto", [REF]),
    ("swap", "swap her", {"video": [CS], "character": [P]}, 3, "keep", 0, "auto", [REF]),
    ("vedit", "make it night", {"video": [CS], "pin": [P]}, 3, "keep", 0, "auto", ["Night now <Video 1>, <Picture 2>"]),
    ("vedit", "make it night", {"video": [C5]}, 4, "keep", 0, "auto", ["Night now <Video 1> with <Audio 1>"]),
    ("extend", "keep walking", {"video": [C5]}, 3, "generate", 0, "auto", [BASE]),
    ("dub", "rain sounds", {"video": [CL]}, 5, "generate", 1.0, "auto", [BASE]),
    ("control", "a robot", {"video": [C5], "refs": [P]}, 3, "generate", 0, "auto", [REF]),
    ("control", "a robot", {"video": [C5]}, 4, "none", 0, "auto", [BASE]),
    ("image", "a cat", {}, 5, "generate", 0, "auto", [IMAGE]),
    ("image", "a cat", {}, 5, "generate", 0, "16:9", [PE_T2I_ODD]),
    ("image", "a cat", {}, 5, "generate", 0, "auto", [PE_T2I]),
    ("image", "", {}, 5, "generate", 0, "auto", [PE_BAD, PE_T2I]),
    ("image", "like this", {"refs": [P]}, 5, "generate", 0, "auto", [IMAGE, IMAGE]),
    ("imgedit", "make it red \"now\" <b>", {"source": [P]}, 5, "generate", 0, "auto", [PE_EDIT]),
    ("imgedit", "make it blue", {"source": [P]}, 5, "generate", 0, "auto", [PE_EDIT_SAME]),
    ("imgedit", "", {"source": [P], "refs": [L]}, 5, "generate", 0, "3:4", [PE_BADTAG, PE_BAD]),
    ("imgedit", "mix", {"source": [P], "refs": [L]}, 5, "generate", 0, "auto", [IMAGE, IMAGE]),
    ("nope", "x", {}, 5, "generate", 0, "auto", [BASE]),
    ("i2v", "x", {}, 5, "generate", 0, "auto", [BASE]),
]

roots = {str(config.UPLOADS): "{u}", str(config.OUTPUTS): "{o}", str(config.DERIVED): "{d}", str(guides): "{g}"}


def norm(v):
    if isinstance(v, (str, Path)):
        v = str(v)
        for k, r in roots.items():
            v = v.replace(k, r)
        return v
    if isinstance(v, (list, tuple)):
        return [norm(x) for x in v]
    if isinstance(v, dict):
        return {k: norm(x) for k, x in v.items()}
    return v


calls: list = []
answers: list = []


async def fake_chat_parts(system, parts, temperature=None, max_tokens=None):
    calls.append({"system": system or "", "parts": [{"image": norm(p)} if isinstance(p, Path) else {"text": p} for p in parts],
                  "temperature": temperature, "max_tokens": max_tokens})
    if any(isinstance(p, Path) and not p.is_file() for p in parts):
        raise llm.LLMError("picture missing")
    return answers.pop(0) if len(answers) > 1 else answers[0]

llm.chat_parts = fake_chat_parts


def run(coro_fn, answer_list):
    calls.clear()
    answers[:] = answer_list
    case = {"answers": answer_list}
    try:
        case["result"] = norm(asyncio.run(coro_fn()))
    except Exception as exc:  # noqa: BLE001
        case["error"] = str(exc)
    case["calls"] = norm(list(calls))
    return case


def set_guides(on: bool, pe: bool):
    for d in (guides, prompts.PE_DIR):
        shutil.rmtree(d, ignore_errors=True)
    guides.mkdir()
    if on:
        for n, t in GUIDE_FILES.items():
            (guides / n).write_text(t)
    if pe:
        prompts.PE_DIR.mkdir()
        for n, t in PE_FILES.items():
            (prompts.PE_DIR / n).write_text(t)


def clear_derived():
    for f in config.DERIVED.iterdir():
        if f.name != "frame.png":
            f.unlink()


out = {"recipes": [], "director": []}
SETUPS = [("native", True, True), ("native", True, False), ("user", True, False), ("video_only", True, False),
          ("native", False, False)]
for ename, on, pe in SETUPS:
    config.ENGINE_FILE.write_text(json.dumps(ENGINES[ename]))
    set_guides(on, pe)
    for i, (rid, idea, inputs, secs, sound, vstart, aspect, ans) in enumerate(RECIPE_CASES):
        if not on and i % 4:   # without guides: a sample is enough
            continue
        clear_derived()
        case = run(lambda: prompts.for_recipe(rid, idea, inputs, secs, sound, video_start=vstart, aspect=aspect), ans)
        case.update({"engine": ename, "guides": on, "pe": pe, "recipe": rid, "idea": idea, "inputs": inputs,
                     "seconds": secs, "sound": sound, "video_start": vstart, "aspect": aspect})
        out["recipes"].append(case)

# ------------------------------------------------------------------ director
config.ENGINE_FILE.write_text(json.dumps(ENGINES["native"]))
set_guides(True, False)
project = {
    "id": "p1", "title": "短片", "style": "", "logline": "A girl finds a cat.", "story": "", "aspect": "9:16",
    "cards": [{"id": "c1", "type": "image", "src": P, "name": "Look", "role": "style", "note": "film grain"},
              {"id": "c2", "type": "audio", "src": V, "name": "Song", "role": "music", "note": ""},
              {"id": "c3", "type": "audio", "src": V, "name": "Thunder", "role": "sound", "note": "far away"},
              {"id": "c4", "type": "image", "src": L, "name": "Old", "role": "character", "note": ""}],
    "cast": {"actor": ["a1", "a2"], "scene": ["s1"], "prop": []},
    "shots": [],
}
SPLITS = [
    ("一个女孩找到一只猫", 20, None, ['{"logline": "L", "shots": [{"title": "Start", "seconds": 4, "text": "t1", '
                                    '"dialogue": "", "cards": ["Lily", "Look", "Song", "Ghost"], "link": "chain"}, '
                                    '{"title": "' + "很长" * 30 + '", "seconds": 20, "text": "t2", "cards": ["Alley", "Lily", "Alley", "Tom"], '
                                    '"link": "chain"}, "skip me", {"seconds": 2.9, "link": "cut"}, {"seconds": 0}]}']),
    ("story", 60.4, 3, ['```json\n[{"title": "A", "seconds": "5"}, {"title": "B", "link": "chain", "cards": null}]\n```']),
    ("story", 20, None, ["nothing"]),
    ("story", 20, None, ['{"shots": []}']),
    ("story", 20, None, ['{"logline": "x", "shots": [{"title": "A", "seconds": "abc"}]}']),
]
for story, total, count, ans in SPLITS:
    case = run(lambda: prompts.split_story(json.loads(json.dumps(project)), story, total, count), ans)
    case.update({"kind": "split", "story": story, "total": total, "count": count})
    out["director"].append(case)

S = lambda **kw: {"id": "x", "title": "", "seconds": 4, "text": "she runs", "dialogue": "", "cards": [], "refs": [],
                  "link": "cut", "prompt": "", "chosen": None, **kw}
SHOTS = [
    (S(), None, False, None, False, [BASE]),
    (S(dialogue="Lily: 走吧", seconds=6.3), S(text="before"), True, "frame.png", False, [I2V]),
    (S(), S(text="before"), True, None, False, [BASE]),
    (S(seconds=5), S(text="before"), True, "frame.png", True, [BASE]),
    (S(cards=["c1", "c2", "c3", "zz"], refs=[{"id": "a1", "items": ["i1", "i2"]}, {"id": "s1", "items": ["i3"]}]),
     S(text="before"), True, "frame.png", False, [REF]),
    (S(cards=["c3"]), None, False, None, True, [REF_SHORT, REF_SHORT]),
    (S(cards=["c4"], seconds=0), None, False, None, False, [REF]),
]
for shot, prev, chained, frame, extend, ans in SHOTS:
    f = config.DERIVED / frame if frame else None
    case = run(lambda: prompts.shot_prompt(json.loads(json.dumps(project)), shot, prev, chained, f, extend), ans)
    case.update({"kind": "shot", "shot": shot, "prev": prev, "chained": chained, "frame": frame, "extend": extend})
    out["director"].append(case)

for lang, ans in (("zh", ['{"name": "黄雨衣女孩很长很长很长很长很长很长很长很长很长很长很长很长很长很长很长很长很长很长很长", '
                          '"role": "scene", "note": "雨夜"}']), ("en", ['{"name": "Girl", "role": "villain", "note": null}']),
                  ("fr", ['{"name": 5}'])):
    case = run(lambda: prompts.analyze_card(config.UPLOADS / "pic_916.png", lang), ans)
    case.update({"kind": "analyze", "lang": lang})
    out["director"].append(case)

for ideo, ans in ((False, [IMAGE]), (True, ["```\nturn the shirt red\n```"]), (False, [""])):
    case = run(lambda: prompts._write(prompts.IDEOGRAM_EDIT_SYSTEM if ideo else prompts.FRAME_EDIT_SYSTEM,
                                       "The edit (may be in Chinese): 衣服变红", [config.DERIVED / "frame.png"], "image", []), ans)
    case.update({"kind": "frame_edit", "ideogram": ideo, "idea": "衣服变红"})
    out["director"].append(case)

print(json.dumps(out, ensure_ascii=False, indent=0))
