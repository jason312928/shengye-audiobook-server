from __future__ import annotations

from pathlib import Path

import numpy as np
import soundfile as sf
from shengye.config import Settings
from shengye.db import Database
from shengye.domain import GenerationOptions
from shengye.jobs import JobService
from shengye.worker import Worker


class FakeTTS:
    model_id = "fake/model"
    load_seconds = 0.01

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> tuple[int, float]:
        sample_rate = 24000
        duration = max(1.0, len(text) / 5)
        samples = np.arange(int(sample_rate * duration))
        audio = (0.12 * np.sin(2 * np.pi * 220 * samples / sample_rate)).astype(np.float32)
        destination.parent.mkdir(parents=True, exist_ok=True)
        sf.write(destination, audio, sample_rate, format="FLAC")
        return sample_rate, 0.1


class FakeASR:
    def transcribe(self, path: Path, language: str) -> str:
        return "完全不同的内容"


def test_worker_generates_and_validates_segment(settings: Settings, database: Database) -> None:
    staged = settings.staging_dir / "worker.txt"
    staged.write_text("第一章\n这是一段足够长的测试文本，用来验证后台生成片段。", encoding="utf-8")
    job_id = JobService(settings, database).create_from_staged(
        staged, "worker.txt", GenerationOptions(quality="fast")
    )
    worker = Worker(settings, database, FakeTTS())
    assert worker.process_once()
    row = database.get_job(job_id)
    assert row is not None
    assert row["completed_segments"] == 1
    assert row["chapters"][0]["status"] == "completed"
    assert row["chapters"][0]["duration_seconds"] > 0
    segment = database.chapter_segments(job_id)[0]
    assert Path(segment["audio_path"]).is_file()
    assert segment["status"] == "completed"


def test_quality_failure_preserves_audio_for_review(
    settings: Settings, database: Database
) -> None:
    staged = settings.staging_dir / "review.txt"
    staged.write_text("第一章\n这是需要回读校验的测试文本。", encoding="utf-8")
    job_id = JobService(settings, database).create_from_staged(
        staged, "review.txt", GenerationOptions(quality="high")
    )
    worker = Worker(settings, database, FakeTTS())
    worker.asr = FakeASR()  # type: ignore[assignment]
    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "needs_review"
    assert segment["attempts"] == 1
    assert Path(segment["audio_path"]).is_file()
    assert segment["asr_text"] == "完全不同的内容"
    assert segment["similarity"] < 0.72
