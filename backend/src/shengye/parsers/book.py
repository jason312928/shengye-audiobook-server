from __future__ import annotations

from pathlib import Path

from shengye.domain import BookData
from shengye.parsers.epub import parse_epub
from shengye.parsers.txt import parse_txt


def parse_book(path: Path, kind: str, original_name: str) -> BookData:
    if kind == "txt":
        return parse_txt(path, original_name)
    if kind == "epub":
        return parse_epub(path)
    raise ValueError(f"unsupported book kind: {kind}")
