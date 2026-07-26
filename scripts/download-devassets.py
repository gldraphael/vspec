#!/usr/bin/env python3
import json
import os
import sys
import urllib.error
import urllib.request
from pathlib import Path


SCRIPT_DIR = Path(__file__).resolve().parent
REPO_ROOT = SCRIPT_DIR.parent

MANIFEST = Path(os.environ.get("MANIFEST", SCRIPT_DIR / "devassets.json"))
DEVASSETS_DIR = Path(os.environ.get("DEVASSETS_DIR", REPO_ROOT / "devassets"))


def relative_output_path(filename: str) -> Path:
    if filename.startswith("/") or "\\" in filename:
        raise ValueError(f"filename must be a relative POSIX path: {filename}")

    parts = filename.split("/")
    if any(part in {"", ".", ".."} for part in parts):
        raise ValueError(f"filename must not include empty, current, or parent directories: {filename}")

    return Path(*parts)


def download(url: str, output: Path) -> None:
    request = urllib.request.Request(
        url,
        headers={"User-Agent": "video-spec-devasset-downloader/1.0"},
    )

    with urllib.request.urlopen(request) as response:
        total = response.headers.get("content-length")
        expected = int(total) if total else None

        with output.open("wb") as f:
            downloaded = 0
            while True:
                chunk = response.read(1024 * 1024)
                if not chunk:
                    break

                f.write(chunk)
                downloaded += len(chunk)

                if expected:
                    percent = downloaded * 100 / expected
                    print(f"\r{downloaded}/{expected} bytes ({percent:.1f}%)", end="", flush=True)
                else:
                    print(f"\r{downloaded} bytes", end="", flush=True)

        print()


def main() -> int:
    if not MANIFEST.is_file():
        print(f"error: manifest not found: {MANIFEST}", file=sys.stderr)
        return 1

    with MANIFEST.open("r", encoding="utf-8") as f:
        assets = json.load(f)

    if not isinstance(assets, list):
        print("error: manifest must be a JSON array", file=sys.stderr)
        return 1

    DEVASSETS_DIR.mkdir(parents=True, exist_ok=True)

    for asset in assets:
        if not isinstance(asset, dict):
            print("error: each asset entry must be an object", file=sys.stderr)
            return 1

        filename = asset.get("filename")
        url = asset.get("url")
        source = asset.get("source", "")

        if not filename or not url:
            print("error: each asset must include filename and url", file=sys.stderr)
            return 1

        try:
            relative_path = relative_output_path(filename)
        except ValueError as exc:
            print(f"error: {exc}", file=sys.stderr)
            return 1

        output = DEVASSETS_DIR / relative_path
        if output.exists():
            print(f"exists: {output}")
            continue

        output.parent.mkdir(parents=True, exist_ok=True)

        print(f"downloading: {filename}")
        if source:
            print(f"source: {source}")
        print(f"url: {url}")
        print(f"output: {output}")

        partial = output.with_suffix(output.suffix + ".part")
        try:
            download(url, partial)
            partial.replace(output)
        except (OSError, urllib.error.URLError) as exc:
            print(f"error: failed to download {url}: {exc}", file=sys.stderr)
            return 1

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
