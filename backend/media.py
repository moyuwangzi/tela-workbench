"""Media helpers. ffmpeg/ffprobe run from the host when config.FFMPEG_DIR has them, else from the tela image."""
from __future__ import annotations

import asyncio
import json
import math
import re
import subprocess
from pathlib import Path
from typing import Any

from PIL import Image

from . import config

FPS = 24
IMAGE_EXT = {".png", ".jpg", ".jpeg", ".webp"}
VIDEO_EXT = {".mp4", ".mov", ".webm", ".mkv", ".m4v"}
AUDIO_EXT = {".wav", ".mp3", ".flac", ".ogg", ".m4a", ".aac"}


class MediaError(RuntimeError):
    pass


def kind_of(path: Path) -> str | None:
    ext = path.suffix.lower()
    if ext in IMAGE_EXT:
        return "image"
    if ext in VIDEO_EXT:
        return "video"
    if ext in AUDIO_EXT:
        return "audio"
    return None


def _cmd(tool: str) -> list[str]:
    """How to start ffmpeg / ffprobe: directly when the host has them, else inside the tela image."""
    if config.FFMPEG_DIR is not None:
        return [str(config.FFMPEG_DIR / tool)]
    if config.container_ok():
        return ["apptainer", "exec", str(config.SIF), tool]
    raise MediaError("找不到 ffmpeg 和 ffprobe：请先安装 ffmpeg，或在 local.env 里用 TELA_FFMPEG_DIR 指定它们所在的文件夹")


def _run_tool(tool: str, *args: str, timeout: float = 600) -> str:
    p = subprocess.run([*_cmd(tool), *args], capture_output=True, text=True, timeout=timeout)
    if p.returncode != 0:
        tail = (p.stderr or p.stdout).strip().splitlines()[-6:]
        raise MediaError(f"{tool} 失败：" + " | ".join(tail))
    return p.stdout


def ffmpeg(*args: str, timeout: float = 600) -> None:
    _run_tool("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", *args, timeout=timeout)


async def run(fn, *args, **kw):
    """Run a blocking helper without stalling the event loop."""
    return await asyncio.to_thread(fn, *args, **kw)


# ------------------------------------------------------------------ inspection
def probe(path: Path) -> dict[str, Any]:
    kind = kind_of(path)
    if kind == "image":
        with Image.open(path) as im:
            return {"kind": "image", "width": im.width, "height": im.height}
    out = _run_tool("ffprobe", "-v", "error", "-print_format", "json",
                     "-show_streams", "-show_format", str(path), timeout=60)
    data = json.loads(out)
    info: dict[str, Any] = {"kind": kind, "duration": float(data.get("format", {}).get("duration") or 0)}
    for s in data.get("streams", []):
        if s.get("codec_type") == "video" and "width" not in info:
            info.update(width=s.get("width"), height=s.get("height"))
            num, _, den = (s.get("avg_frame_rate") or "0/1").partition("/")
            info["fps"] = round(float(num) / float(den or 1), 3) if float(den or 1) else 0
        if s.get("codec_type") == "audio":
            info["has_audio"] = True
    info.setdefault("has_audio", False)
    if kind == "video" and "width" not in info:
        raise MediaError("这个文件里没有视频画面")
    return info


def scene_cuts(path: Path, limit: float = 60.0, threshold: float = 0.4) -> list[float]:
    """Timestamps (s) of hard cuts in the first `limit` seconds. Motion transfer wants one continuous take."""
    cmd = [*_cmd("ffmpeg"), "-hide_banner", "-nostats", "-t", str(limit), "-i", str(path),
           "-an", "-vf", f"scale=160:-2,select='gt(scene,{threshold})',showinfo", "-f", "null", "-"]
    p = subprocess.run(cmd, capture_output=True, text=True, timeout=180)
    cuts = [float(m) for m in re.findall(r"pts_time:([0-9.]+)", p.stderr)]
    return [round(c, 2) for c in cuts if c > 0.15]


# ------------------------------------------------------------------ frame grid
def frames_for(seconds: float) -> int:
    """Smallest H3-legal frame count (17k+5 at 24 fps) covering `seconds`."""
    return max(1, math.ceil((seconds * FPS - 5) / 17)) * 17 + 5


