from __future__ import annotations

import zipfile
from pathlib import Path

import pytest
from shengye.security import (
    UploadSecurityError,
    ensure_within,
    sanitize_filename,
    validate_epub_archive,
)


def test_sanitize_filename_removes_path_and_controls() -> None:
    assert sanitize_filename("../../坏书\x00 name.EPUB") == "坏书_name.epub"


def test_ensure_within_rejects_traversal(tmp_path: Path) -> None:
    root = tmp_path / "jobs"
    root.mkdir()
    with pytest.raises(UploadSecurityError):
        ensure_within(root, tmp_path / "outside.txt")


def test_epub_zip_slip_is_rejected(tmp_path: Path) -> None:
    archive = tmp_path / "bad.epub"
    with zipfile.ZipFile(archive, "w") as handle:
        handle.writestr("mimetype", "application/epub+zip")
        handle.writestr("../escape", "bad")
    with pytest.raises(UploadSecurityError, match="路径穿越"):
        validate_epub_archive(archive, max_files=100, max_unpacked_bytes=10000)


def test_epub_requires_correct_mimetype(tmp_path: Path) -> None:
    archive = tmp_path / "bad.epub"
    with zipfile.ZipFile(archive, "w") as handle:
        handle.writestr("mimetype", "application/zip")
    with pytest.raises(UploadSecurityError, match="mimetype"):
        validate_epub_archive(archive, max_files=100, max_unpacked_bytes=10000)
