"""Use the real Drive client with an offline transport, then recover with the production binary."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def command(binary, home, *args, scenario="", fail=False, profile=None):
    home.mkdir(exist_ok=True)
    env = {"HOME": str(home), "PATH": os.environ["PATH"], "MEDIA_SCENARIO": scenario}
    if profile is not None:
        env["MEETCRAWL_GOOGLE_PROFILE"] = profile
    result = subprocess.run([binary, "--json", *args], env=env, text=True,
                            capture_output=True, timeout=30)
    for marker in ("synthetic-circleback-marker", "synthetic-tldv-key", "private-clip", "private-attachment", "synthetic-grain-marker", "synthetic-fireflies-marker", "private-error-marker", "panic:"):
        assert marker not in result.stderr + result.stdout, (scenario, result)
    assert (result.returncode != 0) == fail, (scenario, result)
    envelope = json.loads(result.stdout)
    assert envelope["ok"] == (not fail), envelope
    return envelope.get("result")


def build_fixture(root, target, fixture):
    repo = Path(__file__).resolve().parents[1]
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        str(repo / target): str(repo / fixture)
    }}))
    binary = root / "mock-provider"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary),
                    "./cmd/meetcrawl"], cwd=repo, check=True)
    return binary


def check(root, production):
    binary = build_fixture(root, "internal/gmeet/oauth/http_client.go",
                           "testdata/fixtures/gdrive/http_client.go")
    home, fresh = root / "capture", root / "restored"
    sync = ("sync", "--source", "gmeet", "--files")
    profile_home = root / "profile"
    for profile in (None, "beta", ""):
        command(binary, profile_home, *sync, scenario="profile", profile=profile, fail=True)
    assert command(binary, profile_home, *sync, scenario="profile", profile="alpha")["captured"] == 1
    pdf_home = root / "pdf-home"
    command(binary, pdf_home, "init")
    disabled = command(binary, pdf_home, *sync, scenario="pdf-disabled", fail=True)
    assert disabled["unsupported"] == 1 and disabled["captured"] == 0
    config, = pdf_home.rglob("config.toml")
    config.write_text(config.read_text().replace("[gmeet]", "[gmeet]\ninclude_pdf_attachments = true"))
    result = command(binary, pdf_home, *sync, scenario="pdf")
    assert result["captured"] == 1
    assert command(binary, pdf_home, *sync, scenario="pdf-reuse")["reused"] == 1
    damaged = command(binary, pdf_home, *sync, scenario="pdf-broken", fail=True)
    assert damaged["invalid"] == 1 and damaged["captured"] == 0
    snap = command(production, pdf_home, "backup")
    restored = root / "pdf-restored"
    command(production, restored, "restore", "--repo", snap["repo"], "--key", snap["key"])
    dest = root / "pdf-export"
    command(production, restored, "backup", "export", "--source", "gmeet", "--out", str(dest))
    entry, = json.loads((dest / "manifest.json").read_text())
    assert entry["kind"] == "attachment"
    assert (dest / entry["file"]).read_bytes() == b"%PDF-1.6\nsynthetic attachment\n%%EOF\n"
    for mode, repeats in (("empty-page", 0), ("normal", 1), ("no-hash", 1), ("edit", 0)):
        result = command(binary, home, *sync, scenario=mode)
        assert result["captured"] == 1 and result["unchanged"] == repeats, result
        assert result["unavailable"] == 2 and result["state"] == "partial", result
        assert result["missing"] == result["download_denied"] == result["unsupported"] == 1
        assert result["listed"] == 4
    result = command(binary, home, *sync, scenario="resume")
    assert result["reused"] == result["captured"] == result["unchanged"] == 1, result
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

    recover(production, home, fresh, root, "gmeet")
    print("Synthetic Drive recording capture, failures and offline recovery passed")


def recover(production, home, fresh, root, source):
    def files(path):
        report = command(production, path, "status", "--coverage")
        return next(p["local"]["files"] for p in report["providers"] if p["source"] == source)

    for file in home.rglob("*"):
        if file.is_file():
            data = file.read_bytes()
            for marker in (b"private-error-marker", b"synthetic-circleback-marker",
                           b"synthetic-tldv-key", b"synthetic-grain-marker", b"synthetic-fireflies-marker"):
                assert marker not in data
    before = files(home)
    assert before["objects"] == before["captures"] == 2 and before["invalid"] == 0, before
    assert before["last_sync"]["state"] == "failed"
    snapshot = command(production, home, "backup")
    command(production, fresh, "restore", "--repo", snapshot["repo"], "--key", snapshot["key"])
    assert files(fresh) == before
    out = root / "recovered"
    command(production, fresh, "backup", "export", "--source", source, "--out", str(out))
    entries = json.loads((out / "manifest.json").read_text())
    assert len(entries) == 2 and all(e["kind"] == "recording" for e in entries)
    base = b"\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42\x00\x00\x00\x10mdatfixture"
    assert {(out / e["file"]).read_bytes() for e in entries} == {base+b"1", base+b"2"}
    assert all(hashlib.sha256((out / e["file"]).read_bytes()).hexdigest() == e["sha256"]
               for e in entries)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve(), Path(sys.argv[1]).resolve())
