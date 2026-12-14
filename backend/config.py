"""Paths, engine profile and user settings for the studio."""
from __future__ import annotations

import json
import os
import re
import shutil
import uuid
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parent.parent
VAR = ROOT / "var"
OUTPUTS = ROOT / "outputs"
UPLOADS = VAR / "uploads"
DERIVED = VAR / "derived"          # trimmed guide videos, last frames, contact sheets
PROJECTS = VAR / "projects"
GUIDES = VAR / "prompt_guides"
JOBS_FILE = VAR / "jobs.json"
SETTINGS_FILE = VAR / "settings.json"
ENGINE_FILE = VAR / "engine.json"
FRONTEND = ROOT / "frontend"
SCRIPTS = ROOT / "scripts"


def _load_local_env(path: Path) -> None:
    """local.env (not in git) holds this machine's paths; the same rules as scripts/env.sh:
    KEY=VALUE lines, ~ and $VARS expanded, never overriding a variable that is already set."""
    try:
        lines = path.read_text("utf-8").splitlines()
    except OSError:
        return
    for line in lines:
        m = re.match(r"\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)=(.*)$", line)
        if not m or m.group(1) in os.environ:
            continue
        val = m.group(2).strip()
        if len(val) >= 2 and val[0] == val[-1] and val[0] in "\"'":
            val = val[1:-1]
        elif " #" in val:
            val = val.split(" #", 1)[0].rstrip()
        os.environ[m.group(1)] = os.path.expanduser(os.path.expandvars(val))


_load_local_env(ROOT / "local.env")

# tela for one-off renders such as upscaling: scripts/tela.sh runs it directly or in the Apptainer image
TELA_WRAPPER = Path(os.environ.get("TELA_WRAPPER", SCRIPTS / "tela.sh"))

for _d in (VAR, OUTPUTS, UPLOADS, DERIVED, PROJECTS, GUIDES):
    _d.mkdir(parents=True, exist_ok=True)

TELA_URL = os.environ.get("TELA_URL", "http://127.0.0.1:8765").rstrip("/")
TELA_KEY_FILE = Path(os.environ.get("TELA_KEY_FILE", VAR / "tela_api_key"))
SIF = Path(os.environ.get("TELA_SIF", Path.home() / ".local/share/tela/tela-ffmpeg.sif"))


def _ffmpeg_dir() -> Path | None:
    """A host folder with both ffmpeg and ffprobe: starting them directly takes ~0.05 s, through the
    Apptainer image ~0.6 s per call. TELA_FFMPEG_DIR wins ("container" forces the image); then PATH,
    then the ml conda env. None = use the image."""
    env = os.environ.get("TELA_FFMPEG_DIR", "")
    if env == "container":
        return None
    cands = [Path(env)] if env else []
    on_path = shutil.which("ffmpeg")
    if on_path:
        cands.append(Path(on_path).parent)
    for d in cands:
        if all(os.access(d / t, os.X_OK) for t in ("ffmpeg", "ffprobe")):
            return d
    return None


FFMPEG_DIR = _ffmpeg_dir()


def _models_root() -> Path:
    """TELA_MODELS, else ~/ComfyUI/models, else tela's own default (same as scripts/env.sh)."""
    env = os.environ.get("TELA_MODELS", "")
    if env:
        return Path(env).expanduser()
    comfy = Path.home() / "ComfyUI/models"
    return comfy if comfy.is_dir() else Path.home() / ".tela/models"


MODELS = _models_root()

# CPU pinning for the helper processes this app starts (upscaling); empty = every core
CPUS = os.environ.get("WORKBENCH_CPUS", "").strip()


def pinned(cmd: list[str]) -> list[str]:
    return ["taskset", "-c", CPUS, *cmd] if CPUS and shutil.which("taskset") else cmd


