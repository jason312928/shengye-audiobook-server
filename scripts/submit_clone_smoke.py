"""Register a reference voice and submit a clone-mode smoke job."""

from __future__ import annotations

import argparse
import json
from pathlib import Path
from typing import Any

import requests


def response_json(response: requests.Response) -> dict[str, Any]:
    response.raise_for_status()
    value = response.json()
    if not isinstance(value, dict):
        raise TypeError("API response is not an object")
    return value


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("reference_audio", type=Path)
    parser.add_argument("source_text", type=Path)
    parser.add_argument("--base-url", default="http://127.0.0.1:8787")
    arguments = parser.parse_args()

    with arguments.reference_audio.open("rb") as audio:
        voice = response_json(
            requests.post(
                f"{arguments.base_url}/api/voices",
                files={"file": (arguments.reference_audio.name, audio, "audio/flac")},
                data={"name": "端到端克隆验收", "language": "zh", "notes": "自动化验收声线"},
                timeout=120,
            )
        )
    options = {
        "voice_mode": "clone",
        "voice_id": voice["id"],
        "language": "zh",
        "quality": "fast",
        "output_formats": ["m4a", "m4b"],
        "bitrate": "96k",
        "seed": 42,
        "segment_target_chars": 100,
        "segment_max_chars": 160,
    }
    with arguments.source_text.open("rb") as source:
        job = response_json(
            requests.post(
                f"{arguments.base_url}/api/jobs",
                files={"file": (arguments.source_text.name, source, "text/plain")},
                data={
                    "title": "声音克隆验收",
                    "author": "Codex",
                    "language": "zh",
                    "options_json": json.dumps(options, ensure_ascii=False),
                },
                timeout=120,
            )
        )
    print(json.dumps({"voice": voice, "job": job}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
