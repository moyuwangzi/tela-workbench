"""Recipes: what a beginner wants to make, mapped onto tela requests.

A recipe names its material slots; the slot order fixes the reference labels
(<Picture N>, <Video N>, <Audio N>) the prompt must use. The same spec is sent
to the browser, so the UI and the backend never disagree about a slot.
"""
from __future__ import annotations

import secrets
from pathlib import Path
from typing import Any

from . import config, engine, media

# ------------------------------------------------------------------ media refs
# Materials are addressed as "u:<name>" (an upload) or "o:<name>" (a finished result).
_ROOTS = {"u": config.UPLOADS, "o": config.OUTPUTS, "d": config.DERIVED}


class RecipeError(ValueError):
    pass


def resolve(ref: str) -> Path:
    prefix, _, name = (ref or "").partition(":")
    root = _ROOTS.get(prefix)
    if root is None or not name or Path(name).name != name:
        raise RecipeError(f"素材地址无效：{ref}")
    p = root / name
    if not p.is_file():
        raise RecipeError(f"素材不存在或已被删除：{name}")
    return p


def url_of(ref: str) -> str:
    prefix, _, name = ref.partition(":")
    return {"u": "files/uploads/", "o": "files/outputs/", "d": "files/derived/"}[prefix] + name


# ------------------------------------------------------------------ specs
ASPECTS = {"9:16": (9, 16), "16:9": (16, 9), "1:1": (1, 1), "3:4": (3, 4), "4:3": (4, 3), "21:9": (21, 9),
           "2:3": (2, 3), "3:2": (3, 2), "4:5": (4, 5), "5:4": (5, 4)}
VIDEO_ASPECTS = ["9:16", "16:9", "1:1", "3:4", "4:3", "21:9"]
# stills may use every ratio the official MiniMax-H3-Image prompt expander picks from
IMAGE_ASPECTS = ["9:16", "2:3", "3:4", "4:5", "1:1", "5:4", "4:3", "3:2", "16:9", "21:9"]
VIDEO_MP = {"draft": 0.40, "standard": 0.59, "fine": 0.92}   # 480x864 / 576x1024 / 704x1280 at 9:16
IMAGE_MP = {"draft": 1.0, "standard": 2.0, "fine": 4.0}
H3_IMAGE_MP = {"draft": 4.0, "standard": 8.0, "fine": 16.0}  # native MiniMax-H3-Image, long side ≤ 4736
H3_IMAGE_MAX_SIDE = 4736
IDEOGRAM_MP = {"draft": 1.0, "standard": 2.0, "fine": 4.0}   # Ideogram 4.6: native 1024², crisp up to 2048²
IDEOGRAM_MAX_SIDE = 4096
REMAKE_MP = {"draft": 0.38, "standard": 0.57, "fine": 0.92}   # Viggle Remake renders small and fast

