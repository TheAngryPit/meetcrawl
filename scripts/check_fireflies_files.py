"""Check the Fireflies media pass without network access or real credentials."""
import json
from pathlib import Path
import sys
import tempfile

from check_drive_files import build_fixture, command, recover


def check(root, production):
    binary = build_fixture(root, "internal/material/offline_fireflies.go",
                           "testdata/fixtures/fireflies/transport.go")
    home = root / "capture"
    sync = ("sync", "--source", "fireflies", "--files")
    for mode, repeats in (("normal", 0), ("normal", 1), ("edit", 0)):
        result = command(binary, home, *sync, scenario=mode)
        assert result["captured"] == result["unavailable"] == 1, result
        assert result["unchanged"] == repeats, result
    for mode in ("fail", "graphql", "loop", "invalid"):
        result = command(binary, home, *sync, scenario=mode, fail=True)
        assert result["failed"] or result["invalid"] or result.get("listing_failed"), result
    recover(production, home, root / "restored", root, "fireflies")

    audio_home = root / "audio"
    audio = command(binary, audio_home, *sync, scenario="audio")
    assert audio["captured"] == audio["unavailable"] == 1, audio
    snapshot = command(production, audio_home, "backup")
    fresh, out = root / "audio-restore", root / "audio-files"
    command(production, fresh, "restore", "--repo", snapshot["repo"], "--key", snapshot["key"])
    command(production, fresh, "backup", "export", "--source", "fireflies", "--out", str(out))
    entry, = json.loads((out / "manifest.json").read_text())
    assert (out / entry["file"]).read_bytes() == b"ID3\x04" + bytes(6) + b"synthetic-audio"
    for path in (home, audio_home, fresh, out):
        for file in path.rglob("*"):
            if file.is_file():
                data = file.read_bytes()
                assert b"private-error-marker" not in data and b"synthetic-fireflies-marker" not in data
    print("Synthetic Fireflies audio and video recovery passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve(), Path(sys.argv[1]).resolve())