def frames_within(seconds: float) -> int:
    """Largest H3-legal frame count that does not exceed `seconds`."""
    return max(1, math.floor((seconds * FPS - 5) / 17)) * 17 + 5


def size_for(aspect_w: float, aspect_h: float, megapixels: float,
             max_side: int | None = None) -> tuple[int, int]:
    """WxH in multiples of 32 near the pixel budget, picking the rounding that keeps the aspect ratio
    closest (independent rounding turned 9:16 at 0.57 MP into 576x992, a 3 % squash)."""
    w = math.sqrt(megapixels * 1e6 * aspect_w / aspect_h)
    h = w * aspect_h / aspect_w
    if max_side and max(w, h) > max_side:
        k = max_side / max(w, h)
        w, h = w * k, h * k
    ratio, area = aspect_w / aspect_h, w * h
    cands = [(cw, ch) for cw in {max(256, math.floor(w / 32) * 32), max(256, math.ceil(w / 32) * 32)}
             for ch in {max(256, math.floor(h / 32) * 32), max(256, math.ceil(h / 32) * 32)}
             if not max_side or max(cw, ch) <= max_side] or [(max(256, round(w / 32) * 32), max(256, round(h / 32) * 32))]
    return min(cands, key=lambda c: abs(math.log(c[0] / c[1] / ratio)) + 0.3 * abs(math.log(c[0] * c[1] / area)))


# ------------------------------------------------------------------ derived files
def poster(video: Path, out: Path, at: float = 0.6) -> Path:
    ffmpeg("-ss", f"{at:.2f}", "-i", str(video), "-frames:v", "1",
           "-vf", "scale='min(720,iw)':-2", "-q:v", "4", str(out), timeout=60)
    return out


def frame_at(video: Path, at: float, out: Path) -> Path:
    ffmpeg("-ss", f"{max(0.0, at):.3f}", "-i", str(video), "-frames:v", "1", str(out), timeout=60)
    return out


def last_frame(video: Path, out: Path) -> Path:
    ffmpeg("-sseof", "-0.2", "-i", str(video), "-update", "1", "-frames:v", "1", str(out), timeout=60)
    return out


