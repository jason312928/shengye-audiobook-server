"""FastAPI server that exposes faster-whisper inference to the Go controller.

The server holds two Whisper models side by side (small + medium) and
switches between them per request. Both run on the same process; the
Go controller decides which one to use based on the configured
quality gate.
"""

from __future__ import annotations

import base64
import binascii
import tempfile
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Annotated, Any

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from .settings import ASRModelSettings

_inference_lock_serial = False  # set in main; only one in-flight transcribe


class TranscribeRequest(BaseModel):
    audio_b64: str
    language: str = "zh"
    # Go supplies the concrete model id. The optional kind retains the
    # small/medium decoding profile and keeps older alias-only clients working.
    model: str | None = None
    model_kind: Annotated[str, Field(pattern=r"^(small|medium)$")] | None = None
    beam_size: int = 1


class TranscribeResponse(BaseModel):
    text: str
    language: str
    model: str
    inference_seconds: float


@dataclass
class _WhisperInstance:
    model_name: str
    model: Any


def create_app(settings: ASRModelSettings | None = None) -> FastAPI:
    cfg = settings or ASRModelSettings()
    app = FastAPI(title="Audiobook ASR Server", version="0.1.0")

    state: dict[str, _WhisperInstance | None] = {
        "small": None,
        "medium": None,
    }

    def _load(kind: str, model_name: str) -> _WhisperInstance:
        inst = state[kind]
        if inst is not None and inst.model_name == model_name:
            return inst
        from faster_whisper import WhisperModel

        beam_size = (
            cfg.small_beam_size if kind == "small" else cfg.medium_beam_size
        )
        # `beam_size` is supplied per request later, but we want the
        # underlying WhisperModel initialised with a reasonable default.
        # faster-whisper takes beam_size on transcribe(), not on init.
        _ = beam_size
        instance = _WhisperInstance(
            model_name=model_name,
            model=WhisperModel(
                model_name,
                device=cfg.device,
                compute_type=cfg.compute_type,
                cpu_threads=cfg.cpu_threads,
                download_root=cfg.download_root,
            ),
        )
        state[kind] = instance
        return instance

    @app.get("/health")
    def health() -> dict[str, Any]:
        return {
            "status": "ok",
            "device": cfg.device,
            "compute_type": cfg.compute_type,
            "loaded": {k: (v is not None) for k, v in state.items()},
        }

    @app.post("/transcribe")
    def transcribe(req: TranscribeRequest) -> TranscribeResponse:
        if not req.audio_b64:
            raise HTTPException(422, "audio_b64 不能为空")
        try:
            audio_bytes = base64.b64decode(req.audio_b64, validate=True)
        except binascii.Error as exc:
            raise HTTPException(422, "audio_b64 不是合法 base64") from exc

        with tempfile.NamedTemporaryFile(suffix=".flac", delete=False) as tmp:
            tmp.write(audio_bytes)
            tmp_path = Path(tmp.name)
        try:
            # Backward compatibility: model="small|medium" used to mean a
            # profile alias. New Go clients send both the exact id and kind.
            if req.model_kind is None and req.model in {"small", "medium"}:
                model_kind = req.model
                model_name = cfg.model_small if model_kind == "small" else cfg.model_medium
            else:
                model_kind = req.model_kind or "small"
                model_name = req.model or (
                    cfg.model_small if model_kind == "small" else cfg.model_medium
                )
            inst = _load(model_kind, model_name)
            beam_size = (
                cfg.small_beam_size if model_kind == "small" else cfg.medium_beam_size
            )
            started = time.perf_counter()
            segments, info = inst.model.transcribe(
                str(tmp_path),
                language=req.language if req.language else None,
                beam_size=beam_size,
                vad_filter=False,
            )
            text = "".join(seg.text for seg in segments).strip()
            elapsed = time.perf_counter() - started
            return TranscribeResponse(
                text=text,
                language=info.language,
                model=inst.model_name,
                inference_seconds=elapsed,
            )
        finally:
            tmp_path.unlink(missing_ok=True)

    return app


def main() -> None:
    import uvicorn

    cfg = ASRModelSettings()
    uvicorn.run(
        create_app(cfg),
        host=cfg.host,
        port=cfg.port,
        log_level="info",
        workers=1,
    )


if __name__ == "__main__":
    main()
