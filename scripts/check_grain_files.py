"""Exercise the Grain client through an offline transport and restore with the normal CLI."""
from pathlib import Path
import sys
import tempfile

from check_drive_files import build_fixture, command, recover


def check(root, production):
    binary = build_fixture(root, "internal/material/offline_grain.go",
                           "testdata/fixtures/grain/transport.go")
    home = root / "capture"
    sync = ("sync", "--source", "grain", "--files")
    for mode, repeats in (("direct", 0), ("redirect", 1), ("edit", 0)):
        result = command(binary, home, *sync, scenario=mode)
        assert result["state"] == "partial" and result["listed"] == 2, result
        assert result["captured"] == result["missing"] == 1 and result["unchanged"] == repeats
    for mode in ("bad", "unsafe", "hop", "partial"):
        result = command(binary, home, *sync, scenario=mode, fail=True)
        assert result["captured"] == 0 and result["failed"] + result["invalid"] == 1
    for mode in ("loop", "malformed"):
        result = command(binary, home, *sync, scenario=mode, fail=True)
        assert result["listing_failed"] and result["captured"] == int(mode == "loop"), result
    recover(production, home, root / "restored", root, "grain")
    print("Synthetic Grain capture, redirects and offline recovery passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve(), Path(sys.argv[1]).resolve())
