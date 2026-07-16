from __future__ import annotations

import re
from pathlib import Path

from charset_normalizer import from_bytes

from shengye.domain import BookData, ChapterData
from shengye.text.normalization import normalize_text


class TextEncodingError(ValueError):
    pass


_CHAPTER = re.compile(
    r"^(?:第[\d一二三四五六七八九十百千万零〇两]+[章节卷回部篇]|chapter\s+[\divxlcdm]+\b|序章|楔子|前言|后记|尾声).{0,80}$",
    re.IGNORECASE,
)


def _decode(raw: bytes) -> tuple[str, str]:
    if raw.startswith(b"\xef\xbb\xbf"):
        return raw.decode("utf-8-sig"), "utf-8-sig"
    if raw.startswith((b"\xff\xfe", b"\xfe\xff")):
        return raw.decode("utf-16"), "utf-16"
    try:
        return raw.decode("utf-8"), "utf-8"
    except UnicodeDecodeError:
        match = from_bytes(raw).best()
        if match is None or match.encoding is None or match.percent_chaos > 20:
            raise TextEncodingError("无法可靠识别 TXT 编码，请转换为 UTF-8 后重试") from None
        return str(match), match.encoding


def _split_chapters(text: str, language: str) -> list[ChapterData]:
    lines = text.splitlines()
    boundaries = [index for index, line in enumerate(lines) if _CHAPTER.match(line.strip())]
    if not boundaries:
        normalized = normalize_text(text, language)
        return [ChapterData(position=0, title="正文", raw_text=text, normalized_text=normalized)]
    if boundaries[0] > 0 and any(line.strip() for line in lines[: boundaries[0]]):
        boundaries.insert(0, 0)
    boundaries.append(len(lines))
    chapters: list[ChapterData] = []
    for left, right in zip(boundaries, boundaries[1:], strict=False):
        block = "\n".join(lines[left:right]).strip()
        if not block:
            continue
        title_line = lines[left].strip()
        title = title_line if _CHAPTER.match(title_line) else "正文"
        body = "\n".join(lines[left + 1 : right]).strip() if title == title_line else block
        normalized = normalize_text(body or title, language)
        chapters.append(
            ChapterData(
                position=len(chapters),
                title=title,
                raw_text=block,
                normalized_text=normalized,
            )
        )
    return chapters


def parse_txt(path: Path, original_name: str) -> BookData:
    raw = path.read_bytes()
    text, encoding = _decode(raw)
    normalized_probe = normalize_text(text[:20_000], "auto")
    cjk = sum("\u3040" <= char <= "\u9fff" for char in normalized_probe)
    language = "zh" if cjk / max(len(normalized_probe), 1) > 0.15 else "en"
    chapters = _split_chapters(text, language)
    title = Path(original_name).stem.strip() or "未命名书籍"
    return BookData(
        title=title,
        language=language,
        chapters=chapters,
        warnings=[f"TXT 编码识别为 {encoding}"],
    )
