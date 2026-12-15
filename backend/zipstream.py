"""Stream a zip of existing files without writing it anywhere (home quota): entries are stored, not
compressed (video and pictures are already compressed), and bytes go out as they are read."""
from __future__ import annotations

import re
import time
import zipfile
from pathlib import Path
from typing import Iterator
from urllib.parse import quote


class _Sink:
    """A write-only, non-seekable file: zipfile then writes data descriptors and we drain as we go."""

    def __init__(self) -> None:
        self.buf = bytearray()
        self.pos = 0

    def write(self, b: bytes) -> int:
        self.buf += b
        self.pos += len(b)
        return len(b)

    def tell(self) -> int:
        return self.pos

    def flush(self) -> None:
        pass

    def take(self) -> bytes:
        out = bytes(self.buf)
        self.buf.clear()
        return out


def safe_name(name: str, fallback: str) -> str:
    name = re.sub(r'[\\/:*?"<>|\x00-\x1f]+', "_", name).strip(" .")
    return name[:80] or fallback


def unique(names: list[str]) -> list[str]:
    """Give clashing entry names a (2), (3)… so no file overwrites another on unzip."""
    seen: dict[str, int] = {}
    out = []
    for n in names:
        key = n.lower()
        if key in seen:
            seen[key] += 1
            stem, dot, ext = n.rpartition(".")
            n = f"{stem} ({seen[key]}).{ext}" if dot else f"{n} ({seen[key]})"
        else:
            seen[key] = 1
        out.append(n)
    return out


def stream(entries: list[tuple[Path | bytes, str]], chunk: int = 1 << 20) -> Iterator[bytes]:
    """entries: (file on disk or bytes in memory, name inside the zip)."""
    sink = _Sink()
    with zipfile.ZipFile(sink, "w", compression=zipfile.ZIP_STORED, allowZip64=True) as zf:
        for path, arcname in entries:
            if isinstance(path, bytes):
                info = zipfile.ZipInfo(arcname, time.localtime()[:6])
                with zf.open(info, "w", force_zip64=True) as dst:
                    dst.write(path)
                yield sink.take()
                continue
            info = zipfile.ZipInfo.from_file(path, arcname)
            info.compress_type = zipfile.ZIP_STORED
            with path.open("rb") as src, zf.open(info, "w", force_zip64=True) as dst:
                while data := src.read(chunk):
                    dst.write(data)
                    yield sink.take()
            yield sink.take()
    yield sink.take()


def disposition(filename: str) -> str:
    return f"attachment; filename=\"download.zip\"; filename*=UTF-8''{quote(filename)}"
