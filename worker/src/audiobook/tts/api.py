from __future__ import annotations

import json
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any

from audiobook.audio import run_command
from audiobook.config import Settings
from audiobook.domain import GenerationOptions, VoiceMode

DASHSCOPE_VOICE_ALIASES = {
    "Vivian": "Cherry",
    "Uncle_Fu": "Andre",
    "Eric": "Dylan",
    "Ryan": "Ethan",
    "Aiden": "Ethan",
    "Ono_Anna": "Ono Anna",
}


class APITTSAdapter:
    """TTS adapter for OpenAI-compatible and Alibaba DashScope HTTP endpoints."""

    load_seconds = 0.0

    def __init__(self, settings: Settings) -> None:
        if not settings.tts_api_url.strip():
            raise ValueError("API TTS 后端需要配置 AUDIOBOOK_TTS_API_URL")
        if not settings.tts_api_model.strip():
            raise ValueError("API TTS 后端需要配置 AUDIOBOOK_TTS_API_MODEL")
        self.settings = settings
        self.model_id: str | None = f"api:{settings.tts_api_model}"

    @property
    def backend(self) -> str:
        # ``api`` is retained as a backwards-compatible alias for OpenAI mode.
        return "openai" if self.settings.tts_backend == "api" else self.settings.tts_backend

    def endpoint(self) -> str:
        raw = self.settings.tts_api_url.strip().rstrip("/")
        parsed = urllib.parse.urlsplit(raw)
        path = parsed.path.rstrip("/")
        if self.backend == "dashscope":
            marker = "/api/v1/services/aigc/multimodal-generation/generation"
            for suffix in ("/compatible-mode/v1/audio/speech", "/compatible-mode/v1", "/api/v1"):
                if path.endswith(suffix):
                    path = path[: -len(suffix)]
                    break
            path += marker
        elif not path.endswith("/audio/speech"):
            path += "/audio/speech"
        return urllib.parse.urlunsplit((parsed.scheme, parsed.netloc, path, "", ""))

    def _request(self, request: urllib.request.Request) -> tuple[bytes, str]:
        try:
            with urllib.request.urlopen(
                request, timeout=self.settings.tts_api_timeout_seconds
            ) as response:
                headers = getattr(response, "headers", {})
                return response.read(), headers.get("Content-Type", "")
        except urllib.error.HTTPError as exc:
            detail = exc.read(2000).decode("utf-8", errors="replace")
            hint = "；请在设置中确认后端类型和远程 TTS 地址" if exc.code == 404 else ""
            raise RuntimeError(
                f"TTS API 返回 HTTP {exc.code}（{request.full_url}）：{detail or '空响应'}{hint}"
            ) from exc
        except urllib.error.URLError as exc:
            raise RuntimeError(f"TTS API 请求失败（{request.full_url}）：{exc.reason}") from exc

    def _payload(self, text: str, options: GenerationOptions) -> dict[str, Any]:
        if self.backend == "dashscope":
            voice = DASHSCOPE_VOICE_ALIASES.get(options.speaker, options.speaker)
            input_data: dict[str, Any] = {"text": text, "voice": voice}
            language = {"zh": "Chinese", "en": "English", "ja": "Japanese"}.get(options.language)
            if language:
                input_data["language_type"] = language
            return {"model": self.settings.tts_api_model, "input": input_data}
        return {
            "model": self.settings.tts_api_model,
            "input": text,
            "voice": options.speaker,
            "response_format": "wav",
        }

    def _audio_from_response(self, body: bytes, content_type: str) -> bytes:
        if not content_type.lower().startswith("application/json"):
            return body
        try:
            payload = json.loads(body)
            audio = payload["output"]["audio"]
            audio_url = audio["url"] if isinstance(audio, dict) else None
        except (KeyError, TypeError, json.JSONDecodeError) as exc:
            detail = body[:2000].decode("utf-8", errors="replace")
            raise RuntimeError(f"TTS API 未返回音频：{detail}") from exc
        if not audio_url:
            raise RuntimeError("TTS API 响应中缺少 output.audio.url")
        request = urllib.request.Request(str(audio_url), headers={"Accept": "audio/*"})
        audio_bytes, _ = self._request(request)
        return audio_bytes

    def prepare_job(
        self,
        job_id: str,
        work_dir: Path,
        anchor_text: str,
        options: GenerationOptions,
        voice: dict[str, object] | None,
    ) -> None:
        if options.voice_mode != VoiceMode.PRESET:
            raise ValueError("API TTS 后端目前仅支持预设音色")

    def synthesize(
        self,
        text: str,
        destination: Path,
        options: GenerationOptions,
        voice: dict[str, object] | None,
        *,
        job_id: str,
    ) -> tuple[int, float]:
        if options.voice_mode != VoiceMode.PRESET:
            raise ValueError("API TTS 后端目前仅支持预设音色")
        payload = self._payload(text, options)
        accept = "application/json" if self.backend == "dashscope" else "audio/wav"
        headers = {"Content-Type": "application/json", "Accept": accept}
        api_key = (
            self.settings.tts_api_key.get_secret_value()
            if self.settings.tts_api_key is not None
            else ""
        )
        if api_key:
            headers["Authorization"] = f"Bearer {api_key}"
        request = urllib.request.Request(
            self.endpoint(),
            data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
            headers=headers,
            method="POST",
        )
        started = time.perf_counter()
        body, content_type = self._request(request)
        audio = self._audio_from_response(body, content_type)
        if not audio:
            raise RuntimeError("TTS API 返回了空音频")

        destination.parent.mkdir(parents=True, exist_ok=True)
        source = destination.with_suffix(".api.wav.partial")
        temporary = destination.with_suffix(destination.suffix + ".partial")
        source.write_bytes(audio)
        try:
            run_command(
                [
                    "ffmpeg",
                    "-hide_banner",
                    "-loglevel",
                    "error",
                    "-y",
                    "-i",
                    str(source),
                    "-ac",
                    "1",
                    "-c:a",
                    "flac",
                    "-f",
                    "flac",
                    str(temporary),
                ],
                timeout=max(60, round(self.settings.tts_api_timeout_seconds)),
            )
            temporary.replace(destination)
        finally:
            source.unlink(missing_ok=True)
            temporary.unlink(missing_ok=True)

        import soundfile as sf

        return int(sf.info(destination).samplerate), time.perf_counter() - started
