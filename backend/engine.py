"""Start / stop tela serve and keep the right checkpoint + LoRA loaded for each job.

tela takes the LoRA only at startup (per-request LoRA is refused over HTTP), but a request may name
another checkpoint. So a job whose pair has the same LoRAs as the running engine (the slot's own LoRA
plus its stacked style LoRAs, with strengths) just sends its checkpoint with the request (tela swaps the
weights, ≈1 min); different LoRAs restart the engine."""
from __future__ import annotations

import asyncio
import json
import os
import re
import struct
import subprocess
from typing import Any, Callable

from . import config, tela_client

_H3 = re.compile(r"(h3|minimax|eros)", re.I)
_IDEO = re.compile(r"ideogram", re.I)
# a Qwen3-VL text-encoder LoRA for Ideogram's prompt rewriting: not something tela stacks on the DiT
_TEXT_LORA = re.compile(r"magic_prompt|qwen3vl", re.I)


def is_ideogram(checkpoint: str) -> bool:
    """Ideogram 4.6 dev: a separate image model (CFG-free, 12-step Euler, Flux.2 VAE, Qwen3-VL-8B)."""
    return bool(checkpoint and _IDEO.search(checkpoint))

# The pruned MiniMax checkpoints are specialists: Ref2VA reads reference pictures/videos,
# FL2VA reads first/last frames. The 10Eros hybrid does both. H3-Image only makes stills.
PIKA_6STEP_KNOTS = "1.0,0.972973,0.923077,0.8,0.571429,0.333333,0.0"
# Viggle Remake's own 6-step curves (what tela's --preset viggle-remake uses; presets are CLI-only)
VIGGLE_KNOTS = {"swap": "1.0,0.990476,0.965243,0.923077,0.8,0.631579,0.0",
                "edit": "1.0,0.983607,0.96,0.923077,0.857143,0.705882,0.0"}
ROLE_NAME = {"fl2va": "FL2VA", "ref2va": "Ref2VA", "image": "出图", "viggle": "Viggle Remake"}


def role_of(checkpoint: str) -> str:
    low = checkpoint.lower()
    if "viggle" in low:
        return "viggle"
    if "h3_image" in low or "h3-image" in low or _IDEO.search(low):
        return "image"
    if "ref2v" in low:
        return "ref2va"
    if "fl2v" in low:
        return "fl2va"
    return "all"


def sampling_for(checkpoint: str, lora: str) -> dict[str, Any]:
    """Sampling that matches the model family; mismatched sampling is the commonest cause of mush."""
    ck, lo = checkpoint.lower(), (lora or "none").lower()
    role = role_of(checkpoint)
    if is_ideogram(checkpoint):   # CFG-free flow matching; only Euler is supported
        return {"sampler": "euler", "steps": 12, "knots": "", "cfg": 1.0, "auto": False,
                "label": "Ideogram 12 步 Euler（不用 CFG）"}
    if role == "image":  # tela picks its own 6-step schedule for H3-Image: send nothing
        return {"sampler": None, "steps": None, "knots": "", "cfg": 1.0, "auto": True, "label": "模型内置 6 步（自动）"}
    if role == "viggle":
        kind = "edit" if "edit" in ck else "swap"
        return {"sampler": "euler", "steps": 6, "knots": VIGGLE_KNOTS[kind], "cfg": 1.0, "auto": False,
                "label": "Viggle 官方 6 步"}
    if "pika" in lo:
        return {"sampler": "lcm", "steps": 6, "knots": PIKA_6STEP_KNOTS, "cfg": 1.0, "auto": False,
                "label": "Pika 加速 6 步（LCM）"}
    if "8step" in ck or "turbo" in ck:
        return {"sampler": "euler", "steps": 8, "knots": "", "cfg": 1.0, "auto": False, "label": "模型内置加速 8 步"}
    return {"sampler": "euler", "steps": 25, "knots": "", "cfg": 1.0, "auto": False, "label": "原生 25 步（慢，约 3 倍时间）"}


# speed LoRAs made for the video models (step distillation): H3-Image is already distilled to 6 steps
_ACCEL = re.compile(r"pika|turbo|lightx2v|distill|\d+[-_]?steps?\b", re.I)


