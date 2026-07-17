from __future__ import annotations

import hashlib
import json
import shutil
import sqlite3
import subprocess
import uuid
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from datetime import UTC, datetime
from pathlib import Path
from typing import Annotated, Any, Literal, cast

from fastapi import Body, FastAPI, File, Form, HTTPException, Query, UploadFile
from fastapi.responses import FileResponse
from fastapi.staticfiles import StaticFiles

from shengye.audio import probe, run_command
from shengye.config import Settings, get_settings
from shengye.db import Database
from shengye.domain import GenerationOptions, HealthComponent, HealthResponse, JobDetail, JobSummary
from shengye.jobs import JobService
from shengye.security import UploadSecurityError, ensure_within, sanitize_filename
from shengye.text import is_speakable_text, prepare_tts_text

PRESET_VOICES = [
    {
        "id": "Vivian",
        "name": "Vivian",
        "description": "明亮、清晰的年轻女声",
        "native_language": "zh",
    },
    {
        "id": "Serena",
        "name": "Serena",
        "description": "温暖、柔和的年轻女声",
        "native_language": "zh",
    },
    {
        "id": "Uncle_Fu",
        "name": "傅叔",
        "description": "低沉、醇厚的成熟男声",
        "native_language": "zh",
    },
    {"id": "Dylan", "name": "Dylan", "description": "清晰自然的北京男声", "native_language": "zh"},
    {
        "id": "Eric",
        "name": "Eric",
        "description": "略带沙哑、明亮的成都男声",
        "native_language": "zh",
    },
    {"id": "Ryan", "name": "Ryan", "description": "节奏感鲜明的英语男声", "native_language": "en"},
    {
        "id": "Aiden",
        "name": "Aiden",
        "description": "阳光、清晰的英语男声",
        "native_language": "en",
    },
    {
        "id": "Ono_Anna",
        "name": "小野杏",
        "description": "自然、轻柔的日语女声",
        "native_language": "ja",
    },
    {
        "id": "Sohee",
        "name": "Sohee",
        "description": "温暖、情感丰富的韩语女声",
        "native_language": "ko",
    },
]


def _job_summary(row: dict[str, Any]) -> JobSummary:
    total = int(row.get("total_segments") or 0)
    completed = int(row.get("completed_segments") or 0)
    generation_seconds = float(row.get("generation_seconds") or 0)
    audio_seconds = float(row.get("generated_duration_seconds") or 0)
    return JobSummary(
        id=row["id"],
        status=row["status"],
        title=row["title"],
        author=row["author"],
        language=row["language"],
        created_at=row["created_at"],
        updated_at=row["updated_at"],
        progress=completed / total if total else 0,
        completed_segments=completed,
        total_segments=total,
        current_chapter=row.get("current_chapter"),
        generated_duration_seconds=audio_seconds,
        realtime_factor=generation_seconds / audio_seconds if audio_seconds else None,
        error=row.get("error"),
    )


def _job_detail(row: dict[str, Any]) -> JobDetail:
    summary = _job_summary(row)
    remaining = summary.total_segments - summary.completed_segments
    eta = None
    if summary.completed_segments and row.get("generation_seconds"):
        eta = remaining * float(row["generation_seconds"]) / summary.completed_segments
    return JobDetail(
        **summary.model_dump(),
        options=GenerationOptions.model_validate_json(row["options_json"]),
        source_filename=row["source_filename"],
        chapters=row["chapters"],
        outputs=row["outputs"],
        recent_events=row["recent_events"],
        retry_count=int(row["retry_count"]),
        started_at=row.get("started_at"),
        finished_at=row.get("finished_at"),
        estimated_remaining_seconds=eta,
    )


async def _save_upload(upload: UploadFile, destination: Path, max_bytes: int) -> None:
    written = 0
    destination.parent.mkdir(parents=True, exist_ok=True)
    try:
        with destination.open("xb") as handle:
            while chunk := await upload.read(1024 * 1024):
                written += len(chunk)
                if written > max_bytes:
                    raise UploadSecurityError("文件超过上传大小限制")
                handle.write(chunk)
    except Exception:
        destination.unlink(missing_ok=True)
        raise
    finally:
        await upload.close()


