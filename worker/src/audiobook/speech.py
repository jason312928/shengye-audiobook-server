from __future__ import annotations

import unicodedata


def is_speakable_text(text: str) -> bool:
    return any(unicodedata.category(character)[0] in {"L", "N"} for character in text)
