"""Use the real Drive client with an offline transport, then recover with the production binary."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def command(binary, home, *args, scenario="", fail=False):
    home.mkdir(exist_ok=True)
    env = {"HOME": str(home), "PATH": os.environ["PATH"], "DRIVE_SCENARIO": scenario}
    result = subprocess.run([binary, "--json", *args], env=env, text=True,
                            capture_output=True, timeout=30)
    for marker in ("private-clip", "private-error-marker", "panic:"):
        assert marker not in result.stderr + result.stdout, (scenario, result)
    assert (result.returncode != 0) == fail, (scenario, result)
    envelope = json.loads(result.stdout)
    assert envelope["ok"] == (not fail), envelope
    return envelope.get("result")


def check(root, production):
    repo = Path(__file__).resolve().parents[1]
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        str(repo / "internal/gmeet/oauth/http_client.go"):
            str(repo / "testdata/fixtures/gdrive/http_client.go")
    }}))
    binary = root / "mock-drive"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary),
                    "./cmd/meetcrawl"], cwd=repo, check=True)
    home, fresh = root / "capture", root / "restored"
    sync = ("sync", "--source", "gmeet", "--files")
    for mode, repeats in (("empty-page", 0), ("normal", 1), ("no-hash", 1), ("edit", 0)):
        result = command(binary, home, *sync, scenario=mode)
        assert result["captured"] == 1 and result["unchanged"] == repeats, result
        assert result["unavailable"] == 2 and result["state"] == "partial", result
        assert result["missing"] == result["download_denied"] == result["unsupported"] == 1
        assert result["listed"] == 4
    result = command(binary, home, *sync, scenario="quota", fail=True)
    assert result["failed"] == result["captured"] == result["download_denied"] == 1, result
    result = command(binary, home, *sync, scenario="forbidden")
    assert result["download_denied"] == 2 and result["state"] == "partial", result
    for mode in ("truncated", "damaged", "changed", "redirect"):
        result = command(binary, home, *sync, scenario=mode, fail=True)
        assert result["failed"] + result["invalid"] == 1 and result["captured"] == 0, result
    for mode in ("incomplete", "repeated", "ambiguous"):
        result = command(binary, home, *sync, scenario=mode, fail=True)
        assert result["listing_failed"] and result["captured"] == 0, result

    result = command(binary, home, *sync, scenario="sibling", fail=True)
    assert result["listing_failed"] and result["state"] == "failed", result
    assert result["captured"] == result["unchanged"] == 1, result

    def files(path):
        report = command(production, path, "status", "--coverage")
        return next(p["local"]["files"] for p in report["providers"] if p["source"] == "gmeet")

    before = files(home)
    assert before["objects"] == before["captures"] == 2 and before["invalid"] == 0, before
    assert before["last_sync"]["state"] == "failed"
    snapshot = command(production, home, "backup")
    command(production, fresh, "restore", "--repo", snapshot["repo"], "--key", snapshot["key"])
    assert files(fresh) == before
    out = root / "recovered"
    command(production, fresh, "backup", "export", "--source", "gmeet", "--out", str(out))
    entries = json.loads((out / "manifest.json").read_text())
    assert len(entries) == 2 and all(e["kind"] == "recording" for e in entries)
    base = b"\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42\x00\x00\x00\x10mdatfixture"
    assert {(out / e["file"]).read_bytes() for e in entries} == {base+b"1", base+b"2"}
    assert all(hashlib.sha256((out / e["file"]).read_bytes()).hexdigest() == e["sha256"]
               for e in entries)
    print("Synthetic Drive recording capture, failures and offline recovery passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve(), Path(sys.argv[1]).resolve())
