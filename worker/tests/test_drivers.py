"""Unit tests for the new driver modules.

These tests do not require the real Controller. The :class:`FakeClient`
records every call so the tests can assert the exact HTTP payload the
drivers would have sent. The TTS and ASR drivers have local fakes
injected for the heavy parts (TTS adapter, ASR validator).
"""

from __future__ import annotations

import json
import sys
import uuid
from pathlib import Path
from typing import Any

# Force UTF-8 output so test diagnostics do not garble Chinese text on
# Windows consoles using cp936/cp1252.
sys.stdout.reconfigure(encoding="utf-8", errors="replace")  # noqa: E402
sys.stderr.reconfigure(encoding="utf-8", errors="replace")  # noqa: E402

import numpy as np  # noqa: E402
import pytest  # noqa: E402
import soundfile as sf  # noqa: E402
from audiobook.config import Settings  # noqa: E402
from audiobook.drivers import (  # noqa: E402
    ASRMediumDriver,
    ASRSmallDriver,
    AssemblerDriver,
    TTSDriver,
)
from audiobook.drivers.base import TaskContext  # noqa: E402
from audiobook.drivers.http_client import (  # noqa: E402
    ControllerClient,
    ControllerNotFoundError,
)


class FakeClient(ControllerClient):
    """In-memory stand-in for the real Controller HTTP client."""

    def __init__(self) -> None:  # noqa: D401 - test helper
        # Skip the real ``httpx`` client entirely; tests never make
        # network calls.
        self.calls: list[tuple[str, tuple, dict]] = []
        self.segments: dict[str, dict[str, Any]] = {}
        self.jobs: dict[str, dict[str, Any]] = {}
        self.voices: dict[str, dict[str, Any]] = {}
        self.task_status: dict[str, str] = {}
        self._task_job_id: dict[str, str] = {}
        self._task_subject_id: dict[str, str] = {}
        self._task_payload: dict[str, dict[str, Any]] = {}
        self.fail_calls: list[tuple[str, str, bool]] = []
        self.complete_calls: list[str] = []
        self.heartbeats: list[dict[str, Any]] = []
        self.outputs: list[dict[str, Any]] = []
        self.chapter_updates: list[list[dict[str, Any]]] = []
        self.patch_job_calls: list[dict[str, Any]] = []

    def close(self) -> None:  # noqa: D401 - test helper
        return None

    # --- driver registry ---
    def heartbeat(self, driver_id, kinds, version="", device="", metadata=None):  # type: ignore[no-untyped-def]
        self.heartbeats.append(
            {"driver_id": driver_id, "kinds": kinds, "version": version}
        )
        return {"status": "ok"}

    def list_drivers(self):  # type: ignore[no-untyped-def]
        return []

    # --- task queue ---
    def claim_task(self, driver_id, kind):  # type: ignore[no-untyped-def]
        for task_id, status in self.task_status.items():
            if status == "ready":
                self.task_status[task_id] = "claimed"
                return {
                    "id": task_id,
                    "kind": kind,
                    "job_id": self._task_job_id[task_id],
                    "subject_id": self._task_subject_id[task_id],
                    "attempts": 1,
                    "payload": self._task_payload.get(task_id, {}),
                }
        return None

    def complete_task(self, task_id):  # type: ignore[no-untyped-def]
        self.complete_calls.append(task_id)
        self.task_status[task_id] = "done"

    def fail_task(self, task_id, reason, *, retry):  # type: ignore[no-untyped-def]
        self.fail_calls.append((task_id, reason, retry))
        self.task_status[task_id] = "ready" if retry else "failed"

    # --- job / segment ---
    def get_job(self, job_id):  # type: ignore[no-untyped-def]
        return self.jobs.get(job_id)

    def get_segment(self, segment_id):  # type: ignore[no-untyped-def]
        return self.segments.get(segment_id)

    def get_voice(self, voice_id):  # type: ignore[no-untyped-def]
        return self.voices.get(voice_id)

    def list_job_segments(self, job_id):  # type: ignore[no-untyped-def]
        return [s for s in self.segments.values() if s.get("job_id") == job_id]

    def patch_segment(self, segment_id, **kwargs):  # type: ignore[no-untyped-def]
        self.calls.append(("patch_segment", (segment_id,), kwargs))
        current = self.segments.setdefault(segment_id, {"id": segment_id})
        current.update({k: v for k, v in kwargs.items() if v is not None})
        return current

    def add_output(self, job_id, output):  # type: ignore[no-untyped-def]
        self.outputs.append({"job_id": job_id, **output})

    def complete_chapters(self, job_id, chapters):  # type: ignore[no-untyped-def]
        self.chapter_updates.append(list(chapters))

    def patch_job(self, job_id, *, status, error=None):  # type: ignore[no-untyped-def]
        self.patch_job_calls.append({"job_id": job_id, "status": status, "error": error})

    # --- helpers for the test ---
    def enqueue_task(
        self,
        kind: str,
        job_id: str,
        subject_id: str,
        payload: dict[str, Any] | None = None,
    ) -> str:
        task_id = str(uuid.uuid4())
        self.task_status[task_id] = "ready"
        self._task_job_id[task_id] = job_id
        self._task_subject_id[task_id] = subject_id
        self._task_payload[task_id] = payload or {}
        return task_id