def child_env() -> dict[str, str]:
    """Environment for heavy helpers: as many OpenMP threads as pinned cores (all cores when not pinned)."""
    env = {**os.environ}
    env.pop("OMP_NUM_THREADS", None)   # run_ui.sh gives the web server 1
    if CPUS:
        n = 0
        for part in CPUS.split(","):
            a, _, b = part.partition("-")
            n += int(b) - int(a) + 1 if b else 1
        env["OMP_NUM_THREADS"] = str(n)
    return env


def container_ok() -> bool:
    """The Apptainer image can stand in for host tools (ffmpeg)."""
    return bool(shutil.which("apptainer")) and SIF.is_file()


# Shown in Settings; its host is also allowed in the Host header (main.py)
PUBLIC_URL = os.environ.get("WORKBENCH_PUBLIC_URL", "").strip()
PORT = int(os.environ.get("WORKBENCH_PORT", "7860") or 7860)


def tela_api_key() -> str:
    """tela_serve.sh writes the key on first start, so read it lazily."""
    env = os.environ.get("TELA_API_KEY", "")
    if env:
        return env
    try:
        return TELA_KEY_FILE.read_text().strip()
    except OSError:
        return ""


# The "local model" provider: an OpenAI-compatible server on this machine (llama-server, Ollama, LM Studio …)
# at LLAMA_URL, or, when LLAMA_ENDPOINT_FILE is set, at the "host port" written in that file
# (a llama-server job whose node changes).
LLAMA_URL = os.environ.get("LLAMA_URL", "http://127.0.0.1:8080/v1").rstrip("/")
LLAMA_ENDPOINT_FILE = Path(os.environ["LLAMA_ENDPOINT_FILE"]).expanduser() if os.environ.get("LLAMA_ENDPOINT_FILE") else None
LLAMA_KEY_FILE = Path(os.environ.get("LLAMA_KEY_FILE", Path.home() / ".config/llama/api_key"))


def _read_json(path: Path) -> dict[str, Any]:
    try:
        return json.loads(path.read_text("utf-8"))
    except (OSError, ValueError):
        return {}


def write_json_atomic(path: Path, data: Any, mode: int = 0o644) -> None:
    tmp = path.with_suffix(path.suffix + ".tmp")
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, mode)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=1)
    os.replace(tmp, path)


# ------------------------------------------------------------------ LLM settings
# Saved providers ("profiles"), one of them active. Each keeps its own address, key, model, temperature
# and output length, so switching between the local llama and an API never loses what was typed.
#   provider "local_llama": host/port from LLAMA_ENDPOINT_FILE, key from LLAMA_KEY_FILE (one such profile)
#   provider "custom":      any OpenAI-compatible endpoint
# load_settings() still returns the flat llm_* keys of the active profile for llm.py.
LOCAL_PROFILE_ID = "local"
PROFILE_DEFAULTS: dict[str, Any] = {"name": "", "provider": "custom", "base_url": "", "api_key": "", "model": "",
                                    "temperature": 0.7, "max_tokens": 12288}


def _host_name(url: str) -> str:
    host = url.split("://", 1)[-1].split("/", 1)[0]
    return host.removeprefix("api.") or "OpenAI 兼容接口"