def create_app(settings: Settings | None = None) -> FastAPI:
    settings = settings or get_settings()
    database = Database(settings)
    jobs = JobService(settings, database)

    @asynccontextmanager
    async def lifespan(_: FastAPI) -> AsyncIterator[None]:
        database.initialize()
        database.event(None, "API 服务启动", category="application")
        yield

    app = FastAPI(
        title="声页 API",
        version="0.1.0",
        description="本地 Qwen3-TTS 有声书生成服务",
        lifespan=lifespan,
    )

    @app.get("/api/health", response_model=HealthResponse)
    def health() -> HealthResponse:
        components: dict[str, HealthComponent] = {}
        components["web"] = HealthComponent(status="ok", detail="FastAPI 正常")
        try:
            with database.connection() as connection:
                connection.execute("SELECT 1").fetchone()
            components["database"] = HealthComponent(status="ok", detail="SQLite WAL 正常")
        except sqlite3.Error as exc:
            components["database"] = HealthComponent(status="unavailable", detail=str(exc))
        try:
            version = subprocess.run(
                ["ffmpeg", "-version"],
                check=True,
                capture_output=True,
                text=True,
                shell=False,
                timeout=5,
            ).stdout.splitlines()[0]
            components["ffmpeg"] = HealthComponent(status="ok", detail=version)
        except Exception as exc:
            components["ffmpeg"] = HealthComponent(status="unavailable", detail=str(exc))
        heartbeat = settings.data_dir / "worker-heartbeat.json"
        if heartbeat.is_file():
            data = json.loads(heartbeat.read_text(encoding="utf-8"))
            age = datetime.now(UTC).timestamp() - float(data["updated_at"])
            worker_status: Literal["ok", "unavailable"] = (
                "ok" if age < max(10, settings.worker_poll_seconds * 4) else "unavailable"
            )
            components["worker"] = HealthComponent(
                status=worker_status, detail=f"心跳 {age:.1f} 秒前"
            )
            model_id = data.get("model_id")
            components["tts_model"] = HealthComponent(
                status="ok" if model_id else "loading",
                detail=str(model_id or "尚未加载；首个片段时加载"),
            )
        else:
            components["worker"] = HealthComponent(status="unavailable", detail="尚无 worker 心跳")
            components["tts_model"] = HealthComponent(status="unavailable", detail="worker 未运行")
        try:
            gpu = subprocess.run(
                [
                    "nvidia-smi",
                    "--query-gpu=name,memory.total,memory.used,utilization.gpu",
                    "--format=csv,noheader,nounits",
                ],
                check=True,
                capture_output=True,
                text=True,
                shell=False,
                timeout=5,
            ).stdout.strip()
            components["compute_device"] = HealthComponent(status="ok", detail=gpu)
        except Exception as exc:
            components["compute_device"] = HealthComponent(status="unavailable", detail=str(exc))
        usage = shutil.disk_usage(settings.data_dir)
        free_gib = usage.free / 1024**3
        components["disk"] = HealthComponent(
            status="ok" if free_gib >= 5 else "degraded",
            detail=f"可用 {free_gib:.1f} GiB",
        )
        statuses = [component.status for component in components.values()]
        overall: Literal["ok", "degraded", "unavailable"]
        if "unavailable" in statuses[:3]:
            overall = "unavailable"
        elif any(status in {"degraded", "unavailable"} for status in statuses):
            overall = "degraded"
        else:
            overall = "ok"
        return HealthResponse(status=overall, components=components)

    @app.post("/api/jobs", response_model=JobDetail, status_code=201)
    async def create_job(
        file: Annotated[UploadFile, File()],
        options_json: Annotated[str, Form()] = "{}",
        title: Annotated[str | None, Form()] = None,
        author: Annotated[str | None, Form()] = None,
        language: Annotated[str | None, Form()] = None,
    ) -> JobDetail:
        safe = sanitize_filename(file.filename or "book")
        staged = settings.staging_dir / f"{uuid.uuid4()}-{safe}"
        try:
            await _save_upload(file, staged, settings.max_upload_mb * 1024 * 1024)
            options = GenerationOptions.model_validate_json(options_json)
            job_id = jobs.create_from_staged(
                staged,
                safe,
                options,
                {
                    key: value
                    for key, value in {
                        "title": title,
                        "author": author,
                        "language": language,
                    }.items()
                    if value
                },
            )
            row = database.get_job(job_id)
            assert row is not None
            return _job_detail(row)
        except (ValueError, UploadSecurityError) as exc:
            staged.unlink(missing_ok=True)
            raise HTTPException(status_code=422, detail=str(exc)) from exc

    @app.get("/api/jobs", response_model=list[JobSummary])
    def list_jobs() -> list[JobSummary]:
        return [_job_summary(row) for row in database.list_jobs()]

    @app.get("/api/jobs/{job_id}", response_model=JobDetail)
    def get_job(job_id: str) -> JobDetail:
        row = database.get_job(job_id)
        if row is None:
            raise HTTPException(status_code=404, detail="任务不存在")
        return _job_detail(row)

    @app.post("/api/jobs/{job_id}/{action}")
    def job_action(job_id: str, action: str) -> dict[str, str]:
        if action not in {"pause", "resume", "cancel", "retry"}:
            raise HTTPException(status_code=404, detail="未知操作")
        try:
            return {"status": database.request_action(job_id, action)}
        except KeyError as exc:
            raise HTTPException(status_code=404, detail="任务不存在") from exc
        except ValueError as exc:
            raise HTTPException(status_code=409, detail=str(exc)) from exc

    @app.delete("/api/jobs/{job_id}")
    def delete_job(job_id: str) -> None:
        try:
            work_dir = database.delete_job(job_id)
            ensure_within(settings.jobs_dir, work_dir)
            shutil.rmtree(work_dir, ignore_errors=False)
        except KeyError as exc:
            raise HTTPException(status_code=404, detail="任务不存在") from exc
        except ValueError as exc:
            raise HTTPException(status_code=409, detail=str(exc)) from exc

    @app.get("/api/jobs/{job_id}/events")
    def job_events(job_id: str) -> list[dict[str, Any]]:
        row = database.get_job(job_id)
        if row is None:
            raise HTTPException(status_code=404, detail="任务不存在")
        return cast(list[dict[str, Any]], row["recent_events"])

    @app.get("/api/jobs/{job_id}/segments/review")
    def review_segments(
        job_id: str,
        page: Annotated[int, Query(ge=1)] = 1,
        page_size: Annotated[int, Query(ge=1, le=50)] = 10,
        view: Literal["review", "accepted"] = "review",
    ) -> dict[str, Any]:
        if database.get_job(job_id) is None:
            raise HTTPException(status_code=404, detail="任务不存在")
        return database.list_review_segments(
            job_id, page=page, page_size=page_size, view=view
        )

    @app.patch("/api/segments/{segment_id}/regenerate")
    def regenerate_segment(
        segment_id: str, text: Annotated[str, Body(embed=True, max_length=5000)] = ""
    ) -> dict[str, str]:
        current = database.get_segment(segment_id)
        if current is None:
            raise HTTPException(status_code=404, detail="片段不存在")
        prepared = prepare_tts_text(text)
        new_hash = hashlib.sha256(
            (
                f"manual-v2\0{current['job_id']}\0{current['global_position']}\0"
                f"{current['source_text']}\0{prepared}"
            ).encode()
        ).hexdigest()
        job_id = database.update_segment_text(segment_id, prepared, new_hash)
        action = "改为纯停顿并重新排队" if not is_speakable_text(prepared) else "已修改并重新排队"
        database.event(
            job_id, f"片段 {current['global_position']} {action}", category="job"
        )
        return {"status": "queued"}

    @app.post("/api/segments/{segment_id}/accept")
    def accept_segment(segment_id: str) -> dict[str, str]:
        try:
            job_id = database.accept_segment(segment_id)
            database.event(job_id, "人工接受当前片段", category="quality")
            return {"status": "accepted"}
        except KeyError as exc:
            raise HTTPException(status_code=404, detail="片段不存在") from exc
        except ValueError as exc:
            raise HTTPException(status_code=409, detail=str(exc)) from exc

    @app.post("/api/segments/{segment_id}/reopen")
    def reopen_segment(segment_id: str) -> dict[str, str]:
        try:
            job_id = database.reopen_segment(segment_id)
            database.event(job_id, "已撤销人工接受，片段重新进入复核", category="quality")
            return {"status": "needs_review"}
        except KeyError as exc:
            raise HTTPException(status_code=404, detail="片段不存在") from exc
        except ValueError as exc:
            raise HTTPException(status_code=409, detail=str(exc)) from exc

    @app.get("/api/segments/{segment_id}/audio")
    def segment_audio(segment_id: str) -> FileResponse:
        row = database.get_segment(segment_id)
        if row is None or not row["audio_path"]:
            raise HTTPException(status_code=404, detail="片段音频不存在")
        job = database.get_job(row["job_id"])
        assert job is not None
        path = ensure_within(Path(job["work_dir"]), Path(row["audio_path"]))
        return FileResponse(path, media_type="audio/flac", filename=path.name)

    @app.get("/api/jobs/{job_id}/outputs/{output_format}")
    def download_output(job_id: str, output_format: str) -> FileResponse:
        row = database.get_job(job_id)
        if row is None:
            raise HTTPException(status_code=404, detail="任务不存在")
        output = next((item for item in row["outputs"] if item["format"] == output_format), None)
        if output is None:
            raise HTTPException(status_code=404, detail="输出不存在")
        path = ensure_within(Path(row["work_dir"]), Path(output["path"]))
        return FileResponse(path, media_type="audio/mp4", filename=path.name)

    @app.get("/api/jobs/{job_id}/manifest")
    def download_manifest(job_id: str) -> FileResponse:
        row = database.get_job(job_id)
        if row is None:
            raise HTTPException(status_code=404, detail="任务不存在")
        path = ensure_within(Path(row["work_dir"]), Path(row["work_dir"]) / "manifest.json")
        if not path.is_file():
            raise HTTPException(status_code=404, detail="生成清单不存在")
        return FileResponse(
            path,
            media_type="application/json",
            filename=f"{job_id}-manifest.json",
        )

    @app.get("/api/voices")
    def list_voices() -> dict[str, Any]:
        return {"presets": PRESET_VOICES, "custom": database.list_voices()}

    @app.post("/api/voices", status_code=201)
    async def create_voice(
        file: Annotated[UploadFile, File()],
        name: Annotated[str, Form(min_length=1, max_length=100)],
        reference_text: Annotated[str, Form(max_length=2000)] = "",
        language: Annotated[str, Form(max_length=20)] = "auto",
        notes: Annotated[str, Form(max_length=1000)] = "",
    ) -> dict[str, Any]:
        voice_id = str(uuid.uuid4())
        directory = settings.voices_dir / voice_id
        directory.mkdir(parents=True, exist_ok=False)
        staged = directory / sanitize_filename(file.filename or "reference.wav", "reference")
        try:
            await _save_upload(file, staged, 100 * 1024 * 1024)
            standardized = directory / "reference.flac"
            run_command(
                [
                    "ffmpeg",
                    "-hide_banner",
                    "-loglevel",
                    "error",
                    "-y",
                    "-i",
                    str(staged),
                    "-ar",
                    "24000",
                    "-ac",
                    "1",
                    "-c:a",
                    "flac",
                    str(standardized),
                ]
            )
            details = probe(standardized)
            duration = float(details["format"]["duration"])
            if not 3 <= duration <= 60:
                raise ValueError("参考音频时长需为 3–60 秒，建议 10–30 秒")
            validation = {"duration_seconds": duration, "sample_rate": 24000, "channels": 1}
            voice = {
                "id": voice_id,
                "name": name,
                "mode": "clone",
                "reference_audio_path": str(standardized),
                "reference_text": reference_text,
                "language": language,
                "notes": notes,
                "validation": validation,
            }
            database.create_voice(voice)
            staged.unlink(missing_ok=True)
            return voice
        except Exception as exc:
            shutil.rmtree(directory, ignore_errors=True)
            raise HTTPException(status_code=422, detail=f"参考音频不可用：{exc}") from exc

    @app.delete("/api/voices/{voice_id}")
    def delete_voice(voice_id: str) -> None:
        try:
            audio_path = database.delete_voice(voice_id)
            if audio_path:
                directory = ensure_within(settings.voices_dir, audio_path).parent
                shutil.rmtree(directory)
        except KeyError as exc:
            raise HTTPException(status_code=404, detail="声音不存在") from exc
        except ValueError as exc:
            raise HTTPException(status_code=409, detail=str(exc)) from exc

    @app.get("/api/settings")
    def public_settings() -> dict[str, Any]:
        return {
            "max_upload_mb": settings.max_upload_mb,
            "default_quality": settings.default_quality,
            "max_retries": settings.max_retries,
            "models": {
                "preset": settings.tts_model_preset,
                "clone": settings.tts_model_clone,
                "design": settings.tts_model_design,
            },
            "device": settings.tts_device,
            "dtype": settings.tts_dtype,
            "attention": settings.tts_attention,
            "loudness_lufs": settings.loudness_lufs,
            "true_peak_db": settings.true_peak_db,
        }

    frontend = settings.static_dir
    if frontend.is_dir():
        app.mount("/", StaticFiles(directory=frontend, html=True), name="frontend")
    return app


app = create_app()