class FakeTTS:
    model_id = "fake/model"
    load_seconds = 0.01

    def __init__(self) -> None:
        self.calls: list[dict[str, Any]] = []

    def prepare_job(self, *args, **kwargs):  # type: ignore[no-untyped-def]
        return None

    def synthesize(self, text, destination, options, voice, *, job_id):  # type: ignore[no-untyped-def]
        self.calls.append({"text": text, "seed": options.seed})
        sample_rate = 24000
        duration = max(1.0, len(text) / 5)
        samples = np.arange(int(sample_rate * duration), dtype=np.float64)
        audio = (0.12 * np.sin(2 * np.pi * 220 * samples / sample_rate)).astype(np.float32)
        destination.parent.mkdir(parents=True, exist_ok=True)
        sf.write(destination, audio, sample_rate, format="FLAC")
        return sample_rate, 0.1


class FakeASR:
    def __init__(self, text: str) -> None:
        self.text = text
        self.calls = 0

    def transcribe(self, path: Path, language: str) -> str:  # type: ignore[no-untyped-def]
        self.calls += 1
        return self.text


def _build_settings(tmp_path: Path) -> Settings:
    data = tmp_path / "data"
    result = Settings(
        _env_file=None,
        data_dir=data,
        database_url=f"sqlite:///{data / 'test.sqlite3'}",
        model_cache=data / "models",
        worker_poll_seconds=0.1,
    )
    result.ensure_directories()
    return result


def _make_job(client: FakeClient, settings: Settings, job_id: str) -> None:
    work_dir = settings.jobs_dir / job_id
    (work_dir / "segments").mkdir(parents=True, exist_ok=True)
    client.jobs[job_id] = {
        "id": job_id,
        "work_dir": str(work_dir),
        "options_json": json.dumps(
            {
                "voice_mode": "preset",
                "speaker": "Vivian",
                "language": "auto",
                "quality": "fast",
                "output_formats": ["m4a"],
                "bitrate": "96k",
                "seed": 42,
                "segment_target_chars": 280,
                "segment_max_chars": 420,
                "pause_sentence_ms": 260,
                "pause_paragraph_ms": 620,
                "pause_chapter_ms": 1200,
            }
        ),
        "chapters": [],
    }


def test_tts_driver_writes_audio_and_reports_completion(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    _make_job(client, settings, job_id)
    client.segments[segment_id] = {
        "id": segment_id,
        "job_id": job_id,
        "model_text": "这是一段测试文本。",
        "global_position": 0,
        "status": "pending",
    }
    task_id = client.enqueue_task(
        "generate",
        job_id,
        segment_id,
        {"model_text": "这是一段测试文本。", "global_position": 0},
    )

    driver = TTSDriver(settings, client=client, tts=FakeTTS())  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("tts@host", "generate"))
    assert ctx is not None
    assert ctx.id == task_id
    driver.process_one(ctx)

    assert client.complete_calls == [task_id]
    assert client.fail_calls == []
    assert client.segments[segment_id]["status"] == "completed"
    assert Path(str(client.segments[segment_id]["audio_path"])).is_file()
    assert client.task_status[task_id] == "done"