def _profiles_of(raw: dict[str, Any]) -> tuple[list[dict[str, Any]], str]:
    profiles = [{**PROFILE_DEFAULTS, **p} for p in raw.get("llm_profiles") or [] if isinstance(p, dict) and p.get("id")]
    active = raw.get("llm_active") or ""
    if not profiles:  # older flat file: turn it into profiles
        flat_custom = raw.get("llm_provider") == "custom"
        local = {**PROFILE_DEFAULTS, "id": LOCAL_PROFILE_ID, "name": "本地 llama", "provider": "local_llama"}
        if not flat_custom:
            local.update(model=raw.get("llm_model") or "", temperature=raw.get("llm_temperature", 0.7),
                         max_tokens=raw.get("llm_max_tokens", 12288))
        profiles = [local]
        active = LOCAL_PROFILE_ID
        if raw.get("llm_base_url"):
            pid = "p" + uuid.uuid4().hex[:8]
            profiles.append({**PROFILE_DEFAULTS, "id": pid, "name": _host_name(raw["llm_base_url"]),
                             "base_url": raw["llm_base_url"], "api_key": raw.get("llm_api_key") or "",
                             "model": raw.get("llm_model") or "" if flat_custom else "",
                             "temperature": raw.get("llm_temperature", 0.7) if flat_custom else 0.7,
                             "max_tokens": raw.get("llm_max_tokens", 12288) if flat_custom else 12288})
            if flat_custom:
                active = pid
    if not any(p["provider"] == "local_llama" for p in profiles):
        profiles.insert(0, {**PROFILE_DEFAULTS, "id": LOCAL_PROFILE_ID, "name": "本地 llama", "provider": "local_llama"})
    if active not in {p["id"] for p in profiles}:
        active = profiles[0]["id"]
    return profiles, active


def _store_profiles(profiles: list[dict[str, Any]], active: str) -> None:
    write_json_atomic(SETTINGS_FILE, {"llm_profiles": profiles, "llm_active": active}, 0o600)  # holds API keys


def _load_profiles() -> tuple[list[dict[str, Any]], str]:
    raw = _read_json(SETTINGS_FILE)
    profiles, active = _profiles_of(raw)
    if not raw.get("llm_profiles"):  # first read of an older file: keep the new ids stable
        try:
            _store_profiles(profiles, active)
        except OSError:
            pass
    return profiles, active


def load_settings() -> dict[str, Any]:
    profiles, active = _load_profiles()
    p = next(x for x in profiles if x["id"] == active)
    return {"llm_provider": p["provider"], "llm_base_url": p["base_url"], "llm_api_key": p["api_key"],
            "llm_model": p["model"], "llm_temperature": float(p["temperature"]), "llm_max_tokens": int(p["max_tokens"]),
            "llm_active": active, "llm_name": p["name"]}


def llm_profile(pid: str) -> dict[str, Any] | None:
    profiles, _ = _load_profiles()
    return next((p for p in profiles if p["id"] == pid), None)


def save_llm_profile(data: dict[str, Any], activate: bool = True) -> str:
    """Create (no id) or update a profile; an empty api_key keeps the saved one. Returns its id."""
    profiles, active = _load_profiles()
    pid = data.get("id") or ""
    cur = next((p for p in profiles if p["id"] == pid), None)
    if cur is None:
        if data.get("provider") == "local_llama":
            raise ValueError("本地 llama 只有一个，直接改它就行")
        cur = {**PROFILE_DEFAULTS, "id": "p" + uuid.uuid4().hex[:8]}
        profiles.append(cur)
    keep_key = cur["api_key"]
    for k in ("name", "base_url", "model", "temperature", "max_tokens"):
        if data.get(k) is not None:
            cur[k] = data[k]
    if cur["provider"] == "local_llama":
        cur["base_url"], cur["api_key"] = "", ""
    else:
        cur["base_url"] = (cur["base_url"] or "").strip().rstrip("/")
        cur["api_key"] = "" if data.get("clear_api_key") else (data.get("api_key") or keep_key)
        cur["name"] = (cur["name"] or "").strip() or _host_name(cur["base_url"])
    _store_profiles(profiles, cur["id"] if activate else active)
    return cur["id"]


def activate_llm_profile(pid: str) -> None:
    profiles, _ = _load_profiles()
    if pid not in {p["id"] for p in profiles}:
        raise ValueError("没有这个供应商")
    _store_profiles(profiles, pid)


def delete_llm_profile(pid: str) -> None:
    profiles, active = _load_profiles()
    p = next((x for x in profiles if x["id"] == pid), None)
    if p is None:
        return
    if p["provider"] == "local_llama":
        raise ValueError("本地 llama 不能删除")
    profiles = [x for x in profiles if x["id"] != pid]
    _store_profiles(profiles, active if active != pid else profiles[0]["id"])


