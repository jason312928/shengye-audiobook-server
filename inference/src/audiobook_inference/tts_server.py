"""FastAPI server that exposes Qwen3-TTS inference to the Go controller.

Architecture
============

The Go TTSWorker calls this server to perform GPU-bound speech
synthesis. The server is intentionally narrow:

- One model loaded at a time (preset / clone / design). Switching
  models evicts the previous one to stay under VRAM budget.
- Voice clone prompts are cached per ``voice_token``. The Go worker
  is responsible for the token's lifetime — typically one per job
  per cloned voice.
- There is no segment queue, no claim/report, no heartbeat: those
  live in the Go controller.

Endpoints
---------

``GET  /health``         — readiness + currently loaded model
``GET  /voices``         — preset voice catalogue (matches Go config)
``POST /load``           — pre-load one of {preset, clone, design}
``POST /prepare_voice``  — build a clone/design prompt, return token
``POST /synthesize``     — render text to FLAC bytes (base64)

Concurrency
-----------

A single ASGI worker can saturate the GPU. The server is started
with ``--workers 1`` to avoid duplicate models and CUDA context
conflicts. Synthesis requests are serialised behind an asyncio lock
so a long inference cannot be pre-empted mid-generation.
"""

from __future__ import annotations

import base64
import binascii
import contextlib
import hashlib
import threading
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Annotated, Any, cast

import numpy as np
import soundfile as sf
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from .settings import TTSModelSettings

# Model access control: multiple /synthesize calls may run concurrently
# (shared read), but /load and /prepare_voice must wait for all active
# syntheses to finish before evicting or reloading the model.
_model_use_count = 0
_model_use_cv = threading.Condition()


def _acquire_model() -> None:
    """Increment active user count; blocks model eviction while > 0."""
    global _model_use_count
    with _model_use_cv:
        _model_use_count += 1


def _release_model() -> None:
    """Decrement active user count and wake any waiting eviction."""
    global _model_use_count
    with _model_use_cv:
        _model_use_count -= 1
        if _model_use_count == 0:
            _model_use_cv.notify_all()


def _wait_idle() -> None:
    """Block until no /synthesize call is in flight (safe to evict)."""
    global _model_use_count
    with _model_use_cv:
        while _model_use_count > 0:
            _model_use_cv.wait()

_PRESET_VOICES = [
    {"id": "Vivian", "language": "zh"},
    {"id": "Serena", "language": "zh"},
    {"id": "Uncle_Fu", "language": "zh"},
    {"id": "Dylan", "language": "zh"},
    {"id": "Eric", "language": "zh"},
    {"id": "Ryan", "language": "en"},
    {"id": "Aiden", "language": "en"},
    {"id": "Ono_Anna", "language": "ja"},
    {"id": "Sohee", "language": "ko"},
]

_LANGUAGE_MAP = {
    "zh": "Chinese",
    "zh-cn": "Chinese",
    "en": "English",
    "ja": "Japanese",
    "ko": "Korean",
    "de": "German",
    "fr": "French",
    "ru": "Russian",
    "pt": "Portuguese",
    "es": "Spanish",
    "it": "Italian",
}


def _language(value: str) -> str:
    return _LANGUAGE_MAP.get(value.lower(), "Auto")


# ── Request / response models ────────────────────────────────────────


class LoadRequest(BaseModel):
    kind: Annotated[str, Field(pattern=r"^(preset|clone|design)$")]
    model: str | None = None


class PrepareVoiceRequest(BaseModel):
    voice_mode: Annotated[str, Field(pattern=r"^(clone|design)$")]
    job_id: str
    voice_id: str
    reference_audio_b64: str | None = None
    reference_text: str | None = None
    voice_design: str | None = None
    language: str = "zh"
    seed: int = 42
    design_anchor_b64: str | None = None
    model: str | None = None
    clone_model: str | None = None


class SynthesizeRequest(BaseModel):
    text: str
    voice_mode: Annotated[str, Field(pattern=r"^(preset|clone|design)$")]
    voice_token: str | None = None
    speaker: str | None = None
    language: str = "zh"
    seed: int = 42
    temperature: float | None = None
    top_p: float | None = None
    top_k: int | None = None
    repetition_penalty: float | None = None
    model: str | None = None


class SynthesizeResponse(BaseModel):
    audio_b64: str
    sample_rate: int
    generation_seconds: float
    model: str


class PrepareVoiceResponse(BaseModel):
    voice_token: str
    model: str
    cache_hit: bool


# ── Model state ──────────────────────────────────────────────────────


@dataclass
class LoadedModel:
    kind: str  # preset | clone | design
    model_id: str
    model: Any
    loaded_at: float