def test_tts_driver_silence_for_non_speech(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    _make_job(client, settings, job_id)
    client.segments[segment_id] = {
        "id": segment_id,
        "job_id": job_id,
        "model_text": "____",
        "global_position": 0,
        "status": "pending",
    }
    task_id = client.enqueue_task(
        "generate", job_id, segment_id, {"model_text": "____", "global_position": 0}
    )

    driver = TTSDriver(settings, client=client, tts=FakeTTS())  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("tts@host", "generate"))
    driver.process_one(ctx)

    assert client.complete_calls == [task_id]
    assert client.segments[segment_id]["status"] == "completed"
    assert client.segments[segment_id]["audio_path"]
    # Validation should mark the segment as non-speech.
    patch_kwargs = [call[2] for call in client.calls if call[0] == "patch_segment"]
    assert any(call.get("validation", {}).get("skipped_tts") for call in patch_kwargs)


def test_tts_driver_reports_failure_on_synthesize_exception(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    _make_job(client, settings, job_id)
    client.segments[segment_id] = {
        "id": segment_id,
        "job_id": job_id,
        "model_text": "这是一段测试文本。",
        "global_position": 0,
        "status": "pending",
    }
    task_id = client.enqueue_task(
        "generate", job_id, segment_id, {"model_text": "这是一段测试文本。", "global_position": 0}
    )

    class _BoomTTS(FakeTTS):
        def synthesize(self, text, destination, options, voice, *, job_id):  # type: ignore[no-untyped-def]
            raise RuntimeError("synthetic boom")

    driver = TTSDriver(settings, client=client, tts=_BoomTTS())  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("tts@host", "generate"))
    driver.process_one(ctx)

    assert client.complete_calls == []
    assert client.fail_calls, "expected fail_task to be called"
    task_failed, reason, retry = client.fail_calls[0]
    assert task_failed == task_id
    assert retry is True
    assert "synthetic boom" in reason
    assert client.task_status[task_id] == "ready"


def test_asr_small_passes_when_similarity_high(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    work_dir = settings.jobs_dir / job_id
    audio = work_dir / "segments" / "00000000.flac"
    audio.parent.mkdir(parents=True, exist_ok=True)
    sf.write(
        audio,
        np.zeros(24000, dtype=np.float32),
        24000,
        format="FLAC",
    )
    client.segments[segment_id] = {
        "id": segment_id,
        "job_id": job_id,
        "model_text": "这是一段测试文本。",
        "global_position": 0,
        "status": "processing",
        "audio_path": str(audio),
        "duration_seconds": 1.0,
        "validation_json": "{}",
    }
    task_id = client.enqueue_task("validate_small", job_id, segment_id)
    client.jobs[job_id] = {
        "id": job_id,
        "work_dir": str(work_dir),
        "options_json": json.dumps({"voice_mode": "preset", "language": "zh"}),
    }

    driver = ASRSmallDriver(settings, validator=FakeASR("这是一段测试文本。"), client=client)  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("asr@host", "validate_small"))
    driver.process_one(ctx)

    assert client.complete_calls == [task_id]
    assert client.segments[segment_id]["status"] == "completed"


def test_asr_small_marks_needs_review_on_failure(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    work_dir = settings.jobs_dir / job_id
    audio = work_dir / "segments" / "00000000.flac"
    audio.parent.mkdir(parents=True, exist_ok=True)
    sf.write(
        audio,
        np.zeros(24000, dtype=np.float32),
        24000,
        format="FLAC",
    )
    client.segments[segment_id] = {
        "id": segment_id,
        "job_id": job_id,
        "model_text": "这是一段很长的测试文本用于验证 ASR 复核流程。",
        "global_position": 0,
        "status": "processing",
        "audio_path": str(audio),
        "duration_seconds": 1.0,
        "validation_json": "{}",
    }
    task_id = client.enqueue_task("validate_small", job_id, segment_id)
    client.jobs[job_id] = {
        "id": job_id,
        "work_dir": str(work_dir),
        "options_json": json.dumps({"voice_mode": "preset", "language": "zh"}),
    }

    driver = ASRSmallDriver(settings, validator=FakeASR("完全不同的内容"), client=client)  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("asr@host", "validate_small"))
    driver.process_one(ctx)

    assert client.complete_calls == [task_id]
    assert client.segments[segment_id]["status"] == "needs_review"


