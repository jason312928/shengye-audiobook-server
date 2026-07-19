from audiobook.quality import assess_transcript, normalized_similarity, phonetic_similarity


def test_similarity_normalizes_traditional_chinese() -> None:
    expected = "风从山谷尽头吹来，带回一声清晰而温暖的问候。"
    actual = "風從山谷鏡頭吹來太會一聲清晰而溫暖的問號"
    assert normalized_similarity(expected, actual) >= 0.8


def test_phonetic_similarity_accepts_chinese_homophones() -> None:
    assert normalized_similarity("声与字之间", "生与自之间") == 0.6
    assert phonetic_similarity("声与字之间", "生与自之间") == 1.0
    assessment = assess_transcript("声与字之间", "生与自之间")
    assert assessment["passed"] is True
    assert assessment["same_pronunciation"] is True


def test_transcript_assessment_rejects_missing_content() -> None:
    assessment = assess_transcript(
        "清晨的风穿过树林，远处传来温暖的问候。",
        "清晨的风。",
    )
    assert assessment["passed"] is False
    assert assessment["length_ratio"] < 0.5


def test_numeric_and_near_homophone_variants_are_accepted() -> None:
    assert assess_transcript("成功1", "成功一")["passed"] is True
    assessment = assess_transcript("井井有条的生活习惯", "僅僅有條的生活習慣")
    assert assessment["passed"] is True
    assert assessment["phonetic_similarity"] >= 0.88


def test_trailing_gibberish_is_rejected_even_when_prefix_matches() -> None:
    assessment = assess_transcript(
        "无益的思想：________________________________",
        "无益的思想 first brooch wrote it first brooch wrote",
    )
    assert assessment["passed"] is False
    assert assessment["length_ok"] is False