class _PromptCache:
    """Maps ``voice_token`` to its model identity and prepared prompt.

    Cloned and design voices each produce an opaque prompt object
    that the upstream Qwen3-TTS API requires for every subsequent
    call. We hold it server-side keyed by a token the Go worker
    generated. The Go worker is expected to invalidate entries
    when the job ends (we also cap size defensively).
    """

    def __init__(self, max_entries: int = 256) -> None:
        self._lock = threading.Lock()
        self._entries: dict[str, tuple[str, str, Any, str]] = {}
        self._max = max_entries

    def get(self, token: str) -> tuple[str, str, Any, str] | None:
        with self._lock:
            return self._entries.get(token)

    def put(
        self, token: str, model_kind: str, model_id: str, prompt: Any, voice_id: str
    ) -> None:
        with self._lock:
            if len(self._entries) >= self._max:
                # Drop the oldest entry to make room.
                oldest = next(iter(self._entries))
                self._entries.pop(oldest, None)
            self._entries[token] = (model_kind, model_id, prompt, voice_id)

    def invalidate(self, token: str) -> None:
        with self._lock:
            self._entries.pop(token, None)

    def stats(self) -> dict[str, int]:
        with self._lock:
            return {"entries": len(self._entries), "max": self._max}


# ── Server ────────────────────────────────────────────────────────────


