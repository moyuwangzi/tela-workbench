"""LLM prompt writing for every recipe and for the director.

Video formats follow MiniMax's official H3 prompt-writing skill, downloaded into
var/prompt_guides/ by scripts/fetch_prompt_guides.sh (not redistributed here):
  base-en.txt  T2VA / I2VA / FL2VA / L2VA  (three core fields)
  ref-en.txt   full-reference mode (six sections, <Picture N> / <Video N> / <Audio N>)
Stills on the native MiniMax-H3-Image follow its official prompt expander (MiniMax-H3-Image-PE), whose
prompts the same script downloads into var/prompt_guides/h3_image_pe/: t2i_* for 出图 without pictures,
edit_task_prompt.txt for 改图 and 出图 with reference pictures. They are model-agnostic, so they run on
whichever LLM is set up; without the files, the older single-paragraph rules are used.
"""
from __future__ import annotations

import json
import math
import re
from pathlib import Path
from typing import Any

from . import config, engine, jobs, library, llm, media, recipes

BASE_FIELDS = ("integrated_multimodal_description:", "overall_soundscape:", "non_diegetic_music:")
REF_SECTIONS = ("subject_definitions:", "summary:", "retention_analysis:", "detailed_description:",
                "overall_soundscape:")
I2V_LINE = ("For the target video, at 0.00 seconds into the target video, "
            "<Picture 1> (from [Shot 1]) is fully referenced.")


def fl2v_line(seconds: float) -> str:
    return ("How the reference pictures align with the target video — Picture 1 (from Shot 1) aligns with "
            "the 0.00-second mark of the target video; Picture 2 (from Shot 1) aligns with the "
            f"{seconds:.2f}-second mark of the target video.")


# Ideogram 4.6 dev (tela's skills/tela/models/ideogram-4.6.md): plain English sentences, exact text in quotes,
# pictures named by position, CFG-free so nothing negative; edits are surgical and say what stays
IDEOGRAM_RULES = """You write prompts for Ideogram 4.6, an image model that follows plain English closely and
renders lettering accurately. Task: turn the user's idea into ONE English prompt for a single still image.

Rules:
- Clear natural English sentences, one paragraph of 40-120 words. No headings, lists, tags or keyword piles.
- Start with the kind of image (photograph, poster, illustration, 3D render, ...), then the subject, setting,
  composition, lighting and colour, with concrete visible details.
- Every piece of visible text goes in double quotes, verbatim in its original language, with where it sits,
  the typeface weight and style, and the material (e.g. a bold black grotesque headline reading "OPEN LATE"
  across the top; gold embossed serif lettering).
- Describe only what should appear. Never write what to avoid ("no", "without", "avoid"): the model has no
  negative prompt.
- Attached pictures are "the first image", "the second image", ... in the order given. Refer to what to take
  from each by position, e.g. "the woman from the first image wearing the jacket from the second image".
  Never use <Picture N> tags.
- Output ONLY the prompt text."""

IDEOGRAM_EDIT_SYSTEM = """You write edit instructions for Ideogram 4.6, an image model that edits the attached
picture and pastes every untouched pixel back afterwards.
Write ONE or TWO English sentences: first exactly what changes (concrete colour, material, shape, text in double
quotes), then what stays: "keeping her face, hair, pose, the lighting and the background unchanged" (name the
things that matter in this picture). Do not describe the rest of the picture. Output ONLY the instruction."""

IMAGE_RULES = """You write prompts for MiniMax-H3, a photorealistic image and video diffusion model.
Task: turn the user's idea into ONE English prompt for a single still image.

Rules:
- One dense paragraph, 60-140 words. No headings, no lists, no quotes around it.
- Lead with the medium and look (e.g. "Live-action photograph", "35mm film still", or the style the
  user asks for), then subject, appearance, pose and expression, setting and key props, composition and
  framing, lighting (source, direction, quality, time of day), lens, colour and texture.
- Prefer concrete, visible details over vague words like "beautiful", "epic", "masterpiece".
- Never name illustrators or anime studios unless the user explicitly asks for that style.
- Keep any visible text (signs, labels) verbatim in its original language, inside quotes.
- Output ONLY the prompt text."""

COMMON_VIDEO_RULES = """You are an expert prompt writer for the MiniMax-H3 audio-video model.
Follow the official guide below exactly. Output ONLY the final prompt: no explanations, no markdown
fences, no commentary before or after it.
Write in English, but keep dialogue, lyrics and on-screen text in their original language.
Describe HOW things move (direction, speed, amplitude) and give every shot one sentence for the camera."""

