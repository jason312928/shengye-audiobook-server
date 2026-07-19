from __future__ import annotations

import json
import uuid
from collections.abc import Iterator
from contextlib import contextmanager
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Any

from sqlalchemy import create_engine, delete, event, func, select, update
from sqlalchemy.orm import Session, sessionmaker

from audiobook.config import Settings
from audiobook.domain import GenerationOptions, JobStatus, SegmentStatus
from audiobook.models import Chapter, Event, Job, Output, Segment, Voice, model_dict


def utc_now() -> str:
    return datetime.now(UTC).isoformat()


class Database:
    def __init__(self, settings: Settings) -> None:
        self.settings = settings
        engine_options: dict[str, Any] = {"pool_pre_ping": True}
        self.is_sqlite = settings.database_url.startswith("sqlite")
        if self.is_sqlite:
            engine_options["connect_args"] = {"check_same_thread": False, "timeout": 30}
        else:
            engine_options.update(pool_size=5, max_overflow=5, pool_recycle=1800)
        self.engine = create_engine(settings.database_url, **engine_options)
        if self.is_sqlite:
            event.listen(self.engine, "connect", self._configure_sqlite)
        self._sessions = sessionmaker(self.engine, expire_on_commit=False)

    @staticmethod
    def _configure_sqlite(dbapi_connection: Any, _: Any) -> None:
        cursor = dbapi_connection.cursor()
        try:
            cursor.execute("PRAGMA foreign_keys=ON")
            cursor.execute("PRAGMA journal_mode=WAL")
            cursor.execute("PRAGMA synchronous=NORMAL")
            cursor.execute("PRAGMA busy_timeout=30000")
        finally:
            cursor.close()

    def initialize(self) -> None:
        # Controller owns DDL via db/schema.sql; the worker only ensures
        # required directories exist and applies the same schema as a
        # safety net for first-boot scenarios (e.g. running tests before
        # the Controller has started). CREATE TABLE IF NOT EXISTS makes
        # the statement idempotent so the two processes cannot diverge.
        self.settings.ensure_directories()
        self._apply_schema_if_present()

    def _apply_schema_if_present(self) -> None:
        from pathlib import Path

        from sqlalchemy import text

        # Walk up from cwd to find the project-root db/schema.sql so
        # the worker picks it up regardless of where pytest is invoked.
        candidates: list[Path] = [
            Path(self.settings.data_dir) / "db" / "schema.sql",
        ]
        cwd = Path.cwd()
        for ancestor in [cwd, *cwd.parents]:
            candidates.append(ancestor / "db" / "schema.sql")
        schema_path = next((p for p in candidates if p.is_file()), None)
        if schema_path is None:
            return
        raw = schema_path.read_text(encoding="utf-8")
        statements: list[str] = []
        cleaned: list[str] = []
        for line in raw.splitlines():
            stripped = line.strip()
            if stripped.startswith("--") or not stripped:
                continue
            if "--" in line:
                line = line.split("--", 1)[0]
            cleaned.append(line)
        for chunk in "\n".join(cleaned).split(";"):
            chunk = chunk.strip()
            if chunk:
                statements.append(chunk)
        with self.engine.begin() as conn:
            for stmt in statements:
                conn.execute(text(stmt))

    @contextmanager
    def connection(self) -> Iterator[Session]:
        with self._sessions() as session:
            yield session

    @contextmanager
    def transaction(self) -> Iterator[Session]:
        with self._sessions.begin() as session:
            yield session

    def event(
        self,
        job_id: str | None,
        message: str,
        *,
        level: str = "info",
        category: str = "application",
        data: dict[str, Any] | None = None,
    ) -> None:
        with self.transaction() as session:
            session.add(
                Event(
                    job_id=job_id,
                    level=level,
                    category=category,
                    message=message,
                    data_json=json.dumps(data, ensure_ascii=False) if data else None,
                    created_at=utc_now(),
                )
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
        with self.transaction() as session:
            session.add(
                Job(
                    id=job_id,
                    status=JobStatus.QUEUED,
                    source_filename=source_filename,
                    source_sha256=source_sha256,
                    source_kind=source_kind,
                    title=title,
                    author=author,
                    language=language,
                    description=description,
                    cover_path=cover_path,
                    options_json=options.model_dump_json(),
                    work_dir=str(work_dir),
                    created_at=now,
                    updated_at=now,
                )
            )
            session.add_all(
                Chapter(
                    id=item["id"],
                    job_id=item["job_id"],
                    position=item["position"],
                    title=item["title"],
                    href=item.get("href"),
                    included=int(item["included"]),
                    raw_path=item["raw_path"],
                    normalized_path=item["normalized_path"],
                    status="pending",
                )
                for item in chapters
            )
            session.add_all(
                Segment(
                    id=item["id"],
                    job_id=item["job_id"],
                    chapter_id=item["chapter_id"],
                    position=item["position"],
                    global_position=item["global_position"],
                    source_text=item["source_text"],
                    model_text=item["model_text"],
                    pause_after_ms=item["pause_after_ms"],
                    input_hash=item["input_hash"],
                    status="pending",
                    updated_at=item["updated_at"],
                )
                for item in segments
            )
        self.event(job_id, "任务已创建并进入队列", category="job")

    @staticmethod
    def _summary_values(session: Session, job_id: str) -> tuple[int, int, str | None]:
        total, completed = session.execute(
            select(
                func.count(Segment.id),
                func.count(Segment.id).filter(
                    Segment.status.in_((SegmentStatus.COMPLETED, SegmentStatus.ACCEPTED))
                ),
            ).where(Segment.job_id == job_id)
        ).one()
        current_chapter = session.scalar(
            select(Chapter.title)
            .join(Segment, Segment.chapter_id == Chapter.id)
            .where(Segment.job_id == job_id, Segment.status == SegmentStatus.PROCESSING)
            .limit(1)
        )
        return int(total), int(completed), current_chapter

    def list_jobs(self, limit: int = 100) -> list[dict[str, Any]]:
        with self.connection() as session:
            jobs = session.scalars(select(Job).order_by(Job.created_at.desc()).limit(limit)).all()
            result = []
            for job in jobs:
                total, completed, current = self._summary_values(session, job.id)
                result.append(
                    model_dict(
                        job,
                        total_segments=total,
                        completed_segments=completed,
                        current_chapter=current,
                    )
                )
            return result

    def get_job(self, job_id: str) -> dict[str, Any] | None:
        with self.connection() as session:
            job = session.get(Job, job_id)
            if job is None:
                return None
            total, completed, current = self._summary_values(session, job_id)
            result = model_dict(
                job,
                total_segments=total,
                completed_segments=completed,
                current_chapter=current,
            )
            chapter_items: list[dict[str, Any]] = []
            chapters = session.scalars(
                select(Chapter).where(Chapter.job_id == job_id).order_by(Chapter.position)
            ).all()
            for chapter in chapters:
                chapter_segments = session.scalars(
                    select(Segment).where(Segment.chapter_id == chapter.id)
                ).all()
                chapter_total = len(chapter_segments)
                chapter_completed = sum(
                    item.status in {SegmentStatus.COMPLETED, SegmentStatus.ACCEPTED}
                    for item in chapter_segments
                )
                if not chapter_total:
                    status = "pending"
                elif chapter_completed == chapter_total:
                    status = "completed"
                elif any(item.status == SegmentStatus.PROCESSING for item in chapter_segments):
                    status = "running"
                elif any(
                    item.status in {SegmentStatus.FAILED, SegmentStatus.NEEDS_REVIEW}
                    for item in chapter_segments
                ):
                    status = "needs_review"
                else:
                    status = "pending"
                duration = (
                    chapter.duration_seconds
                    if chapter.output_path is not None
                    else sum(item.duration_seconds for item in chapter_segments)
                )
                chapter_items.append(
                    model_dict(
                        chapter,
                        status=status,
                        duration_seconds=duration,
                        total_segments=chapter_total,
                        completed_segments=chapter_completed,
                    )
                )
            result["chapters"] = chapter_items
            result["outputs"] = [
                model_dict(item)
                for item in session.scalars(
                    select(Output).where(Output.job_id == job_id).order_by(Output.format)
                ).all()
            ]
            result["recent_events"] = [
                model_dict(item)
                for item in session.scalars(
                    select(Event).where(Event.job_id == job_id).order_by(Event.id.desc()).limit(100)
                ).all()
            ]
            return result

    def get_segment(self, segment_id: str) -> dict[str, Any] | None:
        with self.connection() as session:
            segment = session.get(Segment, segment_id)
            return model_dict(segment) if segment else None

    def list_review_segments(
        self, job_id: str, *, page: int = 1, page_size: int = 10, view: str = "review"
    ) -> dict[str, Any]:
        statuses = (
            (SegmentStatus.ACCEPTED,)
            if view == "accepted"
            else (
                SegmentStatus.FAILED,
                SegmentStatus.NEEDS_REVIEW,
            )
        )
        offset = (page - 1) * page_size
        with self.connection() as session:
            review_total, accepted_total = session.execute(
                select(
                    func.count(Segment.id).filter(
                        Segment.status.in_((SegmentStatus.FAILED, SegmentStatus.NEEDS_REVIEW))
                    ),
                    func.count(Segment.id).filter(Segment.status == SegmentStatus.ACCEPTED),
                ).where(Segment.job_id == job_id)
            ).one()
            total = (
                session.scalar(
                    select(func.count(Segment.id)).where(
                        Segment.job_id == job_id, Segment.status.in_(statuses)
                    )
                )
                or 0
            )
            rows = session.execute(
                select(Segment, Chapter.title)
                .join(Chapter, Chapter.id == Segment.chapter_id)
                .where(Segment.job_id == job_id, Segment.status.in_(statuses))
                .order_by(Segment.global_position)
                .limit(page_size)
                .offset(offset)
            ).all()
            return {
                "items": [model_dict(segment, chapter_title=title) for segment, title in rows],
                "page": page,
                "page_size": page_size,
                "pages": (total + page_size - 1) // page_size,
                "total": total,
                "review_total": int(review_total),
                "accepted_total": int(accepted_total),
            }

    def get_voice(self, voice_id: str) -> dict[str, Any] | None:
        with self.connection() as session:
            voice = session.get(Voice, voice_id)
            return model_dict(voice) if voice else None

    def list_voices(self) -> list[dict[str, Any]]:
        with self.connection() as session:
            return [
                model_dict(voice)
                for voice in session.scalars(select(Voice).order_by(Voice.created_at.desc())).all()
            ]

    def create_voice(self, voice: dict[str, Any]) -> None:
        now = utc_now()
        with self.transaction() as session:
            session.add(
                Voice(
                    id=voice["id"],
                    name=voice["name"],
                    mode=voice["mode"],
                    speaker=voice.get("speaker"),
                    reference_audio_path=voice.get("reference_audio_path"),
                    reference_text=voice.get("reference_text"),
                    language=voice.get("language", "auto"),
                    notes=voice.get("notes", ""),
                    validation_json=(
                        json.dumps(voice.get("validation"), ensure_ascii=False)
                        if voice.get("validation")
                        else None
                    ),
                    created_at=now,
                    updated_at=now,
                )
            )

    def delete_voice(self, voice_id: str) -> Path | None:
        with self.transaction() as session:
            voice = session.get(Voice, voice_id)
            if voice is None:
                raise KeyError(voice_id)
            active_options = session.scalars(
                select(Job.options_json).where(
                    Job.status.not_in((JobStatus.COMPLETED, JobStatus.CANCELLED, JobStatus.FAILED))
                )
            ).all()
            if any(json.loads(options).get("voice_id") == voice_id for options in active_options):
                raise ValueError("声音正被未结束任务使用")
            reference_path = (
                Path(voice.reference_audio_path) if voice.reference_audio_path else None
            )
            session.delete(voice)
            return reference_path

    @staticmethod
    def _refresh_job_totals(session: Session, job: Job) -> None:
        duration, generation = session.execute(
            select(
                func.coalesce(func.sum(Segment.duration_seconds), 0),
                func.coalesce(func.sum(Segment.generation_seconds), 0),
            ).where(
                Segment.job_id == job.id,
                Segment.status.in_((SegmentStatus.COMPLETED, SegmentStatus.ACCEPTED)),
            )
        ).one()
        job.generated_duration_seconds = float(duration)
        job.generation_seconds = float(generation)

    def update_segment_text(self, segment_id: str, text: str, input_hash: str) -> str:
        with self.transaction() as session:
            segment = session.get(Segment, segment_id)
            if segment is None:
                raise KeyError(segment_id)
            segment.model_text = text
            segment.input_hash = input_hash
            segment.status = SegmentStatus.PENDING
            segment.attempts = 0
            segment.error = None
            segment.audio_path = None
            segment.duration_seconds = 0
            segment.generation_seconds = 0
            segment.validation_json = None
            segment.asr_text = None
            segment.similarity = None
            segment.updated_at = utc_now()
            job = session.get_one(Job, segment.job_id)
            job.status = JobStatus.QUEUED
            job.error = None
            job.finished_at = None
            job.updated_at = utc_now()
            session.flush()
            self._refresh_job_totals(session, job)
            session.execute(delete(Output).where(Output.job_id == job.id))
            return job.id

    def accept_segment(self, segment_id: str) -> str:
        with self.transaction() as session:
            segment = session.get(Segment, segment_id)
            if segment is None:
                raise KeyError(segment_id)
            if not segment.audio_path:
                raise ValueError("当前片段没有可接受的音频")
            segment.status = SegmentStatus.ACCEPTED
            segment.error = None
            segment.updated_at = utc_now()
            job = session.get_one(Job, segment.job_id)
            job.status = JobStatus.QUEUED
            job.error = None
            job.finished_at = None
            job.updated_at = utc_now()
            session.flush()
            self._refresh_job_totals(session, job)
            return job.id

    def reopen_segment(self, segment_id: str) -> str:
        now = utc_now()
        with self.transaction() as session:
            segment = session.get(Segment, segment_id)
            if segment is None:
                raise KeyError(segment_id)
            if segment.status != SegmentStatus.ACCEPTED:
                raise ValueError("只有已人工接受的片段可以撤销")
            segment.status = SegmentStatus.NEEDS_REVIEW
            segment.error = "已撤销人工接受；可试听、修改或重新生成"
            segment.updated_at = now
            job = session.get_one(Job, segment.job_id)
            job.status = JobStatus.FAILED
            job.error = "有片段撤销了人工接受，需要重新处理"
            job.updated_at = now
            job.finished_at = now
            session.flush()
            self._refresh_job_totals(session, job)
            session.execute(delete(Output).where(Output.job_id == job.id))
            return job.id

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
        with self.transaction() as session:
            job = session.get(Job, job_id)
            if job is None:
                raise KeyError(job_id)
            target = transitions.get(action, {}).get(job.status)
            if target is None:
                raise ValueError(f"任务状态 {job.status} 不能执行 {action}")
            job.status = target
            job.error = None
            job.updated_at = utc_now()
            if action == "retry":
                job.retry_count += 1
                session.execute(
                    update(Segment)
                    .where(
                        Segment.job_id == job_id,
                        Segment.status.in_((SegmentStatus.FAILED, SegmentStatus.NEEDS_REVIEW)),
                    )
                    .values(status=SegmentStatus.PENDING, error=None, updated_at=utc_now())
                )
        self.event(job_id, f"已请求操作：{action}", category="job")
        return target

    def recover_interrupted(self) -> int:
        now = utc_now()
        with self.transaction() as session:
            result = session.execute(
                update(Segment)
                .where(Segment.status == SegmentStatus.PROCESSING)
                .values(
                    status=SegmentStatus.PENDING, error="worker restart recovery", updated_at=now
                )
            )
            session.execute(
                update(Job)
                .where(Job.status.in_((JobStatus.RUNNING, JobStatus.ASSEMBLING)))
                .values(status=JobStatus.QUEUED, updated_at=now)
            )
            session.execute(
                update(Job)
                .where(Job.status == JobStatus.PAUSING)
                .values(status=JobStatus.PAUSED, updated_at=now)
            )
            session.execute(
                update(Job)
                .where(Job.status == JobStatus.CANCELLING)
                .values(status=JobStatus.CANCELLED, updated_at=now, finished_at=now)
            )
            return int(getattr(result, "rowcount", 0) or 0)

    def claim_next_segment(self) -> dict[str, Any] | None:
        now = utc_now()
        with self.transaction() as session:
            job_query = (
                select(Job)
                .where(Job.status.in_((JobStatus.QUEUED, JobStatus.RUNNING)))
                .order_by(Job.created_at)
                .limit(1)
            )
            if not self.is_sqlite:
                job_query = job_query.with_for_update(skip_locked=True)
            job = session.scalar(job_query)
            if job is None:
                return None
            if job.status == JobStatus.QUEUED:
                job.status = JobStatus.RUNNING
                job.started_at = job.started_at or now
                job.updated_at = now
            segment = session.scalar(
                select(Segment)
                .where(Segment.job_id == job.id, Segment.status == SegmentStatus.PENDING)
                .order_by(Segment.global_position)
                .limit(1)
            )
            if segment is None:
                incomplete, processing, review = session.execute(
                    select(
                        func.count(Segment.id).filter(
                            Segment.status.not_in((SegmentStatus.COMPLETED, SegmentStatus.ACCEPTED))
                        ),
                        func.count(Segment.id).filter(Segment.status == SegmentStatus.PROCESSING),
                        func.count(Segment.id).filter(
                            Segment.status.in_((SegmentStatus.FAILED, SegmentStatus.NEEDS_REVIEW))
                        ),
                    ).where(Segment.job_id == job.id)
                ).one()
                if processing:
                    return None
                if review and review == incomplete:
                    message = f"{review} 个片段需要人工复核；其余片段已继续生成"
                    job.status = JobStatus.FAILED
                    job.error = message
                    job.updated_at = now
                    job.finished_at = now
                    return None
                if incomplete:
                    return None
                return {"job_complete": True, **model_dict(job)}
            chapter = session.get_one(Chapter, segment.chapter_id)
            anchor = session.scalar(
                select(Segment.model_text)
                .where(Segment.job_id == job.id)
                .order_by(func.length(Segment.model_text).desc(), Segment.global_position)
                .limit(1)
            )
            claimed = model_dict(
                segment,
                options_json=job.options_json,
                work_dir=job.work_dir,
                language=job.language,
                title=job.title,
                author=job.author,
                cover_path=job.cover_path,
                chapter_title=chapter.title,
                chapter_position=chapter.position,
                voice_anchor_text=anchor,
            )
            segment.status = SegmentStatus.PROCESSING
            segment.attempts += 1
            segment.updated_at = now
            return claimed

    def cache_hit(self, input_hash: str) -> dict[str, Any] | None:
        with self.connection() as session:
            segment = session.scalar(
                select(Segment)
                .where(
                    Segment.input_hash == input_hash,
                    Segment.status.in_((SegmentStatus.COMPLETED, SegmentStatus.ACCEPTED)),
                    Segment.audio_path.is_not(None),
                    Segment.attempts == 1,
                )
                .order_by(Segment.updated_at.desc())
                .limit(1)
            )
            if segment and segment.audio_path and Path(segment.audio_path).is_file():
                return model_dict(segment)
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
        with self.transaction() as session:
            segment = session.get(Segment, segment_id)
            if segment is None:
                raise KeyError(segment_id)
            segment.status = status
            segment.audio_path = str(audio_path)
            segment.duration_seconds = duration_seconds
            segment.generation_seconds = generation_seconds
            segment.validation_json = json.dumps(validation, ensure_ascii=False)
            segment.asr_text = asr_text
            segment.similarity = similarity
            segment.error = None
            segment.updated_at = utc_now()
            session.flush()
            job = session.get_one(Job, segment.job_id)
            self._refresh_job_totals(session, job)
            job.updated_at = utc_now()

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
        with self.transaction() as session:
            segment = session.get(Segment, segment_id)
            if segment is None:
                raise KeyError(segment_id)
            segment.status = SegmentStatus.PENDING if retry else SegmentStatus.NEEDS_REVIEW
            segment.error = error[:2000]
            segment.updated_at = utc_now()
            if audio_path is not None:
                segment.audio_path = str(audio_path)
            if generation_seconds is not None:
                segment.generation_seconds = generation_seconds
            if validation is not None:
                segment.validation_json = json.dumps(validation, ensure_ascii=False)
                segment.duration_seconds = validation["duration_seconds"]
            if asr_text is not None:
                segment.asr_text = asr_text
            if similarity is not None:
                segment.similarity = similarity
            session.get_one(Job, segment.job_id).updated_at = utc_now()

    def mark_action_boundary(self, job_id: str) -> str | None:
        with self.transaction() as session:
            job = session.get(Job, job_id)
            if job is None:
                return None
            if job.status == JobStatus.PAUSING:
                job.status = JobStatus.PAUSED
                job.updated_at = utc_now()
                return JobStatus.PAUSED
            if job.status == JobStatus.CANCELLING:
                now = utc_now()
                job.status = JobStatus.CANCELLED
                job.updated_at = now
                job.finished_at = now
                return JobStatus.CANCELLED
            return job.status

    def set_job_status(self, job_id: str, status: JobStatus, *, error: str | None = None) -> None:
        now = utc_now()
        with self.transaction() as session:
            job = session.get_one(Job, job_id)
            job.status = status
            job.error = error
            job.updated_at = now
            if status in {JobStatus.COMPLETED, JobStatus.FAILED, JobStatus.CANCELLED}:
                job.finished_at = now

    def add_output(self, job_id: str, output: dict[str, Any]) -> None:
        with self.transaction() as session:
            record = session.scalar(
                select(Output).where(Output.job_id == job_id, Output.format == output["format"])
            )
            if record is None:
                record = Output(id=str(uuid.uuid4()), job_id=job_id, format=output["format"])
                session.add(record)
            record.path = output["path"]
            record.size_bytes = output["size_bytes"]
            record.duration_seconds = output["duration_seconds"]
            record.codec = output["codec"]
            record.bitrate = output.get("bitrate")
            record.sample_rate = output.get("sample_rate")
            record.channels = output.get("channels")
            record.chapter_count = output["chapter_count"]
            record.report_path = output.get("report_path")
            record.created_at = utc_now()

    def complete_chapters(self, job_id: str, chapters: list[dict[str, Any]]) -> None:
        with self.transaction() as session:
            for item in chapters:
                chapter = session.scalar(
                    select(Chapter).where(
                        Chapter.job_id == job_id, Chapter.position == int(item["position"])
                    )
                )
                if chapter:
                    chapter.status = "completed"
                    chapter.output_path = str(item["path"])
                    chapter.duration_seconds = float(item["duration_seconds"])

    def chapter_segments(self, job_id: str) -> list[dict[str, Any]]:
        with self.connection() as session:
            job = session.get_one(Job, job_id)
            rows = session.execute(
                select(Segment, Chapter.title, Chapter.position)
                .join(Chapter, Chapter.id == Segment.chapter_id)
                .where(Segment.job_id == job_id)
                .order_by(Segment.global_position)
            ).all()
            return [
                {
                    **model_dict(job),
                    **model_dict(segment),
                    "chapter_title": title,
                    "chapter_position": position,
                }
                for segment, title, position in rows
            ]

    def job_and_segments_for_assembly(
        self, job_id: str
    ) -> tuple[dict[str, Any], list[dict[str, Any]]]:
        with self.connection() as session:
            job = session.get(Job, job_id)
            if job is None:
                raise KeyError(job_id)
            rows = session.execute(
                select(Segment, Chapter.title, Chapter.position)
                .join(Chapter, Chapter.id == Segment.chapter_id)
                .where(Segment.job_id == job_id)
                .order_by(Segment.global_position)
            ).all()
            segments = [
                model_dict(segment, chapter_title=title, chapter_position=position)
                for segment, title, position in rows
            ]
            return model_dict(job), segments

    def delete_job(self, job_id: str) -> Path:
        with self.transaction() as session:
            job = session.get(Job, job_id)
            if job is None:
                raise KeyError(job_id)
            if job.status in {
                JobStatus.RUNNING,
                JobStatus.ASSEMBLING,
                JobStatus.PAUSING,
                JobStatus.CANCELLING,
            }:
                raise ValueError("运行中的任务不能删除")
            work_dir = Path(job.work_dir)
            session.delete(job)
            return work_dir

    # ------------------------------------------------------------------
    # Tasks queue. Workers only need read access; the Controller is the
    # sole writer of task rows. Methods are raw SQL to keep this layer
    # decoupled from the SQLAlchemy models.
    # ------------------------------------------------------------------
    def claim_task(self, kind: str, driver_id: str) -> dict[str, Any] | None:
        """Atomically claim the next ready task of ``kind`` for ``driver_id``."""
        from sqlalchemy import text

        with self.engine.begin() as conn:
            row = conn.execute(
                text(
                    """
                    SELECT id FROM tasks
                     WHERE status='ready'
                       AND kind=:kind
                       AND (depends_on IS NULL
                            OR depends_on IN (SELECT id FROM tasks WHERE status='done'))
                     ORDER BY priority DESC, created_at ASC
                     LIMIT 1
                    """
                ),
                {"kind": kind},
            ).first()
            if row is None:
                return None
            now = utc_now()
            lease = (datetime.now(UTC) + timedelta(seconds=60)).isoformat()
            conn.execute(
                text(
                    """
                    UPDATE tasks
                       SET status='claimed', claimed_by=:driver, claimed_at=:now,
                           lease_until=:lease, attempts=attempts+1, updated_at=:now
                     WHERE id=:id AND status='ready'
                    """
                ),
                {"driver": driver_id, "now": now, "lease": lease, "id": row[0]},
            )
            return self.get_task(row[0])

    def get_task(self, task_id: str) -> dict[str, Any] | None:
        from sqlalchemy import text

        with self.connection() as session:
            row = session.execute(
                text(
                    """
                    SELECT id, job_id, kind, subject_id, depends_on, payload_json,
                           priority, status, claimed_by, claimed_at, lease_until,
                           attempts, last_error, created_at, updated_at
                      FROM tasks WHERE id=:id
                    """
                ),
                {"id": task_id},
            ).first()
            if row is None:
                return None
            keys = [
                "id", "job_id", "kind", "subject_id", "depends_on", "payload_json",
                "priority", "status", "claimed_by", "claimed_at", "lease_until",
                "attempts", "last_error", "created_at", "updated_at",
            ]
            return {k: (None if v is None else v) for k, v in zip(keys, row, strict=True)}

    def complete_task(self, task_id: str) -> None:
        from sqlalchemy import text

        with self.engine.begin() as conn:
            conn.execute(
                text("UPDATE tasks SET status='done', updated_at=:now, last_error=NULL WHERE id=:id AND status='claimed'"),
                {"now": utc_now(), "id": task_id},
            )

    def fail_task(self, task_id: str, reason: str, *, retry: bool) -> None:
        from sqlalchemy import text

        with self.engine.begin() as conn:
            if retry:
                conn.execute(
                    text(
                        """
                        UPDATE tasks
                           SET status='ready', claimed_by=NULL, claimed_at=NULL,
                               lease_until=NULL, last_error=:reason, updated_at=:now
                         WHERE id=:id AND status='claimed'
                        """
                    ),
                    {"reason": reason, "now": utc_now(), "id": task_id},
                )
            else:
                conn.execute(
                    text(
                        "UPDATE tasks SET status='failed', last_error=:reason, updated_at=:now WHERE id=:id AND status='claimed'"
                    ),
                    {"reason": reason, "now": utc_now(), "id": task_id},
                )

    def heartbeat(self, driver_id: str, kinds: list[str], version: str, device: str) -> None:
        from sqlalchemy import text

        with self.engine.begin() as conn:
            conn.execute(
                text(
                    """
                    INSERT INTO drivers(id, kinds, version, device, last_seen_at)
                    VALUES(:id, :kinds, :version, :device, :now)
                    ON CONFLICT(id) DO UPDATE SET
                      kinds=excluded.kinds,
                      version=excluded.version,
                      device=excluded.device,
                      last_seen_at=excluded.last_seen_at
                    """
                ),
                {
                    "id": driver_id,
                    "kinds": json.dumps(kinds, ensure_ascii=False),
                    "version": version,
                    "device": device,
                    "now": utc_now(),
                },
            )

    def active_drivers(self, stale_seconds: float = 30.0) -> list[dict[str, Any]]:
        from sqlalchemy import text

        cutoff = (datetime.now(UTC) - timedelta(seconds=stale_seconds)).isoformat()
        with self.connection() as session:
            rows = session.execute(
                text(
                    "SELECT id, kinds, version, device, last_seen_at FROM drivers WHERE last_seen_at >= :cutoff ORDER BY last_seen_at DESC"
                ),
                {"cutoff": cutoff},
            ).all()
            return [
                {"id": r[0], "kinds": r[1], "version": r[2], "device": r[3], "last_seen_at": r[4]}
                for r in rows
            ]
