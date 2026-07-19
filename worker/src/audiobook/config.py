from __future__ import annotations

from functools import lru_cache
from pathlib import Path
from typing import Literal

from pydantic import Field, SecretStr, model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", env_prefix="AUDIOBOOK_", extra="ignore")

    host: str = "0.0.0.0"
    port: int = 8787
    data_dir: Path = Path("/data/audiobook")
    database_url: str = ""
    static_dir: Path = Path("frontend/dist")
    model_cache: Path = Path("/data/models")
    max_upload_mb: int = Field(500, ge=1, le=4096)
    max_epub_files: int = Field(10_000, ge=10, le=100_000)
    max_epub_unpacked_mb: int = Field(2048, ge=10, le=10_000)
    default_quality: Literal["fast", "standard", "high"] = "standard"
    max_retries: int = Field(2, ge=0, le=10)
    tts_backend: Literal["local", "api", "openai", "dashscope"] = "local"
    tts_model_preset: str = "Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice"
    tts_model_clone: str = "Qwen/Qwen3-TTS-12Hz-1.7B-Base"
    tts_model_design: str = "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign"
    tts_device: str = "cuda:0"
    tts_dtype: Literal["float16", "bfloat16", "float32"] = "float16"
    tts_attention: Literal["sdpa", "eager", "flash_attention_2"] = "sdpa"
    tts_api_url: str = ""
    tts_api_key: SecretStr | None = None
    tts_api_model: str = ""
    tts_api_timeout_seconds: float = Field(120.0, ge=1, le=3600)
    aac_bitrate: str = "96k"
    loudness_lufs: float = Field(-18.0, ge=-30, le=-12)
    true_peak_db: float = Field(-2.0, ge=-9, le=-0.1)
    worker_poll_seconds: float = Field(1.0, ge=0.1, le=30)
    asr_enabled: bool = True
    asr_model: str = "small"
    asr_model_medium: str = "medium"
    asr_device: Literal["cpu", "cuda"] = "cpu"
    asr_compute_type: str = "int8"
    asr_cpu_threads: int = Field(6, ge=0, le=64)
    asr_small_beam_size: int = Field(1, ge=1, le=10)
    asr_medium_beam_size: int = Field(3, ge=1, le=10)
    asr_accept_similarity: float = Field(0.78, ge=0.0, le=1.0)
    asr_short_phonetic_similarity: float = Field(0.88, ge=0.0, le=1.0)
    pipeline_depth: int = Field(2, ge=1, le=4)

    @model_validator(mode="after")
    def normalize_paths(self) -> Settings:
        self.data_dir = self.data_dir.expanduser().resolve()
        self.model_cache = self.model_cache.expanduser().resolve()
        self.static_dir = self.static_dir.expanduser().resolve()
        if not self.database_url.strip():
            self.database_url = f"sqlite:///{self.data_dir / 'db' / 'audiobook.sqlite3'}"
        return self

    @property
    def jobs_dir(self) -> Path:
        return self.data_dir / "jobs"

    @property
    def database_dir(self) -> Path:
        return self.data_dir / "db"

    @property
    def voices_dir(self) -> Path:
        return self.data_dir / "voices"

    @property
    def cache_dir(self) -> Path:
        return self.data_dir / "cache" / "segments"

    @property
    def staging_dir(self) -> Path:
        return self.data_dir / "staging"

    def ensure_directories(self) -> None:
        for path in (
            self.data_dir,
            self.database_dir,
            self.jobs_dir,
            self.voices_dir,
            self.cache_dir,
            self.staging_dir,
            self.model_cache,
        ):
            path.mkdir(parents=True, exist_ok=True)


@lru_cache(maxsize=1)
def get_settings() -> Settings:
    settings = Settings()
    settings.ensure_directories()
    return settings
