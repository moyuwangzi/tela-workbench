"""Thin async client for `tela serve` (OpenAI-compatible /v1/* API)."""
from __future__ import annotations

import asyncio
from pathlib import Path
from typing import Any, Callable

import httpx

from . import config


class TelaError(RuntimeError):
    pass


class Cancelled(RuntimeError):
    pass


def _client(timeout: float) -> httpx.AsyncClient:
    key = config.tela_api_key()
    headers = {"Authorization": f"Bearer {key}"} if key else {}
    return httpx.AsyncClient(base_url=config.TELA_URL, headers=headers, timeout=timeout)


def _raise(r: httpx.Response) -> None:
    if r.is_success:
        return
    try:
        err = r.json().get("error", {})
        msg = err.get("message") or str(err)
    except Exception:  # noqa: BLE001 - non-JSON error body
        msg = r.text[:500]
    raise TelaError(f"tela {r.status_code}: {msg}")


async def health() -> dict[str, Any]:
    async with _client(4) as c:
        r = await c.get("/health")
        _raise(r)
        return r.json()


async def free_vram() -> dict[str, Any]:
    async with _client(60) as c:
        r = await c.post("/free")
        _raise(r)
        return r.json() if r.content else {}


async def generate_image(payload: dict[str, Any], out_path: Path,
                         should_cancel: Callable[[], bool] | None = None) -> dict[str, Any]:
    """Synchronous on the tela side; can take minutes on a cold start."""
    body = dict(payload, response_format="url", output_format="png")
    async with _client(1800) as c:
        r = await c.post("/v1/images/generations", json=body)
        _raise(r)
        res = r.json()
        url = ((res.get("data") or [{}])[0]).get("url")
        if not url:
            raise TelaError(f"tela 没有返回图片地址：{str(res)[:300]}")
        rc = await c.get(url)  # absolute or relative URL both work
        _raise(rc)
        out_path.write_bytes(rc.content)
        return res


async def generate_video(
    payload: dict[str, Any],
    out_path: Path,
    on_progress: Callable[[float, dict[str, Any]], None] | None = None,
    should_cancel: Callable[[], bool] | None = None,
) -> dict[str, Any]:
    async with _client(60) as c:
        r = await c.post("/v1/videos", json=payload)
        _raise(r)
        job = r.json()
        vid = job["id"]
        try:
            while True:
                await asyncio.sleep(1.5)
                if should_cancel and should_cancel():
                    raise Cancelled()
                r = await c.get(f"/v1/videos/{vid}")
                _raise(r)
                job = r.json()
                if on_progress:
                    on_progress(float(job.get("progress") or 0), job)
                if job.get("status") == "completed":
                    break
                if job.get("status") == "failed":
                    err = job.get("error")
                    if isinstance(err, dict):
                        err = err.get("message") or err
                    raise TelaError(f"tela 渲染失败：{err}")
            async with c.stream("GET", f"/v1/videos/{vid}/content", timeout=600) as rs:
                if not rs.is_success:
                    await rs.aread()
                    _raise(rs)
                with out_path.open("wb") as f:
                    async for chunk in rs.aiter_bytes():
                        f.write(chunk)
        finally:
            try:  # frees tela's temp mp4, and cancels the render if it is still running
                await c.delete(f"/v1/videos/{vid}")
            except httpx.HTTPError:
                pass
        return job
