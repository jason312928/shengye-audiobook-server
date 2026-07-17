from __future__ import annotations

import json
from pathlib import Path

import pytest
from shengye.config import Settings
from shengye.db import Database
from shengye.domain import GenerationOptions
from shengye.jobs import JobService


def create_text_job(
    settings: Settings, database: Database, text: str = "第一章 开始\n这是测试正文。"
) -> str:
    staged = settings.staging_dir / "test.txt"
    staged.write_text(text, encoding="utf-8")
    return JobService(settings, database).create_from_staged(
        staged, "测试.txt", GenerationOptions()
    )


def test_job_persists_segments_and_manifest(settings: Settings, database: Database) -> None:
    job_id = create_text_job(settings, database)
    row = database.get_job(job_id)
    assert row is not None
    assert row["status"] == "queued"
    assert row["total_segments"] == 1
    assert (Path(row["work_dir"]) / "manifest.json").is_file()
    assert Path(row["chapters"][0]["raw_path"]).is_file()


def test_pause_resume_and_recovery(settings: Settings, database: Database) -> None:
    job_id = create_text_job(settings, database)
    claimed = database.claim_next_segment()
    assert claimed and claimed["status"] == "pending"
    assert database.request_action(job_id, "pause") == "pausing"
    assert database.mark_action_boundary(job_id) == "paused"
    assert database.request_action(job_id, "resume") == "queued"
    claimed_again = database.claim_next_segment()
    assert claimed_again is None
    assert database.recover_interrupted() == 1
    assert database.claim_next_segment() is not None


def test_voice_design_uses_dedicated_model(settings: Settings, database: Database) -> None:
    staged = settings.staging_dir / "design.txt"
    staged.write_text("第一章\n这是语音设计模型路由测试。", encoding="utf-8")
    job_id = JobService(settings, database).create_from_staged(
        staged,
        "design.txt",
        GenerationOptions(voice_mode="design", voice_design="沉稳温暖的女声"),
    )
    job = database.get_job(job_id)
    assert job is not None
    manifest = Path(job["work_dir"]) / "manifest.json"
    assert settings.tts_model_design in manifest.read_text(encoding="utf-8")


def test_clone_reference_content_is_part_of_cache_fingerprint(
    settings: Settings, database: Database
) -> None:
    voice_dir = settings.voices_dir / "voice-1"
    voice_dir.mkdir(parents=True)
    reference = voice_dir / "reference.flac"
    reference.write_bytes(b"first-reference-audio")
    database.create_voice(
        {
            "id": "voice-1",
            "name": "测试声音",
            "mode": "clone",
            "reference_audio_path": str(reference),
            "reference_text": "这是参考文本。",
            "language": "zh",
            "notes": "",
            "validation": {},
        }
    )

    service = JobService(settings, database)
    staged_one = settings.staging_dir / "clone-one.txt"
    staged_one.write_text("第一章\n这是用于严格缓存测试的正文。", encoding="utf-8")
    first_id = service.create_from_staged(
        staged_one,
        "clone-one.txt",
        GenerationOptions(voice_mode="clone", voice_id="voice-1"),
    )
    first = database.chapter_segments(first_id)[0]
    first_job = database.get_job(first_id)
    assert first_job is not None
    manifest = json.loads((Path(first_job["work_dir"]) / "manifest.json").read_text("utf-8"))
    fingerprint = manifest["generation_fingerprint"]
    assert fingerprint["voice"]["reference_text"] == "这是参考文本。"
    assert len(fingerprint["voice"]["reference_audio_sha256"]) == 64
    assert "qwen_tts_version" in fingerprint
    assert "model_revision" in fingerprint

    reference.write_bytes(b"second-reference-audio")
    staged_two = settings.staging_dir / "clone-two.txt"
    staged_two.write_text("第一章\n这是用于严格缓存测试的正文。", encoding="utf-8")
    second_id = service.create_from_staged(
        staged_two,
        "clone-two.txt",
        GenerationOptions(voice_mode="clone", voice_id="voice-1"),
    )
    second = database.chapter_segments(second_id)[0]
    assert first["input_hash"] != second["input_hash"]


def test_assembled_chapter_uses_container_duration(
    settings: Settings, database: Database
) -> None:
    job_id = create_text_job(settings, database)
    chapter_path = settings.jobs_dir / job_id / "chapters" / "0000.flac"
    database.complete_chapters(
        job_id,
        [{"position": 0, "path": chapter_path, "duration_seconds": 12.34}],
    )

    job = database.get_job(job_id)
    assert job is not None
    assert job["chapters"][0]["duration_seconds"] == pytest.approx(12.34)


def test_review_pagination_and_reopen_accepted_segment(
    settings: Settings, database: Database
) -> None:
    job_id = create_text_job(settings, database)
    segment = database.chapter_segments(job_id)[0]
    audio_path = settings.jobs_dir / job_id / "segments" / "accepted.flac"
    audio_path.write_bytes(b"placeholder")
    database.complete_segment(
        segment["id"],
        audio_path=audio_path,
        duration_seconds=1.0,
        generation_seconds=1.0,
        validation={"duration_seconds": 1.0},
    )
    database.accept_segment(segment["id"])

    accepted = database.list_review_segments(job_id, view="accepted")
    assert accepted["total"] == 1
    assert accepted["items"][0]["status"] == "accepted"
    database.reopen_segment(segment["id"])
    review = database.list_review_segments(job_id)
    assert review["review_total"] == 1
    assert review["items"][0]["status"] == "needs_review"
