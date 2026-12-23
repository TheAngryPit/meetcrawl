"""Run one backup check, or emit a macOS LaunchAgent for the same check."""
import argparse
import fcntl
import os
from pathlib import Path
import plistlib
import subprocess
import sys


def absolute(value):
    if not Path(value).is_absolute():
        raise argparse.ArgumentTypeError("use an absolute path")
    return value


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("action", choices=["run", "plist"])
    parser.add_argument("--binary", required=True, type=absolute)
    parser.add_argument("--replica-dir", required=True, type=absolute)
    parser.add_argument("--max-snapshots", type=int, default=30)
    args = parser.parse_args()
    if args.max_snapshots <= 0:
        parser.error("use a positive snapshot limit")
    if args.action == "plist":
        plistlib.dump({
            "Label": "io.meetcrawl.backup",
            "ProgramArguments": [sys.executable, str(Path(__file__).resolve()), "run",
                                 "--binary", args.binary, "--replica-dir", args.replica_dir,
                                 "--max-snapshots", str(args.max_snapshots)],
            "RunAtLoad": True,
            "StartInterval": 3600,
            "ProcessType": "Background",
        }, sys.stdout.buffer)
        return 0
    os.umask(0o077)
    binary = [args.binary, "--json"]
    with open(__file__, "rb") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            sys.exit("another backup check is running")
        return subprocess.run([*binary, "backup", "--if-due", "24h",
                               "--max-snapshots", str(args.max_snapshots),
                               "--replica-dir", args.replica_dir]).returncode


if __name__ == "__main__":
    sys.exit(main())
