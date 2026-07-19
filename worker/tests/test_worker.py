from __future__ import annotations

import hashlib
import json
import uuid
from pathlib import Path

import numpy as np
import soundfile as sf
from audiobook.config import Settings
from audiobook.db import Database
from audiobook.domain import GenerationOptions
from audiobook.worker import Worker


class FakeTTS:
    model_id = "fake/model"
    load_seconds = 0.01

    def __init__(self) -> None:
        self.seeds: list[int] = []

    def prepare_job(self, *args: object, **kwargs: object) -> None:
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


class TextASR:
    def __init__(self, text: str) -> None:
        self.text = text
        self.calls = 0

    def transcribe(self, path: Path, language: str) -> str:
        self.calls += 1
        return self.text


def seed_job(
    settings: Settings,
    database: Database,
    text: str,
    options: GenerationOptions,
    *,
    segments: int = 1,
    model_text: str | None = None,
) -> str:
    job_id = str(uuid.uuid4())
    chapter_id = str(uuid.uuid4())
    work_dir = settings.jobs_dir / job_id
    for name in ("source", "text", "segments", "validation", "chapters", "output", "logs"):
        (work_dir / name).mkdir(parents=True)
    raw_path = work_dir / "text" / "0000-raw.txt"
    normalized_path = work_dir / "text" / "0000-normalized.txt"
    raw_path.write_text(text, encoding="utf-8")
    normalized_path.write_text(text, encoding="utf-8")
    segment_rows = []
    for position in range(segments):
        current = (
            model_text if model_text is not None else f"{text}{position if segments > 1 else ''}"
        )
        segment_rows.append(
            {
                "id": str(uuid.uuid4()),
                "job_id": job_id,
                "chapter_id": chapter_id,
                "position": position,
                "global_position": position,
                "source_text": text,
                "model_text": current,
                "pause_after_ms": 260,
                "input_hash": hashlib.sha256(current.encode()).hexdigest(),
                "updated_at": "2026-01-01T00:00:00+00:00",
            }
        )
    database.create_job(
        job_id=job_id,
        source_filename="worker.txt",
        source_sha256=hashlib.sha256(text.encode()).hexdigest(),
        source_kind="txt",
        title="测试",
        author="",
        language="zh",
        description="",
        cover_path=None,
        options=options,
        work_dir=work_dir,
        chapters=[
            {
                "id": chapter_id,
                "job_id": job_id,
                "position": 0,
                "title": "正文",
                "href": None,
                "included": 1,
                "raw_path": str(raw_path),
                "normalized_path": str(normalized_path),
            }
        ],
        segments=segment_rows,
    )
    return job_id


def test_worker_generates_segment(settings: Settings, database: Database) -> None:
    job_id = seed_job(
        settings, database, "这是一段足够长的测试文本。", GenerationOptions(quality="fast")
    )
    worker = Worker(settings, database, FakeTTS())
    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "completed"
    assert Path(segment["audio_path"]).is_file()


def test_quality_failure_retries_and_preserves_audio(
    settings: Settings, database: Database
) -> None:
    job_id = seed_job(
        settings, database, "这是需要回读校验的测试文本。", GenerationOptions(quality="high")
    )
    tts = FakeTTS()
    worker = Worker(settings, database, tts)
    worker.asr = TextASR("完全不同的内容")  # type: ignore[assignment]
    worker.asr_medium = TextASR("完全不同的内容")
    assert worker.process_once()
    assert worker.process_once()
    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "needs_review"
    assert segment["attempts"] == 3
    assert tts.seeds == [42, 43, 44]
    assert Path(segment["audio_path"]).is_file()


def test_medium_asr_can_accept(settings: Settings, database: Database) -> None:
    expected = "这是用于验证分级语音识别复检的完整文本。"
    job_id = seed_job(settings, database, expected, GenerationOptions(quality="high"))
    worker = Worker(settings, database, FakeTTS())
    worker.asr = TextASR("完全不同的内容")  # type: ignore[assignment]
    medium = TextASR(expected)
    worker.asr_medium = medium
    assert worker.process_once()
    assert database.chapter_segments(job_id)[0]["status"] == "completed"
    assert medium.calls == 1


def test_failed_segment_does_not_stop_remaining(settings: Settings, database: Database) -> None:
    job_id = seed_job(
        settings,
        database,
        "这是用于验证失败后继续生成其他片段的文本。",
        GenerationOptions(quality="high"),
        segments=3,
    )
    worker = Worker(settings, database, FakeTTS())
    worker.asr = TextASR("完全不同")  # type: ignore[assignment]
    worker.asr_medium = TextASR("完全不同")
    while worker.process_once():
        pass
    rows = database.chapter_segments(job_id)
    assert all(row["status"] == "needs_review" for row in rows)
    assert all(row["attempts"] == 3 for row in rows)


def test_non_speech_becomes_silence(settings: Settings, database: Database) -> None:
    job_id = seed_job(
        settings,
        database,
        "________________________________",
        GenerationOptions(quality="high"),
        model_text="",
    )
    tts = FakeTTS()
    worker = Worker(settings, database, tts)
    asr = TextASR("不应调用")
    worker.asr = asr  # type: ignore[assignment]
    assert worker.process_once()
    segment = database.chapter_segments(job_id)[0]
    assert segment["status"] == "completed"
    assert tts.seeds == []
    assert asr.calls == 0
    assert json.loads(segment["validation_json"])["skipped_tts"] is True