def check_pair(checkpoint: str, lora: str) -> str | None:
    lo = (lora or "none").lower()
    role = role_of(checkpoint)
    if lo != "none" and _TEXT_LORA.search(lo):
        return "这是 Ideogram 文本编码器的 magic prompt LoRA，不能叠在画图模型上"
    if is_ideogram(checkpoint) and lo != "none" and not _IDEO.search(lo):
        return "这是 MiniMax-H3 的 LoRA，Ideogram 4.6 用不了"
    if lo != "none" and _IDEO.search(lo) and not is_ideogram(checkpoint):
        return "这是 Ideogram 4.6 的 LoRA，MiniMax-H3 用不了"
    if role == "image" and lo != "none" and _ACCEL.search(lo):
        return "这是视频模型的加速 LoRA，MiniMax-H3-Image 自带 6 步，不能叠"
    if role == "ref2va" and "fl2v" in lo:
        return "这个 LoRA 是给 FL2VA 模型用的，和 Ref2VA 模型不配套"
    if role == "fl2va" and "ref2v" in lo:
        return "这个 LoRA 是给 Ref2VA 模型用的，和 FL2VA 模型不配套"
    return None


SLOT_TEXT = {"fl2va": "文生视频、图生视频、首尾帧、续拍、配音、不带参考图的出图",
             "ref2va": "全能参考、动作迁移、导演台、带参考图的出图",
             "image": "出图（不选就跟着上面两栏走）",
             "swap": "视频换人", "vedit": "视频编辑"}
SLOT_RECIPES = {"fl2va": {"t2v", "i2v", "fl2v", "extend", "dub"}, "ref2va": {"ref", "motion"}, "swap": {"swap"}, "vedit": {"vedit"},
                "image": {"imgedit"}}   # 改图 needs the native MiniMax-H3-Image (出图 can fall back to the video models)
FIXED_SLOTS = ("swap", "vedit")   # Viggle Remake: fixed checkpoints, no LoRA


def viggle_file(kind: str) -> str | None:
    """The Viggle Remake checkpoint for "swap" or "edit" (INT8 preferred over INT4)."""
    root = config.MODELS / "diffusion_models"
    found = sorted(str(p.relative_to(root)) for p in root.rglob(f"*viggle*{kind}*.safetensors")) if root.is_dir() else []
    return next((f for f in found if "int8" in f.lower()), found[0] if found else None)


def slot_for(recipe_id: str, params: dict[str, Any] | None = None) -> str:
    if recipe_id == "control":   # ControlNet runs on either video model: reference pictures need Ref2VA
        return "ref2va" if any(((params or {}).get("inputs") or {}).get("refs") or []) else "fl2va"
    for slot, ids in SLOT_RECIPES.items():
        if recipe_id in ids:
            return slot
    if config.load_engine()["image"]["checkpoint"]:
        return "image"
    inputs = (params or {}).get("inputs") or {}  # pictures: references need Ref2VA
    return "ref2va" if any(inputs.values()) else "fl2va"


def pair_of(slot: str, engine_cfg: dict[str, Any] | None = None) -> dict[str, Any]:
    if slot in FIXED_SLOTS:
        return {"checkpoint": viggle_file("swap" if slot == "swap" else "edit") or "", "lora": "none", "styles": []}
    return dict((engine_cfg or config.load_engine())[slot])


def lora_key(pair: dict[str, Any]) -> tuple:
    """What has to match for the running engine to serve a pair without a restart."""
    return (pair.get("lora") or "none",
            tuple((st["file"], float(st["strength"])) for st in pair.get("styles") or []))


def styles_env(styles: list[dict[str, Any]]) -> str:
    """file:strength|file:strength for scripts/tela_serve.sh"""
    return "|".join(f"{st['file']}:{float(st['strength']):g}" for st in styles)


