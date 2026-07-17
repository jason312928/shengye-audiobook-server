from __future__ import annotations

import re
import unicodedata

_INVISIBLE = re.compile(
    "[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f\u200b\u200c\u200d\u2060\ufeff]"
)
_SPACES = re.compile(r"[\t\u00a0\u1680\u2000-\u200a\u202f\u205f\u3000 ]+")
_BLANKS = re.compile(r"\n[ \t]*\n(?:[ \t]*\n)+")
_ZH_YEAR = re.compile(r"(?<!\d)(\d{4})年")
_ZH_DATE = re.compile(r"(?<!\d)(\d{1,2})月(\d{1,2})日")
_ZH_PERCENT = re.compile(r"(\d+(?:\.\d+)?)%")
_LAYOUT_FILLERS = re.compile(r"[_＿﹍﹎]{2,}")
_SPACE_BEFORE_PUNCTUATION = re.compile(r"[ \t]+([，。！？；：、,.!?;:])")

_ZH_DIGITS = "零一二三四五六七八九"


def _digits_zh(value: str) -> str:
    return "".join(_ZH_DIGITS[int(char)] for char in value)


def _small_int_zh(value: str) -> str:
    number = int(value)
    if number < 10:
        return _ZH_DIGITS[number]
    if number < 20:
        return "十" + (_ZH_DIGITS[number % 10] if number % 10 else "")
    if number < 100:
        return _ZH_DIGITS[number // 10] + "十" + (_ZH_DIGITS[number % 10] if number % 10 else "")
    return _digits_zh(value)


def _normalize_common(text: str) -> str:
    text = text.replace("\r\n", "\n").replace("\r", "\n")
    text = unicodedata.normalize("NFC", text)
    text = _INVISIBLE.sub("", text)
    lines = [_SPACES.sub(" ", line).strip() for line in text.split("\n")]
    text = "\n".join(lines)
    text = _BLANKS.sub("\n\n", text)
    return text.strip()


def _normalize_zh(text: str) -> str:
    # 只做朗读层面的确定性转换；不改写措辞。
    text = re.sub(
        r"(?<=[\u4e00-\u9fff])[,:;!?](?=[\u4e00-\u9fff“‘])",
        lambda m: {",": "，", ":": "：", ";": "；", "!": "！", "?": "？"}[m.group()],
        text,
    )
    text = text.replace("...", "……")
    text = _ZH_YEAR.sub(lambda m: f"{_digits_zh(m.group(1))}年", text)
    text = _ZH_DATE.sub(
        lambda m: f"{_small_int_zh(m.group(1))}月{_small_int_zh(m.group(2))}日", text
    )
    text = _ZH_PERCENT.sub(lambda m: f"百分之{m.group(1)}", text)
    return text


def _normalize_en(text: str) -> str:
    text = re.sub(r"\bNo\.(?=\s*\d)", "number ", text, flags=re.IGNORECASE)
    text = re.sub(r"\bMr\.(?=\s+[A-Z])", "Mister", text)
    text = re.sub(r"\bMrs\.(?=\s+[A-Z])", "Missus", text)
    text = re.sub(r"\bDr\.(?=\s+[A-Z])", "Doctor", text)
    return text


def _normalize_ja(text: str) -> str:
    return text.replace("...", "……")


def normalize_text(text: str, language: str) -> str:
    normalized = _normalize_common(text)
    lang = language.lower()
    if lang.startswith("zh") or lang == "chinese":
        normalized = _normalize_zh(normalized)
    elif lang.startswith("en") or lang == "english":
        normalized = _normalize_en(normalized)
    elif lang.startswith("ja") or lang == "japanese":
        normalized = _normalize_ja(normalized)
    return _normalize_common(normalized)


def prepare_tts_text(text: str) -> str:
    """Remove visual form fillers without changing meaningful punctuation or wording."""
    prepared = _LAYOUT_FILLERS.sub("", text)
    prepared = _SPACE_BEFORE_PUNCTUATION.sub(r"\1", prepared)
    return _normalize_common(prepared)


def is_speakable_text(text: str) -> bool:
    """Return whether text contains something a speech model should pronounce."""
    return any(unicodedata.category(character)[0] in {"L", "N"} for character in text)
