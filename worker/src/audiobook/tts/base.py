from __future__ import annotations

from pathlib import Path
from typing import Protocol

from audiobook.domain import GenerationOptions


class TTSAdapter(Protocol):
    model_id: str | None
    load_seconds: float

    def prepare_job(
        self,
        job_id: str,
        work_dir: Path,
        anchor_text: str,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> None: ...

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
        *,
        job_id: str,
    ) -> tuple[int, float]: ...
