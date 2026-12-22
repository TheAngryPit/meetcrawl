"""Prove continuation failures never replace a complete Granola transcript."""
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile


def check(root):
    repo = Path(__file__).resolve().parents[1]
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        str(repo / "internal/granola/api/offline.go"):
            str(repo / "testdata/fixtures/granola/transport.go")
    }}))
    binary = root / "meetcrawl"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary),
                    "./cmd/meetcrawl"], cwd=repo, check=True)
    env = {"HOME": str(root), "PATH": os.environ["PATH"]}
    subprocess.run([binary, "init"], env=env, check=True, capture_output=True)
    scenarios = ["positive", "http"] + [
        f"{endpoint}-{error}" for endpoint in ("list", "transcript")
        for error in ("missing", "repeat", "array", "state")
    ]
    for scenario in scenarios:
        env["GRANOLA_SCENARIO"] = scenario
        result = subprocess.run([binary, "--json", "sync", "--source", "granola"],
                                env=env, text=True, capture_output=True, timeout=30)
        for marker in ("synthetic-key", "private-cursor-marker", "panic:"):
            assert marker not in result.stdout + result.stderr, scenario
        assert (result.returncode == 0) == (scenario == "positive"), scenario
        assert json.loads(result.stdout)["ok"] == (scenario == "positive"), scenario
        db, = root.rglob("granolacrawl.db")
        with sqlite3.connect(db.as_uri() + "?mode=ro", uri=True) as conn:
            rows = conn.execute("select normalized_text from artifacts").fetchall()
            assert len(rows) == 1 and "secondpage" in rows[0][0], scenario
    print("Granola preserved the complete transcript across pagination failures")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
