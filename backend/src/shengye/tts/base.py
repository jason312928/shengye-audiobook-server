from __future__ import annotations

from pathlib import Path
from typing import Protocol

from shengye.domain import GenerationOptions


class TTSAdapter(Protocol):
    model_id: str | None
    load_seconds: float

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> tuple[int, float]: ...
