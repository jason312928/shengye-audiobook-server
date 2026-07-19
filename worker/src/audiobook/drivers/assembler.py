"""drivers.assembler
===================

Assembler driver: claims ``assemble`` tasks and produces the final
m4a / m4b output. The driver only ever runs after every segment of a
job is ``completed`` or ``accepted``; the Controller enqueues the
task once it detects this condition.

The driver mirrors the previous ``_assemble`` method on the legacy
Worker: it groups segments by chapter, runs loudnorm, and finally
encodes the requested output formats. The only change is that every
state mutation goes through the Controller's internal API.
"""

from __future__ import annotations

import json
import logging
import subprocess
from pathlib import Path
from typing import Any

from audiobook.audio import assemble_job
from audiobook.config import Settings
from audiobook.drivers.base import BaseDriver, TaskContext, TaskResult

LOGGER = logging.getLogger(__name__)


class AssemblerDriver(BaseDriver):
    """Driver that claims ``assemble`` tasks."""

    kind = "assemble"
    kinds = ["assemble"]

    def __init__(self, settings: Settings) -> None:
        super().__init__(settings)

    def process_task(self, ctx: TaskContext) -> TaskResult:
        try:
            job = self.client.get_job(ctx.job_id)
        except Exception as exc:  # noqa: BLE001
            LOGGER.warning("get_job %s failed: %s", ctx.job_id, exc)
            return TaskResult.failed(reason=f"无法获取任务详情：{exc}", retry=True)
        if not job:
            return TaskResult.failed(reason="任务不存在", retry=False)
        try:
            segments = self.client.list_job_segments(ctx.job_id)
        except Exception as exc:  # noqa: BLE001
            return TaskResult.failed(reason=f"无法获取片段列表：{exc}", retry=True)
        if not self._all_segments_done(segments):
            return TaskResult.failed(
                reason="仍有未完成片段，等待下一轮合并",
                retry=True,
            )
        try:
            self.client.patch_job(ctx.job_id, status="assembling")
        except Exception as exc:  # noqa: BLE001
            LOGGER.warning("patch_job assembling failed: %s", exc)

        try:
            job_payload, segments_payload = self._build_payload(job, segments)
            outputs_list, report = assemble_job(job_payload, segments_payload, self.settings)
        except subprocess.CalledProcessError as exc:
            stderr = (exc.stderr or str(exc))[-2000:]
            self._mark_failed(ctx.job_id, f"ffmpeg 失败：{stderr}")
            return TaskResult.failed(reason=f"ffmpeg 失败：{stderr}", retry=False)
        except Exception as exc:  # noqa: BLE001
            LOGGER.exception("assemble failed")
            self._mark_failed(ctx.job_id, str(exc))
            return TaskResult.failed(reason=str(exc), retry=False)

        try:
            self._post_outputs(ctx.job_id, outputs_list, report)
        except Exception as exc:  # noqa: BLE001
            LOGGER.exception("post-outputs failed")
            self._mark_failed(ctx.job_id, f"写入产物失败：{exc}")
            return TaskResult.failed(reason=str(exc), retry=False)

        try:
            self.client.patch_job(ctx.job_id, status="completed")
        except Exception as exc:  # noqa: BLE001
            LOGGER.warning("patch_job completed failed: %s", exc)
        return TaskResult.ok()

    # ------------------------------------------------------------------
    # Helpers
    # ------------------------------------------------------------------
    @staticmethod
    def _all_segments_done(segments: list[dict[str, Any]]) -> bool:
        if not segments:
            return False
        for segment in segments:
            status = str(segment.get("status") or "")
            if status not in {"completed", "accepted"}:
                return False
            if not segment.get("audio_path"):
                return False
        return True

    def _build_payload(
        self, job: dict[str, Any], segments: list[dict[str, Any]]
    ) -> tuple[dict[str, Any], list[dict[str, Any]]]:
        """Translate the HTTP shapes into the dicts that ``assemble_job`` expects."""
        work_dir = Path(str(job["work_dir"]))
        chapter_index: dict[int, dict[str, Any]] = {}
        for chapter in (job.get("chapters") or []):
            if not isinstance(chapter, dict):
                continue
            position = chapter.get("position")
            if position is None:
                continue
            chapter_index[int(position)] = chapter
        segments_payload: list[dict[str, Any]] = []
        for segment in segments:
            chapter_position = int(segment.get("chapter_position") or 0)
            chapter_meta = chapter_index.get(chapter_position) or {}
            segments_payload.append(
                {
                    "id": segment.get("id"),
                    "status": segment.get("status"),
                    "audio_path": segment.get("audio_path"),
                    "duration_seconds": float(segment.get("duration_seconds") or 0.0),
                    "pause_after_ms": int(segment.get("pause_after_ms") or 0),
                    "chapter_position": chapter_position,
                    "global_position": int(segment.get("global_position") or 0),
                    "chapter_title": str(chapter_meta.get("title") or ""),
                }
            )
        job_payload: dict[str, Any] = dict(job)
        job_payload["options_json"] = json.dumps(
            json.loads(str(job.get("options_json") or "{}")), ensure_ascii=False
        )
        job_payload["work_dir"] = str(work_dir)
        return job_payload, segments_payload

    def _post_outputs(
        self,
        job_id: str,
        outputs: list[dict[str, Any]],
        report: dict[str, Any],
    ) -> None:
        chapters = [
            {
                "position": int(item.get("position") or 0),
                "path": str(item.get("path") or ""),
                "duration_seconds": float(item.get("duration_seconds") or 0.0),
            }
            for item in (report.get("chapters") or [])
            if item.get("path")
        ]
        if chapters:
            self.client.complete_chapters(job_id, chapters)
        for output in outputs:
            payload = dict(output)
            payload.setdefault("report_path", str(report.get("source_lossless") or ""))
            self.client.add_output(job_id, payload)

    def _mark_failed(self, job_id: str, error: str) -> None:
        try:
            self.client.patch_job(job_id, status="failed", error=error[:2000])
        except Exception as exc:  # noqa: BLE001
            LOGGER.warning("patch_job failed failed: %s", exc)
