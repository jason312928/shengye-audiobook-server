from __future__ import annotations

import json
import sqlite3
import uuid
from collections.abc import Iterator
from contextlib import contextmanager
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

from shengye.config import Settings
from shengye.domain import GenerationOptions, JobStatus, SegmentStatus


def utc_now() -> str:
    return datetime.now(UTC).isoformat()


SCHEMA = """
PRAGMA foreign_keys = ON;
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS jobs (
    id TEXT PRIMARY KEY,
    status TEXT NOT NULL,
    source_filename TEXT NOT NULL,
    source_sha256 TEXT NOT NULL,
    source_kind TEXT NOT NULL,
    title TEXT NOT NULL,
    author TEXT NOT NULL DEFAULT '',
    language TEXT NOT NULL DEFAULT 'auto',
    description TEXT NOT NULL DEFAULT '',
    cover_path TEXT,
    options_json TEXT NOT NULL,
    work_dir TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT,
    error TEXT,
    retry_count INTEGER NOT NULL DEFAULT 0,
    generated_duration_seconds REAL NOT NULL DEFAULT 0,
    generation_seconds REAL NOT NULL DEFAULT 0,
    model_load_seconds REAL NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_jobs_status_created ON jobs(status, created_at);

CREATE TABLE IF NOT EXISTS chapters (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    title TEXT NOT NULL,
    href TEXT,
    included INTEGER NOT NULL DEFAULT 1,
    raw_path TEXT NOT NULL,
    normalized_path TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    output_path TEXT,
    duration_seconds REAL NOT NULL DEFAULT 0,
    UNIQUE(job_id, position)
);

CREATE TABLE IF NOT EXISTS segments (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    chapter_id TEXT NOT NULL REFERENCES chapters(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    global_position INTEGER NOT NULL,
    source_text TEXT NOT NULL,
    model_text TEXT NOT NULL,
    pause_after_ms INTEGER NOT NULL DEFAULT 0,
    input_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    audio_path TEXT,
    duration_seconds REAL NOT NULL DEFAULT 0,
    generation_seconds REAL NOT NULL DEFAULT 0,
    validation_json TEXT,
    asr_text TEXT,
    similarity REAL,
    error TEXT,
    updated_at TEXT NOT NULL,
    UNIQUE(job_id, global_position)
);

CREATE INDEX IF NOT EXISTS idx_segments_job_status_pos ON segments(job_id, status, global_position);
CREATE INDEX IF NOT EXISTS idx_segments_hash_status ON segments(input_hash, status);

CREATE TABLE IF NOT EXISTS outputs (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    format TEXT NOT NULL,
    path TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    duration_seconds REAL NOT NULL,
    codec TEXT NOT NULL,
    bitrate INTEGER,
    sample_rate INTEGER,
    channels INTEGER,
    chapter_count INTEGER NOT NULL,
    report_path TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(job_id, format)
);

CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    job_id TEXT REFERENCES jobs(id) ON DELETE CASCADE,
    level TEXT NOT NULL,
    category TEXT NOT NULL,
    message TEXT NOT NULL,
    data_json TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_events_job_id ON events(job_id, id DESC);

CREATE TABLE IF NOT EXISTS voices (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    mode TEXT NOT NULL,
    speaker TEXT,
    reference_audio_path TEXT,
    reference_text TEXT,
    language TEXT NOT NULL DEFAULT 'auto',
    notes TEXT NOT NULL DEFAULT '',
    validation_json TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
"""