MOTION_RULES = """This is a MOTION TRANSFER task in full-reference mode:
- <Video 1> is the motion reference clip. Its performer supplies the complete motion sequence, gesture
  order and timing, arm heights, body direction, weight shifts and the camera framing.
- Define the performer's choreography as its own <Subject N> abstracted from <Video 1>, with
  retention 'attribute_transfer': transfer the motion onto the character while EXCLUDING the reference
  performer's identity, face, clothing, room, captions, watermarks and overlays.
- The character picture keeps 'fully_preserved' identity and outfit. A scene picture (if given) keeps
  'fully_preserved' environment; otherwise describe the setting from the user's idea.
- In detailed_description: a single continuous shot; at the first frame the character matches the exact
  starting pose of <Video 1>; then follow the reference body part by body part with the exact order,
  amplitude and cadence; preserve left-right orientation (no mirroring); held poses stay held, fast accents
  stay snappy; no extra wind-up, no repeated or skipped moves; the final pose matches the last pose of
  <Video 1>. Hair and clothing react to the character's real momentum.
- A contact sheet of frames from <Video 1> (left to right in time) is attached after the pictures so you can
  describe the actual moves."""

REMAKE_SWAP_RULES = """This is a CHARACTER SWAP with Viggle Remake, written in the six-section full-reference format:
- <Video 1> is the source video. Keep its exact body choreography, facial timing, lip movement, camera
  trajectory, framing, environment and lighting. Only the performer changes.
- Define ONE <Subject 1> from the character picture(s): <Picture 1> (and <Picture 2> when given, the same
  character from another angle). Describe face, hair, build and outfit concretely; it is fully_preserved.
- summary starts with "[video editing + reference generation + audio reuse]" ("[video editing + reference
  generation]" when the video is silent) and says: Replace the performer in <Video 1> with <Subject 1>, keeping
  the choreography, facial timing, camera, environment and lighting of <Video 1>.
- retention_analysis: <Subject 1> fully_preserved from the picture(s); <Video 1> scene layout, lighting, camera
  movement and every gesture attribute_transfer; <Audio 1> fully_copy when the soundtrack is kept.
- detailed_description: a single [Shot 1]. Describe the movements actually visible in the contact sheet of
  <Video 1> (attached after the character pictures, left to right in time), now performed by <Subject 1>.
  The background is the one of <Video 1>, never the background of the character picture.
- Live-action unless the character picture is clearly a drawing, then keep its art style for <Subject 1> only.
- Do not mention any pinned keyframe picture."""

REMAKE_EDIT_RULES = """This is a VIDEO EDIT with Viggle Remake: the model re-renders <Video 1> so it matches an edited
first frame, keeping every movement.
- Write 2-4 plain English sentences: no sections, no headings, no labels other than <Video 1>.
- Describe the FINISHED video as it looks after the edit, matching the edited first frame and the user's idea:
  the changed things concretely (colour, material, shape, light), then that the movements, camera, framing and
  everything else stay exactly as in <Video 1>.
- Describe only what IS there after the edit. Never name removed objects or what was replaced: "remove the
  turbines" becomes "an empty grassy ridge".
- Attached: a contact sheet of <Video 1> (left to right in time), then the edited first frame."""

EXTEND_RULES = """Mode: T2VA CONTINUATION of an existing clip. The attached image is the clip's final frame. The first
{anchor:.2f} seconds of the target video are the end of that clip, locked as they are; the video carries on from
there without a cut, in the same place, with the same people, wardrobe, light and camera style.
- Start directly with the three core fields; no alignment instruction, no <Picture N> labels.
- Shot 1 opens on what the final frame shows, then the action develops from about {anchor:.2f} s to {total:.2f} s
  following the user's idea. Describe the people by what they look like in the frame.
- The soundscape continues the clip's sound naturally; carry on any music rather than starting a new piece."""

DUB_RULES = """Mode: T2VA used to ADD SOUND to an existing video. The picture is fixed: the attached contact sheet shows
it from start to end (left to right, top to bottom). Only the sound will be generated from your prompt.
- Start directly with the three core fields; no alignment instruction, no <Picture N> labels.
- integrated_multimodal_description: describe what happens on screen as it is, in time order, so sounds land on
  the right moments (footsteps when someone walks, a door when it closes). Put spoken lines the user gives in
  <d>…</d> on the person who says them, at the moment their mouth moves.
- Put most of the detail into overall_soundscape (ambience, actions, materials, distance) and non_diegetic_music
  (style, instruments, tempo, where it starts), following the user's idea; N/A when they want no music."""

CONTROL_RULES = """STRUCTURE CONTROL: a structure video (edges, depth or pose) fixes the layout, the outlines and the
motion of the result, frame by frame. Its contact sheet is attached last. Describe a scene that FITS that structure:
the same number of figures in the same places doing the same movements, the same camera path; change only what the
user asks (look, style, characters, materials, setting). Do not describe edges, lines or depth maps themselves."""

SOUND_RULES = {
    "keep": ("overall_soundscape must say that the original soundtrack of <Video 1> plays unchanged, and that the "
             "character's lips stay closed unless the user asks for singing. Do not write non_diegetic_music."),
    "none": "The video is silent: say so in overall_soundscape and do not invent music.",
    "generate": "",
}


# ------------------------------------------------------------------ guides
def _guide(name: str) -> str:
    p = config.GUIDES / name
    if not p.is_file():
        raise llm.LLMError(f"缺少官方 prompt 指南 {p.name}，请先运行 scripts/fetch_prompt_guides.sh")
    return p.read_text("utf-8")


def guides_ready() -> bool:
    return all((config.GUIDES / n).is_file() for n in ("SKILL.md", "base-en.txt", "ref-en.txt"))


