from __future__ import annotations

import re
from dataclasses import dataclass


@dataclass(frozen=True, slots=True)
class SegmentDraft:
    position: int
    text: str
    pause_after_ms: int


_URL = re.compile(
    r"https?://[^\s”’」』】）》〉〕，。！？!?；;]+|www\.[^\s”’」』】）》〉〕，。！？!?；;]+",
    re.IGNORECASE,
)
_DECIMAL = re.compile(r"(?<=\d)[.。](?=\d)")
_EN_ABBREVIATION = re.compile(
    r"\b(?:Mr|Mrs|Ms|Dr|Prof|Sr|Jr|St|vs|etc|e\.g|i\.e)\.$", re.IGNORECASE
)
_CLOSERS = set("”’」』】）》〉〕\"'")
_STRONG_END = set("。！？!?\n")
_SOFT_END = set("；;：:,，、")


def _protected_positions(text: str) -> set[int]:
    protected: set[int] = set()
    for match in _URL.finditer(text):
        protected.update(range(match.start(), match.end()))
    for match in _DECIMAL.finditer(text):
        protected.add(match.start())
    return protected


def _sentence_units(paragraph: str) -> list[str]:
    protected = _protected_positions(paragraph)
    units: list[str] = []
    start = 0
    index = 0
    while index < len(paragraph):
        char = paragraph[index]
        if char in _STRONG_END and index not in protected:
            candidate = paragraph[start : index + 1]
            if char == "." and _EN_ABBREVIATION.search(candidate.rstrip()):
                index += 1
                continue
            end = index + 1
            while end < len(paragraph) and paragraph[end] in _CLOSERS:
                end += 1
            unit = paragraph[start:end].strip()
            if unit:
                units.append(unit)
            start = end
            index = end
            continue
        index += 1
    tail = paragraph[start:].strip()
    if tail:
        units.append(tail)
    return units


def _split_oversized(text: str, maximum: int) -> list[str]:
    if len(text) <= maximum:
        return [text]
    pieces: list[str] = []
    start = 0
    protected = _protected_positions(text)
    while len(text) - start > maximum:
        lower = start + max(40, int(maximum * 0.55))
        upper = start + maximum
        cut = -1
        for index in range(upper - 1, lower - 1, -1):
            if index in protected:
                continue
            if text[index] in _SOFT_END or text[index].isspace():
                cut = index + 1
                break
        if cut < 0:
            # 中日韩无空格文本在极端长句中仍需保证模型输入上限。
            if upper in protected:
                token_start = upper
                while token_start > start and token_start - 1 in protected:
                    token_start -= 1
                if token_start > start:
                    cut = token_start
                else:
                    cut = upper
                    while cut < len(text) and cut in protected:
                        cut += 1
            else:
                cut = upper
        pieces.append(text[start:cut].strip())
        start = cut
    tail = text[start:].strip()
    if tail:
        pieces.append(tail)
    return [piece for piece in pieces if piece]


def segment_chapter(
    text: str,
    *,
    target_chars: int,
    max_chars: int,
    sentence_pause_ms: int,
    paragraph_pause_ms: int,
) -> list[SegmentDraft]:
    paragraphs = [part.strip() for part in re.split(r"\n\s*\n+", text) if part.strip()]
    result: list[SegmentDraft] = []
    current: list[str] = []
    current_length = 0

    def flush(pause_after_ms: int) -> None:
        nonlocal current, current_length
        if not current:
            return
        result.append(SegmentDraft(len(result), "".join(current).strip(), pause_after_ms))
        current = []
        current_length = 0

    for paragraph_index, paragraph in enumerate(paragraphs):
        units: list[str] = []
        for sentence in _sentence_units(paragraph):
            units.extend(_split_oversized(sentence, max_chars))
        for unit_index, unit in enumerate(units):
            at_paragraph_start = unit_index == 0
            separator = "\n\n" if at_paragraph_start and current else ""
            if current and current_length + len(separator) + len(unit) > max_chars:
                flush(paragraph_pause_ms if at_paragraph_start else sentence_pause_ms)
                separator = ""
            if separator:
                current.append(separator)
                current_length += len(separator)
            current.append(unit)
            current_length += len(unit)
            if current_length >= target_chars:
                at_paragraph_end = unit_index == len(units) - 1
                flush(
                    paragraph_pause_ms
                    if at_paragraph_end and paragraph_index < len(paragraphs) - 1
                    else sentence_pause_ms
                )
    flush(sentence_pause_ms)
    return result
