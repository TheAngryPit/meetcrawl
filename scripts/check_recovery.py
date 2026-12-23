"""Exercise the packaged CLI against synthetic sources and a fresh home."""
from meeting_exports import meeting_exports
from check_granola_mcp import mcp_call, synthetic_client
import base64
import hashlib
import json
import shutil
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile


def run(home, *args, fail=False, extra_env=None):
    home.mkdir(exist_ok=True)
    proc = subprocess.run(
        [sys.argv[1], "--json", *args],
        env={"HOME": str(home), "PATH": os.environ["PATH"], **(extra_env or {})},
        text=True, capture_output=True, check=False,
    )
    assert (proc.returncode != 0) == fail, (args, proc.stderr)
    if not fail:
        return json.loads(proc.stdout)["result"]
    if args[:2] == ("backup", "export") or "--files" in args:
        assert json.loads(proc.stdout)["ok"] is False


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


def check_provider_boundaries(root):
    home = root / "boundary"
    run(home, "init")
    for args in (["--fixture"], ["--fixture="], ["--fixture", "  "], ["--fixture", "--files"],
                 ["--files", "--fixture=synthetic", "--fixture="],
                 ["--files", "-fixture="], ["-fixture=synthetic"],
                 ["--files", "--fixture=synthetic", "-fixture="],
                 ["--files", "--source", "--fixture=DIR", "--source", "otter"],
                 ["--config", "--fixture=DIR", "--files"]):
        proc = subprocess.run(
            [sys.argv[1], "--json", "sync", "--source", "otter", *args],
            env={"HOME": str(home), "PATH": os.environ["PATH"]},
            text=True, capture_output=True, check=False)
        error = json.loads(proc.stdout)["error"]
        assert proc.returncode and error in {"--fixture requires a value", "unknown or repeated sync option"}, proc
    fixtures = Path(__file__).resolve().parents[1] / "testdata/fixtures/otter/supported"
    linked = shutil.copytree(fixtures, root / "linked-otter")
    audio = linked / "audio-synthetic1.mp3"
    outside = audio.rename(root / "outside.mp3")
    audio.symlink_to(outside)
    run(home, "sync", "--source", "otter", "--files", "--fixture", str(linked), fail=True)
    assert not rows(home, "ottercrawl.db", "file_chunks")
    cfg = root / "collision.toml"
    cfg.write_text(f'version = 1\ndb_path = "{root}/index.db"\npocketcrawl_db = "{root}/zoomcrawl.db"\n')
    run(home, "--config", str(cfg), "status", "--coverage", fail=True)
    run(home, "index", "--pocket-db", str(next(home.rglob("ottercrawl.db"))), fail=True)