def _with_guide(rules: str, full_ref: bool) -> str:
    text = rules + "\n\n===== OFFICIAL SKILL =====\n" + _guide("SKILL.md")
    text += "\n\n===== OFFICIAL GUIDE (base modes) =====\n" + _guide("base-en.txt")
    if full_ref:
        text += "\n\n===== OFFICIAL GUIDE (full-reference mode) =====\n" + _guide("ref-en.txt")
    return text


# ------------------------------------------------------------------ cleanup + checks
def _strip_fences(text: str) -> str:
    t = text.strip()
    if t.startswith("```"):
        t = t.split("\n", 1)[1] if "\n" in t else ""
        t = t.rsplit("```", 1)[0]
    return t.strip()


def _cut_after_paragraph(t: str, header: str) -> str:
    i = t.find(header)
    if i < 0:
        return t
    j = t.find("\n\n", i)
    return t[:j] if j >= 0 else t


def clean(fmt: str, text: str) -> str:
    """Drop chatter around the prompt (local models sometimes add text before or after it)."""
    t = _strip_fences(text)
    if fmt in ("image", "compact"):
        return t
    if fmt == "ref":
        start = t.find(REF_SECTIONS[0])
        last = "non_diegetic_music:" if "non_diegetic_music:" in t else "overall_soundscape:"
    else:
        markers = [m for m in (I2V_LINE[:40], "How the reference pictures align", BASE_FIELDS[0]) if m in t]
        start = min(t.find(m) for m in markers) if markers else -1
        last = BASE_FIELDS[-1]
    if start > 0:
        t = t[start:]
    return _cut_after_paragraph(t, last).strip()


_TAG = re.compile(r"<(Picture|Video|Audio) (\d+)>")


def check(fmt: str, text: str, tags: list[str], first_line: str | None = None,
          extra: tuple[str, ...] = ()) -> list[str]:
    problems: list[str] = []
    if not text.strip():
        return ["输出为空"]
    if fmt == "base":
        missing = [f for f in BASE_FIELDS if f not in text]
        if missing:
            problems.append("缺少字段 " + "、".join(m.rstrip(":") for m in missing))
    if fmt == "ref":
        missing = [f for f in REF_SECTIONS if f not in text]
        if missing:
            problems.append("缺少段落 " + "、".join(m.rstrip(":") for m in missing))
    if first_line and not text.lstrip().startswith(first_line[:60]):
        problems.append("第一行不是规定的对齐指令")
    used = {m.group(0) for m in _TAG.finditer(text)}
    if fmt == "base" and first_line is None and used:
        problems.append("文生视频不应出现 " + "、".join(sorted(used)))
    if fmt in ("ref", "image", "compact") and tags:
        unknown = sorted(used - set(tags) - set(extra))
        if unknown:
            problems.append("引用了不存在的素材 " + "、".join(unknown))
        if fmt == "ref":
            unused = [t for t in tags if t not in used]
            if unused:
                problems.append("没有用到素材 " + "、".join(unused))
    return problems


async def _write(system: str, user: str, images: list[Path], fmt: str, tags: list[str],
                 first_line: str | None = None, extra: tuple[str, ...] = ()) -> dict[str, Any]:
    text = clean(fmt, await llm.chat(system, user, images=images))
    if first_line and fmt == "base" and not text.startswith(first_line[:60]):
        # the alignment line is fixed text: put it in place rather than spend a retry on it
        text = first_line + "\n\n" + text[text.find(BASE_FIELDS[0]):] if BASE_FIELDS[0] in text else text
    problems = check(fmt, text, tags, first_line, extra)
    retried = False
    if problems:
        retried = True
        fix = (f"{user}\n\nYour previous answer had problems: {'; '.join(problems)}.\n"
               f"Previous answer:\n{text}\n\nRewrite it so it follows the required format exactly.")
        text = clean(fmt, await llm.chat(system, fix, images=images))
        problems = check(fmt, text, tags, first_line, extra)
    return {"prompt": text, "problems": problems, "retried": retried}


# ------------------------------------------------------------------ MiniMax-H3-Image prompt expansion
PE_DIR = config.GUIDES / "h3_image_pe"
PE_FILES = ("t2i_system_prompt.txt", "t2i_task_prompt.txt", "edit_task_prompt.txt")
T2I_RATIOS = ("1:1", "5:4", "4:3", "3:2", "16:9", "21:9", "4:5", "3:4", "2:3", "9:16")


def image_pe_ready() -> bool:
    return all((PE_DIR / n).is_file() for n in PE_FILES)


def _ratio_text(w: float, h: float) -> str:
    """A reduced W:H; a ratio within 1.5 % of a common one is named by it (3168x1344 -> 33:14, 1920x1080 -> 16:9)."""
    for r in T2I_RATIOS:
        a, b = map(int, r.split(":"))
        if abs((w / h) / (a / b) - 1) < 0.015:
            return r
    g = math.gcd(int(w), int(h)) or 1
    return f"{int(w) // g}:{int(h) // g}"


