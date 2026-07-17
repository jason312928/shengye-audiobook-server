from __future__ import annotations

import hashlib
import json
import shutil
import uuid
from pathlib import Path
from typing import Any

from shengye.config import Settings
from shengye.db import Database, utc_now
from shengye.domain import BookData, GenerationOptions
from shengye.fingerprints import (
    CACHE_SCHEMA_VERSION,
    DESIGN_CLONE_VERSION,
    VOICE_PROMPT_VERSION,
    model_revision,
    package_version,
    reference_fingerprint,
)
from shengye.parsers import parse_book
from shengye.security import sanitize_filename, sha256_file, validate_upload
from shengye.text import prepare_tts_text, segment_chapter


class JobService:
    def __init__(self, settings: Settings, database: Database) -> None:
        self.settings = settings
        self.database = database

    def create_from_staged(
        self,
        staged_path: Path,
        original_name: str,
        options: GenerationOptions,
        overrides: dict[str, str] | None = None,
    ) -> str:
        safe_name = sanitize_filename(original_name)
        kind = validate_upload(
            staged_path,
            safe_name,
            max_bytes=self.settings.max_upload_mb * 1024 * 1024,
            max_epub_files=self.settings.max_epub_files,
            max_epub_unpacked_bytes=self.settings.max_epub_unpacked_mb * 1024 * 1024,
        )
        book = parse_book(staged_path, kind, safe_name)
        overrides = overrides or {}
        book.title = overrides.get("title") or book.title
        book.author = overrides.get("author") or book.author
        book.language = overrides.get("language") or options.language or book.language
        if options.language == "auto":
            options.language = book.language
        return self._persist(book, staged_path, safe_name, kind, options)

    def _persist(
        self,
        book: BookData,
        staged_path: Path,
        safe_name: str,
        kind: str,
        options: GenerationOptions,
    ) -> str:
        job_id = str(uuid.uuid4())
        work_dir = self.settings.jobs_dir / job_id
        source_dir = work_dir / "source"
        text_dir = work_dir / "text"
        segment_dir = work_dir / "segments"
        validation_dir = work_dir / "validation"
        chapter_audio_dir = work_dir / "chapters"
        output_dir = work_dir / "output"
        logs_dir = work_dir / "logs"
        for path in (
            source_dir,
            text_dir,
            segment_dir,
            validation_dir,
            chapter_audio_dir,
            output_dir,
            logs_dir,
        ):
            path.mkdir(parents=True, exist_ok=False)
        source_path = source_dir / safe_name
        shutil.move(str(staged_path), source_path)
        cover_path: Path | None = None
        if book.cover_bytes and book.cover_extension:
            cover_path = source_dir / f"cover{book.cover_extension}"
            cover_path.write_bytes(book.cover_bytes)

        chapter_records: list[dict[str, Any]] = []
        segment_records: list[dict[str, Any]] = []
        global_position = 0
        generation_fingerprint = self._generation_fingerprint(options)
        for chapter in book.chapters:
            chapter_id = str(uuid.uuid4())
            raw_path = text_dir / f"{chapter.position:04d}-raw.txt"
            normalized_path = text_dir / f"{chapter.position:04d}-normalized.txt"
            raw_path.write_text(chapter.raw_text, encoding="utf-8")
            normalized_path.write_text(chapter.normalized_text, encoding="utf-8")
            chapter_records.append(
                {
                    "id": chapter_id,
                    "job_id": job_id,
                    "position": chapter.position,
                    "title": chapter.title,
                    "href": chapter.href,
                    "included": int(chapter.included),
                    "raw_path": str(raw_path),
                    "normalized_path": str(normalized_path),
                }
            )
            if not chapter.included:
                continue
            drafts = segment_chapter(
                chapter.normalized_text,
                target_chars=options.segment_target_chars,
                max_chars=options.segment_max_chars,
                sentence_pause_ms=options.pause_sentence_ms,
                paragraph_pause_ms=options.pause_paragraph_ms,
            )
            for draft in drafts:
                model_text = prepare_tts_text(draft.text)
                input_hash = hashlib.sha256(
                    json.dumps(
                        {
                            "text": model_text,
                            "generation": generation_fingerprint,
                            "options": options.model_dump(mode="json"),
                            "normalizer": "v2-layout-aware",
                            "cache_schema": CACHE_SCHEMA_VERSION,
                        },
                        ensure_ascii=False,
                        sort_keys=True,
                        separators=(",", ":"),
                    ).encode("utf-8")
                ).hexdigest()
                segment_records.append(
                    {
                        "id": str(uuid.uuid4()),
                        "job_id": job_id,
                        "chapter_id": chapter_id,
                        "position": draft.position,
                        "global_position": global_position,
                        "source_text": draft.text,
                        "model_text": model_text,
                        "pause_after_ms": draft.pause_after_ms,
                        "input_hash": input_hash,
                        "updated_at": utc_now(),
                    }
                )
                global_position += 1
        if not segment_records:
            raise ValueError("书籍没有可生成的文本片段")

        manifest = {
            "job_id": job_id,
            "source_filename": safe_name,
            "source_sha256": sha256_file(source_path),
            "book": book.model_dump(mode="json", exclude={"cover_bytes"}),
            "options": options.model_dump(mode="json"),
            "model_id": self._model_id(options),
            "generation_fingerprint": generation_fingerprint,
            "created_at": utc_now(),
            "segment_count": len(segment_records),
        }
        (work_dir / "manifest.json").write_text(
            json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
        )
        source_sha256 = str(manifest["source_sha256"])
        self.database.create_job(
            job_id=job_id,
            source_filename=safe_name,
            source_sha256=source_sha256,
            source_kind=kind,
            title=book.title,
            author=book.author,
            language=book.language,
            description=book.description,
            cover_path=str(cover_path) if cover_path else None,
            options=options,
            work_dir=work_dir,
            chapters=chapter_records,
            segments=segment_records,
        )
        for warning in book.warnings:
            self.database.event(job_id, warning, level="warning", category="parser")
        return job_id

    def _model_id(self, options: GenerationOptions) -> str:
        if options.voice_mode == "clone":
            return self.settings.tts_model_clone
        if options.voice_mode == "design":
            return self.settings.tts_model_design
        return self.settings.tts_model_preset

    def _voice_fingerprint(self, options: GenerationOptions) -> dict[str, Any]:
        if options.voice_mode == "preset":
            return {"mode": "preset", "speaker": options.speaker}
        if options.voice_mode == "design":
            return {
                "mode": "design_then_clone",
                "description": options.voice_design or "",
                "prompt_version": VOICE_PROMPT_VERSION,
                "design_clone_version": DESIGN_CLONE_VERSION,
            }
        voice = self.database.get_voice(options.voice_id) if options.voice_id else None
        return {
            "mode": "clone",
            "voice_id": options.voice_id or "",
            **reference_fingerprint(
                str(voice.get("reference_audio_path"))
                if voice and voice.get("reference_audio_path")
                else None,
                str(voice.get("reference_text") or "") if voice else "",
            ),
            "prompt_version": VOICE_PROMPT_VERSION,
        }

    def _generation_fingerprint(self, options: GenerationOptions) -> dict[str, Any]:
        model_id = self._model_id(options)
        result: dict[str, Any] = {
            "cache_schema": CACHE_SCHEMA_VERSION,
            "qwen_tts_version": package_version("qwen-tts"),
            "model_id": model_id,
            "model_revision": model_revision(model_id),
            "voice": self._voice_fingerprint(options),
        }
        if options.voice_mode == "design":
            result["clone_model_id"] = self.settings.tts_model_clone
            result["clone_model_revision"] = model_revision(self.settings.tts_model_clone)
        return result
