"""Simulate metadata-only damage without changing transcript text or stored hashes."""
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile


def run(home, *args, fail=False):
    p = subprocess.run([sys.argv[1], "--json", *args], env={"HOME": str(home), "PATH": os.environ["PATH"]},
                       capture_output=True, timeout=60, text=True)
    assert "private-metadata-marker" not in p.stdout + p.stderr
    assert (p.returncode != 0) == fail, (args, p.returncode, p.stderr)
    return json.loads(p.stdout).get("result")


def check(root):
    live = root / "initial"
    live.mkdir()
    src = root / "source"
    src.mkdir()
    sync = ("sync", "--source", "export-file", "--source-dir", str(src))
    run(live, "init")
    for value in ("Synthetic original", "Synthetic replacement"):
        (src / "note.txt").write_text(value)
        run(live, *sync)
    snap = run(live, "backup")
    failures = []
    for table in ("artifact_revisions", "artifacts"):
        for field, value in (("privacy_class", "shareable"), ("calendar_event_id", "private-metadata-marker"),
                             ("provenance_hash", "changed"), ("window_start", "2024-01-01T00:00:00Z")):
            home = root / (table + "-" + field)
            home.mkdir()
            run(home, "restore", "--repo", snap["repo"], "--key", snap["key"])
            db, = home.rglob("exportcrawl.db")
            with sqlite3.connect(db) as conn:
                assert conn.execute(f"update {table} set {field}=? where {field} is not ?", (value,value)).rowcount == 1
            conn.close()
            try:
                run(home, "backup", fail=True)
            except AssertionError:
                failures.append((table, field))
                continue
            assert run(home, "backup", "list") == []
            report = run(home, "status", "--coverage")
            local = next(p["local"] for p in report["providers"] if p["source"] == "export-file")
            assert local["invalid_revisions"] == int(table == "artifact_revisions")
            assert local["current_state_valid"] == (table != "artifacts")
            dest = home / "export"
            run(home, "backup", "export", "--source", "export-file", "--out", str(dest), fail=True)
            assert not dest.exists()
            run(home, *sync, fail=True)
            run(home, "backup", fail=True)
    assert not failures, ("accepted metadata corruption", failures)


with tempfile.TemporaryDirectory() as work:
    check(Path(work).resolve())
print("Transcript privacy, calendar, provenance and timing integrity passed")
