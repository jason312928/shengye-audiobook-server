from __future__ import annotations

import math
import re
from difflib import SequenceMatcher
from pathlib import Path
from typing import Any

import soundfile as sf
from opencc import OpenCC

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


def normalized_similarity(expected: str, actual: str) -> float:
    def clean(value: str) -> str:
        normalized = _T2S.convert(value.lower())
        return re.sub(r"[^\w\u3040-\u30ff\u3400-\u9fff]+", "", normalized)

    left, right = clean(expected), clean(actual)
    if not left or not right:
        return 0.0
    return SequenceMatcher(None, left, right, autojunk=False).ratio()


class ASRValidator:
    def __init__(self, model_name: str, device: str, compute_type: str) -> None:
        self.model_name = model_name
        self.device = device
        self.compute_type = compute_type
        self._model: Any = None

    def transcribe(self, path: Path, language: str) -> str:
        if self._model is None:
            from faster_whisper import WhisperModel

            self._model = WhisperModel(
                self.model_name, device=self.device, compute_type=self.compute_type
            )
        candidate = language.split("-")[0].lower()
        lang: str | None = (
            candidate
            if candidate in {"zh", "en", "ja", "ko", "de", "fr", "ru", "pt", "es", "it"}
            else None
        )
        segments, _ = self._model.transcribe(str(path), language=lang, beam_size=3, vad_filter=True)
        return "".join(segment.text for segment in segments).strip()
