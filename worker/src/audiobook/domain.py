from __future__ import annotations

from enum import StrEnum
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field


def _default_output_formats() -> list[Literal["m4a", "m4b"]]:
    return ["m4a", "m4b"]


class JobStatus(StrEnum):
    QUEUED = "queued"
    RUNNING = "running"
    PAUSING = "pausing"
    PAUSED = "paused"
    CANCELLING = "cancelling"
    CANCELLED = "cancelled"
    FAILED = "failed"
    ASSEMBLING = "assembling"
    COMPLETED = "completed"


class SegmentStatus(StrEnum):
    PENDING = "pending"
    PROCESSING = "processing"
    COMPLETED = "completed"
    FAILED = "failed"
    NEEDS_REVIEW = "needs_review"
    ACCEPTED = "accepted"


class QualityMode(StrEnum):
    FAST = "fast"
    STANDARD = "standard"
    HIGH = "high"


class VoiceMode(StrEnum):
    PRESET = "preset"
    CLONE = "clone"
    DESIGN = "design"


class ChapterData(BaseModel):
    model_config = ConfigDict(extra="forbid")

    position: int
    title: str
    href: str | None = None
    raw_text: str
    normalized_text: str
    included: bool = True


class BookData(BaseModel):
    model_config = ConfigDict(extra="forbid")

    title: str
    author: str = ""
    language: str = "auto"
    description: str = ""
    cover_bytes: bytes | None = Field(default=None, exclude=True)
    cover_extension: str | None = None
    chapters: list[ChapterData]
    warnings: list[str] = Field(default_factory=list)


class BookPreviewChapter(BaseModel):
    position: int
    title: str
    text: str
    included: bool = True


class BookPreview(BaseModel):
    title: str
    author: str
    language: str
    chapters: list[BookPreviewChapter]
    warnings: list[str] = Field(default_factory=list)


class EditedChapter(BaseModel):
    model_config = ConfigDict(extra="forbid")

    position: int = Field(ge=0)
    title: str = Field(min_length=1, max_length=300)
    text: str
    included: bool = True


class GenerationOptions(BaseModel):
    model_config = ConfigDict(extra="forbid")

    voice_mode: VoiceMode = VoiceMode.PRESET
    speaker: str = "Vivian"
    voice_id: str | None = None
    voice_design: str | None = None
    language: str = "auto"
    quality: QualityMode = QualityMode.STANDARD
    output_formats: list[Literal["m4a", "m4b"]] = Field(default_factory=_default_output_formats)
    bitrate: str = "96k"
    temperature: float | None = Field(None, ge=0.01, le=3.0)
    top_p: float | None = Field(None, ge=0.01, le=1.0)
    top_k: int | None = Field(None, ge=1, le=200)
    repetition_penalty: float | None = Field(None, ge=1.0, le=2.0)
    seed: int = Field(42, ge=0, le=2**31 - 1)
    segment_target_chars: int = Field(280, ge=60, le=1000)
    segment_max_chars: int = Field(420, ge=100, le=1600)
    pause_sentence_ms: int = Field(260, ge=0, le=2000)
    pause_paragraph_ms: int = Field(620, ge=0, le=4000)
    pause_chapter_ms: int = Field(1200, ge=0, le=8000)


class JobSummary(BaseModel):
    id: str
    status: JobStatus
    title: str
    author: str
    language: str
    created_at: str
    updated_at: str
    progress: float
    completed_segments: int
    total_segments: int
    current_chapter: str | None = None
    generated_duration_seconds: float = 0
    realtime_factor: float | None = None
    error: str | None = None


class JobDetail(JobSummary):
    options: GenerationOptions
    source_filename: str
    chapters: list[dict[str, Any]]
    outputs: list[dict[str, Any]]
    recent_events: list[dict[str, Any]]
    retry_count: int = 0
    started_at: str | None = None
    finished_at: str | None = None
    estimated_remaining_seconds: float | None = None


class HealthComponent(BaseModel):
    status: Literal["ok", "loading", "degraded", "unavailable"]
    detail: str


class HealthResponse(BaseModel):
    status: Literal["ok", "degraded", "unavailable"]
    components: dict[str, HealthComponent]
