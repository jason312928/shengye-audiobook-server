from __future__ import annotations

import shutil
import subprocess
from pathlib import Path

import numpy as np
import pytest
import soundfile as sf
from audiobook.audio import _concat_file, probe


def ffmpeg_supports_standard_cli() -> bool:
    if shutil.which("ffmpeg") is None:
        return False
    result = subprocess.run(
        ["ffmpeg", "-hide_banner", "-version"], capture_output=True, check=False
    )
    return result.returncode == 0


@pytest.mark.skipif(not ffmpeg_supports_standard_cli(), reason="standard ffmpeg is required")
def test_lossless_concat_reports_the_full_duration(tmp_path: Path) -> None:
    sample_rate = 24_000
    first = tmp_path / "first.flac"
    second = tmp_path / "second.flac"
    samples = np.zeros(sample_rate, dtype=np.float32)
    sf.write(first, samples, sample_rate, format="FLAC")
    sf.write(second, samples, sample_rate, format="FLAC")

    destination = tmp_path / "joined.flac"
    _concat_file([first, second], destination)

    duration = float(probe(destination)["format"]["duration"])
    assert duration == pytest.approx(2.0, abs=0.05)
