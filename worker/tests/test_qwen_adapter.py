from __future__ import annotations

from audiobook.config import Settings
from audiobook.domain import GenerationOptions
from audiobook.tts.qwen import QwenTTSAdapter


def test_each_voice_mode_routes_to_its_official_model(settings: Settings) -> None:
    adapter = QwenTTSAdapter(settings)

    assert adapter._target_model(GenerationOptions(voice_mode="preset")) == (
        settings.tts_model_preset
    )
    assert adapter._target_model(GenerationOptions(voice_mode="clone")) == (
        settings.tts_model_clone
    )
    assert adapter._target_model(GenerationOptions(voice_mode="design")) == (
        settings.tts_model_design
    )
