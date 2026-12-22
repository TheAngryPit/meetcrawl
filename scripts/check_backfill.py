"""Exercise interrupted Grain backfill using only synthetic HTTP responses."""
import json
import os
import sqlite3
from pathlib import Path
import subprocess
import tempfile


def check(root):
    repo = Path(__file__).resolve().parents[1]
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        str(repo / "internal/material/offline_backfill.go"):
            str(repo / "testdata/fixtures/grain/backfill.go")
    }}))
    binary = root / "meetcrawl"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary),
                    "./cmd/meetcrawl"], cwd=repo, check=True)

    def run(home, *args, scenario="", fail=False):
        home.mkdir(exist_ok=True)
        env = {"HOME": str(home), "PATH": os.environ["PATH"], "BACKFILL_SCENARIO": scenario}
        p = subprocess.run([binary, "--json", *args], env=env, text=True,
                           capture_output=True, timeout=60)
        assert "synthetic-grain-marker" not in p.stdout + p.stderr
        assert (p.returncode != 0) == fail, (args, p.stdout, p.stderr)
        envelope = json.loads(p.stdout)
        assert envelope["ok"] != fail
        return envelope.get("result")

    home, fresh = root / "initial", root / "restored"
    run(home, "init")
    sync = ("sync", "--source", "grain", "--backfill")
    for args in (("sync","--source","all","--backfill"), ("sync","--source","gmeet","--backfill"),
                 (*sync,"--fixture","ignored"), (*sync,"--backfill"), (*sync,"--files")):
        run(home, *args, fail=True)
    run(home, *sync, scenario="failure", fail=True)
    def pending(where):
        return next(x["local"]["pending_transcripts"] for x in
                    run(where, "status", "--coverage")["providers"] if x["source"] == "grain")
    assert pending(home) == 1
    snapshot = run(home, "backup")
    damaged = root / "damaged"
    run(damaged, "restore", "--repo", snapshot["repo"], "--key", snapshot["key"])
    db, = damaged.rglob("graincrawl.db")
    with sqlite3.connect(db) as conn:
        conn.execute("delete from originals")
    with sqlite3.connect(db) as conn:
        conn.execute("pragma wal_checkpoint(truncate)")
    run(damaged, "backup", fail=True)
    run(damaged, *sync, scenario="retry", fail=True)
    run(home, *sync, scenario="changed")
    run(home, "index")
    assert run(home,"search","changedword")["hits"]
    run(fresh, "restore", "--repo", snapshot["repo"], "--key", snapshot["key"])
    assert pending(fresh) == 1
    run(fresh, *sync, scenario="retry")
    assert pending(fresh) == 0
    run(fresh, "index")
    assert run(fresh, "search", "firstword")["hits"]
    assert run(fresh, "search", "secondword")["hits"]
    run(fresh, *sync, scenario="complete")
    run(fresh, "index")
    assert run(fresh,"search","completeword")["hits"]
    run(fresh, "sync", "--source", "grain", scenario="ordinary")
    run(fresh, "index")
    assert run(fresh,"search","ordinaryword")["hits"]
    print("Interrupted Grain backfill resumed after encrypted restore")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
