"""Exercise the packaged CLI against synthetic sources and a fresh home."""
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile


def run(home, *args, fail=False):
    home.mkdir(exist_ok=True)
    proc = subprocess.run(
        [sys.argv[1], "--json", *args],
        env={"HOME": str(home), "PATH": os.environ["PATH"]},
        text=True, capture_output=True, check=False,
    )
    assert (proc.returncode != 0) == fail, (args, proc.stderr)
    if not fail:
        return json.loads(proc.stdout)["result"]


def rows(home, db, table):
    path, = home.rglob(db)
    with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as conn:
        return sorted(conn.execute(f"select * from {table}").fetchall(), key=repr)


def check(root):
    live, fresh = root / "live", root / "fresh"
    run(live, "init")
    for folder, files in [("initial", {"a": "cobalt", "b": "umber"}),
                          ("subset", {"a": "orchid"})]:
        src = root / folder
        src.mkdir()
        for name, word in files.items():
            (src / (name + ".txt")).write_bytes(f"Synthetic {word}.\r\n".encode())
        for _ in range(2):
            run(live, "sync", "--source", "export-file", "--source-dir", str(src))
        run(live, "index")
        info = run(live, "backup")
    assert len(run(live, "backup", "list")) == 2
    assert run(live, "search", "umber")["hits"]
    assert run(live, "search", "orchid")["hits"]
    assert not run(live, "search", "cobalt")["hits"]
    repo, key = Path(info["repo"]), Path(info["key"])
    opts = ["--repo", str(repo), "--key", str(key)]
    run(fresh, "backup", "verify", *opts)
    run(fresh, "restore", *opts)
    run(fresh, "restore", *opts, fail=True)
    for db, tables in [("exportcrawl.db", ["artifacts", "artifact_revisions", "originals"]),
                       ("meetcrawl.db", ["meetings", "meeting_contents", "content_sources"])]:
        for table in tables:
            assert rows(fresh, db, table) == rows(live, db, table)
    assert len(rows(fresh, "exportcrawl.db", "artifact_revisions")) == 1
    assert len(rows(fresh, "exportcrawl.db", "originals")) == 3
    assert run(fresh, "search", "umber")["hits"]
    run(fresh, "index", "--reuse-calendar")
    assert run(fresh, "search", "orchid")["hits"]
    for file in repo.rglob("*.age"):
        assert not file.stat().st_mode & 0o077
        assert b"orchid" not in file.read_bytes()
    assert not key.stat().st_mode & 0o077
    run(fresh, "backup", "verify", "--repo", str(repo), fail=True)
    chunk = next((repo / info["snapshot"]).glob("index-*.age"))
    chunk.write_bytes(chunk.read_bytes()[:50])
    run(live, "backup", "verify", fail=True)
    run(root / "failed", "restore", *opts, fail=True)
    assert not list((root / "failed").rglob("*.db"))
    first = run(live, "backup", "list")[0]
    run(root / "older", "restore", *opts, "--snapshot", first)
    assert run(root / "older", "search", "cobalt")["hits"]


def check_all_sources(root):
    live, fresh = root / "all", root / "offline"
    fixtures = Path(__file__).resolve().parents[1] / "testdata" / "fixtures"
    run(live, "init")
    run(live, "sync", "--source", "openwhispr", "--source-db",
        str(fixtures / "openwhispr/supported/transcriptions.db"))
    for source in ("gmeet", "export-file", "grain", "granola", "fireflies",
                   "fathom", "krisp", "circleback", "tldv", "pocket"):
        folder = "gdrive" if source == "gmeet" else source
        run(live, "sync", "--source", source, "--fixture", str(fixtures / folder / "supported"))
    run(live, "index", "--calendar-fixture", str(fixtures / "calendar/synthetic"))
    info = run(live, "backup")
    run(fresh, "restore", "--repo", info["repo"], "--key", info["key"])
    databases = list(live.rglob("*.db"))
    assert len(databases) == 13
    for db in databases:
        if db.name == "meetcrawl.db":
            continue
        tables = ["read_log"] if db.name == "reads.db" else ["artifacts", "artifact_revisions"]
        if db.name in ("gmeetcrawl.db", "exportcrawl.db"):
            tables.append("originals")
        for table in tables:
            assert rows(fresh, db.name, table) == rows(live, db.name, table)
    run(fresh, "index", "--reuse-calendar")
    for table in ("meetings", "meeting_contents", "content_sources", "meeting_fidelities"):
        assert rows(fresh, "meetcrawl.db", table) == rows(live, "meetcrawl.db", table)


with tempfile.TemporaryDirectory() as work:
    check(Path(work))
    check_all_sources(Path(work))
print("Encrypted recovery, revision history and corruption checks passed")