RECIPES: list[dict[str, Any]] = [
    {
        "id": "image", "kind": "image", "name": "出图",
        "blurb": "一句话出一张图。放上参考图，可以保留人物长相或画风。",
        "slots": [{"key": "refs", "type": "image", "label": "参考图", "min": 0, "max": 3, "tag": "Picture",
                   "hint": "可选。人物、服装或想要的画风"}],
        "idea_hint": "例：雨后的东京小巷，一个穿黄色雨衣的女孩回头看镜头",
    },
    {
        "id": "imgedit", "kind": "image", "name": "改图",
        "blurb": "在原图上改：换衣服、加减东西、换背景、改姿势或画风，其余保持不变。可以再放参考图，把里面的人物、物品或风格用进来。",
        "slots": [{"key": "source", "type": "image", "label": "原图", "min": 1, "max": 1, "tag": "Picture",
                   "hint": "要修改的图"},
                  {"key": "refs", "type": "image", "label": "参考图", "min": 0, "max": 7, "tag": "Picture",
                   "hint": "可选。要放进图里的人物、物品，或想要的画风"}],
        "idea_hint": "例：把她的白衬衫换成<Picture 2>里的红色皮夹克，背景改成夜晚的霓虹街道，其他不变",
        "aspect_from": "source", "native_only": True,
    },
    {
        "id": "t2v", "kind": "video", "lift": True, "name": "文生视频",
        "blurb": "只用文字描述，生成一段带声音的视频。",
        "slots": [],
        "idea_hint": "例：清晨的海边，一只柴犬追着浪花跑，镜头低角度跟拍",
    },
    {
        "id": "i2v", "kind": "video", "lift": True, "name": "图生视频",
        "blurb": "让一张图动起来。视频的第一帧就是这张图。",
        "slots": [{"key": "first", "type": "image", "label": "首帧", "min": 1, "max": 1, "tag": "Picture",
                   "hint": "视频从这张图开始"}],
        "idea_hint": "例：她转过身，沿着小巷慢慢走远，雨越下越大",
        "aspect_from": "first",
    },
    {
        "id": "fl2v", "kind": "video", "lift": True, "name": "首尾帧",
        "blurb": "给开头和结尾两张图，自动补出中间的变化。",
        "slots": [{"key": "first", "type": "image", "label": "首帧", "min": 1, "max": 1, "tag": "Picture",
                   "hint": "第一帧"},
                  {"key": "last", "type": "image", "label": "尾帧", "min": 1, "max": 1, "tag": "Picture",
                   "hint": "最后一帧"}],
        "idea_hint": "例：灯光暗下来，影棚慢慢变成夜晚的街道",
        "aspect_from": "first",
    },
    {
        "id": "ref", "kind": "video", "lift": True, "name": "全能参考",
        "blurb": "角色、场景、道具各放一张图，人物在任何镜头里都认得出。还可以给参考声音。",
        "slots": [{"key": "refs", "type": "image", "label": "参考图", "min": 1, "max": 4, "tag": "Picture",
                   "hint": "人物、场景、道具，一张图一样东西"},
                  {"key": "audios", "type": "audio", "label": "参考声音", "min": 0, "max": 2, "tag": "Audio",
                   "hint": "可选。人物的声音或想要的音乐风格"}],
        "idea_hint": "例：她走进这条小巷，抬头看雨，笑了",
    },
    {
        "id": "motion", "kind": "video", "name": "动作迁移",
        "blurb": "让你的角色跳出视频里的动作，节奏一帧不差，可以保留原视频的音乐。",
        "slots": [{"key": "character", "type": "image", "label": "角色", "min": 1, "max": 1, "tag": "Picture",
                   "hint": "要做动作的人，最好是全身图"},
                  {"key": "scene", "type": "image", "label": "场景", "min": 0, "max": 1, "tag": "Picture",
                   "hint": "可选。不放就由文字决定背景"},
                  {"key": "video", "type": "video", "label": "动作视频", "min": 1, "max": 1, "tag": "Video",
                   "hint": "舞蹈或动作参考，镜头固定的效果最好"}],
        "idea_hint": "例：动漫风格，在樱花乡道上跳舞，嘴巴闭着微笑",
        "aspect_from": "video",
        "sound_options": ["keep", "generate", "none"],
        "guide_video": True,
    },
    {
        "id": "swap", "kind": "video", "name": "视频换人",
        "blurb": "把视频里的人换成你的角色。动作、表情、镜头、背景和原声都不变。",
        "slots": [{"key": "video", "type": "video", "label": "原视频", "min": 1, "max": 1, "tag": "Video",
                   "hint": "要换人的视频，人物完整入画效果最好"},
                  {"key": "character", "type": "image", "label": "新角色", "min": 1, "max": 2, "tag": "Picture",
                   "hint": "角色设定图或全身照。纯色背景最好，否则背景也会被带进视频"},
                  {"key": "pin", "type": "image", "label": "定稿首帧", "min": 0, "max": 1, "tag": "Picture",
                   "hint": "可选。原视频第一帧换好人的样子，开头会严格对上它"}],
        "idea_hint": "例：换成穿黄色雨衣的黑色短发女孩，其他都不变",
        "aspect_from": "video", "aspect_lock": True, "sound_options": ["keep", "none"],
        "guide_video": True, "remake": "swap", "refine": False,
    },
    {
        "id": "vedit", "kind": "video", "name": "视频编辑",
        "blurb": "改视频里的东西：换衣服、换天气、换背景、去掉物体。动作和镜头不变。给一张改好的首帧，整段都会照着改。",
        "slots": [{"key": "video", "type": "video", "label": "原视频", "min": 1, "max": 1, "tag": "Video",
                   "hint": "要修改的视频"},
                  {"key": "pin", "type": "image", "label": "改好的首帧", "min": 1, "max": 1, "tag": "Picture",
                   "hint": "原视频第一帧改成想要的样子。可以点下面的「AI 改首帧」生成"}],
        "idea_hint": "例：把他的黑色 T 恤换成红色连帽卫衣",
        "aspect_from": "video", "aspect_lock": True, "sound_options": ["keep", "none"],
        "guide_video": True, "remake": "edit", "refine": False,
    },
    {
        "id": "extend", "kind": "video", "name": "续拍",
        "blurb": "接着一段视频往下拍：动作、镜头和声音都从它的结尾无缝接上。成片是原视频加上新拍的部分。",
        "slots": [{"key": "video", "type": "video", "label": "原视频", "min": 1, "max": 1, "tag": "Video",
                   "hint": "要接着拍的视频，至少 2 秒。从它的结尾往下接"}],
        "idea_hint": "例：她推开门走进雨里，镜头跟着她走出去",
        "aspect_from": "video", "aspect_lock": True, "sound_options": ["generate", "none"],
        "extend": True, "seconds_label": "往后接多长", "refine": False,
    },
    {
        "id": "dub", "kind": "video", "name": "配音",
        "blurb": "给视频配上新的声音：环境声、动作声、台词和配乐都对着画面生成。画面原样保留，一帧不改。",
        "slots": [{"key": "video", "type": "video", "label": "视频", "min": 1, "max": 1, "tag": "Video",
                   "hint": "要配音的视频，原来有声音也行，会换成新的。最长 22 秒"}],
        "idea_hint": "例：雨声和远处的车流声，她轻声说“我们走吧”，最后进来一段钢琴",
        "aspect_from": "video", "aspect_lock": True, "sound_options": ["generate"],
        "dub": True, "whole_video": True, "fixed_size": True, "refine": False,
    },
    {
        "id": "control", "kind": "video", "name": "结构控制",
        "blurb": "照着一段视频的轮廓、构图和动作拍一条新的：人物、场景和画风都可以换，结构跟原视频一致。",
        "slots": [{"key": "video", "type": "video", "label": "结构视频", "min": 1, "max": 1, "tag": "Video",
                   "hint": "提供构图和动作的视频。也可以直接放深度图或骨架视频"},
                  {"key": "refs", "type": "image", "label": "参考图", "min": 0, "max": 3, "tag": "Picture",
                   "hint": "可选。人物、场景或想要的画风"}],
        "idea_hint": "例：换成水彩动画风格，主角是一只穿雨衣的狐狸，场景改成森林小路",
        "aspect_from": "video", "guide_video": True, "control": True, "refine": False,
    },
]
# ControlNet: how the structure video is turned into a control signal, and how closely the take follows it
CONTROL_MODES = {"canny": "轮廓（自动提取）", "raw": "原样使用"}
CONTROL_STRENGTH = {"loose": (0.6, 0.6), "medium": (1.0, 0.75), "strict": (1.4, 0.9)}   # strength, end
CONTROLNET = "minimax_h3_fun_controlnet_union_2.0_pruned_int8_convrot.safetensors"
EXTEND_ANCHOR = 39   # frames of the clip's end that tela locks (39 + 51k with sound; 1.6 s)
BY_ID = {r["id"]: r for r in RECIPES}

