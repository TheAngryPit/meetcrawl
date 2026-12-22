"""Exercise live clients through a synthetic transport without credentials."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

repo = Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory() as work:
    root = Path(work)
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        str(repo / "internal/secret/offline_pagination.go"):
            str(repo / "testdata/fixtures/pagination/transport.go")}}))
    binary = root / "meetcrawl"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary),
                    "./cmd/meetcrawl"], cwd=repo, check=True)
    env = {"HOME": str(root), "PATH": os.environ["PATH"]}
    subprocess.run([binary, "init"], env=env, check=True, capture_output=True)
    for mode in ("positive", "missing", "repeat", "http", "graphql"):
        env["PAGINATION_SCENARIO"] = mode
        source = "fireflies" if mode == "graphql" else "krisp"
        result = subprocess.run([binary, "--json", "sync", "--source", source], env=env,
                                capture_output=True, text=True, timeout=30)
        assert (result.returncode == 0) == (mode == "positive"), (mode, result.stdout, result.stderr)
        assert all(x not in result.stdout + result.stderr for x in
                   ("synthetic-token", "private-cursor-marker", "panic:")), mode
        if mode == "positive":
            assert json.loads(result.stdout)["result"]["artifacts"] == 2
print("Synthetic pagination, errors and redaction passed")
