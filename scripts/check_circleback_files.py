from pathlib import Path
import sys
import tempfile
from check_drive_files import build_fixture, command, recover

def check(root, production):
    binary = build_fixture(root, "internal/material/offline_circleback.go", "testdata/fixtures/circleback/transport.go")
    home = root / "capture"
    for mode, unchanged in (("paged", 0), ("normal", 1), ("edit", 0)):
        result = command(binary, home, "sync", "--source", "circleback", "--files", scenario=mode)
        assert result["captured"] == 1 and result["unavailable"] == 1 and result["unchanged"] == unchanged, result
    for mode in ("fail", "loop", "invalid", "broken"):
        result = command(binary, home, "sync", "--source", "circleback", "--files", scenario=mode, fail=True)
        assert result.get("failed", 0) or result.get("listing_failed"), result
    recover(production, home, root / "restored", root, "circleback")
    print("Synthetic Circleback signed download and encrypted recovery passed")

if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve(), Path(sys.argv[1]).resolve())