def public_settings() -> dict[str, Any]:
    """Profiles safe to send to the browser: keys are never sent, only whether one is saved."""
    profiles, active = _load_profiles()
    return {"active": active,
            "profiles": [{**{k: v for k, v in p.items() if k != "api_key"}, "has_api_key": bool(p["api_key"])}
                         for p in profiles]}


# ------------------------------------------------------------------ engine profile
# tela serve takes the LoRA only at startup (the checkpoint can change per request), so each "slot"
# keeps its own pair:
#   fl2va  — text / image / first-last-frame to video (and pictures without references)
#   ref2va — full reference, motion transfer, the director (and pictures with references)
#   image  — pictures; checkpoint "" = follow the two video slots, or a native MiniMax-H3-Image
# Both video slots on the 10Eros hybrid = one model for everything; split = MiniMax's own layout.
# The video slots may also stack any number of extra (style) LoRAs, each with its own strength.
# Viggle Remake (video swap / edit) uses fixed checkpoints without LoRA (see engine.py).
ENGINE_SLOTS = ("fl2va", "ref2va", "image")
DEFAULT_CHECKPOINT = "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors"
LOADED_FILE = VAR / "engine_loaded.json"


def _styles(raw: Any) -> list[dict[str, Any]]:
    """Extra LoRAs stacked on top of the slot's own LoRA: [{"file", "strength"}], in load order."""
    out = []
    for d in raw if isinstance(raw, list) else []:
        try:
            if d.get("file"):
                out.append({"file": str(d["file"]), "strength": round(float(d.get("strength", 1.0)), 3)})
        except (AttributeError, TypeError, ValueError):
            continue
    return out


MAX_STEPS = 100


def _steps(raw: Any) -> int | None:
    """A slot's own step count; None = the one the model family calls for (engine.sampling_for)."""
    try:
        n = int(raw)
    except (TypeError, ValueError):
        return None
    return n if 1 <= n <= MAX_STEPS else None


def load_engine() -> dict[str, dict[str, Any]]:
    raw = _read_json(ENGINE_FILE)
    if "checkpoint" in raw:  # older single-model file: the same pair in both video slots
        raw = {s: {"checkpoint": raw["checkpoint"], "lora": raw.get("lora") or "none"} for s in ("fl2va", "ref2va")}
    out = {}
    for s in ENGINE_SLOTS:
        d = raw.get(s) or {}
        default = "" if s == "image" else DEFAULT_CHECKPOINT
        out[s] = {"checkpoint": d.get("checkpoint", default) if s == "image" else (d.get("checkpoint") or default),
                  "lora": "none" if s == "image" else (d.get("lora") or "none"),
                  # the image slot's style LoRAs only apply to the native image model
                  "styles": _styles(d.get("styles")) if s != "image" or d.get("checkpoint") else [],
                  "steps": _steps(d.get("steps"))}
    return out


def save_engine(slots: dict[str, dict[str, Any]]) -> dict[str, dict[str, Any]]:
    merged = load_engine()
    for s in ENGINE_SLOTS:
        if slots.get(s) is not None:
            merged[s] = {"checkpoint": slots[s]["checkpoint"], "lora": slots[s].get("lora") or "none",
                         "styles": _styles(slots[s].get("styles")) if s != "image" or slots[s]["checkpoint"] else [],
                         "steps": _steps(slots[s].get("steps"))}
    write_json_atomic(ENGINE_FILE, merged)
    return merged


def loaded_engine() -> dict[str, Any]:
    """What tela serve currently runs (slot, checkpoint, lora, styles): written by scripts/tela_serve.sh at start
    and by engine.py when a request switches the checkpoint."""
    return _read_json(LOADED_FILE)


def set_loaded(data: dict[str, str]) -> None:
    write_json_atomic(LOADED_FILE, data)
