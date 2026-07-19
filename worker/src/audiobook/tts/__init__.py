from audiobook.config import Settings
from audiobook.tts.api import APITTSAdapter
from audiobook.tts.base import TTSAdapter
from audiobook.tts.qwen import QwenTTSAdapter

__all__ = ["APITTSAdapter", "QwenTTSAdapter", "TTSAdapter", "create_tts_adapter"]


def create_tts_adapter(settings: Settings) -> TTSAdapter:
    if settings.tts_backend != "local":
        return APITTSAdapter(settings)
    return QwenTTSAdapter(settings)
