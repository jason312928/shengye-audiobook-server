from __future__ import annotations

import json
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

    def __init__(self) -> None:
        self.seeds: list[int] = []

    def prepare_job(
        self,
        job_id: str,
        work_dir: Path,
        anchor_text: str,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> None:
        return None

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
        *,
        job_id: str,
    ) -> tuple[int, float]:
        self.seeds.append(options.seed)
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


class TextASR:
    def __init__(self, text: str) -> None:
        self.text = text
        self.calls = 0

    def transcribe(self, path: Path, language: str) -> str:
        self.calls += 1
        return self.text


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


def test_quality_failure_retries_and_preserves_audio_for_review(
    settings: Settings, database: Database
) -> None:
    staged = settings.staging_dir / "review.txt"
    staged.write_text("第一章\n这是需要回读校验的测试文本。", encoding="utf-8")
    job_id = JobService(settings, database).create_from_staged(
        staged, "review.txt", GenerationOptions(quality="high")
    )
    fake_tts = FakeTTS()
    worker = Worker(settings, database, fake_tts)
    worker.asr = FakeASR()  # type: ignore[assignment]
    worker.asr_medium = FakeASR()
    assert worker.process_once()
    assert worker.process_once()
    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "needs_review"
    assert segment["attempts"] == 3
    assert fake_tts.seeds == [42, 43, 44]
    assert Path(segment["audio_path"]).is_file()
    assert segment["asr_text"] == "完全不同的内容"
    assert segment["similarity"] < 0.72


def test_small_failure_escalates_to_medium_once(
    settings: Settings, database: Database
) -> None:
    staged = settings.staging_dir / "tiered-asr.txt"
    staged.write_text("第一章\n这是用于验证分级语音识别复检的完整文本。", encoding="utf-8")
    job_id = JobService(settings, database).create_from_staged(
        staged, "tiered-asr.txt", GenerationOptions(quality="high")
    )
    expected = str(database.chapter_segments(job_id)[0]["model_text"])
    worker = Worker(settings, database, FakeTTS())
    small = TextASR("完全不同的内容")
    medium = TextASR(expected)
    worker.asr = small  # type: ignore[assignment]
    worker.asr_medium = medium

    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "completed"
    assert small.calls == 1
    assert medium.calls == 1
    assert segment["asr_text"] == expected


def test_failed_segment_does_not_stop_remaining_segments(
    settings: Settings, database: Database
) -> None:
    staged = settings.staging_dir / "continue.txt"
    staged.write_text(
        "章节\n" + ("这是用于验证失败后继续生成其他片段的长文本。" * 30),
        encoding="utf-8",
    )
    job_id = JobService(settings, database).create_from_staged(
        staged,
        "continue.txt",
        GenerationOptions(quality="high", segment_target_chars=80, segment_max_chars=120),
    )
    worker = Worker(settings, database, FakeTTS())
    worker.asr = FakeASR()  # type: ignore[assignment]
    worker.asr_medium = FakeASR()
    while worker.process_once():
        pass
    segments = database.chapter_segments(job_id)
    assert len(segments) > 1
    assert all(item["status"] == "needs_review" for item in segments)
    assert all(item["attempts"] == 3 for item in segments)
    job = database.get_job(job_id)
    assert job is not None
    assert job["status"] == "failed"
    assert "需要人工复核" in job["error"]


def test_non_speech_segment_becomes_silence_without_tts_or_asr(
    settings: Settings, database: Database
) -> None:
    staged = settings.staging_dir / "filler.txt"
    staged.write_text("________________________________", encoding="utf-8")
    job_id = JobService(settings, database).create_from_staged(
        staged, "filler.txt", GenerationOptions(quality="high")
    )
    fake_tts = FakeTTS()
    worker = Worker(settings, database, fake_tts)
    small = TextASR("不应调用")
    worker.asr = small  # type: ignore[assignment]

    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "completed"
    assert segment["model_text"] == ""
    assert segment["generation_seconds"] == 0
    assert fake_tts.seeds == []
    assert small.calls == 0
    assert json.loads(segment["validation_json"])["skipped_tts"] is True