SOUND_LABEL = {"generate": "生成声音", "none": "静音", "keep": "保留原声"}


LIFT_SPLIT = 2   # 超清: the last steps run at the lifted size


def lift_file() -> str | None:
    """The native latent upscaler (SelfLift), if one is installed."""
    root = config.MODELS / "latent_upscale_models"
    files = sorted(root.glob("*latent_upscaler*.safetensors")) if root.is_dir() else []
    return files[0].name if files else None


def mp_table(recipe: dict[str, Any]) -> dict[str, float]:
    """Pixel budgets for 草稿 / 标准 / 精细, which depend on the model that will render the recipe."""
    if recipe.get("remake"):
        return REMAKE_MP
    if recipe["kind"] == "video":
        return VIDEO_MP
    if engine.slot_for(recipe["id"]) != "image":
        return IMAGE_MP
    return IDEOGRAM_MP if ideogram() else H3_IMAGE_MP


def ideogram() -> bool:
    """出图栏 holds Ideogram 4.6 rather than MiniMax-H3-Image."""
    return engine.is_ideogram(engine.pair_of("image")["checkpoint"])



# ------------------------------------------------------------------ "提示词怎么写" (shown in the UI)
_BASE_TIPS = [
    "三段固定顺序：integrated_multimodal_description（画面、动作、台词，按时间顺序）→ overall_soundscape（环境声）→ non_diegetic_music（配乐，没有就写 N/A）。",
    "画面开头写风格和景别（Live-action, cinematic, a medium shot …），再写谁在做什么、往哪个方向，最后一句写镜头怎么动。",
    "写看得见的东西，不写情绪形容词：“她攥紧雨衣的抽绳”比“她很紧张”好。",
    "说话的人给固定编号 (S1)，台词原文放进 <d>[Chinese] …</d>，不翻译。",
    "不要用 || 分段。单段最长 22 秒，更长的片子用导演台分镜头。",
]
_BASE_SKELETON = ("integrated_multimodal_description: [Shot 1] Live-action, cinematic, [景别] frames [主体和场景]. "
                  "[按时间顺序的动作]. The camera [运镜]. The young woman with a soft voice (S1) says: <d>[Chinese] 台词原文</d>\n\n"
                  "overall_soundscape: [环境声、动作声].\n\n"
                  "non_diegetic_music: [配乐风格和节奏，没有就写 N/A].")
_REF_SKELETON = ("subject_definitions:\n<Subject 1> is the young woman shown in <Picture 1>; [脸、发型、服装要点].\n"
                 "<Subject 2> is the [场景] shown in <Picture 2>; [场景要点].\n\n"
                 "summary: [一句话：做什么样的视频，谁、在哪]\n\n"
                 "retention_analysis: <Subject 1> is fully preserved … <Subject 2> is used as the environment …\n\n"
                 "detailed_description: [Shot 1] Live-action, cinematic, [景别]. <Subject 1> [动作] in <Subject 2>. "
                 "The camera [运镜]. <Subject 1> (S1) says: <d>[Chinese] 台词原文</d>\n\n"
                 "overall_soundscape: [环境声].\n\nnon_diegetic_music: [配乐，没有就写 N/A].")
