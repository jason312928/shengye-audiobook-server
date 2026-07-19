from __future__ import annotations

import argparse
import json
import shutil
import signal
import threading
import time
from collections import deque
from concurrent.futures import Future, ThreadPoolExecutor
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from audiobook.audio import assemble_job, write_silence
from audiobook.config import Settings, get_settings
from audiobook.db import Database
from audiobook.domain import GenerationOptions, JobStatus, QualityMode, SegmentStatus
from audiobook.fingerprints import VOICE_PROMPT_VERSION, model_revision, package_version
from audiobook.quality import ASRValidator, assess_transcript, normalized_text, validate_audio
from audiobook.speech import is_speakable_text
from audiobook.tts import create_tts_adapter
from audiobook.tts.base import TTSAdapter


@dataclass(slots=True)
class PendingValidation:
    segment_id: str
    job_id: str
    global_position: int
    target: Path
    text: str
    language: str
    attempt: int
    generation_seconds: float
    validation: dict[str, Any]


@dataclass(slots=True)
class ValidationOutcome:
    pending: PendingValidation
    passed: bool
    validation: dict[str, Any]
    asr_text: str | None
    similarity: float | None
    error: str | None = None


class Worker:
    def __init__(self, settings: Settings, database: Database, tts: TTSAdapter) -> None:
        self.settings = settings
        self.database = database
        self.tts = tts
        self.asr: Any = ASRValidator(
            settings.asr_model,
            settings.asr_device,
            settings.asr_compute_type,
            cpu_threads=settings.asr_cpu_threads,
            beam_size=settings.asr_small_beam_size,
        )
        self.asr_medium: Any = ASRValidator(
            settings.asr_model_medium,
            settings.asr_device,
            settings.asr_compute_type,
            cpu_threads=settings.asr_cpu_threads,
            beam_size=settings.asr_medium_beam_size,
        )
        self.stop_event = threading.Event()
        self._last_disk_warning_at = 0.0

    def recover(self) -> None:
        count = self.database.recover_interrupted()
        self.database.event(None, f"worker 启动；恢复 {count} 个处理中片段", category="worker")

    def stop(self, *_: object) -> None:
        self.stop_event.set()

    def run(self, *, once: bool = False) -> None:
        self.recover()
        heartbeat_stop = threading.Event()
        heartbeat_thread = threading.Thread(
            target=self._heartbeat_loop,
            args=(heartbeat_stop,),
            name="audiobook-heartbeat",
            daemon=True,
        )
        heartbeat_thread.start()
        if once:
            try:
                self.process_once()
            finally:
                heartbeat_stop.set()
                heartbeat_thread.join(timeout=3)
            return

        pending_futures: deque[Future[ValidationOutcome]] = deque()
        executor = ThreadPoolExecutor(max_workers=1, thread_name_prefix="audiobook-asr")
        try:
            while not self.stop_event.is_set():
                if not self._has_disk_space():
                    self.stop_event.wait(max(30.0, self.settings.worker_poll_seconds))
                    continue
                worked = self._drain_validations(pending_futures)
                while (
                    not self.stop_event.is_set()
                    and len(pending_futures) < self.settings.pipeline_depth
                ):
                    item = self.database.claim_next_segment()
                    if item is None:
                        break
                    worked = True
                    if item.get("job_complete"):
                        self._assemble(str(item["id"]))
                        continue
                    pending = self._generate_segment(item)
                    self.database.mark_action_boundary(str(item["job_id"]))
                    if pending is not None:
                        pending_futures.append(executor.submit(self._validate_with_asr, pending))
                if not worked:
                    if pending_futures:
                        try:
                            outcome = pending_futures[0].result(
                                timeout=self.settings.worker_poll_seconds
                            )
                        except TimeoutError:
                            continue
                        pending_futures.popleft()
                        self._finalize_validation(outcome)
                    else:
                        self.stop_event.wait(self.settings.worker_poll_seconds)
        finally:
            executor.shutdown(wait=True, cancel_futures=False)
            while pending_futures:
                self._finalize_validation(pending_futures.popleft().result())
            heartbeat_stop.set()
            heartbeat_thread.join(timeout=3)

    def _drain_validations(self, futures: deque[Future[ValidationOutcome]]) -> bool:
        worked = False
        while futures and futures[0].done():
            self._finalize_validation(futures.popleft().result())
            worked = True
        return worked

    def _heartbeat_loop(self, stop_event: threading.Event) -> None:
        interval = min(2.0, max(0.5, self.settings.worker_poll_seconds))
        while not stop_event.is_set():
            self._write_heartbeat()
            stop_event.wait(interval)

    def _write_heartbeat(self) -> None:
        path = self.settings.data_dir / "worker-heartbeat.json"
        temporary = path.with_suffix(".partial")
        temporary.write_text(
            json.dumps(
                {
                    "updated_at": time.time(),
                    "model_id": self.tts.model_id,
                    "model_load_seconds": self.tts.load_seconds,
                    "tts_backend": self.settings.tts_backend,
                    "device": (
                        self.settings.tts_device if self.settings.tts_backend == "local" else "api"
                    ),
                    "pipeline_depth": self.settings.pipeline_depth,
                    "asr_enabled": self.settings.asr_enabled,
                    "asr_small": self.settings.asr_model if self.settings.asr_enabled else None,
                    "asr_medium": (
                        self.settings.asr_model_medium if self.settings.asr_enabled else None
                    ),
                    "asr_small_beam_size": self.settings.asr_small_beam_size,
                    "asr_medium_beam_size": self.settings.asr_medium_beam_size,
                },
                ensure_ascii=False,
            ),
            encoding="utf-8",
        )
        temporary.replace(path)

    def process_once(self) -> bool:
        if not self._has_disk_space():
            return False
        item = self.database.claim_next_segment()
        if item is None:
            return False
        if item.get("job_complete"):
            self._assemble(str(item["id"]))
            return True
        pending = self._generate_segment(item)
        if pending is not None:
            self._finalize_validation(self._validate_with_asr(pending))
        self.database.mark_action_boundary(str(item["job_id"]))
        return True

    def _has_disk_space(self) -> bool:
        if shutil.disk_usage(self.settings.data_dir).free >= 2 * 1024**3:
            return True
        now = time.monotonic()
        if now - self._last_disk_warning_at >= 60:
            self.database.event(
                None,
                "磁盘剩余不足 2 GiB，worker 暂停领取任务",
                level="error",
                category="worker",
            )
            self._last_disk_warning_at = now
        return False

    def _generate_segment(self, item: dict[str, object]) -> PendingValidation | None:
        segment_id = str(item["id"])
        job_id = str(item["job_id"])
        base_options = GenerationOptions.model_validate_json(str(item["options_json"]))
        attempt = int(str(item["attempts"])) + 1
        effective_seed = (base_options.seed + attempt - 1) % (2**31)
        options = base_options.model_copy(update={"seed": effective_seed})
        global_position = int(str(item["global_position"]))
        target = Path(str(item["work_dir"])) / "segments" / f"{global_position:08d}.flac"
        model_text = str(item["model_text"])

        if not is_speakable_text(model_text):
            duration = write_silence(target)
            silence_validation = {
                "duration_seconds": round(duration, 4),
                "sample_rate": 24_000,
                "channels": 1,
                "attempt": attempt,
                "effective_seed": effective_seed,
                "non_speech": True,
                "skipped_tts": True,
                "skipped_asr": True,
                "reason": "片段不含可朗读的文字或数字；仅保留停顿",
            }
            self._write_validation(Path(str(item["work_dir"])), global_position, silence_validation)
            self.database.complete_segment(
                segment_id,
                audio_path=target,
                duration_seconds=duration,
                generation_seconds=0,
                validation=silence_validation,
                asr_text="",
                similarity=1.0,
            )
            self.database.event(
                job_id,
                f"片段 {global_position} 为纯标点或排版占位，已转换为停顿",
                category="quality",
            )
            return None

        if attempt == 1:
            cache = self.database.cache_hit(str(item["input_hash"]))
            if cache:
                target.parent.mkdir(parents=True, exist_ok=True)
                try:
                    target.hardlink_to(Path(str(cache["audio_path"])))
                except OSError:
                    shutil.copy2(str(cache["audio_path"]), target)
                cache_validation = json.loads(str(cache["validation_json"] or "{}"))
                cache_validation["cache_hit"] = True
                self.database.complete_segment(
                    segment_id,
                    audio_path=target,
                    duration_seconds=float(cache["duration_seconds"]),
                    generation_seconds=0,
                    validation=cache_validation,
                    asr_text=cache.get("asr_text"),
                    similarity=cache.get("similarity"),
                )
                self.database.event(
                    job_id, f"片段 {global_position} 命中严格指纹缓存", category="cache"
                )
                return None

        voice = self.database.get_voice(options.voice_id) if options.voice_id else None
        generation_seconds: float | None = None
        validation: dict[str, Any] | None = None
        try:
            prepare = getattr(self.tts, "prepare_job", None)
            if prepare is not None:
                prepare(
                    job_id,
                    Path(str(item["work_dir"])),
                    str(item.get("voice_anchor_text") or item["model_text"]),
                    options,
                    voice,
                )
            _, generation_seconds = self.tts.synthesize(
                model_text,
                target,
                options,
                voice,
                job_id=job_id,
            )
            validation = validate_audio(target, model_text)
            validation.update(
                {
                    "attempt": attempt,
                    "effective_seed": effective_seed,
                    "generation_parameters": options.model_dump(mode="json"),
                    "tts_backend": self.settings.tts_backend,
                    "tts_model": self.tts.model_id,
                    "tts_model_revision": model_revision(str(self.tts.model_id or "unknown")),
                    "voice_prompt_version": VOICE_PROMPT_VERSION,
                }
            )
            if self.settings.tts_backend == "local":
                validation["qwen_tts_version"] = package_version("qwen-tts")
            should_asr = self.settings.asr_enabled and (
                options.quality == QualityMode.HIGH
                or (
                    options.quality == QualityMode.STANDARD
                    and global_position % 10 == 0
                    and len(normalized_text(model_text)) >= 6
                )
            )
            if not self.settings.asr_enabled:
                validation["skipped_asr"] = True
                validation["asr_reason"] = "Whisper/ASR 已由配置关闭"
            if should_asr:
                return PendingValidation(
                    segment_id=segment_id,
                    job_id=job_id,
                    global_position=global_position,
                    target=target,
                    text=model_text,
                    language=options.language,
                    attempt=attempt,
                    generation_seconds=generation_seconds,
                    validation=validation,
                )
            self._write_validation(Path(str(item["work_dir"])), global_position, validation)
            self.database.complete_segment(
                segment_id,
                audio_path=target,
                duration_seconds=float(validation["duration_seconds"]),
                generation_seconds=generation_seconds,
                validation=validation,
            )
            self.database.event(
                job_id,
                f"片段 {global_position} 完成",
                category="model",
                data={
                    "attempt": attempt,
                    "effective_seed": effective_seed,
                    "generation_seconds": generation_seconds,
                    "duration_seconds": validation["duration_seconds"],
                },
            )
        except Exception as exc:
            self._record_failure(
                segment_id=segment_id,
                job_id=job_id,
                global_position=global_position,
                attempt=attempt,
                error=str(exc),
                target=target,
                generation_seconds=generation_seconds,
                validation=validation,
            )
        return None

    def _validate_with_asr(self, pending: PendingValidation) -> ValidationOutcome:
        validation = dict(pending.validation)
        started = time.perf_counter()
        try:
            small_text = self.asr.transcribe(pending.target, pending.language)
        except Exception as exc:
            validation["asr_small_error"] = str(exc)
            return ValidationOutcome(
                pending,
                False,
                validation,
                None,
                None,
                f"Small ASR 运行失败：{exc}",
            )
        validation["asr_small_seconds"] = time.perf_counter() - started
        small_assessment = assess_transcript(
            pending.text,
            small_text,
            accept_similarity=self.settings.asr_accept_similarity,
            short_phonetic_similarity=self.settings.asr_short_phonetic_similarity,
        )
        validation["asr_small"] = {
            "model": self.settings.asr_model,
            "text": small_text,
            **small_assessment,
        }
        if small_assessment["passed"]:
            return ValidationOutcome(
                pending,
                True,
                validation,
                small_text,
                float(small_assessment["effective_similarity"]),
            )

        medium_text: str | None = None
        medium_assessment: dict[str, Any] | None = None
        if self.settings.asr_model_medium:
            medium_started = time.perf_counter()
            try:
                medium_text = str(self.asr_medium.transcribe(pending.target, pending.language))
                medium_assessment = assess_transcript(
                    pending.text,
                    medium_text,
                    accept_similarity=self.settings.asr_accept_similarity,
                    short_phonetic_similarity=self.settings.asr_short_phonetic_similarity,
                )
                validation["asr_medium_seconds"] = time.perf_counter() - medium_started
                validation["asr_medium"] = {
                    "model": self.settings.asr_model_medium,
                    "text": medium_text,
                    **medium_assessment,
                }
                if medium_assessment["passed"]:
                    return ValidationOutcome(
                        pending,
                        True,
                        validation,
                        medium_text,
                        float(medium_assessment["effective_similarity"]),
                    )
            except Exception as exc:
                validation["asr_medium_error"] = str(exc)

        final_text = medium_text or small_text
        final_assessment = medium_assessment or small_assessment
        similarity = float(final_assessment["effective_similarity"])
        return ValidationOutcome(
            pending,
            False,
            validation,
            final_text,
            similarity,
            f"ASR 校验未通过：字符 {final_assessment['character_similarity']:.3f}，"
            f"拼音 {final_assessment['phonetic_similarity']:.3f}",
        )

    def _finalize_validation(self, outcome: ValidationOutcome) -> None:
        pending = outcome.pending
        self._write_validation(
            pending.target.parent.parent,
            pending.global_position,
            outcome.validation,
        )
        if outcome.passed:
            self.database.complete_segment(
                pending.segment_id,
                audio_path=pending.target,
                duration_seconds=float(outcome.validation["duration_seconds"]),
                generation_seconds=pending.generation_seconds,
                validation=outcome.validation,
                asr_text=outcome.asr_text,
                similarity=outcome.similarity,
            )
            self.database.event(
                pending.job_id,
                f"片段 {pending.global_position} 完成质量校验",
                category="quality",
                data={
                    "attempt": pending.attempt,
                    "similarity": outcome.similarity,
                    "used_medium": "asr_medium" in outcome.validation,
                },
            )
            return
        self._record_failure(
            segment_id=pending.segment_id,
            job_id=pending.job_id,
            global_position=pending.global_position,
            attempt=pending.attempt,
            error=outcome.error or "ASR 校验未通过",
            target=pending.target,
            generation_seconds=pending.generation_seconds,
            validation=outcome.validation,
            asr_text=outcome.asr_text,
            similarity=outcome.similarity,
        )

    def _record_failure(
        self,
        *,
        segment_id: str,
        job_id: str,
        global_position: int,
        attempt: int,
        error: str,
        target: Path,
        generation_seconds: float | None,
        validation: dict[str, Any] | None,
        asr_text: str | None = None,
        similarity: float | None = None,
    ) -> None:
        retry = attempt <= self.settings.max_retries
        self.database.fail_segment(
            segment_id,
            error,
            retry=retry,
            audio_path=target if target.is_file() else None,
            generation_seconds=generation_seconds,
            validation=validation,
            asr_text=asr_text,
            similarity=similarity,
        )
        self.database.event(
            job_id,
            f"片段 {global_position} 第 {attempt} 次未通过：{error}",
            level="warning" if retry else "error",
            category="quality",
            data={
                "attempt": attempt,
                "max_attempts": self.settings.max_retries + 1,
                "will_retry": retry,
                "continues_other_segments": not retry,
            },
        )

    @staticmethod
    def _write_validation(work_dir: Path, global_position: int, validation: dict[str, Any]) -> None:
        path = work_dir / "validation" / f"{global_position:08d}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        temporary = path.with_suffix(".json.partial")
        temporary.write_text(json.dumps(validation, ensure_ascii=False, indent=2), encoding="utf-8")
        temporary.replace(path)

    def _assemble(self, job_id: str) -> None:
        action = self.database.mark_action_boundary(job_id)
        if action in {JobStatus.PAUSED, JobStatus.CANCELLED}:
            return
        job, segments = self.database.job_and_segments_for_assembly(job_id)
        if not segments or any(
            item["status"] not in {SegmentStatus.COMPLETED, SegmentStatus.ACCEPTED}
            for item in segments
        ):
            return
        self.database.set_job_status(job_id, JobStatus.ASSEMBLING)
        self.database.event(job_id, "开始无损合并、响度处理和最终编码", category="audio")
        try:
            outputs, report = assemble_job(job, segments, self.settings)
            self.database.complete_chapters(job_id, report["chapters"])
            for output in outputs:
                self.database.add_output(job_id, output)
            self.database.set_job_status(job_id, JobStatus.COMPLETED)
            self.database.event(job_id, "任务完成", category="job")
        except Exception as exc:
            self.database.set_job_status(job_id, JobStatus.FAILED, error=str(exc))
            self.database.event(job_id, f"最终合并失败：{exc}", level="error", category="audio")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--once", action="store_true")
    arguments = parser.parse_args()
    settings = get_settings()
    database = Database(settings)
    database.initialize()
    worker = Worker(settings, database, create_tts_adapter(settings))
    signal.signal(signal.SIGTERM, worker.stop)
    signal.signal(signal.SIGINT, worker.stop)
    worker.run(once=arguments.once)


if __name__ == "__main__":
    main()