def lora_mode(name: str) -> str:
    """What a LoRA was trained on (fl2va / ref2va / …) from its safetensors header, or ""."""
    path = config.MODELS / "loras" / name
    try:
        with open(path, "rb") as f:
            n = struct.unpack("<Q", f.read(8))[0]
            if n > 64 << 20:
                return ""
            meta = json.loads(f.read(n)).get("__metadata__") or {}
    except (OSError, ValueError, struct.error):
        return ""
    arch = f"{meta.get('ss_architecture', '')} {meta.get('modelspec.architecture', '')}".lower()
    if "h3image" in arch.replace("-", "").replace("_", ""):
        return "image"   # trained on MiniMax-H3-Image
    return str(meta.get("ss_h3_training_mode") or "").lower()


def slot_problem(slot: str, checkpoint: str, lora: str) -> str | None:
    role = role_of(checkpoint) if checkpoint else ""
    if slot in FIXED_SLOTS:
        return None if checkpoint else "模型目录里没有 Viggle Remake 模型"
    if slot == "image":
        return None if not checkpoint or role == "image" else f"{checkpoint} 不是出图模型"
    if role not in (slot, "all"):
        return f"{checkpoint} 是 {ROLE_NAME[role]} 专用模型，不能放在这一栏"
    return check_pair(checkpoint, lora)


def recommended_steps(checkpoint: str, lora: str) -> int:
    rec = sampling_for(checkpoint, lora)
    return rec["steps"] or 6   # H3-Image: tela's own schedule is 6 steps


def with_steps(rec: dict[str, Any], steps: int | None, checkpoint: str, lora: str) -> dict[str, Any]:
    """Apply a slot's own step count (设置 › 采样步数) on top of the recommended sampling."""
    if not steps:
        return rec
    default = recommended_steps(checkpoint, lora)
    if steps == default and not rec["auto"]:
        return rec   # same count as recommended: keep the model's own curve too
    # tela rebuilds the schedule from steps, so a distilled model's own curve (knots) no longer applies
    return {**rec, "steps": steps, "knots": "", "auto": False,
            "label": f"自定义 {steps} 步（推荐 {default} 步）"}


def profile(slot: str, engine_cfg: dict[str, Any] | None = None) -> dict[str, Any]:
    pair = pair_of(slot, engine_cfg)
    rec = sampling_for(pair["checkpoint"], pair["lora"])
    if slot not in FIXED_SLOTS:
        rec = with_steps(rec, pair.get("steps"), pair["checkpoint"], pair["lora"])
    return {**pair, **rec, "slot": slot}


def supports(recipe_id: str, params: dict[str, Any] | None = None) -> bool:
    slot = slot_for(recipe_id, params)
    pair = pair_of(slot)
    return slot_problem(slot, pair["checkpoint"], pair["lora"]) is None


def describe(engine_cfg: dict[str, Any]) -> dict[str, Any]:
    slots = {}
    for s in config.ENGINE_SLOTS:
        pair = engine_cfg[s]
        rec = sampling_for(pair["checkpoint"], pair["lora"]) if pair["checkpoint"] else None
        slots[s] = {**pair, "text": SLOT_TEXT[s],
                    "sampling": with_steps(rec, pair.get("steps"), pair["checkpoint"], pair["lora"])["label"] if rec else "",
                    "default_steps": recommended_steps(pair["checkpoint"], pair["lora"]) if rec else None,
                    "default_sampling": rec["label"] if rec else "",
                    "curve": bool(rec and rec["knots"]),   # the recommended sampling uses its own sigma curve
                    "family": "ideogram" if is_ideogram(pair["checkpoint"]) else "h3",
                    "problem": slot_problem(s, pair["checkpoint"], pair["lora"])}
    ok = {s for s in slots if not slots[s]["problem"]}
    recipes = set()
    for s in ("fl2va", "ref2va"):
        if s in ok:
            recipes |= SLOT_RECIPES[s]
    if (engine_cfg["image"]["checkpoint"] and "image" in ok) or (not engine_cfg["image"]["checkpoint"] and ok & {"fl2va", "ref2va"}):
        recipes.add("image")
    if engine_cfg["image"]["checkpoint"] and "image" in ok:
        recipes.add("imgedit")
    if ok & {"fl2va", "ref2va"}:
        from . import recipes as _recipes   # recipes imports this module
        if _recipes.controlnet_file():
            recipes.add("control")
    viggle = {"swap": viggle_file("swap"), "edit": viggle_file("edit")}
    recipes |= {r for r, f in (("swap", viggle["swap"]), ("vedit", viggle["edit"])) if f}
    return {"slots": slots, "same": all(engine_cfg["fl2va"].get(k) == engine_cfg["ref2va"].get(k) for k in ("checkpoint", "lora", "styles")), "recipes": sorted(recipes),
            "viggle": viggle}