GUIDES: dict[str, dict[str, Any]] = {
    "image": {
        "intro": "出图只要一段详细的英文描述，像摄影师写拍摄笔记。用 MiniMax-H3-Image 时，AI 按官方提示词扩写（PE）来写，"
                 "画幅选「自动」时还会替你挑一个合适的比例；放了参考图就按官方的编辑格式写，用 <Picture N> 指代。",
        "skeleton": "35mm film still, photorealistic. The young woman from <Picture 1>, [外貌、服装要点],\n"
                    "[在哪里、在做什么、姿势和表情]. [背景细节]. [光线：方向、时间、色温].\n"
                    "[镜头：焦段、景深、质感].",
        "tips": ["先说画面类型和风格，再说主体，然后环境、光线、镜头。",
                 "参考图里必须保留的特征（发型、服装颜色）要写出来，AI 才不会改。",
                 "不要写“高清、杰作、8k”之类的空话，写具体的光和材质更有用。"],
    },
    "imgedit": {
        "intro": "改图用 MiniMax-H3-Image 官方提示词扩写（PE）的编辑格式：先给原图和参考图里的东西编号，再写哪些完全保留、哪些改。"
                 "写想法时直接说要改什么，用“图1、图2”或 <Picture N> 指代素材，AI 会展开成完整的英文描述。",
        "skeleton": "The [原图里的主体] in <Picture 1> is <Subject 1>. The [参考图里的东西] in <Picture 2> is <Subject 2>.\n"
                    "The target image shows <Subject 1> [改成什么样], [和 <Subject 2> 的关系].\n"
                    "<Subject 1> is partially preserved; [保留的：脸、发型…], while [改掉的].\n"
                    "[其他编号] is fully preserved.\n"
                    "[只写改动和新加的内容：材质、光线、和周围怎么融合].",
        "tips": ["一次说清楚要改的地方，没提到的默认保持原样，不用一一列出。",
                 "画幅选「跟随素材」时跟原图一样；要扩图或裁成别的比例，就直接选那个画幅。",
                 "要把参考图里的衣服、物品放进来，说清楚只借用哪一样（比如“只换外套，脸和发型不变”）。",
                 "图里要出现的文字用引号写原文，AI 会照抄。"],
    },
    "t2v": {"intro": "文生视频用 MiniMax 官方的三段格式（T2VA）。", "skeleton": _BASE_SKELETON, "tips": _BASE_TIPS},
    "i2v": {
        "intro": "图生视频（I2VA）：首帧就是你给的图。第一行是固定的首帧对齐句，AI 会自动补上，你只要写“接下来发生什么”。",
        "skeleton": "For the target video, at 0.00 seconds into the target video, <Picture 1> (from [Shot 1]) is fully referenced.\n\n"
                    + _BASE_SKELETON,
        "tips": ["以首帧里的人物、构图和场景为起点，重点写动作和变化，不用重复描述首帧。"] + _BASE_TIPS,
    },
    "fl2v": {
        "intro": "首尾帧（FL2VA）：给开头和结尾两张图，模型补出中间。第一行的对齐句会按时长自动生成。",
        "skeleton": "How the reference pictures align with the target video — Picture 1 (from Shot 1) aligns with the 0.00-second mark "
                    "of the target video; Picture 2 (from Shot 1) aligns with the 4.46-second mark of the target video.\n\n"
                    + _BASE_SKELETON,
        "tips": ["写清楚中间的过程：人物怎么走过去、镜头怎么推过去。两张图差别越大，越要写具体。",
                 "两张图的光线和风格最好一致，否则中间会有明显的跳变。"] + _BASE_TIPS,
    },
    "ref": {
        "intro": "全能参考（Ref2VA）用官方的六段格式。素材按顺序编号，<Picture 1>、<Audio 1> 这些标签就是它们在提示词里的名字。",
        "skeleton": _REF_SKELETON,
        "tips": ["每个参考素材先在 subject_definitions 里定义成 <Subject N>，后面一律用 Subject 指代。",
                 "一张图只放一个主体（一个人、或一个场景），识别最准。",
                 "retention_analysis 写清楚谁要原样保留（脸、服装），谁只借用（场景、画风）。",
                 "给了 <Audio N> 人声时，在 subject_definitions 写明它是谁的音色，台词写进 detailed_description 的 <d> 里。"],
    },
    "motion": {
        "intro": "动作迁移也是六段格式：<Video 1> 只提供动作和节奏，人物长相和场景来自图片。",
        "skeleton": _REF_SKELETON.replace("<Subject 2> is the [场景] shown in <Picture 2>; [场景要点].",
            "<Subject 2> is the [场景] shown in <Picture 2>; [场景要点].\n<Subject 3> is the dance choreography of the performer in <Video 1>, "
            "abstracted as a move sequence, excluding the reference performer's identity, face, clothing and background.")
            .replace("<Subject 1> [动作] in <Subject 2>.", "<Subject 1> performs <Subject 3> in <Subject 2>, [每段动作的时间和方向]."),
        "tips": ["一定要写明“只取动作、不要参考视频里那个人的脸和衣服”，否则会串脸。",
                 "动作视频最好是一个连续镜头、机位固定、全身入画；中间有剪辑切换会让动作乱掉。",
                 "选「保留原视频声音」时，节奏和原视频逐帧对齐，适合跳舞卡点。"],
    },
    "swap": {
        "intro": "视频换人（Viggle Remake）用六段格式。<Video 1> 是原视频，<Picture N> 是新角色；定稿首帧不用写进提示词。",
        "skeleton": "subject_definitions:\n<Subject 1>: The woman from <Picture 1>, keeping her exact face, hair, build and outfit "
                    "([发型、服装要点]).\n\nsummary:\n[video editing + reference generation + audio reuse] Replace the performer in "
                    "<Video 1> with <Subject 1>, preserving the exact body choreography, facial timing, camera trajectory, "
                    "environment and lighting from <Video 1> while keeping the original soundtrack from <Audio 1>.\n\n"
                    "retention_analysis:\n<Subject 1> (throughout [Shot 1]): face, identity, hair and clothing fully_preserved "
                    "from <Picture 1>.\n<Video 1> (throughout [Shot 1]): scene layout, lighting, camera movement and every "
                    "gesture attribute_transfer from <Video 1>.\n\ndetailed_description:\n[Shot 1] Live-action [景别] matching "
                    "the framing and camera movement of <Video 1>. <Subject 1> performs the exact movements of the performer "
                    "in <Video 1> [按时间写动作]. Hair and clothing react naturally.\n\noverall_soundscape: Matches <Audio 1> "
                    "verbatim.\n\nnon_diegetic_music: N/A",
        "tips": ["新角色的长相、发型、服装要在 subject_definitions 里写具体，模型只看文字和图，不认识人名。",
                 "动作照抄原视频即可，不需要自己编动作；重点写清楚“谁换成谁”。",
                 "角色图有背景时，背景也可能被带进视频：用纯色背景的设定图，或在提示词里写明背景保持原视频不变。",
                 "原视频没有声音时，选「静音」。"],
    },
    "vedit": {
        "intro": "视频编辑（Viggle Remake）只要 2–4 句英文，描述改完之后的画面。改好的首帧会锁住开头，其余帧照着改。",
        "skeleton": "Live-action [景别] matching <Video 1>. The man now wears a bright red hooded sweatshirt instead of "
                    "his black t-shirt, [新的样子的细节]. Everything else — his movements, the room, the lighting and the "
                    "camera — stays exactly as in <Video 1>.",
        "tips": ["只描述改完的样子，不要提被去掉的东西：写“空旷的山脊”，不要写“去掉风车”。",
                 "改好的首帧决定了最终效果：颜色、款式、光线都以它为准，提示词和它保持一致。",
                 "改动越局部越稳（换衣服、换颜色、换天空）；整个人或整个场景大变样，用「视频换人」或「动作迁移」。",
                 "「AI 改首帧」是整张重画，背景细节可能和原视频不完全一样，成片会跟着首帧走；要求背景一点不变时，用修图软件只改那一块再上传。"],
    },
}
for _r in RECIPES:
    _r["guide"] = GUIDES.get(_r["id"])


