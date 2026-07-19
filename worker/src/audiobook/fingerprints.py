from __future__ import annotations

import hashlib
import json
from functools import lru_cache
from importlib.metadata import PackageNotFoundError, version
from pathlib import Path
from typing import Any

CACHE_SCHEMA_VERSION = "segment-v3"
VOICE_PROMPT_VERSION = "voice-prompt-v1"
DESIGN_CLONE_VERSION = "design-clone-v1"


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def package_version(package: str) -> str:
    try:
        return version(package)
    except PackageNotFoundError:
        return "not-installed"


@lru_cache(maxsize=16)
def model_revision(model_ref: str) -> str:
    """Return a stable revision fingerprint for a local model or remote model id.

    Model weights are intentionally not re-hashed for every job. Weight size and
    nanosecond mtime are combined with hashes of the small model configuration
    files, which detects normal ModelScope/Hugging Face model replacements while
    keeping job creation fast.
    """

    path = Path(model_ref).expanduser()
    if not path.is_dir():
        return f"remote:{model_ref}"

    entries: list[dict[str, Any]] = []
    for item in sorted(path.rglob("*")):
        if not item.is_file():
            continue
        stat = item.stat()
        record: dict[str, Any] = {
            "path": item.relative_to(path).as_posix(),
            "size": stat.st_size,
            "mtime_ns": stat.st_mtime_ns,
        }
        if stat.st_size <= 5 * 1024 * 1024 and item.suffix.lower() in {
            ".json",
            ".txt",
            ".yaml",
            ".yml",
        }:
            record["sha256"] = sha256_file(item)
        entries.append(record)
    digest = hashlib.sha256(
        json.dumps(entries, sort_keys=True, separators=(",", ":")).encode("utf-8")
    ).hexdigest()
    return f"local:{path.resolve()}:{digest}"


def reference_fingerprint(audio_path: str | None, reference_text: str | None) -> dict[str, str]:
    result = {
        "reference_text": reference_text or "",
        "reference_text_sha256": hashlib.sha256((reference_text or "").encode("utf-8")).hexdigest(),
    }
    if audio_path:
        path = Path(audio_path)
        result["reference_audio_path"] = str(path.resolve())
        result["reference_audio_sha256"] = sha256_file(path) if path.is_file() else "missing"
    else:
        result["reference_audio_path"] = ""
        result["reference_audio_sha256"] = ""
    return result
