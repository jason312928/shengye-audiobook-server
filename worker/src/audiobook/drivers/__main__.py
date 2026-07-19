"""CLI entry point for the multi-driver worker process.

Usage::

    python -m audiobook.drivers tts
    python -m audiobook.drivers asr_small
    python -m audiobook.drivers asr_medium
    python -m audiobook.drivers assembler

The kind selects which :class:`BaseDriver` subclass runs. The driver
loops until SIGINT/SIGTERM, claiming one task at a time from the
Controller's task queue.
"""

from __future__ import annotations

import argparse
import logging
import sys

from audiobook.config import get_settings
from audiobook.drivers import build_driver


def main() -> int:
    parser = argparse.ArgumentParser(description="audiobook driver process")
    parser.add_argument(
        "kind",
        choices=("tts", "asr_small", "asr_medium", "assembler"),
        help="which driver to run",
    )
    parser.add_argument("--once", action="store_true", help="process at most one task and exit")
    parser.add_argument(
        "--log-level",
        default="INFO",
        help="Python logging level (default: INFO)",
    )
    arguments = parser.parse_args()

    logging.basicConfig(
        level=getattr(logging, arguments.log_level.upper(), logging.INFO),
        format="%(asctime)s %(levelname)s %(name)s: %(message)s",
    )
    settings = get_settings()
    driver = build_driver(arguments.kind, settings)
    try:
        driver.run(once=arguments.once)
    except KeyboardInterrupt:
        driver.stop()
    return 0


if __name__ == "__main__":
    sys.exit(main())
