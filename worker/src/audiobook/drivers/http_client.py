"""drivers.http_client
====================

Thin HTTP client used by every driver to talk to the Controller's
``/api/internal/*`` endpoints. The Controller is the single writer of
state-machine transitions and the canonical owner of the task queue,
so all claim / complete / fail / heartbeat traffic must flow through
this client.

The client intentionally has zero coupling to FastAPI / the rest of
the worker code base; it only depends on ``httpx`` and the driver's
``Settings``. That keeps the driver's unit tests trivial and lets the
client be reused by the assembler, the TTS driver, and the ASR drivers.
"""

from __future__ import annotations

import logging
import os
import socket
from collections.abc import Iterator
from contextlib import contextmanager
from typing import Any
from urllib.parse import urljoin

import httpx

from audiobook.config import Settings

LOGGER = logging.getLogger(__name__)


class ControllerError(RuntimeError):
    """Raised when the Controller returns a non-2xx status code."""

    def __init__(self, status: int, message: str, body: str = "") -> None:
        super().__init__(f"{status} {message}: {body[:200] if body else ''}")
        self.status = status
        self.message = message
        self.body = body


class ControllerConflictError(ControllerError):
    """FSM conflict (409). The driver should drop the task and continue."""


class ControllerNotFoundError(ControllerError):
    """Resource disappeared between claim and update. Treat as 404."""


