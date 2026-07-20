"""CLI entry for starting the TTS or ASR model server.

Usage
-----

::

    audiobook-tts-server
    audiobook-asr-server
"""

from __future__ import annotations

import argparse
import sys


def main_tts() -> None:
    from .tts_server import main

    main()


def main_asr() -> None:
    from .asr_server import main

    main()


def _dev() -> None:
    """Internal helper: ``python -m audiobook_inference tts|asr``."""
    parser = argparse.ArgumentParser()
    parser.add_argument("kind", choices=["tts", "asr"])
    args = parser.parse_args()
    if args.kind == "tts":
        main_tts()
    else:
        main_asr()


if __name__ == "__main__":
    _dev()
