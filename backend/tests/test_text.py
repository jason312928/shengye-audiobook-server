import re

from shengye.text.normalization import normalize_text
from shengye.text.segmentation import segment_chapter


def test_chinese_normalization_is_deterministic() -> None:
    raw = "\ufeff今天是2026年7月16日...\n\n\n完成率为75%。\u200b"
    assert normalize_text(raw, "zh") == "今天是二零二六年七月十六日……\n\n完成率为百分之75。"


def test_segmentation_preserves_decimals_urls_and_quotes() -> None:
    text = "他说：“价格是 3.14 元，见 https://example.com/a.b。”这是第一句。然后继续第二句。"
    segments = segment_chapter(
        text,
        target_chars=20,
        max_chars=38,
        sentence_pause_ms=260,
        paragraph_pause_ms=620,
    )
    merged = "".join(item.text for item in segments)
    assert re.sub(r"\s+", "", merged) == re.sub(r"\s+", "", text)
    assert any("3.14" in item.text for item in segments)
    assert any("https://example.com/a.b" in item.text for item in segments)
    assert all(len(item.text) <= 38 for item in segments)


def test_paragraph_pause_applies_at_boundary() -> None:
    segments = segment_chapter(
        "第一段。\n\n第二段。",
        target_chars=100,
        max_chars=200,
        sentence_pause_ms=200,
        paragraph_pause_ms=600,
    )
    assert [item.pause_after_ms for item in segments] == [600, 200]
