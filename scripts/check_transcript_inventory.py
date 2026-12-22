"""Preserved data must remain recoverable after the provider stops listing it."""
from pathlib import Path
import json
import os
import sqlite3
import subprocess
import sys
import tempfile


def run(home, *args, fail=False):
    p = subprocess.run([sys.argv[1], "--json", *args], env={"HOME": str(home), "PATH": os.environ["PATH"]},
                       capture_output=True, text=True, timeout=60)
    assert (p.returncode != 0) == fail, (args, p.returncode, p.stderr)
    return json.loads(p.stdout).get("result")


def check(root):
    live, src = root / "initial", root / "input"
    live.mkdir()
    src.mkdir()
    run(live, "init")
    sync = ("sync", "--source", "export-file", "--source-dir", str(src))
    note = src / "note.txt"
    note.write_text("Synthetic first revision")
    retained = src / "prior.txt"
    retained.write_text("Retained meeting")
    run(live, *sync)
    retained.unlink()
    note.write_text("Synthetic second revision")
    run(live, *sync)
    snapshot = run(live, "backup")
    failures = []
    cases = {
        "original": "delete from originals where cast(content as text)='Synthetic first revision'",
        "revision": "delete from artifact_revisions",
        "retained": "delete from artifacts where normalized_text='Retained meeting'",
    }
    db, = live.rglob("exportcrawl.db")
    with sqlite3.connect(db) as conn:
        tracked = conn.execute("select 1 from sqlite_schema where name='transcript_inventory'").fetchone()
    conn.close()
    if tracked:
        cases["receipt"] = "delete from transcript_inventory where category='revision'"
        cases["inventory"] = "drop table transcript_inventory"
    for case, sql in cases.items():
        fresh = root / case
        fresh.mkdir()
        run(fresh, "restore", "--repo", snapshot["repo"], "--key", snapshot["key"])
        db, = fresh.rglob("exportcrawl.db")
        with sqlite3.connect(db) as conn:
            changed = conn.execute(sql).rowcount
            assert case == "inventory" or changed == 1
        conn.close()
        try:
            run(fresh, "backup", fail=True)
        except AssertionError:
            failures.append(case)
            continue
        assert run(fresh, "backup", "list") == []
        out = root / ("out-" + case)
        run(fresh, "backup", "export", "--source", "export-file", "--out", str(out), fail=True)
        assert not out.exists()
        report = run(fresh, "status", "--coverage")
        local = next(p["local"] for p in report["providers"] if p["source"] == "export-file")
        assert local["inventory"]["missing"] > 0
        run(fresh, *sync, fail=True)
        run(fresh, "backup", fail=True)
    assert not failures, ("backup accepted deleted data", failures)
    assert tracked
    # A previous binary records a successful sync without the inventory field.
    run(live, *sync)
    with sqlite3.connect(next(live.rglob("exportcrawl.db"))) as conn:
        conn.execute("update sync_runs set detail=json_remove(detail, '$.inventory_rows') "
                     "where id=(select max(id) from sync_runs)")
    conn.close()
    run(live, "backup")
    run(live, *sync)
    with sqlite3.connect(next(live.rglob("exportcrawl.db"))) as conn:
        conn.execute("update sync_runs set detail=json_remove(detail, '$.inventory_rows') "
                     "where id=(select max(id) from sync_runs)")
        conn.execute("delete from transcript_inventory where category='revision'")
    conn.close()
    run(live, "backup", fail=True)
    run(live, *sync, fail=True)
    with sqlite3.connect(next(live.rglob("exportcrawl.db"))) as conn:
        conn.execute("drop table transcript_inventory")
        conn.execute("update sync_runs set detail=json_remove(detail, '$.inventory_rows')")
    conn.close()
    def inventory():
        report = run(live, "status", "--coverage")
        return next(p["local"]["inventory"] for p in report["providers"] if p["source"] == "export-file")
    assert inventory() is None
    run(live, "backup")
    run(live, *sync)
    assert inventory()["missing"] == 0 and inventory()["expected"] > 0
    run(live, "backup")


with tempfile.TemporaryDirectory() as work:
    check(Path(work).resolve())
print("Transcript inventory detected loss of originals, revisions and retained records")