def contact_sheet(video: Path, out: Path, cols: int = 6, start: float = 0.0,
                  seconds: float | None = None) -> Path:
    """A strip of evenly spaced frames (of the part from `start`), used to show a video to the LLM."""
    info = probe(video)
    dur = max(0.1, min(seconds or info["duration"], info["duration"] - start))
    n = max(1, int(dur * (info.get("fps") or FPS)))
    step = max(1, n // cols)
    ffmpeg("-ss", f"{start:.3f}", "-t", f"{dur:.3f}", "-i", str(video), "-vf",
           f"select='not(mod(n\\,{step}))',scale=240:-2,tile={cols}x1",
           "-frames:v", "1", str(out), timeout=120)
    return out


def trim(video: Path, start: float, frames: int, out: Path) -> Path:
    """Cut `frames` frames at 24 fps from `start`, keeping the soundtrack in sync."""
    dur = frames / FPS
    ffmpeg("-ss", f"{start:.3f}", "-i", str(video), "-t", f"{dur:.4f}",
           "-vf", f"fps={FPS}", "-frames:v", str(frames),
           "-c:v", "libx264", "-preset", "veryfast", "-crf", "16", "-pix_fmt", "yuv420p",
           "-c:a", "aac", "-b:a", "192k", str(out))
    return out


def cut(video: Path, start: float, end: float, out: Path) -> Path:
    """The part of a video between two times, re-encoded at 24 fps with its sound."""
    ffmpeg("-ss", f"{start:.3f}", "-i", str(video), "-t", f"{max(0.04, end - start):.4f}", "-vf", f"fps={FPS}",
           "-c:v", "libx264", "-preset", "veryfast", "-crf", "16", "-pix_fmt", "yuv420p",
           "-c:a", "aac", "-b:a", "192k", str(out))
    return out


def tail_clip(video: Path, frames: int, out: Path) -> float:
    """The last `frames` frames (24 fps) of a video, for tela --extend. Returns where they start.
    Starts a hair early so a duration that rounds down still yields every frame."""
    start = max(0.0, probe(video)["duration"] - frames / FPS - 0.05)
    trim(video, start, frames, out)
    return start


def frame_count(video: Path) -> int:
    """How many video frames a file really has (the container's count, else counted by decoding)."""
    def ask(*extra: str) -> str:
        out = _run_tool("ffprobe", "-v", "error", "-select_streams", "v:0", *extra, "-of", "default=nw=1:nk=1",
                        str(video)).strip()
        return out.splitlines()[0] if out else ""
    n = ask("-show_entries", "stream=nb_frames")
    if not n.isdigit():
        n = ask("-count_frames", "-show_entries", "stream=nb_read_frames")
    return int(n) if n.isdigit() else 0


def pad_clip(video: Path, start: float, seconds: float, frames: int, out: Path) -> Path:
    """`frames` frames at 24 fps from `start` (silent): past the end of the part the last frame is held.
    tela --dub writes sound for whole 17k+5 frame blocks, so the clip it reads is padded up to one."""
    ffmpeg("-ss", f"{start:.3f}", "-t", f"{seconds:.4f}", "-i", str(video),
           "-vf", f"fps={FPS},tpad=stop_mode=clone:stop={frames}", "-frames:v", str(frames),
           "-c:v", "libx264", "-preset", "veryfast", "-crf", "16", "-pix_fmt", "yuv420p", "-an", str(out))
    return out


def edges(video: Path, out: Path) -> Path:
    """Canny-style edge video (white lines on black) for ControlNet."""
    ffmpeg("-i", str(video), "-vf", "edgedetect=low=0.08:high=0.25,format=yuv420p", "-an",
           "-c:v", "libx264", "-preset", "veryfast", "-crf", "16", str(out))
    return out


def tela_meta(path: Path) -> dict[str, Any] | None:
    """The render settings tela embeds in what it writes (--metadata embed): a PNG text chunk "tela",
    or the MP4 "comment" tag. None when the file carries none."""
    try:
        if kind_of(path) == "image":
            with Image.open(path) as im:
                raw = im.info.get("tela")
        elif kind_of(path) == "video":
            out = _run_tool("ffprobe", "-v", "error", "-print_format", "json", "-show_entries", "format_tags=comment",
                            str(path), timeout=30)
            raw = (json.loads(out).get("format") or {}).get("tags", {}).get("comment")
        else:
            return None
        meta = json.loads(raw) if raw else None
    except (OSError, ValueError, MediaError):
        return None
    return meta if isinstance(meta, dict) and "tela_version" in meta else None


def tela_params(meta: dict[str, Any]) -> dict[str, Any]:
    """What the create page can take from a tela RenderSpec: the prompt, seed and sampling, the clip length,
    the frame shape, and a best guess at the recipe. CLI flags ride in "options" as key=value. Input files
    (refs, -i, first/last frame) lived on the machine that rendered it, so they are listed, not carried over."""
    opts = [o for o in meta.get("options") or [] if isinstance(o, str)]
    kv: dict[str, list[str]] = {}
    for o in opts:
        k, _, v = o.partition("=")
        kv.setdefault(k, []).append(v)
    first = lambda k: (kv.get(k) or [None])[0]  # noqa: E731
    def num(v: Any, kind: type) -> Any:
        try:
            return kind(v) if v not in (None, "") else None
        except (TypeError, ValueError):
            return None
    frames = int(meta.get("frames") or 0)
    w, h = int(meta.get("width") or 0), int(meta.get("height") or 0)
    if not (w and h) and "x" in str(meta.get("size") or ""):
        w, h = (int(v) for v in str(meta["size"]).split("x")[:2])
    refs = [str(r) for r in meta.get("refs") or []]
    inputs = refs + [v for k in ("input", "first-frame", "last-frame", "extend", "dub", "control") for v in kv.get(k, [])]
    if kv.get("upscaler") and not meta.get("prompt"):
        recipe = None   # an upscale-only file: nothing to re-render
    elif frames <= 1:
        recipe = "imgedit" if refs or kv.get("input") else "image"
    elif kv.get("extend"):
        recipe = "extend"
    elif kv.get("last-frame"):
        recipe = "fl2v"
    elif refs:
        recipe = "ref"
    elif kv.get("input") or kv.get("first-frame"):
        recipe = "i2v"
    else:
        recipe = "t2v"
    shown = [o for o in opts if o.partition("=")[0] not in ("checkpoint", "steps", "preview", "prompt-neg", "lora", "seed", "cfg")]
    return {
        "recipe": recipe, "prompt": str(meta.get("prompt") or ""),
        "negative": str(meta.get("prompt_neg") or first("prompt-neg") or ""),
        "seed": meta.get("seed") if isinstance(meta.get("seed"), int) and meta["seed"] >= 0 else None,
        "steps": num(meta.get("steps") or first("steps"), int),
        "cfg": num(meta.get("cfg"), float),
        "seconds": round(frames / FPS, 2) if frames > 1 else None,
        "width": w or None, "height": h or None,
        "model": str(meta.get("model") or first("checkpoint") or ""),
        "loras": [v.rsplit("/", 1)[-1] for v in kv.get("lora", [])][:8],
        "inputs": inputs, "options": shown[:20], "version": str(meta.get("tela_version") or ""),
    }


def copy_audio(video_no_audio: Path, audio_src: Path, out: Path) -> Path:
    """Put audio_src's sound under a video. The picture decides the length: every frame is copied as it is, and
    the sound is padded with silence or cut to the video's duration. (Not `-shortest`: H3's sound often ends a
    hair before the picture, and some ffmpeg builds then end the video a few frames before the sound does.)"""
    if not probe(audio_src).get("has_audio"):
        ffmpeg("-i", str(video_no_audio), "-map", "0:v:0", "-c:v", "copy", str(out))
        return out
    frames = frame_count(video_no_audio)
    dur = frames / FPS if frames else float(probe(video_no_audio).get("duration") or 0)
    ffmpeg("-i", str(video_no_audio), "-i", str(audio_src), "-map", "0:v:0", "-map", "1:a:0",
           "-c:v", "copy", "-af", f"apad=whole_dur={dur:.6f},atrim=end={dur:.6f}",
           "-c:a", "aac", "-b:a", "192k", str(out))
    return out


def assemble(clips: list[Path], out: Path, width: int, height: int,
             music: Path | None = None, music_volume: float = 0.3, fade: float = 0.0) -> Path:
    """Concatenate clips (each scaled/padded to WxH at 24 fps) and lay an optional music bed."""
    if not clips:
        raise MediaError("没有可以合成的镜头")
    args: list[str] = []
    filters: list[str] = []
    durations = []
    for i, c in enumerate(clips):
        info = probe(c)
        durations.append(info["duration"])
        args += ["-i", str(c)]
        filters.append(
            f"[{i}:v]scale={width}:{height}:force_original_aspect_ratio=decrease,"
            f"pad={width}:{height}:(ow-iw)/2:(oh-ih)/2,setsar=1,fps={FPS},format=yuv420p[v{i}]")
        if info.get("has_audio"):
            filters.append(f"[{i}:a]aresample=48000,aformat=channel_layouts=stereo,"
                           f"apad,atrim=0:{info['duration']:.4f}[a{i}]")
        else:
            filters.append(f"anullsrc=r=48000:cl=stereo,atrim=0:{info['duration']:.4f}[a{i}]")
    n = len(clips)
    filters.append("".join(f"[v{i}][a{i}]" for i in range(n)) + f"concat=n={n}:v=1:a=1[vc][ac]")
    total = sum(durations)
    if music is not None:
        args += ["-i", str(music)]
        filters.append(f"[{n}:a]aresample=48000,aformat=channel_layouts=stereo,volume={music_volume:.2f},"
                       f"atrim=0:{total:.3f},afade=t=out:st={max(0.0, total - 1.5):.3f}:d=1.5[m]")
        filters.append("[ac][m]amix=inputs=2:duration=first:normalize=0[af]")
        amap = "[af]"
    else:
        amap = "[ac]"
    vmap = "[vc]"
    if fade > 0:
        filters.append(f"[vc]fade=t=in:st=0:d={fade},fade=t=out:st={max(0.0, total - fade):.3f}:d={fade}[vf]")
        vmap = "[vf]"
    ffmpeg(*args, "-filter_complex", ";".join(filters), "-map", vmap, "-map", amap,
           "-c:v", "libx264", "-preset", "medium", "-crf", "17", "-pix_fmt", "yuv420p",
           "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", str(out), timeout=1800)
    return out


# The factors the upscale menu offers, and how big a result may get (long side, pixels)
SCALES = (1.5, 2.0, 3.0, 4.0)
MAX_SIDE = {"video": 4096, "image": 8192}   # past 4K many players refuse a video

# tela's own upscalers (run with `tela render -i … --upscaler <spec>`), best first.
#   id: (weights to look for in diffusion_models/, label, text, how a factor becomes the tela spec)
# SeedVR2 restores at any size; RelayVSR has one set of weights per factor (relayvsr_x2 / relayvsr_x4).
TELA_UPSCALERS = {
    "tela:seedvr2-7b": ({"*": "seedvr2_7b"}, "SeedVR2 7B", "细节和皮肤纹理最好，也最慢", "seedvr2-7b:x{s}"),
    "tela:seedvr2": ({"*": "seedvr2_3b"}, "SeedVR2 3B", "补出真实细节，效果好，4 秒视频约 2 分钟", "seedvr2:x{s}"),
    "tela:relayvsr": ({2.0: "relayvsr_x2", 4.0: "relayvsr_x4"}, "RelayVSR", "快，4 秒视频不到 1 分钟，细节一般",
                      "relayvsr-x{s}"),
}


def _fmt(s: float) -> str:
    return f"{s:g}"


def _tela_scales(files: dict) -> list[float]:
    dm = config.MODELS / "diffusion_models"
    if not dm.is_dir():
        return []
    have = {k for k, prefix in files.items() if any(dm.glob(prefix + "*.safetensors"))}
    return list(SCALES) if "*" in have else [s for s in SCALES if s in have]


def native_scale(name: str) -> int | None:
    """An ESRGAN-style model's own factor, read from its file name (2x-…, …_x4, 4xNomos…)."""
    m = re.search(r"(?<![0-9a-z])([1-8])x(?![0-9])|(?<![0-9a-z])x([1-8])(?![0-9])", Path(name).name.lower())
    return int(m.group(1) or m.group(2)) if m else None


def upscalers() -> list[str]:
    """Available upscalers, best first: tela's SeedVR2 / RelayVSR, then ComfyUI upscale_models (spandrel)."""
    out = [key for key, (files, *_rest) in TELA_UPSCALERS.items() if _tela_scales(files)]
    root = config.MODELS / "upscale_models"
    if root.is_dir():
        out += sorted(str(f.relative_to(root)) for f in root.rglob("*")
                      if f.suffix in (".safetensors", ".pth", ".pt") and f.stat().st_size > 0)
    return out


def upscaler_info(name: str) -> dict[str, Any]:
    if name in TELA_UPSCALERS:
        files, label, text, _ = TELA_UPSCALERS[name]
        return {"id": name, "label": label, "text": text, "scales": _tela_scales(files)}
    # a model of its own factor: it can also stop short of it (the result is scaled down), never go past
    native = native_scale(name)
    return {"id": name, "label": name.rsplit(".", 1)[0], "text": "放大模型逐帧放大，画面不变，约 1 分钟",
            "scales": [s for s in SCALES if s <= (native or 4)], "native": native}


def tela_upscaler_spec(name: str, scale: float) -> str:
    return TELA_UPSCALERS[name][3].format(s=_fmt(scale))


def upscale_target(width: int, height: int, scale: float) -> tuple[int, int]:
    """The size an upscale gives (even edges, as the encoders want)."""
    w, h = round(width * scale), round(height * scale)
    return w - w % 2, h - h % 2
