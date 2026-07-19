"""drivers.base
==============

Base class shared by every concrete driver (TTS, ASR small, ASR medium,
assembler). Each driver runs as its own process; the
:mod:`audiobook.drivers` package contains the per-kind implementations
and the CLI entry point picks which one to launch.

The base class wires the Controller HTTP client, runs the heartbeat
loop on a background thread, and exposes a single :meth:`run` entry
point that alternates between *claim* / *process* / *complete* /
*fail* for the configured task kind. Subclasses implement only the
``process_task`` hook and the optional ``setup`` / ``teardown`` hooks.
"""

from __future__ import annotations

import abc
import contextlib
import json
import logging
import os
import shutil
import signal
import threading
import time
import traceback
from dataclasses import dataclass
from typing import Any

from audiobook.config import Settings
from audiobook.drivers.http_client import (
    ControllerClient,
    ControllerConflictError,
    ControllerError,
    ControllerNotFoundError,
    default_driver_id,
)

LOGGER = logging.getLogger(__name__)


@dataclass(slots=True)
class TaskContext:
    """Convenience wrapper around a claimed task.

    Drivers should not mutate the dicts; the context exposes typed
    accessors for the fields they need (job id, segment id, payload).
    """

    raw: dict[str, Any]

    @property
    def id(self) -> str:
        return str(self.raw.get("id", ""))

    @property
    def kind(self) -> str:
        return str(self.raw.get("kind", ""))

    @property
    def job_id(self) -> str:
        return str(self.raw.get("job_id", ""))

    @property
    def subject_id(self) -> str:
        return str(self.raw.get("subject_id", ""))

    @property
    def attempts(self) -> int:
        return int(self.raw.get("attempts", 0) or 0)

    @property
    def payload(self) -> dict[str, Any]:
        value = self.raw.get("payload")
        if isinstance(value, dict):
            return value
        return {}

    def payload_str(self, key: str, default: str = "") -> str:
        value = self.payload.get(key, default)
        return value if isinstance(value, str) else default


class DriverStopped(RuntimeError):
    """Raised internally to break out of the main loop."""


