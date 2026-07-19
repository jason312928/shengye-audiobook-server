from __future__ import annotations

import json
import random
import time
from pathlib import Path
from typing import Any

from audiobook.config import Settings
from audiobook.domain import GenerationOptions, VoiceMode
from audiobook.fingerprints import (
    DESIGN_CLONE_VERSION,
    VOICE_PROMPT_VERSION,
    model_revision,
    package_version,
    reference_fingerprint,
)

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
    """Official qwen-tts adapter with persistent models and job-scoped voice prompts."""

    def __init__(self, settings: Settings) -> None:
        self.settings = settings
        self.model_id: str | None = None
        self.model: Any = None
        self.load_seconds = 0.0
        self._prepared_job_id: str | None = None
        self._voice_clone_prompt: Any = None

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
        return _LANGUAGES.get(value.lower(), "Auto")

    @staticmethod
    def _generation_kwargs(options: GenerationOptions) -> dict[str, Any]:
        values = {
            "temperature": options.temperature,
            "top_p": options.top_p,
            "top_k": options.top_k,
            "repetition_penalty": options.repetition_penalty,
        }
        return {key: value for key, value in values.items() if value is not None}

    @staticmethod
    def _anchor_text(value: str) -> str:
        text = " ".join(value.split()).strip()
        if len(text) <= 120:
            return text
        candidate = text[:120]
        cuts = [candidate.rfind(mark, 60) for mark in "。！？.!?"]
        cut = max(cuts)
        return candidate[: cut + 1] if cut >= 0 else candidate

    @staticmethod
    def _seed(value: int) -> None:
        import torch

        torch.manual_seed(value)
        if torch.cuda.is_available():
            torch.cuda.manual_seed_all(value)
        random.seed(value)

    def prepare_job(
        self,
        job_id: str,
        work_dir: Path,
        anchor_text: str,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> None:
        if self._prepared_job_id == job_id:
            return
        self._prepared_job_id = None
        self._voice_clone_prompt = None
        if options.voice_mode == VoiceMode.PRESET:
            self._prepared_job_id = job_id
            return

        clone_model = self.settings.tts_model_clone
        if options.voice_mode == VoiceMode.CLONE:
            if not voice or not voice.get("reference_audio_path"):
                raise ValueError("克隆声音缺少参考音频")
            reference_audio = str(voice["reference_audio_path"])
            reference_text = str(voice.get("reference_text") or "")
        else:
            voice_dir = work_dir / "voice"
            voice_dir.mkdir(parents=True, exist_ok=True)
            anchor_path = voice_dir / "design-anchor.flac"
            metadata_path = voice_dir / "design-anchor.json"
            reference_text = self._anchor_text(anchor_text)
            if not reference_text:
                raise ValueError("无法为声音设计选择参考文本")
            if metadata_path.is_file() and anchor_path.is_file():
                metadata = json.loads(metadata_path.read_text(encoding="utf-8"))
                reference_text = str(metadata["reference_text"])
            else:
                import numpy as np
                import soundfile as sf

                design_model = self.settings.tts_model_design
                self._load(design_model)
                self._seed(options.seed)
                started = time.perf_counter()
                wavs, sample_rate = self.model.generate_voice_design(
                    text=reference_text,
                    language=self._language(options.language),
                    instruct=options.voice_design or "Natural audiobook narration",
                    **self._generation_kwargs(options),
                )
                temporary = anchor_path.with_suffix(".flac.partial")
                sf.write(
                    temporary,
                    np.asarray(wavs[0], dtype=np.float32),
                    sample_rate,
                    format="FLAC",
                    subtype="PCM_16",
                )
                temporary.replace(anchor_path)
                metadata = {
                    "version": DESIGN_CLONE_VERSION,
                    "prompt_version": VOICE_PROMPT_VERSION,
                    "reference_text": reference_text,
                    "voice_design": options.voice_design or "",
                    "language": options.language,
                    "seed": options.seed,
                    "generation_seconds": time.perf_counter() - started,
                    "qwen_tts_version": package_version("qwen-tts"),
                    "design_model": design_model,
                    "design_model_revision": model_revision(design_model),
                    "clone_model": clone_model,
                    "clone_model_revision": model_revision(clone_model),
                    **reference_fingerprint(str(anchor_path), reference_text),
                }
                metadata_path.write_text(
                    json.dumps(metadata, ensure_ascii=False, indent=2), encoding="utf-8"
                )
            reference_audio = str(anchor_path)

        self._load(clone_model)
        self._voice_clone_prompt = self.model.create_voice_clone_prompt(
            ref_audio=reference_audio,
            ref_text=reference_text or None,
            x_vector_only_mode=not bool(reference_text),
        )
        self._prepared_job_id = job_id

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
        *,
        job_id: str,
    ) -> tuple[int, float]:
        import numpy as np
        import soundfile as sf

        if options.voice_mode == VoiceMode.PRESET:
            self._load(self.settings.tts_model_preset)
        elif self._prepared_job_id != job_id or self._voice_clone_prompt is None:
            raise RuntimeError("任务声音 Prompt 尚未准备")
        self._seed(options.seed)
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
        else:
            wavs, sample_rate = self.model.generate_voice_clone(
                text=text,
                language=language,
                voice_clone_prompt=self._voice_clone_prompt,
                **kwargs,
            )
        elapsed = time.perf_counter() - started
        audio = np.asarray(wavs[0], dtype=np.float32)
        destination.parent.mkdir(parents=True, exist_ok=True)
        temporary = destination.with_suffix(destination.suffix + ".partial")
        sf.write(temporary, audio, sample_rate, format="FLAC", subtype="PCM_16")
        temporary.replace(destination)
        return int(sample_rate), elapsed
