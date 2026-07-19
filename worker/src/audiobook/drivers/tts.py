"""drivers.tts
=============

TTS driver: claims ``generate`` tasks and produces the per-segment
FLAC file. After a successful synthesis the driver PATCHes the
segment via the Controller (FSM-validated) and lets the ASR drivers
pick the segment up from the validate task queue.

The driver keeps the original Worker generation logic intact: silence
detection, TTS preparation, and audio validation all happen locally.
The only difference is that every persistence step goes through the
Controller's internal API instead of the database directly.
"""

from __future__ import annotations

import json
import logging
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from audiobook.audio import write_silence
from audiobook.config import Settings
from audiobook.domain import GenerationOptions, QualityMode
from audiobook.drivers.base import BaseDriver, TaskContext, TaskResult
from audiobook.drivers.http_client import ControllerClient
from audiobook.fingerprints import VOICE_PROMPT_VERSION, model_revision, package_version
from audiobook.quality import normalized_text, validate_audio
from audiobook.speech import is_speakable_text
from audiobook.tts import create_tts_adapter
from audiobook.tts.base import TTSAdapter

LOGGER = logging.getLogger(__name__)


@dataclass(slots=True)
class _PreparedTask:
    segment_id: str
    job_id: str
    global_position: int
    model_text: str
    work_dir: Path
    target: Path
    attempt: int
    options: GenerationOptions
    base_options: GenerationOptions
    anchor_text: str


