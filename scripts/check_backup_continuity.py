"""Exercise scheduled backup decisions against temporary owner-only archives."""
import fcntl
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


def run(home, *args, fail=False):
    proc = subprocess.run([sys.argv[1], "--json", *args],
                          env={"HOME": str(home), "PATH": os.environ["PATH"]},
                          capture_output=True, text=True, timeout=60)
    data = json.loads(proc.stdout)
    assert (proc.returncode != 0) == fail and data["ok"] != fail, (args, data)
    return data.get("result")


def check(root):
    home = root / "home"
    home.mkdir()
    source = root / "source"
    source.mkdir()
    note = source / "one.txt"
    note.write_text("Synthetic meeting content")
    run(home, "init")
    sync = ("sync", "--source", "export-file", "--source-dir", str(source))
    run(home, *sync)
    fixture = Path(__file__).resolve().parents[1] / "testdata/fixtures/gdrive/supported"
    run(home, "sync", "--source", "gmeet", "--fixture", str(fixture))
    periodic = ("backup", "--if-due", "24h")
    run(home, *periodic, fail=True)
    first = run(home, "backup")
    repo, key = Path(first["repo"]), first["key"]
    assert run(home, *periodic)["action"] == "current"
    run(home, "backup", "--if-due", "0s", fail=True)
    run(home, "backup", "--max-snapshots", "0", fail=True)
    otherkey = root / "otherkey"
    run(home, "backup", "--repo", str(root / "other"), "--key", str(otherkey))
    for args in (("backup",), periodic):
        run(home, *args, "--key", str(otherkey), fail=True)
    db, = home.rglob("exportcrawl.db")
    inside = repo / "misplaced-key"
    shutil.copyfile(key, inside)
    inside.chmod(0o600)
    run(home, *periodic, "--key", str(inside), fail=True)
    inside.unlink()
    db.chmod(0)
    try:
        run(home, *periodic, fail=True)
    finally:
        db.chmod(0o600)
    hidden = db.with_suffix(".hidden")
    db.rename(hidden)
    run(home, "backup", fail=True)
    run(home, *periodic, fail=True)
    hidden.rename(db)
    fd = os.open(repo, os.O_RDONLY)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        run(home, *periodic, fail=True)
    finally:
        os.close(fd)
    assert run(home, "backup", "list") == [first["snapshot"]]
    note.write_text("Synthetic revision")
    run(home, *sync)
    run(home, *periodic, "--max-snapshots", "1", fail=True)
    assert run(home, "backup", "list") == [first["snapshot"]]
    second = run(home, *periodic, "--max-snapshots", "2")
    assert second["action"] == "backup"
    assert run(home, *periodic)["action"] == "current"
    third = run(home, "backup", "--if-due", "1ns")
    assert third["action"] == "backup"
    snapshot = repo / third["snapshot"]
    chunk = next(x for x in snapshot.glob("*.age") if x.name != "inventory.age")
    chunk.write_bytes(b"corrupt synthetic chunk")
    run(home, *periodic, fail=True)
    fresh = run(home, "backup")
    assert len(run(home, "backup", "list")) == 4
    run(home, "backup", "verify", "--snapshot", first["snapshot"])
    run(home, "backup", "verify", "--snapshot", fresh["snapshot"])
    restored = root / "restored"
    restored.mkdir()
    run(restored, "restore", "--repo", str(repo), "--key", key)
    assert next(restored.rglob("exportcrawl.db")).is_file()
    print("Backup continuity, idle, due, retry, retention and restore passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
