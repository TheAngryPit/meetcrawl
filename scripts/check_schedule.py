from meeting_exports import meeting_exports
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

    def tick(job, fail=False):
        proc = subprocess.run(job["ProgramArguments"], env=env, capture_output=True, timeout=60)
        assert (proc.returncode != 0) == fail, proc

    run(home, "init")
    source = root / "notes"
    source.mkdir()
    note = source / "meeting.txt"
    note.write_text("Synthetic meeting")
    sync = ("sync", "--source", "export-file", "--source-dir", str(source))
    run(home, *sync)
    tick(agent, fail=True)
    first = run(home, "backup")
    note.write_text("Synthetic revision")
    run(home, *sync)
    tick(agent, fail=True)
    ids = run(home, "backup", "list")
    assert len(ids) == 2 and not replica.exists()
    replica.symlink_to(replica)
    note.write_text("Another synthetic revision")
    run(home, *sync)
    tick(agent, fail=True)
    ids = run(home, "backup", "list")
    assert len(ids) == 3
    replica.unlink()
    replica.mkdir(mode=0o700)
    tick(agent)
    assert run(home, "backup", "list", "--repo", replica) == ids
    files = {f.relative_to(replica): f.stat().st_mtime_ns for f in replica.rglob("*") if f.is_file()}
    assert files and all(p.suffix == ".age" for p in files)
    tick(agent)
    assert run(home, "backup", "list") == ids
    assert all((replica / p).stat().st_mtime_ns == t for p, t in files.items())
    restored = root / "restore"
    restored.mkdir()
    run(restored, "restore", "--repo", replica, "--key", first["key"])
    assert next(restored.rglob("exportcrawl.db")).is_file()
    folders = {name: root / name for name in ("openwhispr", "krisp", "granola")}
    options = []
    imports = meeting_exports(root)
    for key, path in imports.items():
        options.extend(["--" + key + "-dir", path])
    for name, folder in folders.items():
        options.extend(["--" + name + "-dir", folder])
        if name != "krisp":
            folder.mkdir()
            (folder / "agenda.pdf").write_bytes(b"%PDF-1.7\nsynthetic attachment\n%%EOF\n")
    agent = plistlib.loads(subprocess.check_output([
        sys.executable, script, "plist", "--binary", Path(sys.argv[1]).resolve(),
        "--replica-dir", replica, *options], env=env))
    both = plistlib.loads(subprocess.check_output([
        sys.executable, script, "plist", "--binary", Path(sys.argv[1]).resolve(),
        "--replica-dir", replica, *options, "--cloud", "granola", "--cloud", "krisp",
        "--granola-private"], env=env))["ProgramArguments"]
    assert both.count("--cloud") == 2 and "--granola-private" in both
    assert "--krisp-dir" in both and "--granola-dir" in both
    assert agent["StartInterval"] == 86400
    tick(agent, fail=True)
    partial = root / "partial"
    partial.mkdir()
    run(partial, "restore", "--repo", replica, "--key", first["key"])
    for name in ("openwhispr", "granola"):
        run(partial, "backup", "export", "--source", name, "--out", root / (name + "-export"))
    folders["krisp"].mkdir()
    (folders["krisp"] / "agenda.pdf").write_bytes(b"%PDF-1.7\nsynthetic retry\n%%EOF\n")
    tick(agent)
    recovered = root / "recovered"
    recovered.mkdir()
    run(recovered, "restore", "--repo", replica, "--key", first["key"])
    run(recovered, "backup", "export", "--source", "krisp", "--out", root / "krisp-export")
    for name in imports:
        assert next(recovered.rglob(name + "crawl.db")).is_file()
    chunk = next(replica.rglob("*.age"))
    chunk.write_bytes(b"synthetic corruption")
    tick(agent, fail=True)
    assert chunk.read_bytes() == b"synthetic corruption"
    run(home, "backup", "verify")
    print("Scheduled backup, unavailable destination, idle retry, replica restore and corruption passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