def controlnet_file() -> str | None:
    """The MiniMax-H3 ControlNet-Union in model_patches/ (v2 INT8 preferred)."""
    root = config.MODELS / "model_patches"
    found = sorted(str(f.relative_to(root)) for f in root.rglob("*controlnet*union*.safetensors")) if root.is_dir() else []
    found = [f for f in found if "pruned" in f.lower()] or found
    rank = lambda f: (("2.0" in f) * 2 + ("int8" in f.lower()))  # noqa: E731
    return max(found, key=rank) if found else None


def dials() -> list[str]:
    """Steering vectors tela can load (dials/ or loras/dials/ under the model folder)."""
    out = []
    for sub in ("dials", "loras/dials"):
        root = config.MODELS / sub
        if root.is_dir():
            out += sorted(f.stem for f in root.glob("*.safetensors"))
    return sorted(set(out))


IDEOGRAM_GUIDES: dict[str, dict[str, Any]] = {
    "image": {
        "intro": "用 Ideogram 4.6 出图：写几句自然的英文句子就行，不用 MiniMax 的格式和 <Picture N> 标签。"
                 "它最擅长把字写对：要出现的文字用引号写原文，再说放在哪、什么字体和材质。参考图按顺序叫 the first image、the second image。",
        "skeleton": "A minimalist poster on textured off-white paper. Bold black grotesque headline reading \"[标题原文]\"\n"
                    "across the top, a small subhead \"[副标题]\" below it, [画面主体] in the center, [光线和色调].",
        "tips": ["画面里要出现的文字，用引号写原文（中文也可以），再说位置、字重和材质，比如“金色烫印的衬线字”。",
                 "只写想要的内容，不要写“不要……”：这个模型没有负面提示词。",
                 "带参考图时说清楚从哪张图拿什么：the woman from the first image wearing the jacket from the second image。"],
    },
    "imgedit": {
        "intro": "用 Ideogram 4.6 改图：一两句英文说清楚改什么、哪些保持不变。画幅选「跟随素材」时，没改到的像素会原样贴回去"
                 "（snapback），背景一点都不会变；选了别的画幅或放了参考图，就整张重画。",
        "skeleton": "Change [要改的东西] to [改成什么，颜色材质形状], keeping [脸、发型、姿势、光线和背景] unchanged.",
        "tips": ["一次只改一两处，改动越集中，贴回去的原图像素越多。",
                 "要替换的文字用引号写新的原文，比如 change the sign to read \"OPEN\"。",
                 "要换背景或整体换光线时，画幅随便选一个固定比例，就不会锁住原背景。"],
    },
}


def public() -> dict[str, Any]:
    # the quality table depends on the engine settings, so it is worked out per request
    out = []
    for r in RECIPES:
        native = r["kind"] == "image" and engine.slot_for(r["id"]) == "image"
        ideo = native and ideogram()
        # finishing passes that make sense: Viggle takes can't be 二采'd, native 8-16 MP stills need nothing,
        # Ideogram has no canvas pass but its 1-4 MP stills can still be upscaled
        finish = ["none", "upscale"] if ideo or r.get("refine") is False else ["none"] if native else \
            ["none", "refine", "upscale", "both"]
        out.append({**r, "mp": mp_table(r), "finish": finish, "lift": bool(r.get("lift") and lift_file()),
                    "max_side": (IDEOGRAM_MAX_SIDE if ideo else H3_IMAGE_MAX_SIDE) if native else None,
                    "family": "ideogram" if ideo else "h3",
                    **({"guide": IDEOGRAM_GUIDES[r["id"]]} if ideo and r["id"] in IDEOGRAM_GUIDES else {}),
                    "aspects": IMAGE_ASPECTS if r["kind"] == "image" else VIDEO_ASPECTS})
    return {"recipes": out, "aspects": VIDEO_ASPECTS, "control_modes": CONTROL_MODES,
            "has_controlnet": bool(controlnet_file()), "dials": dials(),
            "video_mp": VIDEO_MP, "image_mp": IMAGE_MP, "sound_label": SOUND_LABEL}


