from __future__ import annotations

import hashlib
import re
import unicodedata
import zipfile
from pathlib import Path, PurePosixPath


class UploadSecurityError(ValueError):
    """上传内容不安全或与声明格式不符。"""


_SAFE_NAME = re.compile(r"[^\w.()\-\u4e00-\u9fff\u3040-\u30ff]+", re.UNICODE)


def sanitize_filename(name: str, fallback: str = "book") -> str:
    normalized = unicodedata.normalize("NFKC", Path(name).name).strip().replace("\x00", "")
    stem = _SAFE_NAME.sub("_", Path(normalized).stem).strip("._")[:100] or fallback
    suffix = Path(normalized).suffix.lower()[:10]
    return f"{stem}{suffix}"


def ensure_within(root: Path, candidate: Path) -> Path:
    resolved_root = root.resolve()
    resolved = candidate.resolve()
    if resolved != resolved_root and resolved_root not in resolved.parents:
        raise UploadSecurityError("检测到非法路径")
    return resolved


def validate_epub_archive(
    path: Path,
    *,
    max_files: int,
    max_unpacked_bytes: int,
    max_single_file_bytes: int = 256 * 1024 * 1024,
) -> None:
    if not zipfile.is_zipfile(path):
        raise UploadSecurityError("EPUB 不是有效的 ZIP 容器")
    with zipfile.ZipFile(path) as archive:
        infos = archive.infolist()
        if len(infos) > max_files:
            raise UploadSecurityError(f"EPUB 文件数量超过限制（{max_files}）")
        total = 0
        for info in infos:
            member = PurePosixPath(info.filename.replace("\\", "/"))
            if member.is_absolute() or ".." in member.parts:
                raise UploadSecurityError("EPUB 包含路径穿越条目")
            if info.file_size > max_single_file_bytes:
                raise UploadSecurityError("EPUB 包含异常大的单文件")
            total += info.file_size
            if total > max_unpacked_bytes:
                raise UploadSecurityError("EPUB 展开体积超过限制")
            if info.compress_size and info.file_size / info.compress_size > 500:
                raise UploadSecurityError("EPUB 包含疑似压缩炸弹条目")
        try:
            mimetype = archive.read("mimetype").strip()
        except KeyError as exc:
            raise UploadSecurityError("EPUB 缺少 mimetype") from exc
        if mimetype != b"application/epub+zip":
            raise UploadSecurityError("EPUB mimetype 不正确")


def validate_upload(
    path: Path,
    original_name: str,
    *,
    max_bytes: int,
    max_epub_files: int,
    max_epub_unpacked_bytes: int,
) -> str:
    size = path.stat().st_size
    if size <= 0:
        raise UploadSecurityError("文件为空")
    if size > max_bytes:
        raise UploadSecurityError("文件超过上传大小限制")
    suffix = Path(original_name).suffix.lower()
    if suffix == ".txt":
        head = path.read_bytes()[:4096]
        if b"\x00" in head and not (head.startswith(b"\xff\xfe") or head.startswith(b"\xfe\xff")):
            raise UploadSecurityError("TXT 包含异常二进制内容")
        return "txt"
    if suffix == ".epub":
        validate_epub_archive(
            path,
            max_files=max_epub_files,
            max_unpacked_bytes=max_epub_unpacked_bytes,
        )
        return "epub"
    raise UploadSecurityError("仅支持 TXT 和 EPUB")


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()
