"""Container runtime smoke test for deployment verification."""

from __future__ import annotations

import importlib.metadata
import json
import subprocess

import torch


def package_version(name: str) -> str:
    return importlib.metadata.version(name)


def main() -> None:
    ffmpeg = subprocess.run(
        ["ffmpeg", "-version"],
        check=True,
        capture_output=True,
        text=True,
    ).stdout.splitlines()[0]
    cuda_available = torch.cuda.is_available()
    report: dict[str, object] = {
        "torch": torch.__version__,
        "torchaudio": package_version("torchaudio"),
        "qwen_tts": package_version("qwen-tts"),
        "shengye": package_version("shengye-audiobook"),
        "cuda_available": cuda_available,
        "ffmpeg": ffmpeg,
    }
    if cuda_available:
        report.update(
            {
                "cuda_runtime": torch.version.cuda,
                "gpu": torch.cuda.get_device_name(0),
                "compute_capability": ".".join(
                    str(part) for part in torch.cuda.get_device_capability(0)
                ),
                "gpu_count": torch.cuda.device_count(),
            }
        )
        probe = torch.ones((1024, 1024), device="cuda", dtype=torch.float16)
        report["cuda_probe_mean"] = float((probe @ probe).mean().item())
    print(json.dumps(report, ensure_ascii=False, indent=2))
    if not cuda_available:
        raise SystemExit("CUDA is not available inside the container")


if __name__ == "__main__":
    main()