# ------------------------------------------------------------------ helpers
def materials(recipe: dict[str, Any], inputs: dict[str, list[str]]) -> list[dict[str, Any]]:
    """Ordered materials with their reference labels, validated against the slot spec."""
    out: list[dict[str, Any]] = []
    counters = {"Picture": 0, "Video": 0, "Audio": 0}
    for slot in recipe["slots"]:
        refs = [r for r in (inputs.get(slot["key"]) or []) if r]
        if len(refs) < slot["min"]:
            raise RecipeError(f"「{recipe['name']}」需要{slot['label']}")
        if len(refs) > slot["max"]:
            raise RecipeError(f"{slot['label']}最多 {slot['max']} 个")
        for ref in refs:
            path = resolve(ref)
            kind = media.kind_of(path)
            if kind != slot["type"]:
                raise RecipeError(f"{slot['label']}需要{ {'image': '图片', 'video': '视频', 'audio': '音频'}[slot['type']] }")
            counters[slot["tag"]] += 1
            out.append({"slot": slot["key"], "label": slot["label"], "ref": ref, "path": path,
                        "kind": kind, "tag": f"<{slot['tag']} {counters[slot['tag']]}>"})
    return out


def aspect_of(recipe: dict[str, Any], mats: list[dict[str, Any]], aspect: str) -> tuple[float, float]:
    if aspect in ASPECTS:
        return ASPECTS[aspect]
    # "auto": follow the slot the recipe names, else the first picture, else 9:16
    key = recipe.get("aspect_from")
    pick = next((m for m in mats if m["slot"] == key), None) or next(
        (m for m in mats if m["kind"] in ("image", "video")), None)
    if pick is None:
        return ASPECTS["9:16"]
    info = media.probe(pick["path"])
    return float(info["width"]), float(info["height"])


# H3's temporal position range: past ~22 s one prompt starts repeating itself (and VRAM runs out).
MAX_FRAMES = 17 * 31 + 5  # 532 frames = 22.2 s
MAX_SECONDS = 22.0


def plan(recipe_id: str, p: dict[str, Any]) -> dict[str, Any]:
    """Validate a request and work out size, frames and labels (no rendering)."""
    recipe = BY_ID.get(recipe_id)
    if recipe is None:
        raise RecipeError(f"未知配方 {recipe_id}")
    if not engine.supports(recipe_id, p):
        raise RecipeError(f"「设置」里给「{recipe['name']}」选的模型和 LoRA 不配套，去「设置」改一下")
    mats = materials(recipe, p.get("inputs") or {})
    aw, ah = aspect_of(recipe, mats, "auto" if recipe.get("aspect_lock") else p.get("aspect") or "auto")
    quality = p.get("quality") or "standard"
    table = mp_table(recipe)
    lift = quality == "ultra"
    if lift:   # 超清: sample at 标准, lift the latents 2× before the last steps
        if not recipe.get("lift"):
            raise RecipeError(f"「{recipe['name']}」不支持超清")
        if not lift_file():
            raise RecipeError("latent_upscale_models 里没有潜空间放大模型（minimax_h3_latent_upscaler）")
        quality = "standard"
    if quality not in table:
        raise RecipeError(f"未知画质 {quality}")
    w, h = media.size_for(aw, ah, table[quality], H3_IMAGE_MAX_SIDE if table is H3_IMAGE_MP else
                          IDEOGRAM_MAX_SIDE if table is IDEOGRAM_MP else None)
    out: dict[str, Any] = {"recipe": recipe, "materials": mats, "width": w, "height": h}
    if lift:
        out["lift"] = (w * 2, h * 2)
    if recipe["kind"] == "video":
        seconds = float(p.get("seconds") or 5)
        if recipe.get("whole_video"):   # 配音: the whole video from its start point, up to 22 s
            vid = next(m for m in mats if m["kind"] == "video")
            info = media.probe(vid["path"])
            start = max(0.0, float(p.get("video_start") or 0))
            avail = info["duration"] - start
            if avail < 0.5:
                raise RecipeError(f"{vid['label']}的起点已经超过视频长度")
            seconds = min(avail, MAX_SECONDS)
            out.update(video_start=start, clip_seconds=seconds, source_duration=info["duration"])
            frames = media.frames_for(seconds)
        elif recipe.get("guide_video"):
            vid = next(m for m in mats if m["kind"] == "video")
            info = media.probe(vid["path"])
            start = max(0.0, float(p.get("video_start") or 0))
            avail = info["duration"] - start
            if avail < 0.5:
                raise RecipeError(f"{vid['label']}的起点已经超过视频长度")
            seconds = min(seconds, avail, MAX_SECONDS)
            out["video_start"] = start
            out["guide_has_audio"] = info.get("has_audio", False)
            frames = media.frames_within(seconds) if seconds * 24 >= 22 else 22
        else:
            frames = media.frames_for(seconds)
        if recipe.get("extend") or p.get("extend_ref"):
            # 续拍: tela locks the last 1.6 s of the clip at the start and renders on from there;
            # `frames` is the new part, the request asks for both together
            if recipe.get("extend"):
                vid = next(m for m in mats if m["kind"] == "video")
                if media.probe(vid["path"])["duration"] < EXTEND_ANCHOR / media.FPS + 0.3:
                    raise RecipeError("原视频至少要 2 秒，才能接着往下拍")
            total = media.frames_for((EXTEND_ANCHOR + frames) / media.FPS)
            if total > MAX_FRAMES:
                raise RecipeError(f"续拍一次最多往后接 {(MAX_FRAMES - EXTEND_ANCHOR) / media.FPS:.0f} 秒")
            out["total_frames"] = total
            frames = total - EXTEND_ANCHOR
        if not 22 <= frames <= MAX_FRAMES:
            raise RecipeError("单段视频最长 22 秒，再长画面会开始重复。更长的片子请用「导演」分成几个镜头")
        out["frames"] = frames
        out["seconds"] = round(frames / media.FPS, 3)
    return out


