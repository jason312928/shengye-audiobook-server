"""drivers
=========

Multi-process driver implementations that talk to the Controller over
HTTP. Each driver handles one task kind (``generate``,
``validate_small``, ``validate_medium``, ``assemble``) and is launched
as its own process by the operator (see :mod:`audiobook.drivers.__main__`).

The new architecture replaces the monolithic ``audiobook.worker``
process with four isolated workers that share the same task queue.
This makes the system horizontally scalable (more TTS drivers, more
ASR drivers) and removes the implicit ordering between synthesis
and validation.
"""

from __future__ import annotations

from audiobook.drivers.asr import ASRMediumDriver, ASRSmallDriver, BaseASRDriver
from audiobook.drivers.assembler import AssemblerDriver
from audiobook.drivers.base import BaseDriver, TaskContext, TaskResult
from audiobook.drivers.http_client import (
    ControllerClient,
    ControllerConflictError,
    ControllerError,
    ControllerNotFoundError,
    default_driver_id,
)
from audiobook.drivers.tts import TTSDriver

DRIVERS: dict[str, type[BaseDriver]] = {
    "tts": TTSDriver,
    "asr_small": ASRSmallDriver,
    "asr_medium": ASRMediumDriver,
    "assembler": AssemblerDriver,
}


def build_driver(kind: str, settings):  # type: ignore[no-untyped-def]
    """Return a fresh driver instance for ``kind``.

    Supported kinds: ``tts``, ``asr_small``, ``asr_medium``, ``assembler``.
    """
    cls = DRIVERS.get(kind)
    if cls is None:
        raise ValueError(f"unknown driver kind: {kind!r}")
    return cls(settings)


__all__ = [
    "DRIVERS",
    "ASRMediumDriver",
    "ASRSmallDriver",
    "AssemblerDriver",
    "BaseASRDriver",
    "BaseDriver",
    "ControllerClient",
    "ControllerConflictError",
    "ControllerError",
    "ControllerNotFoundError",
    "TaskContext",
    "TaskResult",
    "TTSDriver",
    "build_driver",
    "default_driver_id",
]
