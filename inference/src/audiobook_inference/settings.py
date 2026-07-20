"""Process-wide settings for the local inference servers.

Settings are loaded from environment variables (AUDIOBOOK_TTS_*
and AUDIOBOOK_ASR_*) so the same binary can be reused across TTS
and ASR deployments. There is no YAML file; the Go controller
owns the canonical config and passes the relevant subset to each
server.
"""

from __future__ import annotations

import os
from dataclasses import dataclass


def _env_str(key: str, default: str) -> str:
    value = os.environ.get(key)
    return value if value is not None and value != "" else default


def _env_int(key: str, default: int) -> int:
    raw = os.environ.get(key)
    if raw is None or raw == "":
        return default
    return int(raw)


def _env_float(key: str, default: float) -> float:
    raw = os.environ.get(key)
    if raw is None or raw == "":
        return default
    return float(raw)


@dataclass(slots=True, frozen=True)
class TTSModelSettings:
    """Settings used by the TTS server.

    Model ids follow the upstream Qwen naming. The server keeps at
    most one of them loaded at a time; the Go controller picks which
    to use per request.
    """

    host: str = _env_str("AUDIOBOOK_TTS_HOST", "127.0.0.1")
    port: int = _env_int("AUDIOBOOK_TTS_PORT", 8791)
    model_preset: str = _env_str(
        "AUDIOBOOK_TTS_MODEL_PRESET", "Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice"
    )
    model_clone: str = _env_str(
        "AUDIOBOOK_TTS_MODEL_CLONE", "Qwen/Qwen3-TTS-12Hz-1.7B-Base"
    )
    model_design: str = _env_str(
        "AUDIOBOOK_TTS_MODEL_DESIGN", "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign"
    )
    device: str = _env_str("AUDIOBOOK_TTS_DEVICE", "cuda:0")
    dtype: str = _env_str("AUDIOBOOK_TTS_DTYPE", "float16")
    attention: str = _env_str("AUDIOBOOK_TTS_ATTENTION", "sdpa")
    cache_dir: str = _env_str("AUDIOBOOK_MODEL_CACHE", "/data/models")
    idle_evict_seconds: float = _env_float("AUDIOBOOK_TTS_IDLE_EVICT_SECONDS", 600.0)


@dataclass(slots=True, frozen=True)
class ASRModelSettings:
    """Settings used by the ASR server."""

    host: str = _env_str("AUDIOBOOK_ASR_HOST", "127.0.0.1")
    port: int = _env_int("AUDIOBOOK_ASR_PORT", 8792)
    model_small: str = _env_str("AUDIOBOOK_ASR_MODEL_SMALL", "small")
    model_medium: str = _env_str("AUDIOBOOK_ASR_MODEL_MEDIUM", "medium")
    device: str = _env_str("AUDIOBOOK_ASR_DEVICE", "cpu")
    compute_type: str = _env_str("AUDIOBOOK_ASR_COMPUTE_TYPE", "int8")
    cpu_threads: int = _env_int("AUDIOBOOK_ASR_CPU_THREADS", 6)
    small_beam_size: int = _env_int("AUDIOBOOK_ASR_SMALL_BEAM_SIZE", 1)
    medium_beam_size: int = _env_int("AUDIOBOOK_ASR_MEDIUM_BEAM_SIZE", 3)
    download_root: str = _env_str("AUDIOBOOK_MODEL_CACHE", "/data/models")