# ------------------------------------------------------------------ tela payload
def _seed(v: Any) -> int:
    try:
        v = int(v)
    except (TypeError, ValueError):
        v = -1
    return v if v >= 0 else secrets.randbelow(2**31)


def h3_image_ref_size(path: Path) -> str:
    """tela ":<n>mp" for a MiniMax-H3-Image reference, matching ComfyUI's MiniMaxH3ImageConditioning:
    keep the aspect, put the short edge inside 1024-2048 (the picture to edit keeps its detail; a tiny
    one is enlarged to what the model was trained on; a huge one is not sent at 16+ MP)."""
    info = media.probe(path)
    w, h = float(info["width"]), float(info["height"])
    short = min(w, h)
    scale = min(max(short, 1024.0), 2048.0) / short
    return f":{w * h * scale * scale / 1e6:.2f}mp"


async def payload(job: dict[str, Any]) -> dict[str, Any]:
    """Build the tela request. May write derived files (a trimmed guide video)."""
    p = job["params"]
    pl = await media.run(plan, job["recipe"], p)
    recipe = pl["recipe"]
    prof = engine.profile(engine.slot_for(job["recipe"], p))
    body: dict[str, Any] = {
        "prompt": p["prompt"],
        # the engine may hold other weights (same LoRA): naming the checkpoint makes tela switch to it
        "model": prof["checkpoint"],
        "size": f"{pl['width']}x{pl['height']}",
        # always send a concrete seed so every take can be reproduced from its record
        "seed": _seed(p.get("seed")),
        "cfg": float(p.get("cfg") if p.get("cfg") not in (None, "") else prof["cfg"]),
    }
    if "/" in prof["checkpoint"]:
        # tela serve looks up "model" at the top of diffusion_models/ only; a checkpoint in a subfolder was given
        # by path when the engine started (engine.ensure restarts for it), so the loaded weights are the ones
        body.pop("model")
    if p.get("steps") or not prof["auto"]:  # H3-Image: leave the schedule to tela unless steps are forced
        body["steps"] = int(p.get("steps") or prof["steps"])
    if prof["sampler"]:
        body["sampler"] = prof["sampler"]
    opts: list[str] = []
    ideo = engine.is_ideogram(prof["checkpoint"])
    if ideo:
        body["cfg"] = 1.0   # Ideogram 4.6 is CFG-free: cfg > 1 and a negative prompt are refused outright
    elif p.get("negative"):
        opts.append(f"prompt-neg={p['negative']}")
    if prof["knots"] and not p.get("steps"):
        # tela drops knots whenever "steps" is sent too (it rebuilds the schedule from steps + shift),
        # so a distilled model's own sigma curve only applies when steps is left out
        opts.append(f"knots={prof['knots']}")
        body.pop("steps", None)
    if recipe.get("remake") or (pl["width"] * pl["height"] >= 8e6 and not ideo):
        opts.append("spark=on")  # tela's sparse attention: Viggle's preset and big stills use it
    body["options"] = opts
    mats = pl["materials"]
    rid = job["recipe"]
    if recipe["kind"] == "video":
        body["frames"] = pl["frames"]
        body["audio"] = {"keep": "forced"}.get(p.get("sound") or "generate", p.get("sound") or "generate")
    refs: list[str] = []
    if recipe.get("dub"):
        # tela --dub keeps the picture and writes sound for whole 17k+5 blocks: hand it the part padded to one
        # (the sound is put back onto the untouched video afterwards, see jobs._dub_finish)
        vid = next(m for m in mats if m["kind"] == "video")
        clip = config.DERIVED / f"{job['id']}_dub.mp4"
        await media.run(media.pad_clip, vid["path"], pl["video_start"], pl["clip_seconds"], pl["frames"], clip)
        opts.append(f"dub={clip}")
        body["audio"] = "generate"
        for k in ("size", "frames"):   # both come from the video
            body.pop(k, None)
    elif recipe.get("extend"):
        pass   # the clip goes in as --extend below, never as a reference
    elif recipe.get("control"):
        vid = next(m for m in mats if m["kind"] == "video")
        trimmed = config.DERIVED / f"{job['id']}_guide.mp4"
        await media.run(media.trim, vid["path"], pl["video_start"], pl["frames"], trimmed)
        ctl = trimmed
        if (p.get("control_mode") or "canny") == "canny":
            ctl = config.DERIVED / f"{job['id']}_edges.mp4"
            await media.run(media.edges, trimmed, ctl)
        strength, end = CONTROL_STRENGTH.get(p.get("control_strength") or "medium", CONTROL_STRENGTH["medium"])
        cn = controlnet_file()
        if not cn:
            raise RecipeError("model_patches 里没有 ControlNet 模型（minimax_h3_fun_controlnet_union_2.0）")
        opts += [f"controlnet={cn}:{strength:g}:0:{end:g}", f"control={ctl}"]
        refs = [str(m["path"]) for m in mats if m["kind"] == "image"]
        if p.get("sound") == "keep":
            body["audio"] = "generate"
    elif rid in ("i2v", "fl2v"):
        body["first_frame"] = str(next(m["path"] for m in mats if m["slot"] == "first"))
        last = next((m for m in mats if m["slot"] == "last"), None)
        if last:
            body["last_frame"] = str(last["path"])
    elif recipe.get("guide_video"):
        vid = next(m for m in mats if m["kind"] == "video")
        trimmed = config.DERIVED / f"{job['id']}_guide.mp4"
        await media.run(media.trim, vid["path"], pl["video_start"], pl["frames"], trimmed)
        if p.get("sound") == "keep" and not pl["guide_has_audio"]:
            body["audio"] = "none" if recipe.get("remake") else "generate"
        if recipe.get("remake"):
            # Viggle Remake: the guide first (at half the output pixels: ≈27 % faster, same look),
            # then the character pictures unpinned, then a pinned first frame
            guide_mp = round(pl["width"] * pl["height"] / 2e6, 2)
            refs.append(f"{trimmed}:{guide_mp}mp")
            pics = [m for m in mats if m["kind"] == "image"]
            refs += [str(m["path"]) for m in pics]
            if any(m["slot"] == "pin" for m in pics):
                body["pins"] = ",".join("0" if m["slot"] == "pin" else "none" for m in pics)
                body["keyframe_until"] = 0.9  # hold the pin on the coarse steps, release for smooth motion
            body["remake"] = True
        else:
            refs += [str(m["path"]) for m in mats if m["kind"] == "image"]
            refs.append(str(trimmed))
    else:
        if prof["auto"]:  # native H3-Image: references enter the VAE with the short edge in 1024-2048
            refs = [str(m["path"]) + (h3_image_ref_size(m["path"]) if m["kind"] == "image" else "") for m in mats]
        else:
            refs = [str(m["path"]) for m in mats]
    if ideo and refs:
        # --snapback (on by default) pastes the untouched pixels of ref[0] back, which only works when the
        # output has ref[0]'s exact size. 改图 with just the picture and a free frame: let tela size it from
        # the picture and keep the lock. Anything else (several pictures, another frame): turn it off.
        if (recipe["id"] == "imgedit" or p.get("frame_src")) and len(refs) == 1 \
                and (p.get("aspect") or "auto") == "auto" and not p.get("size_override"):
            body.pop("size")
        else:
            opts.append("snapback=off")
    # director shots and continuations add an extra first frame on top of references
    if p.get("first_frame_ref") and "first_frame" not in body:
        body["first_frame"] = str(resolve(p["first_frame_ref"]))
    if refs:
        body["refs"] = refs
    # 续拍 (a recipe, or a director shot set to 「无缝续拍」): the clip's end is locked at frame 0
    if recipe.get("extend") or p.get("extend_ref"):
        if recipe.get("extend"):
            src = next(m for m in mats if m["kind"] == "video")["path"]
            tail = config.DERIVED / f"{job['id']}_tail.mp4"
            p["extend_from"] = await media.run(media.tail_clip, src, EXTEND_ANCHOR, tail)
        else:
            tail = resolve(p["extend_ref"])
        silent = body.get("audio") == "none" or not (await media.run(media.probe, tail)).get("has_audio")
        opts.append(f"extend={tail}:{EXTEND_ANCHOR}" + (":no-audio" if silent else ""))
        body["frames"] = pl["total_frames"]
    # composable guidance for undistilled models (only does anything with CFG > 1)
    if body["cfg"] > 1.0 and recipe["kind"] == "video":
        if p.get("guidance"):
            opts.append("guidance=zero-star,tcfg")
        if p.get("slg") and not recipe.get("control"):
            opts.append("slg=7,8,9")
    for d in p.get("dials") or []:
        opts.append(f"dial={d['name']}:{float(d.get('strength', 1.0)):g}")
    if pl.get("lift") and not p.get("canvas_ref"):
        # SelfLift split: S1 steps at the base size, lift, S2 steps at 2×; S1+S2 must equal the step count
        # (with a knot curve that's the number of knots minus one)
        curve = any(o.startswith("knots=") for o in opts)
        n = len(prof["knots"].split(",")) - 1 if curve else int(body.get("steps") or prof["steps"] or 8)
        s2 = LIFT_SPLIT if n >= 6 else 1
        if n - s2 < 2:
            raise RecipeError(f"步数太少（{n} 步），超清至少要 4 步")
        opts.append(f"latent-upscaler={lift_file()}:{n - s2}+{s2}:x2")
    if not opts:
        body.pop("options")
    # refine pass: re-render on top of an earlier result
    if p.get("canvas_ref"):
        canvas = resolve(p["canvas_ref"])
        if recipe["kind"] == "video" and body.get("frames"):
            # a take can come out a few frames short of its 17k+5 request (seen on takes rendered elsewhere:
            # 359 of 362), and tela refuses a canvas shorter than the render. Hold its last frame up to the
            # length; the extra frames are cut off again after the render (jobs: canvas_frames).
            have = await media.run(media.frame_count, canvas)
            if 0 < have < body["frames"]:
                padded = config.DERIVED / f"{job['id']}_canvas.mp4"
                info = await media.run(media.probe, canvas)
                await media.run(media.pad_clip, canvas, 0.0, float(info.get("duration") or 0) + 1, body["frames"], padded)
                p["canvas_frames"] = have
                canvas = padded
        opts = body.setdefault("options", [])
        opts += [f"canvas={canvas}", f"denoise={float(p.get('denoise') or 0.45):.2f}"]
        if recipe["kind"] == "video":
            body["audio"] = "none"  # the original soundtrack is copied back afterwards
    if p.get("size_override"):
        body["size"] = p["size_override"]
    return body