def check_all_sources(root):
    live, fresh = root / "all", root / "offline"
    fixtures = Path(__file__).resolve().parents[1] / "testdata" / "fixtures"
    run(live, "init")
    empty = coverage(live)
    assert all(p["local"] is None for p in empty.values())
    media = {"gmeet","grain","tldv","circleback","fireflies","export-file","zoom","teams","otter","fathom","pocket","openwhispr","krisp","granola"}
    for name,row in empty.items():
        scan = row["file_scan"]
        assert scan["state"] == ("unknown" if name in media else "unsupported")
        assert scan["reason"]
    run(live, "sync", "--source", "openwhispr", "--source-db",
        str(fixtures / "openwhispr/supported/transcriptions.db"))
    for source in ("gmeet", "export-file", "grain", "granola", "fireflies",
                   "fathom", "krisp", "circleback", "tldv", "pocket", "zoom", "teams", "otter"):
        folder = "gdrive" if source == "gmeet" else source
        run(live, "sync", "--source", source, "--fixture", str(fixtures / folder / "supported"))
    client = root / "client"
    client.mkdir()
    env = synthetic_client(client)
    (client / "mode").write_text("first")
    assert run(live, "sync", "--source", "granola-mcp", extra_env=env)["capture"]["captured"] == 2
    imports = meeting_exports(root)
    for name, folder in imports.items():
        cmd = ("sync", "--source", name)
        run(live, *cmd, fail=True)
        run(live, *cmd, "--files", "--source-dir", folder, fail=True)
        run(live, *cmd, "--fixture", folder, fail=True)
        originals = {p: p.read_bytes() for p in folder.rglob("*") if p.is_file()}
        for _ in range(2):
            assert run(live, *cmd, "--source-dir", folder)["capture"]["captured"] == 1
        assert {p: p.read_bytes() for p in folder.rglob("*") if p.is_file()} == originals
    bad = imports["foresight"] / "bad.md"
    bad.write_bytes(b"\xff")
    run(live, "sync", "--source", "foresight", "--source-dir", imports["foresight"], fail=True)
    bad.unlink()
    bad.symlink_to("meeting_notes.md")
    run(live, "sync", "--source", "foresight", "--source-dir", imports["foresight"], fail=True)
    teams = json.loads((fixtures / "teams/supported/meetings.json").read_text())
    recordings = {
        "pocket": next((fixtures / "pocket/supported").glob("audio-*.mp3")).read_bytes(),
        "fathom": base64.b64decode((fixtures / "fathom/supported/recording.mp4.b64").read_bytes()),
        "zoom": base64.b64decode((fixtures / "zoom/supported/recording.mp4.b64").read_bytes()),
        "teams": base64.b64decode(teams["meetings"]["synthetic-meeting"]["recordings"][0]["data"]),
        "otter": (fixtures / "otter/supported/audio-synthetic1.mp3").read_bytes(),
    }
    for name in recordings:
        for attempt in range(2):
            scan = run(live, "sync", "--source", name, "--files",
                       "--fixture", str(fixtures / name / "supported"))
            assert scan["captured"] == 1 and scan["unchanged"] == attempt, scan
            assert scan["unavailable"] == int(name == "otter")
    for name in ("openwhispr", "granola", "krisp"):
        folder = root / (name + "-media")
        folder.mkdir()
        recordings[name] = b"%PDF-1.7\nsynthetic " + name.encode() + b"\n%%EOF\n"
        filename = "agenda.pdf"
        if name == "openwhispr":
            filename = "OpenWhispr-synthetic.webm"
            recordings[name] = bytes.fromhex("1a45dfa38b4282847765626d18538067") + b"synthetic"
        (folder / filename).write_bytes(recordings[name])
        args = ("sync", "--source", name, "--files")
        run(live, *args, fail=True)
        for attempt in range(2):
            scan = run(live, *args, "--source-dir", folder)
            assert scan["captured"] == 1 and scan["unchanged"] == attempt, scan
    run(live, "index", "--calendar-fixture", str(fixtures / "calendar/synthetic"))
    info = run(live, "backup")
    run(fresh, "restore", "--repo", info["repo"], "--key", info["key"])
    report = coverage(live)
    assert len(report) == 18 and report == coverage(fresh)
    assert sum(p["local"]["artifacts"] for p in report.values()) == 26
    assert sum(p["local"]["originals"]["rows"] for p in report.values()) == 25
    for name, row in report.items():
        state = "not_scanned" if name in media else "unsupported"
        if name in recordings:
            state = "partial" if name == "otter" else "complete"
        assert row["file_scan"]["state"] == state, row
        local = row["local"]
        assert local["records"] == {"openwhispr": 1, "gmeet": 2, "granola-mcp": 2, "export-file": 4}.get(name, 1)
        assert local["records"] == local["last_sync"]["captured"]
        skipped = int(name in ("otter", "openclaw"))
        assert local["last_sync"]["listed"] == local["records"] + skipped
        assert local["last_sync"]["no_transcript"] == skipped
        assert row["index"]["matched"] == local["artifacts"] and not row["index"]["stale"]
        assert not local["originals"]["invalid"] and not local["originals"]["missing"]
    databases = list(live.rglob("*.db"))
    assert len(databases) == len(report) + 2
    archived = []
    prefixes = {"whisp": "openwhispr", "export": "export-file", "fireflyes": "fireflies"}
    for db in databases:
        if db.name == "meetcrawl.db":
            continue
        tables = ["read_log"] if db.name == "reads.db" else ["artifacts", "artifact_revisions"]
        if db.name != "reads.db":
            tables.append("originals")
            with sqlite3.connect(db.as_uri() + "?mode=ro", uri=True) as conn:
                originals = conn.execute("select content, content_hash, source_id, source_revision from originals").fetchall()
                assert originals, db.name
                for data, digest, source_id, revision in originals:
                    assert hashlib.sha256(data).hexdigest() == digest, db.name
                    prefix = db.name.removesuffix("crawl.db")
                    archived.append((prefixes.get(prefix, prefix), source_id, revision, digest))
        for table in tables:
            assert rows(fresh, db.name, table) == rows(live, db.name, table), (db.name, table)
    exported = []
    for name, row in report.items():
        target = root.resolve() / (name + "-export")
        run(fresh, "backup", "export", "--source", name, "--out", target)
        entries = json.loads((target / "manifest.json").read_text())
        originals = [entry for entry in entries if entry["kind"] == "original"]
        assert len(originals) == row["local"]["originals"]["rows"], name
        for entry in entries:
            data = (target / entry["file"]).read_bytes()
            assert hashlib.sha256(data).hexdigest() == entry["sha256"], name
            if entry["kind"] == "original":
                exported.append((name, entry["source_id"], entry["source_revision"], entry["sha256"]))
        if name in recordings:
            assert [(target / e["file"]).read_bytes() for e in entries].count(recordings[name]) == 1, name
    assert sorted(archived) == sorted(exported)
    assert run(fresh, "search", "Granolasynth")["hits"]
    for name in imports:
        assert run(fresh, "search", name.split("-")[0] + "synthetic")["hits"]
        target = root.resolve() / (name + "-export")
        entry, = json.loads((target / "manifest.json").read_text())
        content = (target / entry["file"]).read_bytes()
        if name == "openclaw":
            files = json.loads(content)["files"]
            assert {k: base64.b64decode(v) for k, v in files.items()} == {p.name: p.read_bytes() for p in imports[name].rglob("session/*") if p.is_file()}
        elif name == "foresight":
            assert content == (imports[name] / "meeting_notes.md").read_bytes()
        else:
            assert json.loads(content) == json.loads((imports[name] / "chatgpt-meetings.json").read_text())["notes"][0]
    for name in ("zoom", "teams", "otter"):
        assert run(fresh, "search", name + "synthetic")["hits"]
        target = root.resolve() / (name + "-export")
        entries = json.loads((target / "manifest.json").read_text())
        assert len(entries) == 2, entries
        for entry in entries:
            data = (target / entry["file"]).read_bytes()
            if entry["kind"] == "recording":
                assert data == recordings[name]
            else:
                assert (name + "synthetic").encode() in data
        assert sum(e["kind"] == "recording" for e in entries) == 1
        before = rows(fresh, name + "crawl.db", "originals")
        failed = subprocess.run(
            [sys.argv[1], "--json", "sync", "--source", name,
             "--fixture", str(fixtures / name / "unsupported")],
            env={"HOME": str(fresh), "PATH": os.environ["PATH"]},
            text=True, capture_output=True, check=False)
        assert failed.returncode and json.loads(failed.stdout)["error"] == "unsupported_schema", failed
        assert rows(fresh, name + "crawl.db", "originals") == before
    run(fresh, "index", "--reuse-calendar")
    for table in ("meetings", "meeting_contents", "content_sources", "meeting_fidelities"):
        assert rows(fresh, "meetcrawl.db", table) == rows(live, "meetcrawl.db", table)

    def visible():
        env = {"HOME": str(fresh), "PATH": os.environ["PATH"]}
        return mcp_call(sys.argv[1], env, "list_meetings", {"limit": 50.0})["meetings"] or []

    expected = len(rows(fresh, "meetcrawl.db", "meetings"))
    assert len(visible()) == expected > 0
    rules = ['{source="' + ("gmeet-gemini" if name == "gmeet" else name) + '", class="restricted"}'
             for name in report]
    restored, = fresh.rglob("meetcrawl/config.toml")
    restored.write_text(restored.read_text().replace("rules = []", "rules = [" + ", ".join(rules) + "]"))
    run(fresh, "index", "--reuse-calendar")
    assert not visible()
    assert len(rows(fresh, "meetcrawl.db", "meetings")) == expected
    print(f"Restored {len(report)} sources, {len(exported)} originals and {expected} meetings. Restricted MCP list empty.")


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


