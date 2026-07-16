from shengye.quality import normalized_similarity


def test_similarity_normalizes_traditional_chinese() -> None:
    expected = "风从山谷尽头吹来，带回一声清晰而温暖的问候。"
    actual = "風從山谷鏡頭吹來太會一聲清晰而溫暖的問號"
    assert normalized_similarity(expected, actual) >= 0.8