def _closest_aspect(ratio: str) -> str | None:
    """The 画幅 option nearest to a W:H the expander returned (None if it can't be read)."""
    try:
        a, b = (float(x) for x in ratio.split(":"))
        target = a / b
    except (ValueError, ZeroDivisionError):
        return None
    def value(r: str) -> float:
        x, y = r.split(":")
        return int(x) / int(y)
    return min(recipes.IMAGE_ASPECTS, key=lambda r: abs(math.log(target / value(r))))


async def _pe_json(system: str | None, parts: list[str | Path], key_ratio: str, tags: list[str]) -> dict[str, Any]:
    """Run an expander prompt; returns caption, ratio and format problems. One retry on bad output."""
    def read(text: str) -> tuple[str, str, list[str]]:
        try:
            data = _extract_json(text)
        except llm.LLMError:
            return "", "", ["AI 没有按规定输出 JSON"]
        cap = str(data.get("expanded_caption") or "").strip() if isinstance(data, dict) else ""
        ratio = str(data.get(key_ratio) or "").strip() if isinstance(data, dict) else ""
        probs = [] if cap else ["expanded_caption 是空的"]
        used = {m.group(0) for m in _TAG.finditer(cap)}
        unknown = sorted(used - set(tags))
        if unknown:
            probs.append("引用了不存在的素材 " + "、".join(unknown))
        return cap, ratio, probs

    cap, ratio, probs = read(await llm.chat_parts(system, parts))
    retried = False
    if probs:
        retried = True
        fix = (f"Your previous answer had problems: {'; '.join(probs)}. Answer again: output only the required "
               f"two-field JSON object (expanded_caption and {key_ratio}), nothing else.")
        cap2, ratio2, probs2 = read(await llm.chat_parts(system, [*parts, fix]))
        if cap2 or not cap:
            cap, ratio, probs = cap2, ratio2, probs2
    return {"prompt": cap, "ratio": ratio, "problems": probs, "retried": retried}


async def image_pe(recipe_id: str, idea: str, mats: list[dict[str, Any]], aspect: str) -> dict[str, Any]:
    """出图 / 改图 on the native MiniMax-H3-Image, written the way its official expander does it."""
    pics = [m for m in mats if m["kind"] == "image"]
    if not pics:  # text to image
        system = (PE_DIR / "t2i_system_prompt.txt").read_text("utf-8").strip()
        task = (PE_DIR / "t2i_task_prompt.txt").read_text("utf-8")
        res = await _pe_json(system, [task.format(idea.strip() or "(empty)")], "aspect_ratio", [])
        if res["ratio"] not in T2I_RATIOS:
            res["ratio"] = ""
        # 画幅「自动」: use the ratio the expander picked for this picture
        res["aspect"] = _closest_aspect(res["ratio"]) if aspect == "auto" and res["ratio"] else None
        res.pop("ratio")
        return res

    # image editing: the fixed task prompt first (a shared prefix), then each picture after its label
    task = (PE_DIR / "edit_task_prompt.txt").read_text("utf-8")
    n = len(pics)
    parts: list[str | Path] = [task, f"Reference Image Count:\n{n} input image(s), labeled <Picture 1> through <Picture {n}>."]
    sizes = []
    for i, m in enumerate(pics, start=1):
        info = media.probe(m["path"])
        sizes.append((info["width"], info["height"]))
        parts += [f"Reference Media:\n- <Picture {i}> [aspect_ratio {_ratio_text(info['width'], info['height'])}]", m["path"]]
    selection = "adaptive" if aspect == "auto" else aspect
    instruction = idea.strip() or "Improve <Picture 1> while keeping its content."
    parts.append("\nUser Editing Instruction (JSON string):\n" + json.dumps(instruction, ensure_ascii=False)
                 + f"\n\nUser Aspect Ratio Selection:\n{selection}\n\n"
                 "Apply the instructions above to the supplied inputs and reference images. "
                 "Output only the required two-field JSON object.")
    res = await _pe_json(None, parts, "target_aspect_ratio", [m["tag"] for m in pics])
    ratio = res.pop("ratio")
    res["aspect"] = None
    if aspect == "auto" and ratio:
        # 「跟随素材」 already follows the source exactly; switch only when the edit asks for another canvas
        try:
            a, b = (float(x) for x in ratio.split(":"))
            w, h = sizes[0]
            if abs((a / b) / (w / h) - 1) > 0.03:
                res["aspect"] = _closest_aspect(ratio)
        except (ValueError, ZeroDivisionError):
            pass
    return res


# ------------------------------------------------------------------ recipes
def _material_lines(mats: list[dict[str, Any]], notes: dict[str, str] | None = None) -> str:
    lines = []
    for m in mats:
        what = {"image": "a picture", "video": "a video clip", "audio": "an audio clip"}[m["kind"]]
        note = (notes or {}).get(m["ref"], "")
        lines.append(f"- {m['tag']}: {what} the user put in the '{m['label']}' slot"
                     + (f"; user's note: {note}" if note else ""))
    return "\n".join(lines)


