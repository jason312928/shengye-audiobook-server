from __future__ import annotations

import io
import json
import urllib.request
from pathlib import Path
from typing import Any

import numpy as np
import pytest
import soundfile as sf
from audiobook.config import Settings
from audiobook.domain import GenerationOptions
from audiobook.tts import create_tts_adapter
from audiobook.tts.api import APITTSAdapter
from pydantic import SecretStr


class FakeResponse(io.BytesIO):
    def __init__(self, data: bytes, content_type: str = "") -> None:
        super().__init__(data)
        self.headers = {"Content-Type": content_type}

    def __enter__(self) -> FakeResponse:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()


def _wav_bytes() -> bytes:
    output = io.BytesIO()
    sf.write(output, np.zeros(24_000, dtype=np.float32), 24_000, format="WAV")
    return output.getvalue()


def test_api_adapter_posts_openai_compatible_request(
    settings: Settings, monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    settings.tts_backend = "api"
    settings.tts_api_url = "https://speech.example.test/v1/audio/speech"
    settings.tts_api_model = "speech-model"
    settings.tts_api_key = SecretStr("secret")
    captured: dict[str, Any] = {}

    def fake_urlopen(request: urllib.request.Request, timeout: float) -> FakeResponse:
        captured["url"] = request.full_url
        captured["authorization"] = request.get_header("Authorization")
        captured["payload"] = json.loads(bytes(request.data or b"{}"))
        captured["timeout"] = timeout
        return FakeResponse(_wav_bytes())

    monkeypatch.setattr(urllib.request, "urlopen", fake_urlopen)
    adapter = create_tts_adapter(settings)
    assert isinstance(adapter, APITTSAdapter)
    destination = tmp_path / "speech.flac"

    sample_rate, elapsed = adapter.synthesize(
        "API 语音测试",
        destination,
        GenerationOptions(speaker="Vivian"),
        None,
        job_id="job",
    )

    assert destination.is_file()
    assert sample_rate == 24_000
    assert elapsed >= 0
    assert captured["url"] == settings.tts_api_url
    assert captured["authorization"] == "Bearer secret"
    assert captured["payload"] == {
        "model": "speech-model",
        "input": "API 语音测试",
        "voice": "Vivian",
        "response_format": "wav",
    }


def test_api_adapter_requires_endpoint_and_model(settings: Settings) -> None:
    settings.tts_backend = "api"
    with pytest.raises(ValueError, match="TTS_API_URL"):
        create_tts_adapter(settings)


def test_dashscope_adapter_normalizes_workspace_url_and_downloads_audio(
    settings: Settings, monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    settings.tts_backend = "dashscope"
    settings.tts_api_url = (
        "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/audio/speech"
    )
    settings.tts_api_model = "qwen3-tts-flash"
    requests: list[tuple[str, dict[str, Any]]] = []

    def fake_urlopen(request: urllib.request.Request, timeout: float) -> FakeResponse:
        payload = json.loads(bytes(request.data)) if request.data else {}
        if not requests:
            assert request.get_header("Accept") == "application/json"
        requests.append((request.full_url, payload))
        if len(requests) == 1:
            body = {"output": {"audio": {"url": "https://audio.example.test/result.wav"}}}
            return FakeResponse(json.dumps(body).encode(), "application/json")
        return FakeResponse(_wav_bytes(), "audio/wav")

    monkeypatch.setattr(urllib.request, "urlopen", fake_urlopen)
    adapter = APITTSAdapter(settings)
    destination = tmp_path / "dashscope.flac"
    adapter.synthesize(
        "附录符号测试",
        destination,
        GenerationOptions(speaker="Vivian", language="zh"),
        None,
        job_id="job",
    )

    assert requests[0][0] == (
        "https://workspace.cn-beijing.maas.aliyuncs.com/"
        "api/v1/services/aigc/multimodal-generation/generation"
    )
    assert requests[0][1] == {
        "model": "qwen3-tts-flash",
        "input": {"text": "附录符号测试", "voice": "Cherry", "language_type": "Chinese"},
    }
    assert requests[1][0] == "https://audio.example.test/result.wav"
    assert destination.is_file()


@pytest.mark.parametrize(
    ("configured", "expected"),
    [
        ("https://speech.example.test/v1", "https://speech.example.test/v1/audio/speech"),
        (
            "https://speech.example.test/v1/audio/speech",
            "https://speech.example.test/v1/audio/speech",
        ),
    ],
)
def test_openai_endpoint_accepts_base_or_full_url(
    settings: Settings, configured: str, expected: str
) -> None:
    settings.tts_backend = "openai"
    settings.tts_api_url = configured
    settings.tts_api_model = "tts-model"
    assert APITTSAdapter(settings).endpoint() == expected