def check_file_metadata(root):
    live, src = root / "metadata", root / "metadata-source"
    src.mkdir()
    run(live, "init")
    for name in ("first.pdf", "second.pdf"):
        (src / name).write_bytes(b"%PDF-1.6\nsynthetic attachment\n%%EOF\n")
    sync = ("sync", "--source", "export-file", "--files", "--source-dir", str(src))
    run(live, *sync)
    snap = run(live, "backup")
    failures = []
    for field, value in (("name", "different.pdf"), ("kind", "recording"),
                         ("content_type", "video/mp4"), ("captured_at", "2020-02-01T00:00:00Z")):
        home = root / ("damaged-" + field)
        run(home, "restore", "--repo", snap["repo"], "--key", snap["key"])
        db, = home.rglob("exportcrawl.db")
        with sqlite3.connect(db) as conn:
            assert conn.execute(f"update file_captures set {field}=? where name='first.pdf'", (value,)).rowcount == 1
        conn.close()
        try:
            run(home, "backup", fail=True)
        except AssertionError:
            failures.append(field)
            continue
        assert run(home, "backup", "list") == []
        assert coverage(home)["export-file"]["archive_state"] == "unreadable"
        dest = home / "export"
        run(home, "backup", "export", "--source", "export-file", "--out", str(dest), fail=True)
        assert not dest.exists()
        run(home, *sync, fail=True)
        run(home, "backup", fail=True)
    assert not failures, ("backup accepted changed file metadata", failures)
    stats = coverage(live)["export-file"]["local"]["files"]
    assert stats["objects"] == 1 and stats["metadata_verified"] == stats["captures"] == 2