async def _sheet(vid: dict[str, Any], pl: dict[str, Any]) -> Path:
    """Contact sheet of the part of the guide video that will actually be used."""
    start, secs = pl.get("video_start", 0.0), pl.get("seconds")
    sheet = config.DERIVED / f"sheet_{vid['path'].stem}_{start:.1f}_{secs or 0:.1f}.jpg"
    if not sheet.exists():
        await media.run(media.contact_sheet, vid["path"], sheet, 6, start, secs)
    return sheet


async def for_recipe(recipe_id: str, idea: str, inputs: dict[str, list[str]], seconds: float,
                     sound: str = "generate", notes: dict[str, str] | None = None,
                     video_start: float = 0.0, aspect: str = "auto") -> dict[str, Any]:
    recipe = recipes.BY_ID.get(recipe_id)
    if recipe is None:
        raise llm.LLMError(f"未知配方 {recipe_id}")
    try:
        mats = await media.run(recipes.materials, recipe, inputs)
    except recipes.RecipeError as exc:
        raise llm.LLMError(f"{exc}，放好素材后 AI 才能按素材写 prompt") from exc
    pl = await media.run(recipes.plan, recipe_id, {"inputs": inputs, "seconds": seconds, "video_start": video_start}) \
        if recipe["kind"] == "video" else {}
    seconds = pl.get("seconds", seconds)
    images = [m["path"] for m in mats if m["kind"] == "image"]
    tags = [m["tag"] for m in mats]
    idea_text = idea.strip() or "(no text idea: work from the materials)"
    user = f"User idea (may be in Chinese):\n{idea_text}"

    if recipe.get("remake"):
        vid = next(m for m in mats if m["kind"] == "video")
        sheet = await _sheet(vid, pl)
        audio = ("<Audio 1>",) if sound == "keep" and pl.get("guide_has_audio") else ()
        sound_line = ("The source soundtrack is kept: overall_soundscape is 'Matches <Audio 1> verbatim.' and "
                      "non_diegetic_music is N/A." if audio else
                      "The result is silent: say so in overall_soundscape; non_diegetic_music is N/A.")
        if recipe["remake"] == "edit":
            pin = [m["path"] for m in mats if m["slot"] == "pin"]
            system = REMAKE_EDIT_RULES + f"\nTarget duration: {seconds:.2f} seconds."
            return await _write(system, user, [sheet] + pin, "compact", ["<Video 1>"], extra=audio)
        chars = [m for m in mats if m["slot"] == "character"]
        system = _with_guide(COMMON_VIDEO_RULES + "\n" + REMAKE_SWAP_RULES + "\n" + sound_line
                             + f"\nTarget duration: {seconds:.2f} seconds.\nMaterials:\n" + _material_lines(chars, notes)
                             + "\n- <Video 1>: the source video the user put in the '原视频' slot", True)
        return await _write(system, user, [m["path"] for m in chars] + [sheet], "ref",
                            ["<Video 1>"] + [m["tag"] for m in chars], extra=audio)

    if recipe["kind"] == "image" and engine.slot_for(recipe_id) == "image" and recipes.ideogram():
        if recipe_id == "imgedit" and len(images) == 1:
            return await _write(IDEOGRAM_EDIT_SYSTEM, user, images, "image", [])
        system = IDEOGRAM_RULES
        if recipe_id == "imgedit":
            system += ("\n- This is an edit of the first image combined with the other images: describe the "
                       "finished picture, naming what comes from each image by position.")
        return await _write(system, user, images, "image", [])

    if recipe["kind"] == "image" and engine.slot_for(recipe_id) == "image" and image_pe_ready():
        return await image_pe(recipe_id, idea, mats, aspect)

    if recipe_id in ("image", "imgedit"):
        system = IMAGE_RULES
        if recipe_id == "imgedit":
            system += ("\n- This is an EDIT of <Picture 1>: describe the finished edited image. Name what changes, "
                       "and state that everything the user did not mention in <Picture 1> stays exactly the same.")
        if mats:
            system += ("\n- The attached pictures are " + ", ".join(tags) + " in this order. Where a subject, "
                       "outfit or style from a picture should appear, name it with its exact label followed by a "
                       "short description, e.g. '<Picture 1> the young woman with a black bob ...'.")
        return await _write(system, user, images, "image", tags)

    base = [COMMON_VIDEO_RULES, f"Target duration: {seconds:.2f} seconds. Timestamps must fit inside it.",
            "Use ONE continuous shot (no cut) unless the user idea explicitly asks for a cut or a new angle"
            + (f", or the action needs it; at most {int(seconds // 6)} cuts." if seconds > 8 else
               ". A clip this short has no time for a cut.")]
    if SOUND_RULES.get(sound):
        base.append(SOUND_RULES[sound])

    if recipe.get("extend"):
        vid = next(m for m in mats if m["kind"] == "video")
        last = config.DERIVED / f"last_{vid['path'].stem}.png"
        if not last.exists():
            await media.run(media.last_frame, vid["path"], last)
        anchor = recipes.EXTEND_ANCHOR / media.FPS
        total = pl["total_frames"] / media.FPS
        base[1] = f"Target duration: {total:.2f} seconds. Timestamps must fit inside it."
        base.append(EXTEND_RULES.format(anchor=anchor, total=total))
        return await _write(_with_guide("\n".join(base), False), user, [last], "base", [])
    if recipe.get("dub"):
        vid = next(m for m in mats if m["kind"] == "video")
        sheet = await _sheet(vid, {"video_start": pl["video_start"], "seconds": pl["clip_seconds"]})
        base = [COMMON_VIDEO_RULES, f"Target duration: {pl['clip_seconds']:.2f} seconds. Timestamps must fit inside it.",
                DUB_RULES]
        return await _write(_with_guide("\n".join(base), False), user, [sheet], "base", [])
    if recipe.get("control"):
        vid = next(m for m in mats if m["kind"] == "video")
        sheet = await _sheet(vid, pl)
        pics = [m for m in mats if m["kind"] == "image"]
        base.append(CONTROL_RULES)
        if not pics:
            base.append("Mode: T2VA. Start directly with the three core fields; no alignment instruction. The LAST "
                        "attached image is the contact sheet of the structure video: it has no label, never "
                        "reference it in the prompt.")
            return await _write(_with_guide("\n".join(base), False), user, [sheet], "base", [])
        base.append("Mode: full-reference (six sections). The materials, in label order:\n" + _material_lines(pics, notes)
                    + "\nThe attached pictures are, in order: " + ", ".join(m["tag"] for m in pics)
                    + ", then one unlabeled contact sheet of the structure video (never reference it).")
        return await _write(_with_guide("\n".join(base), True), user, [m["path"] for m in pics] + [sheet], "ref",
                            [m["tag"] for m in pics])

    if recipe_id == "t2v":
        base.append("Mode: T2VA. Start directly with the three core fields; no alignment instruction.")
        return await _write(_with_guide("\n".join(base), False), user, [], "base", [])
    if recipe_id == "i2v":
        base.append(f"Mode: I2VA. The attached image is the first frame <Picture 1>. The first line MUST be "
                    f"exactly:\n{I2V_LINE}\nthen a blank line, then the three core fields. Shot 1 starts from "
                    "the composition, subject and scene of <Picture 1> and develops forward.")
        return await _write(_with_guide("\n".join(base), False), user, images, "base", tags, I2V_LINE)
    if recipe_id == "fl2v":
        line = fl2v_line(seconds)
        base.append("Mode: FL2VA with a single shot. The first attached image is the first frame (Picture 1), "
                    f"the second is the last frame (Picture 2). The first line MUST be exactly:\n{line}\nthen a "
                    "blank line, then the three core fields describing a continuous path from the first frame "
                    "to the last frame.")
        return await _write(_with_guide("\n".join(base), False), user, images, "base", tags, line)

    # full-reference modes
    base.append("Mode: full-reference (six sections). The materials, in label order:\n"
                + _material_lines(mats, notes)
                + "\nThe attached pictures are, in order: " + ", ".join(m["tag"] for m in mats if m["kind"] == "image")
                + ". Audio clips cannot be attached; rely on the user's notes for them.")
    if recipe_id == "motion":
        base.append(MOTION_RULES)
        vid = next(m for m in mats if m["kind"] == "video")
        images = images + [await _sheet(vid, pl)]
    return await _write(_with_guide("\n".join(base), True), user, images, "ref", tags)


