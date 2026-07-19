"""drivers.asr
=============

ASR drivers: small and medium Whisper models that run the
``validate_small`` / ``validate_medium`` tasks. They share a base
class because the only differences are the model name, beam size, and
the task kind they claim.

The ASR driver fetches the segment, runs the model, computes the
similarity, and either marks the segment ``completed`` (pass) or
``needs_review`` (fail). On transient errors the task is failed with
``retry=True``; the Controller re-queues it.
"""

from __future__ import annotations

import logging
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from audiobook.config import Settings
from audiobook.drivers.base import BaseDriver, TaskContext, TaskResult
from audiobook.drivers.http_client import ControllerClient
from audiobook.quality import ASRValidator, assess_transcript

LOGGER = logging.getLogger(__name__)


@dataclass(slots=True)
class _ASRPrepared:
    segment_id: str
    job_id: str
    audio_path: Path
    text: str
    language: str
    duration_seconds: float
    existing_validation: dict[str, Any]


class BaseASRDriver(BaseDriver):
    """Common ASR logic; subclasses pick the model + beam + task kind."""

    #: Task kind this driver claims. Subclasses set to
    #: ``"validate_small"`` or ``"validate_medium"``.
    kind = ""
    #: Subclasses set to a human-readable model name (e.g. ``"small"``).
    model_name: str = ""
    #: Subclasses set the beam size from settings.
    beam_size: int = 1
    #: Per-driver label used in heartbeats (e.g. ``"asr_small"``).
    label: str = ""

    def __init__(
        self,
        settings: Settings,
        validator: ASRValidator | None = None,
        client: ControllerClient | None = None,
    ) -> None:
        # The HTTP client is built by the base class; subclasses pass
        # a pre-built ASRValidator / client for testing.
        if client is None:
            client = ControllerClient.from_settings(settings)
        super().__init__(settings, client)
        self._validator = validator
        self.kinds = [self.kind] if self.kind else []

    @property
    def validator(self) -> ASRValidator:
        if self._validator is None:
            self._validator = ASRValidator(
                self.model_name,
                self.settings.asr_device,
                self.settings.asr_compute_type,
                cpu_threads=self.settings.asr_cpu_threads,
                beam_size=self.beam_size,
            )
        return self._validator

    # ------------------------------------------------------------------
    # Task handling
    # ------------------------------------------------------------------
    def process_task(self, ctx: TaskContext) -> TaskResult:
        prepared = self._prepare(ctx)
        if prepared is None:
            return TaskResult.ok()
        try:
            return self._validate(prepared)
        except Exception as exc:  # noqa: BLE001
            LOGGER.exception("asr validation crashed")
            return TaskResult.failed(reason=f"ASR 运行失败：{exc}", retry=True)

    def _prepare(self, ctx: TaskContext) -> _ASRPrepared | None:
        segment = self.client.get_segment(ctx.subject_id)
        if not segment:
            LOGGER.warning("segment %s disappeared", ctx.subject_id)
            return None
        audio = segment.get("audio_path")
        if not audio:
            self._skip("audio_path 为空")
            return None
        text = str(segment.get("model_text") or "")
        if not text:
            self._skip("片段没有 model_text")
            return None
        language = str(segment.get("language") or "auto")
        existing: dict[str, Any] = {}
        validation = segment.get("validation_json")
        if isinstance(validation, str) and validation:
            import json

            try:
                existing = json.loads(validation)
            except ValueError:
                existing = {}
        return _ASRPrepared(
            segment_id=ctx.subject_id,
            job_id=ctx.job_id,
            audio_path=Path(str(audio)),
            text=text,
            language=language,
            duration_seconds=float(segment.get("duration_seconds") or 0.0),
            existing_validation=existing,
        )

    def _validate(self, prepared: _ASRPrepared) -> TaskResult:
        started = time.perf_counter()
        try:
            transcript = self.validator.transcribe(prepared.audio_path, prepared.language)
        except Exception as exc:  # noqa: BLE001
            return TaskResult.failed(reason=f"{self.label} ASR 运行失败：{exc}", retry=True)
        elapsed = time.perf_counter() - started
        assessment = assess_transcript(
            prepared.text,
            transcript,
            accept_similarity=self.settings.asr_accept_similarity,
            short_phonetic_similarity=self.settings.asr_short_phonetic_similarity,
        )
        validation = dict(prepared.existing_validation)
        validation[f"asr_{self.label}"] = {
            "model": self.model_name,
            "text": transcript,
            **assessment,
        }
        validation[f"asr_{self.label}_seconds"] = round(elapsed, 4)

        if assessment["passed"]:
            return self._emit_passed(prepared, transcript, assessment, validation)
        return self._emit_failed(prepared, transcript, assessment, validation)

    # ------------------------------------------------------------------
    # Outcome reporting
    # ------------------------------------------------------------------
    def _emit_passed(
        self,
        prepared: _ASRPrepared,
        transcript: str,
        assessment: dict[str, Any],
        validation: dict[str, Any],
    ) -> TaskResult:
        patch: dict[str, Any] = {
            "status": "completed",
            "asr_text": transcript,
            "similarity": float(assessment["effective_similarity"]),
            "validation": validation,
        }
        return TaskResult.ok(segment_id=prepared.segment_id, segment_patch=patch)

    def _emit_failed(
        self,
        prepared: _ASRPrepared,
        transcript: str,
        assessment: dict[str, Any],
        validation: dict[str, Any],
    ) -> TaskResult:
        # The ASR result is recorded regardless of the verdict, so the
        # user can listen to the clip with the transcript next to it.
        # We mark the segment as needs_review and let the human
        # decide whether to accept it or regenerate.
        patch: dict[str, Any] = {
            "status": "needs_review",
            "asr_text": transcript,
            "similarity": float(assessment["effective_similarity"]),
            "validation": validation,
            "error": (
                f"ASR 校验未通过：字符 {assessment['character_similarity']:.3f}，"
                f"拼音 {assessment['phonetic_similarity']:.3f}"
            ),
        }
        return TaskResult.ok(segment_id=prepared.segment_id, segment_patch=patch)

    def _skip(self, reason: str) -> None:
        LOGGER.warning("skipping asr task: %s", reason)


class ASRSmallDriver(BaseASRDriver):
    """Driver that claims ``validate_small`` tasks."""

    kind = "validate_small"
    label = "small"

    def __init__(
        self,
        settings: Settings,
        validator: ASRValidator | None = None,
        client: ControllerClient | None = None,
    ) -> None:
        if validator is None and settings.asr_model:
            # honour the configured small model
            self.model_name = settings.asr_model
        super().__init__(settings, validator, client)
        self.beam_size = settings.asr_small_beam_size
        if not self.model_name:
            self.model_name = settings.asr_model


class ASRMediumDriver(BaseASRDriver):
    """Driver that claims ``validate_medium`` tasks."""

    kind = "validate_medium"
    label = "medium"

    def __init__(
        self,
        settings: Settings,
        validator: ASRValidator | None = None,
        client: ControllerClient | None = None,
    ) -> None:
        super().__init__(settings, validator, client)
        self.model_name = settings.asr_model_medium
        self.beam_size = settings.asr_medium_beam_size
