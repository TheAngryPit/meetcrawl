"""Exercise the packaged CLI against synthetic sources and a fresh home."""
import hashlib
import json
import shutil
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


def coverage(home):
    def tree():
        return {p.relative_to(home): hashlib.sha256(p.read_bytes()).digest()
                for p in home.rglob("*") if p.is_file()}

    before = tree()
    report = run(home, "status", "--coverage")
    assert before == tree(), "coverage modified the archive"
    encoded = json.dumps(report)
    for marker in (str(home), "synthetic-grain-001", "standup", "cal-synthetic"):
        assert marker not in encoded
    return {p["source"]: p for p in report["providers"]}


def check_all_sources(root):
    live, fresh = root / "all", root / "offline"
    fixtures = Path(__file__).resolve().parents[1] / "testdata" / "fixtures"
    run(live, "init")
    assert all(p["local"] is None for p in coverage(live).values())
    run(live, "sync", "--source", "openwhispr", "--source-db",
        str(fixtures / "openwhispr/supported/transcriptions.db"))
    for source in ("gmeet", "export-file", "grain", "granola", "fireflies",
                   "fathom", "krisp", "circleback", "tldv", "pocket"):
        folder = "gdrive" if source == "gmeet" else source
        run(live, "sync", "--source", source, "--fixture", str(fixtures / folder / "supported"))
    run(live, "index", "--calendar-fixture", str(fixtures / "calendar/synthetic"))
    info = run(live, "backup")
    run(fresh, "restore", "--repo", info["repo"], "--key", info["key"])
    report = coverage(live)
    assert len(report) == 11 and report == coverage(fresh)
    assert sum(p["local"]["artifacts"] for p in report.values()) == 18
    assert sum(p["local"]["originals"]["rows"] for p in report.values()) == 17
    for name, row in report.items():
        local = row["local"]
        assert local["records"] == {"openwhispr": 1, "gmeet": 2, "export-file": 4}.get(name, 1)
        assert local["records"] == local["last_sync"]["listed"] == local["last_sync"]["captured"]
        assert row["index"]["matched"] == local["artifacts"] and not row["index"]["stale"]
        assert not local["originals"]["invalid"] and not local["originals"]["missing"]
    databases = list(live.rglob("*.db"))
    assert len(databases) == 13
    for db in databases:
        if db.name == "meetcrawl.db":
            continue
        tables = ["read_log"] if db.name == "reads.db" else ["artifacts", "artifact_revisions"]
        if db.name != "reads.db":
            tables.append("originals")
            with sqlite3.connect(db.as_uri() + "?mode=ro", uri=True) as conn:
                originals = conn.execute("select content, content_hash from originals").fetchall()
                assert originals, db.name
                for data, digest in originals:
                    assert hashlib.sha256(data).hexdigest() == digest, db.name
        for table in tables:
            assert rows(fresh, db.name, table) == rows(live, db.name, table)
    run(fresh, "index", "--reuse-calendar")
    for table in ("meetings", "meeting_contents", "content_sources", "meeting_fidelities"):
        assert rows(fresh, "meetcrawl.db", table) == rows(live, "meetcrawl.db", table)


def check_segment_edits(root):
    live, fresh = root / "timing", root / "restored-timing"
    src = root / "grain"
    shutil.copytree(Path(__file__).resolve().parents[1] / "testdata/fixtures/grain/supported", src)
    file = src / "transcripts/standup.json"
    segments = json.loads(file.read_text())
    run(live, "init")
    for start in (1000, 1500, 1500):
        segments[0]["start"] = start
        segments[0]["unknown_field"] = "excluded-synthetic-marker"
        file.write_text(json.dumps(segments))
        run(live, "sync", "--source", "grain", "--fixture", str(src))
    run(live, "index")
    info = run(live, "backup")
    run(fresh, "restore", "--repo", info["repo"], "--key", info["key"])
    assert coverage(fresh)["grain"]["local"]["originals"]["ambiguous"] == 1
    db, = fresh.rglob("graincrawl.db")
    with sqlite3.connect(db.as_uri() + "?mode=ro", uri=True) as conn:
        payloads = conn.execute("select content from originals").fetchall()
    items = [json.loads(data)[0] for data, in payloads]
    assert sorted(item["start"] for item in items) == [1000, 1500]
    for item in items:
        assert item["speaker"] == segments[0]["speaker"]
        assert item["text"] == segments[0]["text"]
        assert "unknown_field" not in item
    assert len(run(fresh, "search", "standup")["hits"]) == 1


def check_inconsistent_sources(root):
    live, alternate = root / "configured", root / "override"
    for home in (live, alternate):
        run(home, "init")
        folder = home / "input"
        folder.mkdir()
        (folder / "same.txt").write_text("Synthetic " + home.name)
        run(home, "sync", "--source", "export-file", "--source-dir", str(folder))

    other, = alternate.rglob("exportcrawl.db")
    run(live, "index", "--export-file-db", str(other))
    assert run(live, "search", "override")["hits"]
    run(live, "backup", fail=True)
    assert not run(live, "backup", "list")

    run(live, "index")
    # A sync after indexing legitimately moves the indexed version to history.
    (live / "input/same.txt").write_text("Synthetic revised")
    run(live, "sync", "--source", "export-file", "--source-dir", str(live / "input"))
    assert coverage(live)["export-file"]["index"]["stale"] == 1
    good = run(live, "backup")
    recovered = root / "recovered"
    run(recovered, "restore", "--repo", good["repo"], "--key", good["key"])
    assert run(recovered, "search", "configured")["hits"]
    run(recovered, "index", "--reuse-calendar")
    assert run(recovered, "search", "revised")["hits"]
    db, = live.rglob("exportcrawl.db")
    with sqlite3.connect(db) as conn:
        conn.execute("update originals set content=?", (b"incorrect synthetic bytes",))
    conn.close()
    run(live, "backup", fail=True)
    assert coverage(live)["export-file"]["local"]["originals"]["invalid"] == 2
    assert run(live, "backup", "list") == [good["snapshot"]]
    run(live, "backup", "verify")


def check_linked_export(root):
    source = root / "linked-exports"
    source.mkdir()
    target = root / "synthetic.txt"
    target.write_bytes(b"Synthetic linked notes.\n")
    link = source / "notes.txt"
    link.symlink_to(target)
    os.utime(target, (1700000000, 1700000000))
    os.utime(link, (1750000000, 1750000000), follow_symlinks=False)
    (source / "nested").mkdir()
    if hasattr(os, "mkfifo"):
        os.mkfifo(source / "pipe.txt")
        (source / "linked-pipe.txt").symlink_to("pipe.txt")
    home = root / "linked-home"
    run(home, "sync", "--source", "export-file", "--source-dir", str(source))
    local = coverage(home)["export-file"]["local"]
    assert local["last_sync"]["listed"] == len(list(source.iterdir()))
    assert local["last_sync"]["captured"] == 1
    assert local["originals"]["verified_bytes"] == len(target.read_bytes())
    assert rows(home, "exportcrawl.db", "originals")[0][1] == "2025-06-15T15:06:40Z"


with tempfile.TemporaryDirectory() as work:
    check_linked_export(Path(work))
    check_inconsistent_sources(Path(work))
    check(Path(work))
    check_segment_edits(Path(work))
    check_all_sources(Path(work))
print("Encrypted recovery, revision history and corruption checks passed")