def check_file_capture(root):
    import wave

    root = root.resolve()
    live, fresh, src = root / "files", root / "files-restored", root / "files-input"
    src.mkdir()
    with wave.open(str(src / "synthetic.wav"), "wb") as w:
        w.setparams((1, 2, 16000, 0, "NONE", "not compressed"))
        w.writeframes(b"\x00\x01" * (4 << 20))
    doc = src / "private-name.pdf"
    doc.write_bytes(b"%PDF-1.6\nsynthetic attachment\n%%EOF\n")
    (src / "link.pdf").symlink_to(doc)
    (src / "folder").mkdir()
    (src / "credentials.txt").write_text("never-copy-this-synthetic-marker")
    before = {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in src.iterdir()
              if p.suffix in (".pdf", ".wav") and not p.is_symlink()}
    cmd = ["sync", "--source", "export-file", "--files", "--source-dir", str(src)]
    src.chmod(0o555)
    try:
        for i in range(2):
            r = run(live, *cmd)
            assert r["captured"] == 2 and r["unchanged"] == i * 2 and r["unsupported"] == 3, r
            assert not any(name in json.dumps(r) for name in before)
    finally:
        src.chmod(0o755)
    assert all(hashlib.sha256((src / n).read_bytes()).hexdigest() == digest for n, digest in before.items())
    first = run(live, "backup")
    restored = root / "only-media"
    run(restored, "restore", "--repo", first["repo"], "--key", first["key"])
    row = coverage(restored)["export-file"]
    assert row["file_scan"]["state"] == "complete"
    local = row["local"]
    assert local["records"] == 0 and local["files"]["objects"] == 2
    assert local["files"]["verified_bytes"] == sum((src / n).stat().st_size for n in before)
    assert "private-name" not in json.dumps(local)
    db, = restored.rglob("exportcrawl.db")
    with sqlite3.connect(db) as conn:
        for table in ("file_chunks", "file_captures", "file_objects"):
            conn.execute(f"delete from {table}")
    conn.close()
    run(restored, "backup", fail=True)
    assert coverage(restored)["export-file"]["archive_state"] == "unreadable"
    with sqlite3.connect(db) as conn:
        for table in ("file_chunks", "file_captures", "file_objects", "file_runs"):
            conn.execute(f"drop table {table}")
    conn.close()
    run(restored, "backup", fail=True)
    assert coverage(restored)["export-file"]["archive_state"] == "unreadable"
    stamp = doc.stat().st_mtime_ns
    doc.write_bytes(b"%PDF-1.6\nupdated attachment\n%%EOF\n")
    os.utime(doc, ns=(stamp, stamp))
    invalid = src / "invalid.pdf"
    invalid.write_bytes(b"synthetic text, not a document")
    run(live, *cmd, fail=True)
    row = coverage(live)["export-file"]
    assert row["file_scan"]["state"] == "failed"
    stats = row["local"]["files"]
    assert stats["last_sync"]["invalid"] == 1 and stats["last_sync"]["state"] == "failed", stats
    assert stats["observed_captures"] == 2 and stats["retained_captures"] == 1, stats
    assert stats["objects"] == 3 and stats["captures"] == 3, stats
    transcript = root / "single-transcript"
    transcript.mkdir()
    (transcript / "sample.txt").write_bytes(b"Complete synthetic original.\r\n")
    run(live, "sync", "--source", "export-file", "--source-dir", str(transcript))
    run(live, "index")
    info = run(live, "backup")
    run(fresh, "restore", "--repo", info["repo"], "--key", info["key"])
    run(fresh, "index")
    assert run(fresh, "search", "synthetic")["hits"]
    assert not run(fresh, "search", "attachment")["hits"]
    destination = root / "owner-export"
    export = ["backup", "export", "--source", "export-file", "--out", str(destination)]
    assert run(fresh, *export) == {"files": 4}
    run(fresh, *export, fail=True)
    manifest = json.loads((destination / "manifest.json").read_text())
    assert len(manifest) == 4 and len(list(destination.iterdir())) == 5
    assert destination.stat().st_mode & 0o777 == 0o700
    assert all(p.stat().st_mode & 0o777 == 0o600 for p in destination.iterdir())
    expected = set(before.values()) | {hashlib.sha256(p.read_bytes()).hexdigest()
                                       for p in (doc, transcript / "sample.txt")}
    assert {m["sha256"] for m in manifest} == expected
    for m in manifest:
        assert Path(m["file"]).name == m["file"]
        data = (destination / m["file"]).read_bytes()
        assert len(data) == m["size"] and hashlib.sha256(data).hexdigest() == m["sha256"]
    db, = live.rglob("exportcrawl.db")
    assert b"never-copy-this-synthetic-marker" not in db.read_bytes()
    with sqlite3.connect(db) as conn:
        conn.execute("update file_chunks set data=zeroblob(length(data)) where ordinal=1")
    conn.close()
    assert coverage(live)["export-file"]["local"]["files"]["invalid"] == 1
    run(live, "backup", fail=True)
    assert len(run(live, "backup", "list")) == 2
    damaged = root / "damaged-export"
    run(live, *export[:-1], str(damaged), fail=True)
    assert not damaged.exists()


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
    check_file_metadata(Path(work))
    check_file_capture(Path(work))
    check_linked_export(Path(work))
    check_inconsistent_sources(Path(work))
    check(Path(work))
    check_segment_edits(Path(work))
    check_provider_boundaries(Path(work))
    check_all_sources(Path(work))
print("Encrypted recovery, revision history and corruption checks passed")