def create_app(settings: TTSModelSettings | None = None) -> FastAPI:
    cfg = settings or TTSModelSettings()
    app = FastAPI(title="Audiobook TTS Server", version="0.1.0")

    state: dict[str, Any] = {
        "loaded": None,  # LoadedModel | None
        "prompts": _PromptCache(),
    }

    def _evict() -> None:
        loaded = state["loaded"]
        if loaded is None:
            return
        with contextlib.suppress(Exception):
            loaded.model = None
        if cfg.device.startswith("cuda"):
            try:
                import torch

                if torch.cuda.is_available():
                    torch.cuda.empty_cache()
            except Exception:  # noqa: BLE001
                pass
        state["loaded"] = None

    def _default_model(kind: str) -> str:
        return {
            "preset": cfg.model_preset,
            "clone": cfg.model_clone,
            "design": cfg.model_design,
        }[kind]

    def _load(kind: str, model_id: str | None = None) -> LoadedModel:
        loaded = cast(LoadedModel | None, state["loaded"])
        target_id = model_id or _default_model(kind)
        if loaded is not None and loaded.kind == kind and loaded.model_id == target_id:
            return loaded
        _evict()
        import torch
        from qwen_tts import Qwen3TTSModel

        dtype = getattr(torch, cfg.dtype)
        model = Qwen3TTSModel.from_pretrained(
            target_id,
            device_map=cfg.device,
            dtype=dtype,
            attn_implementation=cfg.attention,
            cache_dir=cfg.cache_dir,
        )
        loaded = LoadedModel(
            kind=kind, model_id=target_id, model=model, loaded_at=time.time()
        )
        state["loaded"] = loaded
        return loaded

    @app.get("/health")
    def health() -> dict[str, Any]:
        loaded = state["loaded"]
        prompts = state["prompts"].stats()
        return {
            "status": "ok",
            "device": cfg.device,
            "loaded_model": None if loaded is None else {
                "kind": loaded.kind,
                "model_id": loaded.model_id,
                "loaded_at": loaded.loaded_at,
            },
            "voice_prompts_cached": prompts["entries"],
        }

    @app.get("/voices")
    def voices() -> dict[str, list[dict[str, str]]]:
        return {"presets": _PRESET_VOICES}

    @app.post("/load")
    def load_model(req: LoadRequest) -> dict[str, Any]:
        _wait_idle()
        started = time.time()
        loaded = _load(req.kind, req.model)
        return {
            "kind": loaded.kind,
            "model_id": loaded.model_id,
            "load_seconds": time.time() - started,
        }

    @app.post("/prepare_voice")
    def prepare_voice(req: PrepareVoiceRequest) -> PrepareVoiceResponse:
        requested_model = req.model or _default_model(req.voice_mode)
        clone_model = req.clone_model or _default_model("clone")
        render_model = clone_model if req.voice_mode == "design" else requested_model
        model_fingerprint = hashlib.sha256(
            f"{requested_model}\0{render_model}".encode()
        ).hexdigest()[:12]
        token = f"{req.voice_mode}:{req.job_id}:{req.voice_id}:{model_fingerprint}"
        cache: _PromptCache = state["prompts"]
        existing = cache.get(token)
        if existing is not None:
            _, model_id, _, _ = existing
            return PrepareVoiceResponse(
                voice_token=token, model=model_id, cache_hit=True
            )

        _wait_idle()
        if req.voice_mode == "clone":
            if not req.reference_audio_b64:
                raise HTTPException(422, "clone 模式需要 reference_audio_b64")
            try:
                audio_bytes = base64.b64decode(req.reference_audio_b64, validate=True)
            except binascii.Error as exc:
                raise HTTPException(422, "reference_audio_b64 不是合法 base64") from exc
            ref_path = Path("/tmp") / f"ref-{token.replace(':', '_')}.flac"
            ref_path.write_bytes(audio_bytes)
            loaded = _load("clone", requested_model)
            _seed_local(req.seed, cfg.device)
            prompt = loaded.model.create_voice_clone_prompt(
                ref_audio=str(ref_path),
                ref_text=req.reference_text or None,
                x_vector_only_mode=not bool(req.reference_text),
            )
            cache.put(token, "clone", loaded.model_id, prompt, req.voice_id)
            return PrepareVoiceResponse(
                voice_token=token, model=loaded.model_id, cache_hit=False
            )

        # design mode: generate the design anchor first, then build
        # a clone prompt on top of it.
        design_model = _load("design", requested_model)
        anchor_text = (req.reference_text or "").strip() or "自然、清晰的旁白声音"
        if len(anchor_text) > 120:
            anchor_text = anchor_text[:120]
        _seed_local(req.seed, cfg.device)
        wavs, sample_rate = design_model.model.generate_voice_design(
            text=anchor_text,
            language=_language(req.language),
            instruct=req.voice_design or "Natural audiobook narration",
        )
        anchor_path = Path("/tmp") / f"design-{token.replace(':', '_')}.flac"
        sf.write(
            anchor_path,
            np.asarray(wavs[0], dtype=np.float32),
            sample_rate,
            format="FLAC",
            subtype="PCM_16",
        )
        clone_loaded = _load("clone", clone_model)
        prompt = clone_loaded.model.create_voice_clone_prompt(
            ref_audio=str(anchor_path),
            ref_text=anchor_text,
            x_vector_only_mode=False,
        )
        cache.put(token, "design", clone_loaded.model_id, prompt, req.voice_id)
        return PrepareVoiceResponse(
            voice_token=token, model=clone_loaded.model_id, cache_hit=False
        )

    @app.post("/synthesize")
    def synthesize(req: SynthesizeRequest) -> SynthesizeResponse:
        if not req.text.strip():
            raise HTTPException(422, "text 不能为空")
        cache: _PromptCache = state["prompts"]
        _acquire_model()
        try:
            if req.voice_mode == "preset":
                if not req.speaker:
                    raise HTTPException(422, "preset 模式需要 speaker")
                loaded = _load("preset", req.model)
                _seed_local(req.seed, cfg.device)
                wavs, sample_rate = loaded.model.generate_custom_voice(
                    text=req.text,
                    language=_language(req.language),
                    speaker=req.speaker,
                    **_generation_kwargs(req),
                )
            else:
                if not req.voice_token:
                    raise HTTPException(422, f"{req.voice_mode} 模式需要 voice_token")
                cached = cache.get(req.voice_token)
                if cached is None:
                    raise HTTPException(404, "voice_token 已失效或未准备")
                _, prompt_model_id, prompt, _ = cached
                requested_model = req.model or _default_model("clone")
                if prompt_model_id != requested_model:
                    raise HTTPException(409, "voice_token 与请求的模型不匹配")
                loaded = _load("clone", requested_model)
                _seed_local(req.seed, cfg.device)
                wavs, sample_rate = state["loaded"].model.generate_voice_clone(
                    text=req.text,
                    language=_language(req.language),
                    voice_clone_prompt=prompt,
                    **_generation_kwargs(req),
                )
            started = time.perf_counter()
            audio = np.asarray(wavs[0], dtype=np.float32)
            out_path = Path("/tmp") / f"out-{int(time.time() * 1_000_000)}.flac"
            sf.write(out_path, audio, sample_rate, format="FLAC", subtype="PCM_16")
            elapsed = time.perf_counter() - started
            raw = out_path.read_bytes()
            out_path.unlink(missing_ok=True)
            return SynthesizeResponse(
                audio_b64=base64.b64encode(raw).decode("ascii"),
                sample_rate=int(sample_rate),
                generation_seconds=elapsed,
                model=loaded.model_id,
            )
        finally:
            _release_model()

    return app


def _generation_kwargs(req: SynthesizeRequest) -> dict[str, Any]:
    payload: dict[str, Any] = {}
    if req.temperature is not None:
        payload["temperature"] = req.temperature
    if req.top_p is not None:
        payload["top_p"] = req.top_p
    if req.top_k is not None:
        payload["top_k"] = req.top_k
    if req.repetition_penalty is not None:
        payload["repetition_penalty"] = req.repetition_penalty
    return payload


def _seed_local(value: int, device: str) -> None:
    import random

    import torch

    torch.manual_seed(value)
    if device.startswith("cuda") and torch.cuda.is_available():
        torch.cuda.manual_seed_all(value)
    random.seed(value)


def main() -> None:
    import uvicorn

    cfg = TTSModelSettings()
    uvicorn.run(
        create_app(cfg),
        host=cfg.host,
        port=cfg.port,
        log_level="info",
        workers=1,  # single model in VRAM, serialised requests
    )


if __name__ == "__main__":
    main()
