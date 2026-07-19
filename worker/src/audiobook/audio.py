from __future__ import annotations

import json
import re
import subprocess
from collections import OrderedDict
from pathlib import Path
from typing import Any, cast

import numpy as np
import soundfile as sf

from audiobook.config import Settings


class AudioProcessingError(RuntimeError):
    pass


def write_silence(destination: Path, milliseconds: int = 40) -> float:
    sample_rate = 24_000
    duration = max(milliseconds, 20) / 1000
    destination.parent.mkdir(parents=True, exist_ok=True)
    sf.write(
        destination,
        np.zeros(max(1, round(sample_rate * duration)), dtype=np.float32),
        sample_rate,
        format="FLAC",
        subtype="PCM_16",
    )
    return duration


def run_command(arguments: list[str], *, timeout: int = 3600) -> subprocess.CompletedProcess[str]:
    try:
        return subprocess.run(
            arguments,
            check=True,
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=timeout,
            shell=False,
        )
    except subprocess.CalledProcessError as exc:
        detail = (exc.stderr or exc.stdout or str(exc))[-4000:]
        raise AudioProcessingError(detail) from exc


def _concat_file(paths: list[Path], destination: Path) -> None:
    manifest = destination.with_suffix(".concat.txt")
    lines = ["file '" + str(path.resolve()).replace("'", "'\\''") + "'" for path in paths]
    manifest.write_text("\n".join(lines) + "\n", encoding="utf-8")
    run_command(
        [
            "ffmpeg",
            "-hide_banner",
            "-loglevel",
            "error",
            "-y",
            "-f",
            "concat",
            "-safe",
            "0",
            "-i",
            str(manifest),
            "-c:a",
            "flac",
            str(destination),
        ]
    )


def add_tail_silence(source: Path, destination: Path, milliseconds: int) -> None:
    duration = max(milliseconds, 0) / 1000
    run_command(
        [
            "ffmpeg",
            "-hide_banner",
            "-loglevel",
            "error",
            "-y",
            "-i",
            str(source),
            "-af",
            f"aresample=24000,aformat=sample_fmts=s16:channel_layouts=mono,apad=pad_dur={duration:.3f}",
            "-c:a",
            "flac",
            str(destination),
        ]
    )


def probe(path: Path) -> dict[str, Any]:
    result = run_command(
        [
            "ffprobe",
            "-v",
            "error",
            "-show_streams",
            "-show_format",
            "-show_chapters",
            "-of",
            "json",
            str(path),
        ]
    )
    return cast(dict[str, Any], json.loads(result.stdout))


def _loudnorm(source: Path, destination: Path, settings: Settings) -> dict[str, Any]:
    common = f"I={settings.loudness_lufs}:TP={settings.true_peak_db}:LRA=7"
    first = subprocess.run(
        [
            "ffmpeg",
            "-hide_banner",
            "-nostats",
            "-i",
            str(source),
            "-af",
            f"loudnorm={common}:print_format=json",
            "-f",
            "null",
            "-",
        ],
        check=False,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        shell=False,
        timeout=3600,
    )
    matches = re.findall(r"\{\s*\"input_i\".*?\}", first.stderr, flags=re.DOTALL)
    if first.returncode or not matches:
        raise AudioProcessingError((first.stderr or "loudnorm first pass failed")[-4000:])
    measured = cast(dict[str, Any], json.loads(matches[-1]))
    second_filter = (
        f"loudnorm={common}:measured_I={measured['input_i']}:measured_TP={measured['input_tp']}:"
        f"measured_LRA={measured['input_lra']}:measured_thresh={measured['input_thresh']}:"
        f"offset={measured['target_offset']}:linear=true:print_format=summary"
    )
    run_command(
        [
            "ffmpeg",
            "-hide_banner",
            "-loglevel",
            "error",
            "-y",
            "-i",
            str(source),
            "-af",
            second_filter,
            "-ar",
            "24000",
            "-ac",
            "1",
            "-c:a",
            "flac",
            str(destination),
        ]
    )
    return measured


def _ffmetadata(job: dict[str, Any], chapters: list[dict[str, Any]], path: Path) -> None:
    def esc(value: str) -> str:
        return (
            value.replace("\\", "\\\\")
            .replace("=", "\\=")
            .replace(";", "\\;")
            .replace("#", "\\#")
            .replace("\n", " ")
        )

    lines = [
        ";FFMETADATA1",
        f"title={esc(job['title'])}",
        f"artist={esc(job['author'])}",
        f"language={esc(job['language'])}",
    ]
    cursor = 0
    for chapter in chapters:
        duration_ms = round(float(chapter["duration_seconds"]) * 1000)
        lines.extend(
            [
                "[CHAPTER]",
                "TIMEBASE=1/1000",
                f"START={cursor}",
                f"END={cursor + duration_ms}",
                f"title={esc(str(chapter['title']))}",
            ]
        )
        cursor += duration_ms
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")