_state: dict[str, Any] = {"action": None, "message": ""}


def available() -> dict[str, list[str]]:
    def scan(sub: str) -> list[str]:
        root = config.MODELS / sub
        if not root.is_dir():
            return []
        names = [str(p.relative_to(root)) for p in root.rglob("*.safetensors")]
        return sorted(n for n in names if (_H3.search(n) or _IDEO.search(n)) and not _TEXT_LORA.search(n))
    cks, los = scan("diffusion_models"), scan("loras")
    return {"checkpoints": cks, "loras": los, "roles": {c: role_of(c) for c in cks},
            "lora_modes": {l: lora_mode(l) for l in los}, "models_dir": str(config.MODELS)}


async def status() -> dict[str, Any]:
    profile = config.load_engine()
    loaded = config.loaded_engine()
    try:
        h = await tela_client.health()
        res = h.get("residency") or {}
        state = {"state": "ready" if h.get("ready") else "loading", "gpu": h.get("gpu"),
                 "busy": (h.get("jobs_in_progress") or 0) + (h.get("jobs_queued") or 0),
                 "model": h.get("model") or loaded.get("checkpoint"), "lora": loaded.get("lora"),
                 "styles": loaded.get("styles") or [],
                 "loaded_slots": _slots_of(loaded, profile), "resident": res.get("aux_resident")}
    except Exception:  # noqa: BLE001 - not reachable means not running (or still booting)
        state = {"state": "starting" if _state["action"] == "start" else "stopped"}
    return {**state, "profile": profile, "about": describe(profile),
            "action": _state["action"], "message": _state["message"]}


def _slots_of(loaded: dict[str, Any], engine_cfg: dict[str, Any]) -> list[str]:
    """The slots whose pair the running engine has."""
    def key(p: dict[str, Any]) -> tuple:
        return (p.get("checkpoint"), *lora_key(p))
    return [s for s in (*config.ENGINE_SLOTS, *FIXED_SLOTS) if key(pair_of(s, engine_cfg)) == key(loaded)]


def _script(action: str, slot: str | None = None, pair: dict[str, Any] | None = None) -> str:
    env = {"PATH": "/usr/bin:/bin:/usr/local/bin"}
    env.update({k: v for k, v in os.environ.items() if k in ("HOME", "USER", "PATH", "LANG")})
    if slot:
        env["TELA_SLOT"] = slot
    if pair:
        env["TELA_CHECKPOINT"], env["TELA_LORA"] = pair["checkpoint"], pair["lora"] or "none"
        env["TELA_STYLES"] = styles_env(pair.get("styles") or [])
    p = subprocess.run([str(config.SCRIPTS / "tela_serve.sh"), action], capture_output=True, text=True,
                       timeout=120, env=env)
    return (p.stdout + p.stderr).strip().splitlines()[-1] if (p.stdout or p.stderr) else ""


def is_running() -> bool:
    """Is tela serve's process alive (cheap, no request)? Read from the pid file scripts/tela_serve.sh writes."""
    try:
        os.kill(int((config.VAR / "tela_serve.pid").read_text().strip()), 0)
        return True
    except (OSError, ValueError):
        return False


async def stop_for_upscale() -> bool:
    """Before an upscale (its own process): stop tela serve completely so its host memory goes back too.
    「释放显存」 is not enough: it moves the weights from the GPU into host RAM, and serve + upscaler together
    went past the session's memory limit (Condor holds the Jupyter job and every process goes). The next
    render starts the engine again. Returns whether it was running."""
    if not is_running():
        return False
    _state["action"], _state["message"] = "stop", "放大前停掉引擎，腾出内存"
    try:
        await asyncio.to_thread(_script, "stop")
    finally:
        _state["action"], _state["message"] = None, ""
    return True