class Database:
    def __init__(self, settings: Settings) -> None:
        self.settings = settings

    def initialize(self) -> None:
        self.settings.ensure_directories()
        with self.connection() as connection:
            connection.executescript(SCHEMA)

    @contextmanager
    def connection(self) -> Iterator[sqlite3.Connection]:
        connection = sqlite3.connect(self.settings.database_path, timeout=10, isolation_level=None)
        connection.row_factory = sqlite3.Row
        connection.execute("PRAGMA foreign_keys = ON")
        connection.execute("PRAGMA busy_timeout = 5000")
        try:
            yield connection
        finally:
            connection.close()

    @contextmanager
    def transaction(self) -> Iterator[sqlite3.Connection]:
        with self.connection() as connection:
            connection.execute("BEGIN IMMEDIATE")
            try:
                yield connection
                connection.commit()
            except Exception:
                connection.rollback()
                raise

    def event(
        self,
        job_id: str | None,
        message: str,
        *,
        level: str = "info",
        category: str = "application",
        data: dict[str, Any] | None = None,
    ) -> None:
        with self.connection() as connection:
            connection.execute(
                "INSERT INTO events(job_id, level, category, message, data_json, created_at) VALUES(?,?,?,?,?,?)",
                (
                    job_id,
                    level,
                    category,
                    message,
                    json.dumps(data, ensure_ascii=False) if data else None,
                    utc_now(),
                ),
            )

    def create_job(
        self,
        *,
        job_id: str,
        source_filename: str,
        source_sha256: str,
        source_kind: str,
        title: str,
        author: str,
        language: str,
        description: str,
        cover_path: str | None,
        options: GenerationOptions,
        work_dir: Path,
        chapters: list[dict[str, Any]],
        segments: list[dict[str, Any]],
    ) -> None:
        now = utc_now()
        with self.transaction() as connection:
            connection.execute(
                """INSERT INTO jobs(
                    id,status,source_filename,source_sha256,source_kind,title,author,language,description,
                    cover_path,options_json,work_dir,created_at,updated_at
                ) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)""",
                (
                    job_id,
                    JobStatus.QUEUED,
                    source_filename,
                    source_sha256,
                    source_kind,
                    title,
                    author,
                    language,
                    description,
                    cover_path,
                    options.model_dump_json(),
                    str(work_dir),
                    now,
                    now,
                ),
            )
            connection.executemany(
                """INSERT INTO chapters(
                    id,job_id,position,title,href,included,raw_path,normalized_path,status
                ) VALUES(:id,:job_id,:position,:title,:href,:included,:raw_path,:normalized_path,'pending')""",
                chapters,
            )
            connection.executemany(
                """INSERT INTO segments(
                    id,job_id,chapter_id,position,global_position,source_text,model_text,pause_after_ms,
                    input_hash,status,updated_at
                ) VALUES(:id,:job_id,:chapter_id,:position,:global_position,:source_text,:model_text,
                    :pause_after_ms,:input_hash,'pending',:updated_at)""",
                segments,
            )
        self.event(job_id, "任务已创建并进入队列", category="job")

    def list_jobs(self, limit: int = 100) -> list[dict[str, Any]]:
        with self.connection() as connection:
            rows = connection.execute(
                """SELECT j.*,
                    COUNT(s.id) AS total_segments,
                    SUM(CASE WHEN s.status IN ('completed','accepted') THEN 1 ELSE 0 END) AS completed_segments,
                    (SELECT c.title FROM chapters c JOIN segments cs ON cs.chapter_id=c.id
                     WHERE cs.job_id=j.id AND cs.status='processing' LIMIT 1) AS current_chapter
                FROM jobs j LEFT JOIN segments s ON s.job_id=j.id
                GROUP BY j.id ORDER BY j.created_at DESC LIMIT ?""",
                (limit,),
            ).fetchall()
        return [dict(row) for row in rows]

    def get_job(self, job_id: str) -> dict[str, Any] | None:
        with self.connection() as connection:
            row = connection.execute(
                """SELECT j.*,
                    COUNT(s.id) AS total_segments,
                    SUM(CASE WHEN s.status IN ('completed','accepted') THEN 1 ELSE 0 END) AS completed_segments,
                    (SELECT c.title FROM chapters c JOIN segments cs ON cs.chapter_id=c.id
                     WHERE cs.job_id=j.id AND cs.status='processing' LIMIT 1) AS current_chapter
                FROM jobs j LEFT JOIN segments s ON s.job_id=j.id
                WHERE j.id=? GROUP BY j.id""",
                (job_id,),
            ).fetchone()
            if row is None:
                return None
            result = dict(row)
            result["chapters"] = [
                dict(item)
                for item in connection.execute(
                    """SELECT c.id,c.job_id,c.position,c.title,c.href,c.included,c.raw_path,
                    c.normalized_path,c.output_path,
                    CASE WHEN c.output_path IS NOT NULL THEN c.duration_seconds
                         ELSE COALESCE(SUM(s.duration_seconds),0) END duration_seconds,
                    COUNT(s.id) total_segments,
                    SUM(CASE WHEN s.status IN ('completed','accepted') THEN 1 ELSE 0 END) completed_segments,
                    CASE
                        WHEN COUNT(s.id)=0 THEN 'pending'
                        WHEN SUM(CASE WHEN s.status IN ('completed','accepted') THEN 1 ELSE 0 END)=COUNT(s.id)
                            THEN 'completed'
                        WHEN SUM(CASE WHEN s.status='processing' THEN 1 ELSE 0 END)>0 THEN 'running'
                        WHEN SUM(CASE WHEN s.status IN ('failed','needs_review') THEN 1 ELSE 0 END)>0
                            THEN 'needs_review'
                        ELSE 'pending'
                    END status
                    FROM chapters c LEFT JOIN segments s ON s.chapter_id=c.id
                    WHERE c.job_id=? GROUP BY c.id ORDER BY c.position""",
                    (job_id,),
                ).fetchall()
            ]
            result["outputs"] = [
                dict(item)
                for item in connection.execute(
                    "SELECT * FROM outputs WHERE job_id=? ORDER BY format", (job_id,)
                ).fetchall()
            ]
            result["recent_events"] = [
                dict(item)
                for item in connection.execute(
                    "SELECT * FROM events WHERE job_id=? ORDER BY id DESC LIMIT 100", (job_id,)
                ).fetchall()
            ]
            return result

    def get_segment(self, segment_id: str) -> dict[str, Any] | None:
        with self.connection() as connection:
            row = connection.execute("SELECT * FROM segments WHERE id=?", (segment_id,)).fetchone()
            return dict(row) if row else None

    def list_review_segments(
        self, job_id: str, *, page: int = 1, page_size: int = 10, view: str = "review"
    ) -> dict[str, Any]:
        statuses = ("accepted",) if view == "accepted" else ("failed", "needs_review")
        placeholders = ",".join("?" for _ in statuses)
        offset = (page - 1) * page_size
        with self.connection() as connection:
            counts = connection.execute(
                """SELECT
                SUM(CASE WHEN status IN ('failed','needs_review') THEN 1 ELSE 0 END) review_total,
                SUM(CASE WHEN status='accepted' THEN 1 ELSE 0 END) accepted_total
                FROM segments WHERE job_id=?""",
                (job_id,),
            ).fetchone()
            total = int(
                connection.execute(
                    f"SELECT COUNT(*) FROM segments WHERE job_id=? AND status IN ({placeholders})",
                    (job_id, *statuses),
                ).fetchone()[0]
            )
            rows = connection.execute(
                f"""SELECT s.*, c.title chapter_title FROM segments s
                JOIN chapters c ON c.id=s.chapter_id
                WHERE s.job_id=? AND s.status IN ({placeholders})
                ORDER BY s.global_position LIMIT ? OFFSET ?""",
                (job_id, *statuses, page_size, offset),
            ).fetchall()
            return {
                "items": [dict(row) for row in rows],
                "page": page,
                "page_size": page_size,
                "pages": (total + page_size - 1) // page_size,
                "total": total,
                "review_total": int(counts["review_total"] or 0),
                "accepted_total": int(counts["accepted_total"] or 0),
            }

    def get_voice(self, voice_id: str) -> dict[str, Any] | None:
        with self.connection() as connection:
            row = connection.execute("SELECT * FROM voices WHERE id=?", (voice_id,)).fetchone()
            return dict(row) if row else None

    def list_voices(self) -> list[dict[str, Any]]:
        with self.connection() as connection:
            return [
                dict(row)
                for row in connection.execute(
                    "SELECT * FROM voices ORDER BY created_at DESC"
                ).fetchall()
            ]

    def create_voice(self, voice: dict[str, Any]) -> None:
        now = utc_now()
        with self.connection() as connection:
            connection.execute(
                """INSERT INTO voices(id,name,mode,speaker,reference_audio_path,reference_text,language,notes,
                validation_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)""",
                (
                    voice["id"],
                    voice["name"],
                    voice["mode"],
                    voice.get("speaker"),
                    voice.get("reference_audio_path"),
                    voice.get("reference_text"),
                    voice.get("language", "auto"),
                    voice.get("notes", ""),
                    json.dumps(voice.get("validation"), ensure_ascii=False)
                    if voice.get("validation")
                    else None,
                    now,
                    now,
                ),
            )

    def delete_voice(self, voice_id: str) -> Path | None:
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT reference_audio_path FROM voices WHERE id=?", (voice_id,)
            ).fetchone()
            if row is None:
                raise KeyError(voice_id)
            in_use = connection.execute(
                "SELECT COUNT(*) FROM jobs WHERE json_extract(options_json,'$.voice_id')=? AND status NOT IN ('completed','cancelled','failed')",
                (voice_id,),
            ).fetchone()[0]
            if in_use:
                raise ValueError("声音正被未结束任务使用")
            connection.execute("DELETE FROM voices WHERE id=?", (voice_id,))
            return Path(row["reference_audio_path"]) if row["reference_audio_path"] else None

    def update_segment_text(self, segment_id: str, text: str, input_hash: str) -> str:
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT job_id FROM segments WHERE id=?", (segment_id,)
            ).fetchone()
            if row is None:
                raise KeyError(segment_id)
            connection.execute(
                """UPDATE segments SET model_text=?,input_hash=?,status='pending',attempts=0,error=NULL,
                audio_path=NULL,duration_seconds=0,generation_seconds=0,validation_json=NULL,asr_text=NULL,
                similarity=NULL,updated_at=? WHERE id=?""",
                (text, input_hash, utc_now(), segment_id),
            )
            connection.execute(
                """UPDATE jobs SET status='queued',error=NULL,finished_at=NULL,updated_at=?,
                generated_duration_seconds=(SELECT COALESCE(SUM(duration_seconds),0) FROM segments
                    WHERE job_id=? AND status IN ('completed','accepted')),
                generation_seconds=(SELECT COALESCE(SUM(generation_seconds),0) FROM segments
                    WHERE job_id=? AND status IN ('completed','accepted')) WHERE id=?""",
                (utc_now(), row["job_id"], row["job_id"], row["job_id"]),
            )
            connection.execute("DELETE FROM outputs WHERE job_id=?", (row["job_id"],))
            return str(row["job_id"])

    def accept_segment(self, segment_id: str) -> str:
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT job_id,audio_path FROM segments WHERE id=?", (segment_id,)
            ).fetchone()
            if row is None:
                raise KeyError(segment_id)
            if not row["audio_path"]:
                raise ValueError("当前片段没有可接受的音频")
            connection.execute(
                "UPDATE segments SET status='accepted',error=NULL,updated_at=? WHERE id=?",
                (utc_now(), segment_id),
            )
            connection.execute(
                """UPDATE jobs SET status='queued',error=NULL,finished_at=NULL,updated_at=?,
                generated_duration_seconds=(SELECT COALESCE(SUM(duration_seconds),0) FROM segments
                    WHERE job_id=? AND status IN ('completed','accepted')),
                generation_seconds=(SELECT COALESCE(SUM(generation_seconds),0) FROM segments
                    WHERE job_id=? AND status IN ('completed','accepted')) WHERE id=?""",
                (utc_now(), row["job_id"], row["job_id"], row["job_id"]),
            )
            return str(row["job_id"])

    def reopen_segment(self, segment_id: str) -> str:
        now = utc_now()
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT job_id,status FROM segments WHERE id=?", (segment_id,)
            ).fetchone()
            if row is None:
                raise KeyError(segment_id)
            if row["status"] != SegmentStatus.ACCEPTED:
                raise ValueError("只有已人工接受的片段可以撤销")
            connection.execute(
                """UPDATE segments SET status='needs_review',
                error='已撤销人工接受；可试听、修改或重新生成',updated_at=? WHERE id=?""",
                (now, segment_id),
            )
            connection.execute(
                """UPDATE jobs SET status='failed',error='有片段撤销了人工接受，需要重新处理',
                updated_at=?,finished_at=?,generated_duration_seconds=(
                    SELECT COALESCE(SUM(duration_seconds),0) FROM segments
                    WHERE job_id=? AND status IN ('completed','accepted')) WHERE id=?""",
                (now, now, row["job_id"], row["job_id"]),
            )
            connection.execute("DELETE FROM outputs WHERE job_id=?", (row["job_id"],))
            return str(row["job_id"])

    def request_action(self, job_id: str, action: str) -> str:
        transitions: dict[str, dict[str, str]] = {
            "pause": {JobStatus.QUEUED: JobStatus.PAUSED, JobStatus.RUNNING: JobStatus.PAUSING},
            "resume": {JobStatus.PAUSED: JobStatus.QUEUED},
            "cancel": {
                JobStatus.QUEUED: JobStatus.CANCELLED,
                JobStatus.PAUSED: JobStatus.CANCELLED,
                JobStatus.RUNNING: JobStatus.CANCELLING,
                JobStatus.PAUSING: JobStatus.CANCELLING,
            },
            "retry": {JobStatus.FAILED: JobStatus.QUEUED, JobStatus.CANCELLED: JobStatus.QUEUED},
        }
        with self.transaction() as connection:
            row = connection.execute("SELECT status FROM jobs WHERE id=?", (job_id,)).fetchone()
            if row is None:
                raise KeyError(job_id)
            target = transitions.get(action, {}).get(row["status"])
            if target is None:
                raise ValueError(f"任务状态 {row['status']} 不能执行 {action}")
            connection.execute(
                "UPDATE jobs SET status=?, error=NULL, updated_at=?, retry_count=retry_count+? WHERE id=?",
                (target, utc_now(), 1 if action == "retry" else 0, job_id),
            )
            if action == "retry":
                connection.execute(
                    "UPDATE segments SET status='pending', error=NULL, updated_at=? WHERE job_id=? AND status IN ('failed','needs_review')",
                    (utc_now(), job_id),
                )
        self.event(job_id, f"已请求操作：{action}", category="job")
        return str(target)

    def recover_interrupted(self) -> int:
        now = utc_now()
        with self.transaction() as connection:
            cursor = connection.execute(
                "UPDATE segments SET status='pending', error='worker restart recovery', updated_at=? WHERE status='processing'",
                (now,),
            )
            connection.execute(
                "UPDATE jobs SET status='queued', updated_at=? WHERE status IN ('running','assembling')",
                (now,),
            )
            connection.execute(
                "UPDATE jobs SET status='paused', updated_at=? WHERE status='pausing'",
                (now,),
            )
            connection.execute(
                "UPDATE jobs SET status='cancelled', updated_at=?, finished_at=? WHERE status='cancelling'",
                (now, now),
            )
            return cursor.rowcount

    def claim_next_segment(self) -> dict[str, Any] | None:
        now = utc_now()
        with self.transaction() as connection:
            job = connection.execute(
                "SELECT * FROM jobs WHERE status IN ('queued','running') ORDER BY created_at LIMIT 1"
            ).fetchone()
            if job is None:
                return None
            if job["status"] == JobStatus.QUEUED:
                connection.execute(
                    "UPDATE jobs SET status='running', started_at=COALESCE(started_at,?), updated_at=? WHERE id=?",
                    (now, now, job["id"]),
                )
            segment = connection.execute(
                """SELECT s.*, j.options_json, j.work_dir, j.language, j.title, j.author, j.cover_path,
                    c.title chapter_title, c.position chapter_position,
                    (SELECT anchor.model_text FROM segments anchor WHERE anchor.job_id=j.id
                     ORDER BY LENGTH(anchor.model_text) DESC, anchor.global_position LIMIT 1)
                    AS voice_anchor_text
                FROM segments s JOIN jobs j ON j.id=s.job_id JOIN chapters c ON c.id=s.chapter_id
                WHERE s.job_id=? AND s.status='pending' ORDER BY s.global_position LIMIT 1""",
                (job["id"],),
            ).fetchone()
            if segment is None:
                counts = connection.execute(
                    """SELECT
                    SUM(CASE WHEN status NOT IN ('completed','accepted') THEN 1 ELSE 0 END) incomplete,
                    SUM(CASE WHEN status='processing' THEN 1 ELSE 0 END) processing,
                    SUM(CASE WHEN status IN ('failed','needs_review') THEN 1 ELSE 0 END) review
                    FROM segments WHERE job_id=?""",
                    (job["id"],),
                ).fetchone()
                incomplete = int(counts["incomplete"] or 0)
                processing = int(counts["processing"] or 0)
                review = int(counts["review"] or 0)
                if processing:
                    return None
                if review and review == incomplete:
                    message = f"{review} 个片段需要人工复核；其余片段已继续生成"
                    connection.execute(
                        "UPDATE jobs SET status='failed',error=?,updated_at=?,finished_at=? WHERE id=?",
                        (message, now, now, job["id"]),
                    )
                    return None
                if incomplete:
                    return None
                return {"job_complete": True, **dict(job)}
            connection.execute(
                "UPDATE segments SET status='processing', attempts=attempts+1, updated_at=? WHERE id=?",
                (now, segment["id"]),
            )
            return dict(segment)

    def cache_hit(self, input_hash: str) -> dict[str, Any] | None:
        with self.connection() as connection:
            row = connection.execute(
                """SELECT audio_path,duration_seconds,validation_json,asr_text,similarity FROM segments
                WHERE input_hash=? AND status IN ('completed','accepted') AND audio_path IS NOT NULL
                AND attempts=1
                ORDER BY updated_at DESC LIMIT 1""",
                (input_hash,),
            ).fetchone()
            if row and Path(row["audio_path"]).is_file():
                return dict(row)
            return None

    def complete_segment(
        self,
        segment_id: str,
        *,
        audio_path: Path,
        duration_seconds: float,
        generation_seconds: float,
        validation: dict[str, Any],
        asr_text: str | None = None,
        similarity: float | None = None,
        status: SegmentStatus = SegmentStatus.COMPLETED,
    ) -> None:
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT job_id FROM segments WHERE id=?", (segment_id,)
            ).fetchone()
            if row is None:
                raise KeyError(segment_id)
            connection.execute(
                """UPDATE segments SET status=?,audio_path=?,duration_seconds=?,generation_seconds=?,
                validation_json=?,asr_text=?,similarity=?,error=NULL,updated_at=? WHERE id=?""",
                (
                    status,
                    str(audio_path),
                    duration_seconds,
                    generation_seconds,
                    json.dumps(validation, ensure_ascii=False),
                    asr_text,
                    similarity,
                    utc_now(),
                    segment_id,
                ),
            )
            connection.execute(
                """UPDATE jobs SET generated_duration_seconds=(SELECT COALESCE(SUM(duration_seconds),0) FROM segments WHERE job_id=?),
                generation_seconds=(SELECT COALESCE(SUM(generation_seconds),0) FROM segments WHERE job_id=?),updated_at=? WHERE id=?""",
                (row["job_id"], row["job_id"], utc_now(), row["job_id"]),
            )

    def fail_segment(
        self,
        segment_id: str,
        error: str,
        *,
        retry: bool,
        audio_path: Path | None = None,
        generation_seconds: float | None = None,
        validation: dict[str, Any] | None = None,
        asr_text: str | None = None,
        similarity: float | None = None,
    ) -> None:
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT s.job_id,s.attempts,j.options_json FROM segments s JOIN jobs j ON j.id=s.job_id WHERE s.id=?",
                (segment_id,),
            ).fetchone()
            if row is None:
                raise KeyError(segment_id)
            status = SegmentStatus.PENDING if retry else SegmentStatus.NEEDS_REVIEW
            updates = ["status=?", "error=?", "updated_at=?"]
            values: list[Any] = [status, error[:2000], utc_now()]
            if audio_path is not None:
                updates.append("audio_path=?")
                values.append(str(audio_path))
            if generation_seconds is not None:
                updates.append("generation_seconds=?")
                values.append(generation_seconds)
            if validation is not None:
                updates.extend(["validation_json=?", "duration_seconds=?"])
                values.extend(
                    [json.dumps(validation, ensure_ascii=False), validation["duration_seconds"]]
                )
            if asr_text is not None:
                updates.append("asr_text=?")
                values.append(asr_text)
            if similarity is not None:
                updates.append("similarity=?")
                values.append(similarity)
            values.append(segment_id)
            connection.execute(
                f"UPDATE segments SET {','.join(updates)} WHERE id=?",
                values,
            )
            connection.execute(
                "UPDATE jobs SET updated_at=? WHERE id=?", (utc_now(), row["job_id"])
            )

    def mark_action_boundary(self, job_id: str) -> str | None:
        with self.transaction() as connection:
            row = connection.execute("SELECT status FROM jobs WHERE id=?", (job_id,)).fetchone()
            if row is None:
                return None
            if row["status"] == JobStatus.PAUSING:
                connection.execute(
                    "UPDATE jobs SET status='paused',updated_at=? WHERE id=?", (utc_now(), job_id)
                )
                return JobStatus.PAUSED
            if row["status"] == JobStatus.CANCELLING:
                now = utc_now()
                connection.execute(
                    "UPDATE jobs SET status='cancelled',updated_at=?,finished_at=? WHERE id=?",
                    (now, now, job_id),
                )
                return JobStatus.CANCELLED
            return str(row["status"])

    def set_job_status(self, job_id: str, status: JobStatus, *, error: str | None = None) -> None:
        now = utc_now()
        finished = (
            now if status in {JobStatus.COMPLETED, JobStatus.FAILED, JobStatus.CANCELLED} else None
        )
        with self.connection() as connection:
            connection.execute(
                "UPDATE jobs SET status=?,error=?,updated_at=?,finished_at=COALESCE(?,finished_at) WHERE id=?",
                (status, error, now, finished, job_id),
            )

    def add_output(self, job_id: str, output: dict[str, Any]) -> None:
        with self.connection() as connection:
            connection.execute(
                """INSERT OR REPLACE INTO outputs(
                    id,job_id,format,path,size_bytes,duration_seconds,codec,bitrate,sample_rate,channels,
                    chapter_count,report_path,created_at
                ) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)""",
                (
                    str(uuid.uuid4()),
                    job_id,
                    output["format"],
                    output["path"],
                    output["size_bytes"],
                    output["duration_seconds"],
                    output["codec"],
                    output.get("bitrate"),
                    output.get("sample_rate"),
                    output.get("channels"),
                    output["chapter_count"],
                    output.get("report_path"),
                    utc_now(),
                ),
            )

    def complete_chapters(self, job_id: str, chapters: list[dict[str, Any]]) -> None:
        with self.transaction() as connection:
            for chapter in chapters:
                connection.execute(
                    """UPDATE chapters SET status='completed',output_path=?,duration_seconds=?
                    WHERE job_id=? AND position=?""",
                    (
                        str(chapter["path"]),
                        float(chapter["duration_seconds"]),
                        job_id,
                        int(chapter["position"]),
                    ),
                )

    def chapter_segments(self, job_id: str) -> list[dict[str, Any]]:
        with self.connection() as connection:
            rows = connection.execute(
                """SELECT s.*,c.title chapter_title,c.position chapter_position,j.*
                FROM segments s JOIN chapters c ON c.id=s.chapter_id JOIN jobs j ON j.id=s.job_id
                WHERE s.job_id=? ORDER BY s.global_position""",
                (job_id,),
            ).fetchall()
            return [dict(row) for row in rows]

    def job_and_segments_for_assembly(
        self, job_id: str
    ) -> tuple[dict[str, Any], list[dict[str, Any]]]:
        with self.connection() as connection:
            job_row = connection.execute("SELECT * FROM jobs WHERE id=?", (job_id,)).fetchone()
            if job_row is None:
                raise KeyError(job_id)
            rows = connection.execute(
                """SELECT s.id,s.chapter_id,s.position,s.global_position,s.audio_path,s.duration_seconds,
                s.pause_after_ms,s.status,c.title chapter_title,c.position chapter_position
                FROM segments s JOIN chapters c ON c.id=s.chapter_id
                WHERE s.job_id=? ORDER BY s.global_position""",
                (job_id,),
            ).fetchall()
            return dict(job_row), [dict(row) for row in rows]

    def delete_job(self, job_id: str) -> Path:
        with self.transaction() as connection:
            row = connection.execute(
                "SELECT work_dir,status FROM jobs WHERE id=?", (job_id,)
            ).fetchone()
            if row is None:
                raise KeyError(job_id)
            if row["status"] in {
                JobStatus.RUNNING,
                JobStatus.ASSEMBLING,
                JobStatus.PAUSING,
                JobStatus.CANCELLING,
            }:
                raise ValueError("运行中的任务不能删除")
            connection.execute("DELETE FROM jobs WHERE id=?", (job_id,))
            return Path(row["work_dir"])
