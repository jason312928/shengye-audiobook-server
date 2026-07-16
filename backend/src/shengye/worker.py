from __future__ import annotations

import argparse
import json
import shutil
import signal
import threading
import time
from pathlib import Path
from typing import Any

from shengye.audio import assemble_job
from shengye.config import Settings, get_settings
from shengye.db import Database
from shengye.domain import GenerationOptions, JobStatus, QualityMode, SegmentStatus
from shengye.quality import (
    ASRValidator,
    AudioValidationError,
    normalized_similarity,
    validate_audio,
)
from shengye.tts.base import TTSAdapter
from shengye.tts.qwen import QwenTTSAdapter


class Worker:
    def __init__(self, settings: Settings, database: Database, tts: TTSAdapter) -> None:
        self.settings = settings
        self.database = database
        self.tts = tts
        self.asr = ASRValidator(settings.asr_model, settings.asr_device, settings.asr_compute_type)
        self.stop_event = threading.Event()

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
            name="shengye-heartbeat",
            daemon=True,
        )
        heartbeat_thread.start()
        try:
            while not self.stop_event.is_set():
                worked = self.process_once()
                if once:
                    return
                if not worked:
                    self.stop_event.wait(self.settings.worker_poll_seconds)
        finally:
            heartbeat_stop.set()
            heartbeat_thread.join(timeout=3)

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
                    "device": self.settings.tts_device,
                },
                ensure_ascii=False,
            ),
            encoding="utf-8",
        )
        temporary.replace(path)

    def process_once(self) -> bool:
        if shutil.disk_usage(self.settings.data_dir).free < 2 * 1024**3:
            self.database.event(
                None, "磁盘剩余不足 2 GiB，worker 暂停领取任务", level="error", category="worker"
            )
            return False
        item = self.database.claim_next_segment()
        if item is None:
            return False
        if item.get("job_complete"):
            self._assemble(str(item["id"]))
            return True
        self._process_segment(item)
        self.database.mark_action_boundary(str(item["job_id"]))
        return True

    def _process_segment(self, item: dict[str, object]) -> None:
        segment_id = str(item["id"])
        job_id = str(item["job_id"])
        options = GenerationOptions.model_validate_json(str(item["options_json"]))
        global_position = int(str(item["global_position"]))
        target = Path(str(item["work_dir"])) / "segments" / f"{global_position:08d}.flac"
        cache = self.database.cache_hit(str(item["input_hash"]))
        if cache:
            target.parent.mkdir(parents=True, exist_ok=True)
            try:
                target.hardlink_to(Path(str(cache["audio_path"])))
            except OSError:
                shutil.copy2(str(cache["audio_path"]), target)
            self.database.complete_segment(
                segment_id,
                audio_path=target,
                duration_seconds=float(cache["duration_seconds"]),
                generation_seconds=0,
                validation=json.loads(str(cache["validation_json"] or "{}")),
            )
            self.database.event(
                job_id, f"片段 {item['global_position']} 命中缓存", category="cache"
            )
            return
        voice = self.database.get_voice(options.voice_id) if options.voice_id else None
        generation_seconds: float | None = None
        validation: dict[str, Any] | None = None
        asr_text: str | None = None
        similarity: float | None = None
        try:
            _, generation_seconds = self.tts.synthesize(
                str(item["model_text"]), target, options, voice
            )
            validation = validate_audio(target, str(item["model_text"]))
            should_asr = options.quality == QualityMode.HIGH or (
                options.quality == QualityMode.STANDARD and global_position % 10 == 0
            )
            if should_asr:
                try:
                    asr_text = self.asr.transcribe(target, options.language)
                    similarity = normalized_similarity(str(item["model_text"]), asr_text)
                    validation["asr_similarity"] = similarity
                    if similarity < 0.72:
                        raise AudioValidationError(f"ASR 相似度过低：{similarity:.3f}")
                except ImportError:
                    validation["asr_skipped"] = "faster-whisper 未安装"
            validation_path = (
                Path(str(item["work_dir"])) / "validation" / f"{global_position:08d}.json"
            )
            validation_path.write_text(
                json.dumps(validation, ensure_ascii=False, indent=2), encoding="utf-8"
            )
            self.database.complete_segment(
                segment_id,
                audio_path=target,
                duration_seconds=float(validation["duration_seconds"]),
                generation_seconds=generation_seconds,
                validation=validation,
                asr_text=asr_text,
                similarity=similarity,
            )
            self.database.event(
                job_id,
                f"片段 {item['global_position']} 完成",
                category="model",
                data={
                    "generation_seconds": generation_seconds,
                    "duration_seconds": validation["duration_seconds"],
                },
            )
        except Exception as exc:
            current = self.database.get_segment(segment_id)
            attempts = int(current["attempts"]) if current else self.settings.max_retries + 1
            retry = attempts <= self.settings.max_retries and not isinstance(
                exc, AudioValidationError
            )
            self.database.fail_segment(
                segment_id,
                str(exc),
                retry=retry,
                audio_path=target if target.is_file() else None,
                generation_seconds=generation_seconds,
                validation=validation,
                asr_text=asr_text,
                similarity=similarity,
            )
            self.database.event(
                job_id,
                f"片段 {item['global_position']} 失败：{exc}",
                level="warning" if retry else "error",
                category="model",
                data={"attempt": attempts, "will_retry": retry},
            )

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
    worker = Worker(settings, database, QwenTTSAdapter(settings))
    signal.signal(signal.SIGTERM, worker.stop)
    signal.signal(signal.SIGINT, worker.stop)
    worker.run(once=arguments.once)


if __name__ == "__main__":
    main()
