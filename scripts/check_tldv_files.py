from pathlib import Path
import sys
import tempfile
from check_drive_files import build_fixture, command, recover

def check(root, production):
    binary = build_fixture(root, "internal/material/offline_tldv.go", "testdata/fixtures/tldv/transport.go")
    home = root / "capture"
    for mode, unchanged in (("normal", 0), ("normal", 1), ("edit", 0)):
        result = command(binary, home, "sync", "--source", "tldv", "--files", scenario=mode)
        assert result["captured"] == 1 and result["unchanged"] == unchanged, result
    history = command(binary, root / "history", "sync", "--source", "tldv", "--files",
                      scenario="history")
    assert history["listed"] == 10001 and history["captured"] == 1 and history["missing"] == 10000
    for mode in ("failure", "unsafe", "missing", "duplicate"):
        result = command(binary, home, "sync", "--source", "tldv", "--files", scenario=mode, fail=True)
        assert result.get("failed", 0) or result.get("listing_failed"), result
    recover(production, home, root / "restored", root, "tldv")
    print("Synthetic tl;dv signed download and encrypted recovery passed")

if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve(), Path(sys.argv[1]).resolve())