# ------------------------------------------------------------------ director
def _extract_json(text: str) -> Any:
    t = _strip_fences(text)
    start = min([i for i in (t.find("{"), t.find("[")) if i >= 0], default=-1)
    end = max(t.rfind("}"), t.rfind("]"))
    if start < 0 or end < start:
        raise llm.LLMError("AI 没有返回可读的结构化结果，再试一次")
    try:
        return json.loads(t[start:end + 1])
    except ValueError as exc:
        raise llm.LLMError("AI 返回的结构化结果格式不对，再试一次") from exc


ROLE_NAMES = {"character": "character", "scene": "location", "prop": "prop", "style": "visual style",
              "voice": "voice", "music": "music", "sound": "sound reference"}


def _cards_brief(project: dict[str, Any]) -> str:
    lines = []
    for c in project.get("cards", []):
        if c.get("role") == "music":
            continue
        lines.append(f"- {c['name']} ({ROLE_NAMES.get(c.get('role'), c.get('role'))}, "
                     f"{c['type']}): {c.get('note') or 'no description'}")
    shared = library.brief(project.get("cast") or {})
    return "\n".join(lines + ([shared] if shared else [])) or "(no cards)"


SPLIT_SYSTEM = """You are a film director planning a short video for the MiniMax-H3 model, which renders
each shot as a separate 2-15 second clip.
Rules:
- One protagonist the camera can follow. Every cut must answer "and because of that..." — never
  "and then, somewhere else...". The sequence must tell a story a stranger can retell in two sentences.
- Each shot: framing first (close-up / medium / wide), then the action with direction, then one sentence for
  the camera. A new action needs about two seconds after a shot starts.
- Use 'chain' when the shot continues the same action and place directly from the previous shot's last frame;
  use 'cut' for a new angle or place. The first shot is always 'cut'.
- Only list cards (by exact name) that are visible or heard in that shot. Do not invent cards.
- Spoken lines go in 'dialogue' verbatim in the user's language, prefixed by the speaker's card name, e.g.
  "Lily: 我们走吧". Leave it empty when nobody speaks.
- Write 'text' and 'title' in the same language as the user's story.
- Durations are whole seconds between 3 and 10 and add up to the requested total.
Output ONLY JSON: {"logline": "...", "shots": [{"title": "4-8 words", "seconds": 4, "text": "...",
"dialogue": "", "cards": ["Name"], "link": "cut"}]}"""


