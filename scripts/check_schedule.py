import os
from pathlib import Path
import plistlib
import subprocess
import sys
import tempfile

from check_backup_continuity import run


def check(root):
    home = root / "home"
    home.mkdir()
    replica = root / "mounted volume"
    env = {"HOME": str(home), "PATH": os.environ["PATH"]}
    script = Path(__file__).resolve().parents[1] / "contrib/backup/schedule.py"
    agent = plistlib.loads(subprocess.check_output([
        sys.executable, script, "--binary", Path(sys.argv[1]).resolve(), "plist",
        "--replica-dir", replica], env=env))
    assert agent["StartInterval"] == 3600 and agent["RunAtLoad"]

    def tick(fail=False):
        proc = subprocess.run(agent["ProgramArguments"], env=env, capture_output=True, timeout=60)
        assert (proc.returncode != 0) == fail, proc

    run(home, "init")
    source = root / "notes"
    source.mkdir()
    note = source / "meeting.txt"
    note.write_text("Synthetic meeting")
    sync = ("sync", "--source", "export-file", "--source-dir", str(source))
    run(home, *sync)
    tick(fail=True)
    first = run(home, "backup")
    note.write_text("Synthetic revision")
    run(home, *sync)
    tick(fail=True)
    ids = run(home, "backup", "list")
    assert len(ids) == 2 and not replica.exists()
    replica.symlink_to(replica)
    note.write_text("Another synthetic revision")
    run(home, *sync)
    tick(fail=True)
    ids = run(home, "backup", "list")
    assert len(ids) == 3
    replica.unlink()
    replica.mkdir(mode=0o700)
    tick()
    assert run(home, "backup", "list", "--repo", replica) == ids
    files = {f.relative_to(replica): f.stat().st_mtime_ns for f in replica.rglob("*") if f.is_file()}
    assert files and all(p.suffix == ".age" for p in files)
    tick()
    assert run(home, "backup", "list") == ids
    assert all((replica / p).stat().st_mtime_ns == t for p, t in files.items())
    restored = root / "restore"
    restored.mkdir()
    run(restored, "restore", "--repo", replica, "--key", first["key"])
    assert next(restored.rglob("exportcrawl.db")).is_file()
    chunk = next(replica.rglob("*.age"))
    chunk.write_bytes(b"synthetic corruption")
    tick(fail=True)
    assert chunk.read_bytes() == b"synthetic corruption"
    run(home, "backup", "verify")
    print("Scheduled backup, unavailable destination, idle retry, replica restore and corruption passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