def assemble_job(
    job: dict[str, Any],
    segments: list[dict[str, Any]],
    settings: Settings,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    work_dir = Path(job["work_dir"])
    prepared_dir = work_dir / "segments" / "prepared"
    chapter_dir = work_dir / "chapters"
    output_dir = work_dir / "output"
    prepared_dir.mkdir(parents=True, exist_ok=True)
    chapter_dir.mkdir(parents=True, exist_ok=True)
    output_dir.mkdir(parents=True, exist_ok=True)
    grouped: OrderedDict[int, list[dict[str, Any]]] = OrderedDict()
    for segment in segments:
        if segment["status"] not in {"completed", "accepted"} or not segment["audio_path"]:
            raise AudioProcessingError("仍有未完成片段，不能合并")
        grouped.setdefault(int(segment["chapter_position"]), []).append(segment)
    chapter_outputs: list[dict[str, Any]] = []
    for position, items in grouped.items():
        prepared: list[Path] = []
        for item in items:
            target = prepared_dir / f"{int(item['global_position']):08d}.flac"
            add_tail_silence(Path(item["audio_path"]), target, int(item["pause_after_ms"]))
            prepared.append(target)
        chapter_path = chapter_dir / f"{position:04d}.flac"
        _concat_file(prepared, chapter_path)
        chapter_probe = probe(chapter_path)
        duration = float(chapter_probe["format"]["duration"])
        chapter_outputs.append(
            {
                "position": position,
                "title": items[0]["chapter_title"],
                "path": chapter_path,
                "duration_seconds": duration,
            }
        )
    full_lossless = output_dir / "book-lossless.flac"
    _concat_file([item["path"] for item in chapter_outputs], full_lossless)
    normalized = output_dir / "book-normalized.flac"
    loudness = _loudnorm(full_lossless, normalized, settings)
    metadata_path = output_dir / "chapters.ffmeta"
    _ffmetadata(job, chapter_outputs, metadata_path)
    options = json.loads(job["options_json"])
    outputs: list[dict[str, Any]] = []
    for output_format in options.get("output_formats", ["m4a", "m4b"]):
        target = output_dir / f"{Path(job['source_filename']).stem}.{output_format}"
        command = [
            "ffmpeg",
            "-hide_banner",
            "-loglevel",
            "error",
            "-y",
            "-i",
            str(normalized),
            "-i",
            str(metadata_path),
        ]
        cover_path = job.get("cover_path")
        if cover_path and Path(cover_path).is_file():
            command.extend(
                [
                    "-i",
                    cover_path,
                    "-map",
                    "0:a",
                    "-map",
                    "2:v",
                    "-c:v",
                    "copy",
                    "-disposition:v",
                    "attached_pic",
                ]
            )
        else:
            command.extend(["-map", "0:a"])
        command.extend(
            [
                "-map_metadata",
                "1",
                "-map_chapters",
                "1",
                "-c:a",
                "aac",
                "-b:a",
                options.get("bitrate", settings.aac_bitrate),
                "-movflags",
                "+faststart",
                "-metadata",
                f"title={job['title']}",
                "-metadata",
                f"artist={job['author']}",
                "-metadata",
                f"language={job['language']}",
                str(target),
            ]
        )
        run_command(command)
        details = probe(target)
        audio_stream = next(
            stream for stream in details["streams"] if stream["codec_type"] == "audio"
        )
        outputs.append(
            {
                "format": output_format,
                "path": str(target),
                "size_bytes": target.stat().st_size,
                "duration_seconds": float(details["format"]["duration"]),
                "codec": audio_stream["codec_name"],
                "bitrate": int(
                    audio_stream.get("bit_rate", details["format"].get("bit_rate", 0)) or 0
                ),
                "sample_rate": int(audio_stream["sample_rate"]),
                "channels": int(audio_stream["channels"]),
                "chapter_count": len(details.get("chapters", [])),
            }
        )
    report = {
        "source_lossless": str(full_lossless),
        "normalized_lossless": str(normalized),
        "loudnorm_first_pass": loudness,
        "chapters": [{**item, "path": str(item["path"])} for item in chapter_outputs],
        "outputs": outputs,
    }
    report_path = output_dir / "generation-report.json"
    report_path.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    for output in outputs:
        output["report_path"] = str(report_path)
    return outputs, report