class TTSDriver(BaseDriver):
    """Driver that claims ``generate`` tasks."""

    kind = "generate"
    kinds = ["generate"]

    def __init__(
        self,
        settings: Settings,
        client: ControllerClient | None = None,
        tts: TTSAdapter | None = None,
    ) -> None:
        super().__init__(settings, client)
        self._tts = tts

    @property
    def tts(self) -> TTSAdapter:
        if self._tts is None:
            self._tts = create_tts_adapter(self.settings)
        return self._tts

    def setup(self) -> None:
        # Force-load the TTS model so the first task does not pay the
        # cost; failures here are fatal because the driver cannot run
        # without a TTS adapter.
        _ = self.tts

    def process_task(self, ctx: TaskContext) -> TaskResult:
        prepared = self._prepare(ctx)
        if prepared is None:
            return TaskResult.ok()
        try:
            return self._synthesize(prepared)
        except Exception as exc:  # noqa: BLE001
            LOGGER.exception("tts synthesis failed")
            return self._record_failure(prepared, exc)

    # ------------------------------------------------------------------
    # Preparation
    # ------------------------------------------------------------------
    def _prepare(self, ctx: TaskContext) -> _PreparedTask | None:
        try:
            job = self.client.get_job(ctx.job_id)
        except Exception as exc:  # noqa: BLE001
            LOGGER.warning("get_job %s failed: %s", ctx.job_id, exc)
            return None
        payload = ctx.payload
        # model_text is the text to render. Prefer the task payload
        # (it may have been edited by the user) and fall back to the
        # segment row stored on the Controller.
        model_text = str(payload.get("model_text") or "")
        if not model_text:
            segment = self.client.get_segment(ctx.subject_id) or {}
            model_text = str(segment.get("model_text") or "")
        if not model_text:
            raise RuntimeError("片段 model_text 为空")
        try:
            base_options = GenerationOptions.model_validate_json(str(job["options_json"]))
        except Exception as exc:  # noqa: BLE001
            raise RuntimeError(f"options_json 解析失败：{exc}") from exc
        attempt = max(ctx.attempts, 1)
        effective_seed = (base_options.seed + attempt - 1) % (2**31)
        options = base_options.model_copy(update={"seed": effective_seed})
        global_position = int(payload.get("global_position") or 0)
        work_dir = Path(str(job["work_dir"]))
        target = work_dir / "segments" / f"{global_position:08d}.flac"
        anchor_text = str(payload.get("voice_anchor_text") or model_text)
        return _PreparedTask(
            segment_id=ctx.subject_id,
            job_id=ctx.job_id,
            global_position=global_position,
            model_text=model_text,
            work_dir=work_dir,
            target=target,
            attempt=attempt,
            options=options,
            base_options=base_options,
            anchor_text=anchor_text,
        )

    # ------------------------------------------------------------------
    # Synthesis
    # ------------------------------------------------------------------
    def _synthesize(self, task: _PreparedTask) -> TaskResult:
        target = task.target
        target.parent.mkdir(parents=True, exist_ok=True)

        if not is_speakable_text(task.model_text):
            return self._emit_silence(task)

        voice = self._load_voice(task.base_options.voice_id)
        generation_seconds = 0.0
        validation: dict[str, Any] = {}
        try:
            prepare = getattr(self.tts, "prepare_job", None)
            if prepare is not None:
                prepare(task.job_id, task.work_dir, task.anchor_text, task.options, voice)
            _, generation_seconds = self.tts.synthesize(
                task.model_text,
                target,
                task.options,
                voice,
                job_id=task.job_id,
            )
            validation = validate_audio(target, task.model_text)
            validation.update(self._extra_validation(task, generation_seconds))
        except Exception as exc:  # noqa: BLE001
            return self._record_failure(task, exc, validation=validation or None)
        return self._emit_completed(task, validation, generation_seconds)

    def _emit_silence(self, task: _PreparedTask) -> TaskResult:
        duration = write_silence(task.target)
        silence_validation = {
            "duration_seconds": round(duration, 4),
            "sample_rate": 24_000,
            "channels": 1,
            "attempt": task.attempt,
            "effective_seed": task.options.seed,
            "non_speech": True,
            "skipped_tts": True,
            "skipped_asr": True,
            "reason": "片段不含可朗读的文字或数字；仅保留停顿",
        }
        self._write_validation(task.work_dir, task.global_position, silence_validation)
        return TaskResult.ok(
            segment_id=task.segment_id,
            segment_patch={
                "status": "completed",
                "audio_path": str(task.target),
                "duration_seconds": duration,
                "generation_seconds": 0.0,
                "validation": silence_validation,
                "asr_text": "",
                "similarity": 1.0,
            },
        )

    def _emit_completed(
        self, task: _PreparedTask, validation: dict[str, Any], generation_seconds: float
    ) -> TaskResult:
        self._write_validation(task.work_dir, task.global_position, validation)
        if self.settings.asr_enabled and self._should_asr(task):
            # Audio is written; ASR is next. We keep the segment in
            # "processing" with the audio fields set so the Controller
            # can enqueue a validate task. The ASR driver transitions
            # it to "completed" or "needs_review".
            patch: dict[str, Any] = {
                "status": "processing",
                "audio_path": str(task.target),
                "duration_seconds": float(validation["duration_seconds"]),
                "generation_seconds": generation_seconds,
                "validation": validation,
            }
        else:
            validation["skipped_asr"] = True
            validation["asr_reason"] = "Whisper/ASR 已由配置关闭或未达到触发条件"
            patch = {
                "status": "completed",
                "audio_path": str(task.target),
                "duration_seconds": float(validation["duration_seconds"]),
                "generation_seconds": generation_seconds,
                "validation": validation,
            }
        return TaskResult.ok(segment_id=task.segment_id, segment_patch=patch)

    def _record_failure(
        self,
        task: _PreparedTask,
        exc: BaseException,
        *,
        validation: dict[str, Any] | None = None,
    ) -> TaskResult:
        reason = str(exc)[:2000] or "TTS 生成失败"
        retry = task.attempt <= self.settings.max_retries
        patch: dict[str, Any] = {
            "status": "pending" if retry else "needs_review",
            "error": reason,
        }
        if validation:
            patch["validation"] = validation
        if task.target.is_file():
            patch["audio_path"] = str(task.target)
        return TaskResult(
            success=False,
            error=f"片段 {task.global_position} 第 {task.attempt} 次未通过：{reason}",
            retry=retry,
            segment_id=task.segment_id,
            segment_patch=patch,
        )

    # ------------------------------------------------------------------
    # Helpers
    # ------------------------------------------------------------------
    def _load_voice(self, voice_id: str | None) -> dict[str, Any] | None:
        if not voice_id:
            return None
        try:
            return self.client.get_voice(voice_id)
        except Exception as exc:  # noqa: BLE001
            LOGGER.warning("get_voice %s failed: %s", voice_id, exc)
            return None

    def _should_asr(self, task: _PreparedTask) -> bool:
        quality = task.options.quality
        if quality == QualityMode.HIGH:
            return True
        if quality == QualityMode.STANDARD and task.global_position % 10 == 0:
            return len(normalized_text(task.model_text)) >= 6
        return False

    def _extra_validation(self, task: _PreparedTask, generation_seconds: float) -> dict[str, Any]:
        data: dict[str, Any] = {
            "attempt": task.attempt,
            "effective_seed": task.options.seed,
            "generation_parameters": task.options.model_dump(mode="json"),
            "tts_backend": self.settings.tts_backend,
            "tts_model": self.tts.model_id,
            "tts_model_revision": model_revision(str(self.tts.model_id or "unknown")),
            "voice_prompt_version": VOICE_PROMPT_VERSION,
        }
        if self.settings.tts_backend == "local":
            data["qwen_tts_version"] = package_version("qwen-tts")
        return data

    @staticmethod
    def _write_validation(work_dir: Path, global_position: int, validation: dict[str, Any]) -> None:
        path = work_dir / "validation" / f"{global_position:08d}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        temporary = path.with_suffix(".json.partial")
        temporary.write_text(json.dumps(validation, ensure_ascii=False, indent=2), encoding="utf-8")
        temporary.replace(path)
