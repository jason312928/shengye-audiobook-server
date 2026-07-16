from __future__ import annotations

from pathlib import Path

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