class ControllerClient:
    """Blocking HTTP client for the Controller's internal API.

    Blocking rather than async because the drivers themselves run
    synchronous per-task work (TTS / ASR are CPU-bound and not
    cooperative). One client per driver process is the expected usage.
    """

    def __init__(
        self,
        base_url: str,
        *,
        timeout: float = 30.0,
        auth_token: str | None = None,
    ) -> None:
        if not base_url.endswith("/"):
            base_url = base_url + "/"
        self._base_url = base_url
        headers: dict[str, str] = {"User-Agent": "audiobook-driver/1.0"}
        if auth_token:
            headers["Authorization"] = f"Bearer {auth_token}"
        self._client = httpx.Client(
            base_url=base_url,
            timeout=timeout,
            headers=headers,
            follow_redirects=False,
        )

    @classmethod
    def from_settings(cls, settings: Settings) -> ControllerClient:
        """Resolve the controller URL from settings + environment.

        The driver process is the only consumer of the new "controller
        url" setting. For backward compatibility the helper also
        accepts ``AUDIOBOOK_CONTROLLER_URL`` / ``CONTROLLER_URL``
        environment variables so the host environment can override.
        """
        explicit = os.environ.get("AUDIOBOOK_CONTROLLER_URL") or os.environ.get(
            "CONTROLLER_URL", ""
        )
        if explicit:
            return cls(
                explicit,
                timeout=float(os.environ.get("AUDIOBOOK_CONTROLLER_TIMEOUT", "30")),
            )
        host = os.environ.get("AUDIOBOOK_CONTROLLER_HOST", "127.0.0.1")
        port = int(os.environ.get("AUDIOBOOK_CONTROLLER_PORT", "8787"))
        return cls(f"http://{host}:{port}")

    def close(self) -> None:
        self._client.close()

    def __enter__(self) -> ControllerClient:
        return self

    def __exit__(self, *_args: object) -> None:
        self.close()

    # ------------------------------------------------------------------
    # Driver registry
    # ------------------------------------------------------------------
    def heartbeat(
        self,
        driver_id: str,
        kinds: list[str],
        version: str = "",
        device: str = "",
        metadata: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        return self._post(
            "api/internal/drivers/heartbeat",
            {
                "id": driver_id,
                "kinds": kinds,
                "version": version,
                "device": device,
                "metadata": metadata or {},
            },
        )

    def list_drivers(self) -> list[dict[str, Any]]:
        result = self._get("api/internal/drivers")
        return list(result.get("items", []))

    # ------------------------------------------------------------------
    # Task queue
    # ------------------------------------------------------------------
    def claim_task(self, driver_id: str, kind: str) -> dict[str, Any] | None:
        try:
            result = self._post(
                "api/internal/tasks/claim",
                {"driver_id": driver_id, "kind": kind},
            )
        except ControllerNotFoundError:
            # 204 No Content is surfaced by httpx as 404 with empty body
            # when using the test transport; handle both shapes.
            return None
        # 204 No Content decodes to an empty dict. Treat the empty
        # payload as "no task available" so the driver loop idles
        # instead of processing a TaskContext with empty ids (which
        # would 404 against /api/internal/jobs/{id} etc.).
        if not result:
            return None
        return result

    def complete_task(self, task_id: str) -> None:
        self._post(f"api/internal/tasks/{task_id}/complete", {})

    def fail_task(self, task_id: str, reason: str, *, retry: bool) -> None:
        self._post(
            f"api/internal/tasks/{task_id}/fail",
            {"reason": reason, "retry": retry},
        )

    # ------------------------------------------------------------------
    # Job / segment data
    # ------------------------------------------------------------------
    def get_job(self, job_id: str) -> dict[str, Any]:
        return self._get(f"api/internal/jobs/{job_id}")

    def get_segment(self, segment_id: str) -> dict[str, Any] | None:
        try:
            return self._get(f"api/internal/segments/{segment_id}")
        except ControllerNotFoundError:
            return None

    def get_voice(self, voice_id: str) -> dict[str, Any] | None:
        try:
            return self._get(f"api/internal/voices/{voice_id}")
        except ControllerNotFoundError:
            return None

    def list_job_segments(self, job_id: str) -> list[dict[str, Any]]:
        return list(self._get(f"api/internal/jobs/{job_id}/segments").get("items", []))

    def patch_segment(
        self,
        segment_id: str,
        *,
        status: str,
        audio_path: str | None = None,
        duration_seconds: float | None = None,
        generation_seconds: float | None = None,
        validation: dict[str, Any] | None = None,
        asr_text: str | None = None,
        similarity: float | None = None,
        error: str | None = None,
    ) -> dict[str, Any]:
        payload: dict[str, Any] = {"status": status}
        if audio_path is not None:
            payload["audio_path"] = audio_path
        if duration_seconds is not None:
            payload["duration_seconds"] = duration_seconds
        if generation_seconds is not None:
            payload["generation_seconds"] = generation_seconds
        if validation is not None:
            payload["validation"] = validation
        if asr_text is not None:
            payload["asr_text"] = asr_text
        if similarity is not None:
            payload["similarity"] = similarity
        if error is not None:
            payload["error"] = error
        return self._patch(f"api/internal/segments/{segment_id}", payload)

    # ------------------------------------------------------------------
    # Job updates
    # ------------------------------------------------------------------
    def add_output(self, job_id: str, output: dict[str, Any]) -> None:
        self._post(f"api/internal/jobs/{job_id}/outputs", output)

    def complete_chapters(self, job_id: str, chapters: list[dict[str, Any]]) -> None:
        # The Controller expects a list, not an object, so send it as
        # the request body directly. ``_post`` types the body as a
        # dict for the common case, hence the cast.
        self._request_raw(
            "POST",
            f"api/internal/jobs/{job_id}/chapters",
            json=chapters,
        )

    def patch_job(self, job_id: str, *, status: str, error: str | None = None) -> None:
        payload: dict[str, Any] = {"status": status}
        if error is not None:
            payload["error"] = error
        self._patch(f"api/internal/jobs/{job_id}", payload)

    # ------------------------------------------------------------------
    # HTTP helpers
    # ------------------------------------------------------------------
    def _get(self, path: str) -> dict[str, Any]:
        with self._request("GET", path) as response:
            return self._decode(response)

    def _post(self, path: str, body: dict[str, Any]) -> dict[str, Any]:
        with self._request("POST", path, json=body) as response:
            if response.status_code == httpx.codes.NO_CONTENT:
                return {}
            return self._decode(response)

    def _patch(self, path: str, body: dict[str, Any]) -> dict[str, Any]:
        with self._request("PATCH", path, json=body) as response:
            return self._decode(response)

    def _request_raw(self, method: str, path: str, **kwargs: Any) -> dict[str, Any]:
        """POST a non-dict JSON body and return the decoded response.

        Used for endpoints that expect an array (``complete_chapters``)
        rather than an object.
        """
        with self._request(method, path, **kwargs) as response:
            if response.status_code == httpx.codes.NO_CONTENT:
                return {}
            return self._decode(response)

    @contextmanager
    def _request(self, method: str, path: str, **kwargs: Any) -> Iterator[httpx.Response]:
        url = urljoin(self._base_url, path)
        try:
            response = self._client.request(method, url, **kwargs)
        except httpx.RequestError as exc:
            raise ControllerError(0, f"controller unreachable: {exc}") from exc
        try:
            yield response
        finally:
            pass

    def _decode(self, response: httpx.Response) -> dict[str, Any]:
        if response.status_code >= 400:
            message = self._extract_message(response)
            if response.status_code == 404:
                raise ControllerNotFoundError(response.status_code, message, response.text)
            if response.status_code == 409:
                raise ControllerConflictError(response.status_code, message, response.text)
            raise ControllerError(response.status_code, message, response.text)
        if not response.content:
            return {}
        try:
            payload = response.json()
        except ValueError:
            return {"raw": response.text}
        if isinstance(payload, dict):
            return payload
        return {"data": payload}

    @staticmethod
    def _extract_message(response: httpx.Response) -> str:
        try:
            data = response.json()
        except ValueError:
            return response.text or response.reason_phrase or "error"
        if isinstance(data, dict):
            return str(data.get("detail") or data.get("message") or response.reason_phrase)
        return str(data)


def default_driver_id(kind: str) -> str:
    """Construct a stable driver id that is unique per host + kind."""
    return f"{kind}@{socket.gethostname()}"