class BaseDriver(abc.ABC):
    """Long-running poll / process / report loop.

    Subclasses MUST:

    * set :attr:`kind` (e.g. ``"generate"``),
    * set :attr:`kinds` (the kinds list reported in heartbeats),
    * implement :meth:`setup` (load models, etc.),
    * implement :meth:`process_task` (do the work),
    * implement :meth:`finalize_segment` (translate their work into a
      ``patch_segment`` payload).

    The base class is responsible for everything else: heartbeats,
    graceful shutdown, retry/backoff, and translating a returned
    :class:`TaskResult` into the correct HTTP calls.
    """

    #: Task kind this driver claims (``generate`` / ``validate_small``
    #: / ``validate_medium`` / ``assemble``).
    kind: str = ""

    #: Heartbeat-reported kinds. Defaults to ``[kind]``.
    kinds: list[str]

    #: Human-readable driver id, e.g. ``tts@host``. Subclasses may
    #: override to add a model tag (``tts@host#qwen``).
    driver_id: str

    def __init__(self, settings: Settings, client: ControllerClient | None = None) -> None:
        self.settings = settings
        self.client = client or ControllerClient.from_settings(settings)
        self.kinds = list(getattr(self, "kinds", None) or ([self.kind] if self.kind else []))
        self.driver_id = default_driver_id(self.kind or "driver")
        self._stop_event = threading.Event()
        self._heartbeat_thread: threading.Thread | None = None
        self._last_disk_warning = 0.0
        self._max_attempts = max(1, settings.max_retries + 1)

    # ------------------------------------------------------------------
    # Lifecycle hooks
    # ------------------------------------------------------------------
    def setup(self) -> None:  # noqa: B027 - optional hook
        """Load models, warm caches, etc. Default is a no-op."""

    def teardown(self) -> None:  # noqa: B027 - optional hook
        """Release resources. Default is a no-op."""

    @abc.abstractmethod
    def process_task(self, ctx: TaskContext) -> TaskResult:
        """Run the actual work for one claimed task."""

    # ------------------------------------------------------------------
    # Run loop
    # ------------------------------------------------------------------
    def install_signal_handlers(self) -> None:
        for sig in (signal.SIGINT, signal.SIGTERM):
            # Signals can only be installed from the main thread;
            # ignore when running under pytest.
            with contextlib.suppress(ValueError, OSError):
                signal.signal(sig, self._on_signal)

    def _on_signal(self, *_args: object) -> None:
        LOGGER.info("signal received; shutting down %s", self.driver_id)
        self._stop_event.set()

    def stop(self) -> None:
        self._stop_event.set()

    def run(self, *, once: bool = False) -> None:
        self.setup()
        self.install_signal_handlers()
        self._start_heartbeat()
        try:
            if once:
                self._tick()
            else:
                while not self._stop_event.is_set():
                    if not self._has_disk_space():
                        self._stop_event.wait(max(5.0, self.settings.worker_poll_seconds))
                        continue
                    worked = self._tick()
                    if not worked:
                        self._stop_event.wait(self.settings.worker_poll_seconds)
        finally:
            self._stop_heartbeat()
            try:
                self.teardown()
            finally:
                self.client.close()

    def _tick(self) -> bool:
        """One claim/process/report iteration. Returns True if work was done."""
        try:
            task = self.client.claim_task(self.driver_id, self.kind)
        except ControllerError as exc:
            LOGGER.warning("claim_task failed: %s", exc)
            self._stop_event.wait(min(5.0, self.settings.worker_poll_seconds))
            return False
        if not task or not task.get("id") or not task.get("job_id"):
            # Empty payload (HTTP 204) or malformed task must not
            # trigger processing – that would send GET /api/internal/
            # jobs/<empty> which 404s.
            return False
        ctx = TaskContext(task)
        LOGGER.info("claimed %s task %s (job=%s)", ctx.kind, ctx.id, ctx.job_id)
        self.process_one(ctx)
        return True

    def process_one(self, ctx: TaskContext) -> None:
        """Run :meth:`process_task` for a claimed context and report the result.

        This is what :meth:`_tick` calls after a successful ``claim_task``.
        Exposed publicly so tests can drive a single task without the full
        run-loop (claim + heartbeat + signal handling).
        """
        try:
            result = self.process_task(ctx)
        except Exception as exc:  # noqa: BLE001
            LOGGER.exception("process_task crashed")
            result = TaskResult.failed(reason=f"driver crash: {exc}", retry=True)
        self._finalize(ctx, result)

    def _finalize(self, ctx: TaskContext, result: TaskResult) -> None:
        """Translate a TaskResult into HTTP calls."""
        try:
            if result.segment_id is not None and result.segment_patch is not None:
                self.client.patch_segment(result.segment_id, **result.segment_patch)
        except ControllerConflictError as exc:
            LOGGER.warning("segment %s FSM conflict: %s", result.segment_id, exc)
        except ControllerNotFoundError as exc:
            LOGGER.warning("segment %s disappeared: %s", result.segment_id, exc)
        except ControllerError as exc:
            LOGGER.error("segment patch failed: %s", exc)

        if result.success:
            try:
                self.client.complete_task(ctx.id)
            except ControllerError as exc:
                LOGGER.error("complete_task %s failed: %s", ctx.id, exc)
            return

        retry = result.retry and ctx.attempts < self._max_attempts
        reason = result.error or "task failed without message"
        try:
            self.client.fail_task(ctx.id, reason, retry=retry)
        except ControllerError as exc:
            LOGGER.error("fail_task %s failed: %s", ctx.id, exc)

    # ------------------------------------------------------------------
    # Heartbeat
    # ------------------------------------------------------------------
    def _start_heartbeat(self) -> None:
        stop = threading.Event()
        self._heartbeat_stop = stop
        thread = threading.Thread(
            target=self._heartbeat_loop,
            args=(stop,),
            name=f"audiobook-hb-{self.kind}",
            daemon=True,
        )
        thread.start()
        self._heartbeat_thread = thread

    def _stop_heartbeat(self) -> None:
        stop = getattr(self, "_heartbeat_stop", None)
        if stop is not None:
            stop.set()
        thread = self._heartbeat_thread
        if thread is not None:
            thread.join(timeout=3)
            self._heartbeat_thread = None

    def _heartbeat_loop(self, stop: threading.Event) -> None:
        interval = min(2.0, max(0.5, self.settings.worker_poll_seconds))
        self._send_heartbeat()
        while not stop.is_set():
            stop.wait(interval)
            self._send_heartbeat()

    def _send_heartbeat(self) -> None:
        try:
            self.client.heartbeat(
                self.driver_id,
                self.kinds,
                version=os.environ.get("AUDIOBOOK_DRIVER_VERSION", ""),
                device=os.environ.get("AUDIOBOOK_DRIVER_DEVICE", ""),
                metadata=self._heartbeat_metadata(),
            )
        except ControllerError as exc:
            LOGGER.debug("heartbeat failed: %s", exc)

    def _heartbeat_metadata(self) -> dict[str, Any]:
        return {
            "started_at": getattr(self, "_started_at", time.time()),
        }

    # ------------------------------------------------------------------
    # Disk-space guard
    # ------------------------------------------------------------------
    def _has_disk_space(self) -> bool:
        if shutil.disk_usage(self.settings.data_dir).free >= 2 * 1024**3:
            return True
        now = time.monotonic()
        if now - self._last_disk_warning >= 60:
            LOGGER.error("disk free < 2 GiB; driver %s pausing", self.driver_id)
            self._last_disk_warning = now
        return False

    # ------------------------------------------------------------------
    # Error reporting helper
    # ------------------------------------------------------------------
    @staticmethod
    def format_exception(exc: BaseException) -> str:
        return f"{type(exc).__name__}: {exc}\n{traceback.format_exc(limit=4)}".strip()


@dataclass(slots=True)
class TaskResult:
    """Outcome of a single task, consumed by ``BaseDriver._finalize``."""

    success: bool
    error: str | None = None
    retry: bool = True
    segment_id: str | None = None
    segment_patch: dict[str, Any] | None = None

    @classmethod
    def ok(
        cls,
        *,
        segment_id: str | None = None,
        segment_patch: dict[str, Any] | None = None,
    ) -> TaskResult:
        return cls(success=True, segment_id=segment_id, segment_patch=segment_patch)

    @classmethod
    def failed(cls, reason: str, *, retry: bool = True) -> TaskResult:
        return cls(success=False, error=reason[:2000], retry=retry)


def dump_task_for_debug(task: dict[str, Any]) -> str:
    """Render a task as a short JSON string for debug logging."""
    keys = ("id", "kind", "job_id", "subject_id", "attempts")
    return json.dumps({k: task.get(k) for k in keys}, ensure_ascii=False)
