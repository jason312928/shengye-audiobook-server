from __future__ import annotations

import random
import time
from pathlib import Path
from typing import Any

from shengye.config import Settings
from shengye.domain import GenerationOptions, VoiceMode

_LANGUAGES = {
    "zh": "Chinese",
    "zh-cn": "Chinese",
    "en": "English",
    "ja": "Japanese",
    "ko": "Korean",
    "de": "German",
    "fr": "French",
    "ru": "Russian",
    "pt": "Portuguese",
    "es": "Spanish",
    "it": "Italian",
}


class QwenTTSAdapter:
    """官方 qwen-tts 的薄适配层；模型在 worker 生命周期内常驻。"""

    def __init__(self, settings: Settings) -> None:
        self.settings = settings
        self.model_id: str | None = None
        self.model: Any = None
        self.load_seconds = 0.0

    def _target_model(self, options: GenerationOptions) -> str:
        if options.voice_mode == VoiceMode.CLONE:
            return self.settings.tts_model_clone
        if options.voice_mode == VoiceMode.DESIGN:
            return self.settings.tts_model_design
        return self.settings.tts_model_preset

    def _load(self, target: str) -> None:
        if self.model is not None and self.model_id == target:
            return
        import torch
        from qwen_tts import Qwen3TTSModel

        self.model = None
        if torch.cuda.is_available():
            torch.cuda.empty_cache()
        dtype = getattr(torch, self.settings.tts_dtype)
        started = time.perf_counter()
        self.model = Qwen3TTSModel.from_pretrained(
            target,
            device_map=self.settings.tts_device,
            dtype=dtype,
            attn_implementation=self.settings.tts_attention,
            cache_dir=str(self.settings.model_cache),
        )
        self.model_id = target
        self.load_seconds = time.perf_counter() - started

    @staticmethod
    def _language(value: str) -> str:
        key = value.lower()
        return _LANGUAGES.get(key, "Auto")

    @staticmethod
    def _generation_kwargs(options: GenerationOptions) -> dict[str, Any]:
        values = {
            "temperature": options.temperature,
            "top_p": options.top_p,
            "top_k": options.top_k,
            "repetition_penalty": options.repetition_penalty,
        }
        return {key: value for key, value in values.items() if value is not None}

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> tuple[int, float]:
        import numpy as np
        import soundfile as sf
        import torch

        target = self._target_model(options)
        self._load(target)
        torch.manual_seed(options.seed)
        if torch.cuda.is_available():
            torch.cuda.manual_seed_all(options.seed)
        random.seed(options.seed)
        kwargs = self._generation_kwargs(options)
        language = self._language(options.language)
        started = time.perf_counter()
        if options.voice_mode == VoiceMode.PRESET:
            wavs, sample_rate = self.model.generate_custom_voice(
                text=text,
                language=language,
                speaker=options.speaker,
                **kwargs,
            )
        elif options.voice_mode == VoiceMode.DESIGN:
            wavs, sample_rate = self.model.generate_voice_design(
                text=text,
                language=language,
                instruct=options.voice_design or "Natural audiobook narration",
                **kwargs,
            )
        else:
            if not voice or not voice.get("reference_audio_path"):
                raise ValueError("克隆声音缺少参考音频")
            wavs, sample_rate = self.model.generate_voice_clone(
                text=text,
                language=language,
                ref_audio=str(voice["reference_audio_path"]),
                ref_text=str(voice.get("reference_text") or ""),
                x_vector_only_mode=not bool(voice.get("reference_text")),
                **kwargs,
            )
        elapsed = time.perf_counter() - started
        audio = np.asarray(wavs[0], dtype=np.float32)
        destination.parent.mkdir(parents=True, exist_ok=True)
        temporary = destination.with_suffix(destination.suffix + ".partial")
        sf.write(temporary, audio, sample_rate, format="FLAC", subtype="PCM_16")
        temporary.replace(destination)
        return int(sample_rate), elapsed
