"""OpenAI-compatible chat client (local llama-server or any external API)."""
from __future__ import annotations

import base64
import io
import re
from pathlib import Path
from typing import Any

import httpx
from PIL import Image

from . import config


class LLMError(RuntimeError):
    pass


def local_endpoint() -> tuple[str, str]:
    """(base_url, key) of the local model server: LLAMA_ENDPOINT_FILE when set, else LLAMA_URL."""
    key = config.LLAMA_KEY_FILE.read_text().strip() if config.LLAMA_KEY_FILE.is_file() else ""
    if config.LLAMA_ENDPOINT_FILE is None:
        return config.LLAMA_URL, key
    try:
        host, port = config.LLAMA_ENDPOINT_FILE.read_text().split()[:2]
    except (OSError, ValueError) as exc:
        raise LLMError(
            f"无法读取本地 llama 地址 {config.LLAMA_ENDPOINT_FILE}（llama 作业没在运行？）"
        ) from exc
    return f"http://{host}:{port}/v1", key


def resolve_endpoint() -> tuple[str, str, str]:
    """Return (base_url, api_key, model) for the active provider."""
    s = config.load_settings()
    if s["llm_provider"] == "local_llama":
        base, key = local_endpoint()
        return base, key, s.get("llm_model") or ""
    base = (s.get("llm_base_url") or "").rstrip("/")
    if not base:
        raise LLMError("未配置 LLM：请在设置里填写接口地址")
    return base, s.get("llm_api_key") or "", s.get("llm_model") or ""


async def list_models(base: str, key: str, timeout: float = 10) -> list[str]:
    """Model ids the endpoint offers (GET {base}/models)."""
    headers = {"Authorization": f"Bearer {key}"} if key else {}
    try:
        async with httpx.AsyncClient(timeout=timeout) as c:
            r = await c.get(f"{base.rstrip('/')}/models", headers=headers)
    except httpx.HTTPError as exc:
        raise LLMError(f"连不上 {base}：{exc}") from exc
    if r.status_code in (401, 403):
        raise LLMError("API key 不对或没有权限（HTTP %d）" % r.status_code)
    if not r.is_success:
        raise LLMError(f"获取模型列表失败：HTTP {r.status_code} {r.text[:200]}")
    try:
        data = r.json()
    except ValueError as exc:
        raise LLMError("接口返回的不是 JSON，地址是不是少了 /v1？") from exc
    rows = data.get("data") if isinstance(data, dict) else data
    ids = [m.get("id") or m.get("name") for m in rows or [] if isinstance(m, dict)]
    return sorted({i for i in ids if i})


def image_to_data_uri(path: Path, max_side: int = 1024) -> str:
    """Downscale before sending: the LLM only needs to see the content, not every pixel."""
    with Image.open(path) as im:
        im = im.convert("RGB")
        im.thumbnail((max_side, max_side))
        buf = io.BytesIO()
        im.save(buf, "JPEG", quality=88)
    return "data:image/jpeg;base64," + base64.b64encode(buf.getvalue()).decode()


_THINK = re.compile(r"<think>.*?</think>", re.S)


async def chat(
    system: str,
    user_text: str,
    images: list[Path] | None = None,
    temperature: float | None = None,
    max_tokens: int | None = None,
) -> str:
    return await chat_parts(system, [*(images or []), user_text], temperature, max_tokens)


async def chat_parts(
    system: str | None,
    parts: list[str | Path],
    temperature: float | None = None,
    max_tokens: int | None = None,
) -> str:
    """One user message made of text and pictures in the given order (a Path is a picture).
    Interleaving matters for prompts that put a label right before each picture."""
    base, key, model = resolve_endpoint()
    s = config.load_settings()
    content: Any
    if all(isinstance(x, str) for x in parts):
        content = "\n\n".join(parts)  # type: ignore[arg-type]
    else:
        content = [{"type": "image_url", "image_url": {"url": image_to_data_uri(x)}} if isinstance(x, Path)
                   else {"type": "text", "text": x} for x in parts]
    messages: list[dict[str, Any]] = [{"role": "system", "content": system}] if system else []
    messages.append({"role": "user", "content": content})
    body: dict[str, Any] = {
        "messages": messages,
        "temperature": s["llm_temperature"] if temperature is None else temperature,
        "max_tokens": s["llm_max_tokens"] if max_tokens is None else max_tokens,
    }
    if model:
        body["model"] = model
    headers = {"Authorization": f"Bearer {key}"} if key else {}
    async with httpx.AsyncClient(timeout=600) as c:
        r = await c.post(f"{base}/chat/completions", json=body, headers=headers)
    if not r.is_success:
        raise LLMError(f"LLM HTTP {r.status_code}: {r.text[:500]}")
    try:
        choice = r.json()["choices"][0]
        text = choice["message"].get("content") or ""
    except (KeyError, IndexError, ValueError) as exc:
        raise LLMError(f"LLM 返回格式异常：{r.text[:300]}") from exc
    text = _THINK.sub("", text).strip()
    if not text and choice.get("finish_reason") == "length":
        raise LLMError("AI 的思考过程用完了输出长度上限，正文没写出来：在设置里把「最大输出长度」调大")
    return text


async def status() -> dict[str, Any]:
    try:
        base, key, model = resolve_endpoint()
    except LLMError as exc:
        return {"ok": False, "error": str(exc)}
    try:
        ids = await list_models(base, key, timeout=5)
        return {"ok": True, "base_url": base, "model": model or (ids[0] if ids else ""), "error": ""}
    except LLMError as exc:
        return {"ok": False, "base_url": base, "error": str(exc)}