def test_asr_medium_uses_separate_validator(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    work_dir = settings.jobs_dir / job_id
    audio = work_dir / "segments" / "00000000.flac"
    audio.parent.mkdir(parents=True, exist_ok=True)
    sf.write(
        audio,
        np.zeros(24000, dtype=np.float32),
        24000,
        format="FLAC",
    )
    client.segments[segment_id] = {
        "id": segment_id,
        "job_id": job_id,
        "model_text": "中等模型复检",
        "global_position": 0,
        "status": "processing",
        "audio_path": str(audio),
        "duration_seconds": 1.0,
        "validation_json": "{}",
    }
    task_id = client.enqueue_task("validate_medium", job_id, segment_id)
    client.jobs[job_id] = {
        "id": job_id,
        "work_dir": str(work_dir),
        "options_json": json.dumps({"voice_mode": "preset", "language": "zh"}),
    }

    validator = FakeASR("中等模型复检")
    driver = ASRMediumDriver(settings, validator=validator, client=client)  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("asr@host", "validate_medium"))
    driver.process_one(ctx)

    assert validator.calls == 1
    assert client.complete_calls == [task_id]
    assert client.segments[segment_id]["status"] == "completed"


def test_asr_driver_skips_when_segment_missing(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    segment_id = str(uuid.uuid4())
    task_id = client.enqueue_task("validate_small", job_id, segment_id)

    driver = ASRSmallDriver(settings, validator=FakeASR("irrelevant"), client=client)  # type: ignore[arg-type]
    ctx = TaskContext(client.claim_task("asr@host", "validate_small"))
    driver.process_one(ctx)

    assert client.complete_calls == [task_id]
    assert client.fail_calls == []


def test_assembler_skips_when_segments_incomplete(tmp_path: Path) -> None:
    settings = _build_settings(tmp_path)
    client = FakeClient()
    job_id = str(uuid.uuid4())
    client.jobs[job_id] = {
        "id": job_id,
        "work_dir": str(settings.jobs_dir / job_id),
        "options_json": "{}",
        "chapters": [],
    }
    client.segments["s1"] = {
        "id": "s1",
        "job_id": job_id,
        "status": "processing",
        "audio_path": None,
    }
    task_id = client.enqueue_task("assemble", job_id, job_id)

    driver = AssemblerDriver(settings)
    driver.client = client  # type: ignore[assignment]
    ctx = TaskContext(client.claim_task("asm@host", "assemble"))
    driver.process_one(ctx)

    assert client.complete_calls == []
    assert client.fail_calls and client.fail_calls[0][2] is True
    assert client.task_status[task_id] == "ready"


def test_http_client_from_settings_uses_env(monkeypatch: pytest.MonkeyPatch) -> None:
    from audiobook.drivers import http_client as http_module

    monkeypatch.setenv("AUDIOBOOK_CONTROLLER_URL", "http://controller.example:9000/")
    client = http_module.ControllerClient.from_settings(_build_settings(Path(".")))
    try:
        # The trailing slash is normalised by the constructor.
        assert client._base_url == "http://controller.example:9000/"  # type: ignore[attr-defined]
    finally:
        client.close()


def test_controller_client_handles_404() -> None:
    """Verify the real client turns 404 into ``ControllerNotFoundError``."""
    import httpx

    def handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(404, json={"detail": "missing"})

    transport = httpx.MockTransport(handler)
    real = ControllerClient("http://test/", timeout=1.0)
    real._client = httpx.Client(  # type: ignore[attr-defined]
        transport=transport, base_url="http://test/"
    )
    with pytest.raises(ControllerNotFoundError):
        real._get("api/internal/segments/missing")
    real.close()


def test_controller_client_claim_task_handles_204() -> None:
    import httpx

    def handler(request: httpx.Request) -> httpx.Response:
        if request.method == "POST" and request.url.path.endswith("/tasks/claim"):
            return httpx.Response(204)
        return httpx.Response(200, json={})

    transport = httpx.MockTransport(handler)
    real = ControllerClient("http://test/", timeout=1.0)
    real._client = httpx.Client(  # type: ignore[attr-defined]
        transport=transport, base_url="http://test/"
    )
    try:
        result = real.claim_task("tts@host", "generate")
        # 204 No Content is an idle signal; the client must surface
        # it as None so the driver loop does not try to process an
        # empty task.
        assert result is None
    finally:
        real.close()


def test_controller_client_decode_handles_409() -> None:
    import httpx

    def handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(409, json={"detail": "bad state"})

    transport = httpx.MockTransport(handler)
    real = ControllerClient("http://test/", timeout=1.0)
    real._client = httpx.Client(  # type: ignore[attr-defined]
        transport=transport, base_url="http://test/"
    )
    from audiobook.drivers.http_client import ControllerConflictError

    with pytest.raises(ControllerConflictError):
        real._get("api/internal/segments/x")
    real.close()
