#!/usr/bin/env python3
"""Upscale an image or video with a ComfyUI upscale model (ESRGAN / RCAN / ... via spandrel).

Runs as its own process so CUDA memory is returned the moment it finishes.
Video: decoded and re-encoded with PyAV (libx264, CRF 16); the audio stream is copied untouched.
Prints JSON progress lines ({"progress": 0..100}) and a final {"done": ...} line on stdout.

usage: upscale.py <model.safetensors> <input> <output> [--scale F] [--max-side N]
--scale asks for a factor up to the model's own (2x model → 1.5x or 2x); the result is scaled down to it.
"""
from __future__ import annotations

import argparse
import json
import sys
from fractions import Fraction

import av
import numpy as np
import torch
from spandrel import ImageModelDescriptor, ModelLoader


def say(**kw) -> None:
    print(json.dumps(kw), flush=True)


def load(path: str) -> tuple[ImageModelDescriptor, bool]:
    desc = ModelLoader().load_from_file(path)
    if not isinstance(desc, ImageModelDescriptor):
        raise SystemExit("这个文件不是图像放大模型")
    desc.cuda().eval()
    half = desc.supports_half
    if half:
        desc.model.half()
    return desc, half


@torch.inference_mode()
def run(desc: ImageModelDescriptor, half: bool, frames: list[np.ndarray], out_size: tuple[int, int] | None) -> list[np.ndarray]:
    x = torch.from_numpy(np.stack(frames)).cuda().permute(0, 3, 1, 2)
    x = (x.half() if half else x.float()) / 255.0
    y = desc(x).clamp_(0, 1)
    if out_size and (y.shape[3], y.shape[2]) != out_size:
        y = torch.nn.functional.interpolate(y.float(), size=(out_size[1], out_size[0]), mode="bicubic",
                                            antialias=True).clamp_(0, 1)
    return list((y.permute(0, 2, 3, 1) * 255).round().byte().cpu().numpy())


def target(w: int, h: int, scale: int, max_side: int, want: float = 0) -> tuple[int, int] | None:
    if want and want > scale + 1e-6:
        raise SystemExit(f"这个放大模型只能放大 {scale} 倍，选小一点的倍数")
    tw, th = (round(w * want), round(h * want)) if want else (w * scale, h * scale)
    if max_side and max(tw, th) > max_side:
        f = max_side / max(tw, th)
        tw, th = int(tw * f), int(th * f)
    tw, th = tw - tw % 2, th - th % 2  # yuv420 needs even sizes
    return (tw, th) if (tw, th) != (w * scale, h * scale) else None


def image(desc, half, src: str, dst: str, max_side: int, want: float = 0) -> None:
    from PIL import Image
    im = np.asarray(Image.open(src).convert("RGB"))
    h, w = im.shape[:2]
    out = run(desc, half, [im], target(w, h, desc.scale, max_side, want))[0]
    Image.fromarray(out).save(dst)
    say(done=dst, width=out.shape[1], height=out.shape[0])


def video(desc, half, src: str, dst: str, max_side: int, want: float = 0, batch: int = 4) -> None:
    inp = av.open(src)
    vin = inp.streams.video[0]
    ain = inp.streams.audio[0] if inp.streams.audio else None
    total = vin.frames or 0
    rate = vin.average_rate or Fraction(24)
    w, h = vin.codec_context.width, vin.codec_context.height
    size = target(w, h, desc.scale, max_side, want)
    ow, oh = size or (w * desc.scale, h * desc.scale)

    out = av.open(dst, "w")
    vout = out.add_stream("libx264", rate=rate)
    vout.width, vout.height, vout.pix_fmt = ow, oh, "yuv420p"
    vout.options = {"crf": "16", "preset": "medium"}
    vout.codec_context.thread_count = 4
    aout = out.add_stream_from_template(ain) if ain else None

    done = 0
    pending: list[np.ndarray] = []

    def flush() -> None:
        nonlocal done
        for arr in run(desc, half, pending, size):
            for pkt in vout.encode(av.VideoFrame.from_ndarray(arr, format="rgb24")):
                out.mux(pkt)
        done += len(pending)
        pending.clear()
        if total:
            say(progress=round(100 * done / total, 1))

    for frame in inp.decode(vin):
        pending.append(frame.to_ndarray(format="rgb24"))
        if len(pending) == batch:
            flush()
    if pending:
        flush()
    for pkt in vout.encode():
        out.mux(pkt)
    if aout is not None:
        inp.seek(0)
        for pkt in inp.demux(ain):
            if pkt.dts is None:
                continue
            pkt.stream = aout
            out.mux(pkt)
    out.close()
    inp.close()
    say(done=dst, width=ow, height=oh, frames=done)


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("model")
    ap.add_argument("input")
    ap.add_argument("output")
    ap.add_argument("--max-side", type=int, default=0, help="cap the longer side (0 = model scale as is)")
    ap.add_argument("--scale", type=float, default=0, help="factor up to the model's own (0 = the model's)")
    a = ap.parse_args()
    torch.set_num_threads(4)
    desc, half = load(a.model)
    if a.input.lower().endswith((".png", ".jpg", ".jpeg", ".webp")):
        image(desc, half, a.input, a.output, a.max_side, a.scale)
    else:
        video(desc, half, a.input, a.output, a.max_side, a.scale)


if __name__ == "__main__":
    try:
        main()
    except SystemExit as exc:
        if isinstance(exc.code, str):
            say(error=exc.code)
            sys.exit(1)
        raise
    except Exception as exc:  # noqa: BLE001
        say(error=f"{type(exc).__name__}: {exc}")
        sys.exit(1)
