from __future__ import annotations

import math
import re
from difflib import SequenceMatcher
from pathlib import Path
from typing import Any

import soundfile as sf
from opencc import OpenCC
from pypinyin import Style, lazy_pinyin

_T2S = OpenCC("t2s")


class AudioValidationError(ValueError):
    pass


def validate_audio(path: Path, text: str) -> dict[str, Any]:
    if not path.is_file() or path.stat().st_size < 256:
        raise AudioValidationError("生成的音频为空或损坏")
    info = sf.info(path)
    if info.frames <= 0 or info.samplerate < 16_000:
        raise AudioValidationError("音频帧数或采样率异常")
    duration = info.frames / info.samplerate
    if duration < 0.15:
        raise AudioValidationError("音频异常短")
    data, _ = sf.read(path, dtype="float32", always_2d=True)
    peak = float(abs(data).max())
    rms = float(math.sqrt(float((data * data).mean())))
    clipping_ratio = float((abs(data) >= 0.999).mean())
    if peak <= 1e-5 or rms <= 1e-6:
        raise AudioValidationError("音频为静音")
    if clipping_ratio > 0.001:
        raise AudioValidationError("音频存在明显削波")
    chars_per_second = len(re.sub(r"\s+", "", text)) / duration
    if chars_per_second > 18 or chars_per_second < 0.25:
        raise AudioValidationError("音频时长与文本长度严重不匹配")
    return {
        "duration_seconds": round(duration, 4),
        "sample_rate": info.samplerate,
        "channels": info.channels,
        "peak": round(peak, 6),
        "rms": round(rms, 6),
        "clipping_ratio": round(clipping_ratio, 8),
        "chars_per_second": round(chars_per_second, 3),
    }


def normalized_text(value: str) -> str:
    normalized = _T2S.convert(value.lower())
    return re.sub(r"[^\w\u3040-\u30ff\u3400-\u9fff]+", "", normalized)


def normalized_similarity(expected: str, actual: str) -> float:
    left, right = normalized_text(expected), normalized_text(actual)
    if not left or not right:
        return 0.0
    return SequenceMatcher(None, left, right, autojunk=False).ratio()


def phonetic_tokens(value: str) -> list[str]:
    cleaned = normalized_text(value)
    if not cleaned:
        return []
    if not re.search(r"[\u3400-\u9fff]", cleaned):
        return list(cleaned)
    return lazy_pinyin(
        cleaned,
        style=Style.TONE3,
        neutral_tone_with_five=True,
    )


def phonetic_similarity(expected: str, actual: str) -> float:
    left, right = phonetic_tokens(expected), phonetic_tokens(actual)
    if not left or not right:
        return 0.0
    return SequenceMatcher(None, left, right, autojunk=False).ratio()


def assess_transcript(
    expected: str,
    actual: str,
    *,
    accept_similarity: float = 0.78,
    short_phonetic_similarity: float = 0.88,
) -> dict[str, Any]:
    expected_clean = normalized_text(expected)
    actual_clean = normalized_text(actual)
    character = normalized_similarity(expected, actual)
    phonetic = phonetic_similarity(expected, actual)
    effective = max(character, phonetic)
    expected_length = max(1, len(expected_clean))
    length_ratio = len(actual_clean) / expected_length
    short_text = len(expected_clean) <= 12
    same_pronunciation = phonetic >= short_phonetic_similarity
    passed = effective >= accept_similarity or (short_text and same_pronunciation)
    return {
        "character_similarity": round(character, 6),
        "phonetic_similarity": round(phonetic, 6),
        "effective_similarity": round(effective, 6),
        "length_ratio": round(length_ratio, 6),
        "short_text": short_text,
        "same_pronunciation": same_pronunciation,
        "passed": passed,
    }


class ASRValidator:
    def __init__(
        self,
        model_name: str,
        device: str,
        compute_type: str,
        *,
        cpu_threads: int = 0,
        beam_size: int = 1,
    ) -> None:
        self.model_name = model_name
        self.device = device
        self.compute_type = compute_type
        self.cpu_threads = cpu_threads
        self.beam_size = beam_size
        self._model: Any = None

    def transcribe(self, path: Path, language: str) -> str:
        if self._model is None:
            from faster_whisper import WhisperModel

            kwargs: dict[str, Any] = {
                "device": self.device,
                "compute_type": self.compute_type,
                "num_workers": 1,
            }
            if self.device == "cpu" and self.cpu_threads > 0:
                kwargs["cpu_threads"] = self.cpu_threads
            self._model = WhisperModel(self.model_name, **kwargs)
        candidate = language.split("-")[0].lower()
        lang: str | None = (
            candidate
            if candidate in {"zh", "en", "ja", "ko", "de", "fr", "ru", "pt", "es", "it"}
            else None
        )
        segments, _ = self._model.transcribe(
            str(path), language=lang, beam_size=self.beam_size, vad_filter=True
        )
        return "".join(segment.text for segment in segments).strip()