async def split_story(project: dict[str, Any], story: str, total: float, count: int | None) -> dict[str, Any]:
    user = (f"Story idea:\n{story.strip()}\n\nVisual style for the whole film: {project.get('style') or 'not set'}\n"
            f"Available cards:\n{_cards_brief(project)}\n\nTotal duration: about {total:.0f} seconds."
            + (f" Use exactly {count} shots." if count else ""))
    data = _extract_json(await llm.chat(SPLIT_SYSTEM, user, temperature=0.8))
    shots = data.get("shots") if isinstance(data, dict) else data
    if not isinstance(shots, list) or not shots:
        raise llm.LLMError("AI 没有给出分镜，再试一次")
    names = {c["name"]: c["id"] for c in project.get("cards", []) if c.get("role") != "music"}
    entries = library.by_name(project.get("cast") or {})
    out = []
    for i, s in enumerate(shots):
        if not isinstance(s, dict):
            continue
        out.append({
            "title": str(s.get("title") or "")[:40],
            "seconds": max(2, min(15, int(float(s.get("seconds") or 4)))),
            "text": str(s.get("text") or ""),
            "dialogue": str(s.get("dialogue") or ""),
            "cards": [names[n] for n in (s.get("cards") or []) if n in names],
            "refs": [{"id": entries[n]["id"], "items": library.default_items(entries[n])}
                     for n in dict.fromkeys(s.get("cards") or []) if n in entries and n not in names
                     and library.default_items(entries[n])],
            "link": "chain" if i > 0 and s.get("link") == "chain" else "cut",
        })
    return {"logline": str(data.get("logline") or "") if isinstance(data, dict) else "", "shots": out}


async def shot_prompt(project: dict[str, Any], shot: dict[str, Any], prev: dict[str, Any] | None,
                      chained: bool, first_frame: Path | None = None, extend: bool = False) -> dict[str, Any]:
    """Compile one storyboard shot into an H3 prompt. Labels follow director.shot_materials()."""
    used = library.shot_cards(project, shot)
    pics = [c for c in used if c["type"] == "image"]
    voices = [c for c in used if c["type"] == "audio" and c.get("role") in ("voice", "sound")]
    seconds = media.frames_for(float(shot.get("seconds") or 4)) / media.FPS
    story = [f"Visual style for the whole film: {project.get('style') or 'live-action, cinematic'}",
             f"Film logline: {project.get('logline') or '(none)'}",
             f"This shot ({seconds:.2f} s): {shot.get('text') or ''}"]
    if shot.get("dialogue"):
        story.append(f"Spoken lines (keep verbatim): {shot['dialogue']}")
    if prev:
        story.append(f"Previous shot: {prev.get('text') or ''}")
    names = "\n".join(f"- {c['name']}: {c.get('note') or ''}" for c in used)
    user = "\n".join(story) + ("\nCards in this shot:\n" + names if names else "")
    base = [COMMON_VIDEO_RULES, f"Target duration: {seconds:.2f} seconds.",
            "This is ONE shot of a longer film: keep to a single continuous shot unless the text asks for a cut."]
    if extend:
        anchor = recipes.EXTEND_ANCHOR / media.FPS
        total = (media.frames_for((recipes.EXTEND_ANCHOR + media.frames_for(seconds)) / media.FPS)) / media.FPS
        base[1] = f"Target duration: {total:.2f} seconds."
        base.append(f"The first {anchor:.2f} seconds are the end of the previous shot, locked as they are (picture and "
                    "sound); the shot carries on from there without a cut, in the same place and light, continuing the "
                    f"action, the camera move and the sound. Describe what happens from {anchor:.2f} s on.")
    elif chained:
        base.append("The shot continues directly from the final frame of the previous shot (supplied to the model "
                    "as the first frame): no cut at the start, same place, light and positions; continue the action.")
    images = [recipes.resolve(c["src"]) for c in pics]
    if pics or voices:
        if first_frame is not None:
            images.append(first_frame)
            base.append("The LAST attached image is the previous shot's final frame. It has no label: never "
                        "reference it, just continue from it.")
        lines = [f"- <Picture {i + 1}>: card '{c['name']}' ({ROLE_NAMES.get(c.get('role'), 'reference')}) — "
                 f"{c.get('note') or ''}" for i, c in enumerate(pics)]
        lines += [f"- <Audio {i + 1}>: card '{c['name']}' ({ROLE_NAMES.get(c.get('role'))}) — {c.get('note') or ''}"
                  for i, c in enumerate(voices)]
        base.append("Mode: full-reference (six sections). Materials in label order:\n" + "\n".join(lines)
                    + "\nThe attached pictures are, in order: "
                    + ", ".join(f"<Picture {i + 1}>" for i in range(len(pics)))
                    + ". Characters keep fully_preserved identity and outfit; locations keep their look.")
        tags = [f"<Picture {i + 1}>" for i in range(len(pics))] + [f"<Audio {i + 1}>" for i in range(len(voices))]
        return await _write(_with_guide("\n".join(base), True), user, images, "ref", tags)
    if extend:
        base.append("Mode: T2VA. Start directly with the three core fields; no alignment instruction. The attached "
                    "image is the previous shot's final frame, for reference only: never label or reference it.")
        return await _write(_with_guide("\n".join(base), False), user, [first_frame] if first_frame else [], "base", [])
    if chained:
        base.append(f"Mode: I2VA. The first line MUST be exactly:\n{I2V_LINE}\nthen a blank line, then the three "
                    "core fields. <Picture 1> is the previous shot's final frame.")
        return await _write(_with_guide("\n".join(base), False), user, [first_frame] if first_frame else [],
                            "base", ["<Picture 1>"], I2V_LINE)
    base.append("Mode: T2VA. Start directly with the three core fields; no alignment instruction.")
    return await _write(_with_guide("\n".join(base), False), user, [], "base", [])