async def control(action: str) -> dict[str, Any]:
    if action == "free":
        await tela_client.free_vram()
        _state["message"] = "已释放显存。下次生成会自动重新加载模型，第一条会多等约 1 分钟"
        return await status()
    if action not in ("start", "stop", "restart"):
        raise ValueError(action)
    _state["action"] = "start" if action in ("start", "restart") else "stop"
    # a manual start brings back what ran last (Viggle / H3-Image pairs are not in engine.json)
    last = config.loaded_engine()
    pair = {"checkpoint": last["checkpoint"], "lora": last.get("lora") or "none", "styles": last.get("styles") or []} \
        if last.get("checkpoint") and (config.MODELS / "diffusion_models" / last["checkpoint"]).is_file() else None
    out = await asyncio.to_thread(_script, action, last.get("slot") if pair else None, pair)
    ok = ("started" in out or "stopped" in out or "not running" in out or "already" in out)
    _state["message"] = ({"start": "正在启动，约 1 分钟", "restart": "正在重启，约 1 分钟", "stop": "已停止，显存已释放"}[action]
                         if ok else f"操作没有成功：{out}")

    async def settle() -> None:  # clear the "starting" flag once the engine answers (≈1 min)
        for _ in range(120):
            await asyncio.sleep(3)
            try:
                if (await tela_client.health()).get("ready"):
                    _state["message"] = ""
                    break
            except Exception:  # noqa: BLE001
                continue
        _state["action"] = None

    if _state["action"] == "start":
        asyncio.create_task(settle())
    else:
        _state["action"] = None
    return await status()


async def ensure(slot: str, stage: Callable[[str], None], cancelled: Callable[[], bool]) -> bool:
    """Before a job: make sure the running engine can serve this slot's checkpoint + LoRA.

    Returns True when the request itself will switch the checkpoint (same LoRA, other weights): the
    first progress then waits ≈1 min while tela loads them."""
    want = pair_of(slot)
    loaded = config.loaded_engine()
    try:
        ready = bool((await tela_client.health()).get("ready"))
    except Exception:  # noqa: BLE001
        ready = False
    # Ideogram and MiniMax-H3 are different engines (own text encoder and VAE, given at start): never hot-swap
    same_family = is_ideogram(loaded.get("checkpoint") or "") == is_ideogram(want["checkpoint"])
    # a request can only switch to a checkpoint at the top of diffusion_models/ (bare names); one in a subfolder
    # has to be given by path when the engine starts
    reachable = loaded.get("checkpoint") == want["checkpoint"] or "/" not in want["checkpoint"]
    if ready and lora_key(loaded) == lora_key(want) and same_family and reachable:
        switch = loaded.get("checkpoint") != want["checkpoint"]
        if switch:  # the request names the checkpoint; record it so the next job knows what is loaded
            config.set_loaded({"slot": slot, **want})
        return switch
    waited = not ready and _state["action"] == "start"
    if waited:  # someone else is starting it: wait, then check the pair again
        stage("等待引擎启动")
    else:
        stage("切换模型（半分钟到 1 分半）" if ready else "启动引擎（半分钟到 1 分半）")
        _state["action"] = "start"
        _state["message"] = f"正在换上「{SLOT_TEXT[slot].split('、')[0]}」用的模型"
        out = await asyncio.to_thread(_script, "restart", slot, want)
        if "started" not in out:
            _state["action"], _state["message"] = None, ""
            raise tela_client.TelaError(f"引擎没有启动：{out}")
    try:
        for _ in range(200):  # ≈10 minutes
            if cancelled():
                raise tela_client.Cancelled()
            await asyncio.sleep(3)
            try:
                if (await tela_client.health()).get("ready"):
                    break
            except Exception:  # noqa: BLE001
                continue
        else:
            raise tela_client.TelaError("引擎 10 分钟内没有启动好，看一下 var/tela_serve.log")
    finally:
        if not waited:
            _state["action"], _state["message"] = None, ""
    return await ensure(slot, stage, cancelled) if waited else False