ANALYZE_SYSTEM = """Look at the picture and describe it as a reusable card for a film storyboard.
Output ONLY JSON: {"name": "...", "role": "character|scene|prop|style", "note": "..."}
- name: 2-6 characters/words in {lang}, e.g. {examples}.
- role: what the picture is mainly useful for.
- note: one sentence in {lang} of what must stay recognizable: for a person face, hair, outfit, colours;
  for a place the layout, light and key objects."""
# the interface language the user picked: names and notes are shown to them as they are
CARD_LANG = {"zh": ("Chinese", '"黄雨衣女孩", "雨夜小巷"'),
             "en": ("English", '"Girl in yellow raincoat", "Rainy alley"'),
             "es": ("Spanish", '"Chica del impermeable amarillo", "Callejón lluvioso"')}


async def analyze_card(path: Path, lang: str = "zh") -> dict[str, Any]:
    name, examples = CARD_LANG.get(lang, CARD_LANG["zh"])
    system = ANALYZE_SYSTEM.replace("{lang}", name).replace("{examples}", examples)
    data = _extract_json(await llm.chat(system, "Describe this picture.", images=[path], temperature=0.3))
    role = data.get("role") if data.get("role") in ("character", "scene", "prop", "style") else "character"
    return {"name": str(data.get("name") or "")[:40], "role": role, "note": str(data.get("note") or "")}


# ------------------------------------------------------------------ AI 改首帧 (for 视频编辑)
FRAME_EDIT_SYSTEM = """You write prompts for MiniMax-H3, which will repaint the attached video frame with a light
denoise so that it shows the user's edit while every other pixel stays where it is.
Write ONE English paragraph of 50-100 words that describes the whole frame AFTER the edit: medium and look,
the subject with the edit applied (concrete colour, material, shape), the exact same pose, framing, setting
and lighting as the attached frame. Describe only what is there after the edit; never name removed things.
Output ONLY the prompt."""
# H3-Image's compressed 6-step schedule barely changes anything below ≈0.85 (a black shirt stays black at
# 0.85 and turns red at 0.90), so its strengths sit much higher than a video model's
FRAME_EDIT_DENOISE = {"native": {"light": 0.85, "medium": 0.9, "strong": 0.95},
                      "video": {"light": 0.45, "medium": 0.6, "strong": 0.75}}


async def prepare_frame_edit(job: dict[str, Any]) -> None:
    """Runs before an 「AI 改首帧」 image job: grab the frame, size the canvas, write the prompt."""
    p = job["params"]
    src = recipes.resolve(p["frame_src"])
    frame = config.DERIVED / f"{job['id']}_frame.png"
    job["stage"] = "截取首帧"
    await media.run(media.frame_at, src, float(p.get("frame_at") or 0), frame)
    ideo = engine.slot_for("image") == "image" and recipes.ideogram()
    if ideo:   # Ideogram edits from a reference and pastes the untouched pixels back (--snapback)
        p["inputs"] = {"refs": ["d:" + frame.name]}
    else:
        info = await media.run(media.probe, frame)
        w, h = media.size_for(info["width"], info["height"], 1.0)
        p["size_override"], p["canvas_ref"] = f"{w}x{h}", "d:" + frame.name
        table = FRAME_EDIT_DENOISE["native" if engine.slot_for("image") == "image" else "video"]
        p["denoise"] = table.get(p.get("strength") or "medium", table["medium"])
    if not (p.get("prompt") or "").strip():
        job["stage"] = "AI 写改图提示词"
        res = await _write(IDEOGRAM_EDIT_SYSTEM if ideo else FRAME_EDIT_SYSTEM,
                           f"The edit (may be in Chinese): {p['idea']}", [frame], "image", [])
        if not res["prompt"]:
            raise llm.LLMError("AI 没写出改图提示词")
        p["prompt"], p["prompt_auto"] = res["prompt"], True


jobs.PREPARE["frame_edit"] = prepare_frame_edit
