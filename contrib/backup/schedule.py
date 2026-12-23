"""Run one backup check, or emit a macOS LaunchAgent for the same check."""
import argparse
import fcntl
import json
import os
from pathlib import Path
import plistlib
import shutil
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
    parser.add_argument("--cloud", choices=["pocket", "fathom", "granola", "krisp"], action="append", default=[])
    parser.add_argument("--granola-mcp-config", type=absolute)
    parser.add_argument("--granola-private", action="store_true")
    imports = ("openclaw", "foresight", "chatgpt-meetings")
    local = ("openwhispr", "krisp", "granola", *imports)
    for name in local:
        parser.add_argument("--" + name + "-dir", type=absolute)
    args = parser.parse_args()
    sources = []
    options = []
    for name in local:
        folder = getattr(args, name.replace("-", "_") + "_dir")
        if folder:
            sources.append((name, ["--source-dir", folder]))
            options.extend(["--" + name + "-dir", folder])
    for name in dict.fromkeys(args.cloud):
        flags = ["--cloud"] if name in ("krisp", "granola") else []
        if name == "granola" and args.granola_private:
            flags.append("--include-private")
            options.append("--granola-private")
        sources.append((name, flags))
        options.extend(["--cloud", name])
    if args.granola_mcp_config:
        sources.append(("granola-mcp", []))
        options.extend(["--granola-mcp-config", args.granola_mcp_config])
    if args.granola_private and "granola" not in args.cloud:
        parser.error("--granola-private requires --cloud granola")
    if args.max_snapshots <= 0:
        parser.error("use a positive snapshot limit")
    if args.action == "plist":
        extra = {}
        if args.granola_mcp_config:
            tools = [shutil.which(tool) for tool in ("mcporter", "node")]
            if not all(path and Path(path).is_absolute() for path in tools):
                parser.error("mcporter and node must be on an absolute PATH")
            dirs = [str(Path(path).parent) for path in tools]
            extra["EnvironmentVariables"] = {"PATH": os.pathsep.join([*dirs, "/usr/bin", "/bin"])}
            if os.environ.get("XDG_DATA_HOME"):
                if not Path(os.environ["XDG_DATA_HOME"]).is_absolute():
                    parser.error("XDG_DATA_HOME must be absolute")
                extra["EnvironmentVariables"]["XDG_DATA_HOME"] = os.environ["XDG_DATA_HOME"]
        plistlib.dump({
            **extra,
            "Label": "io.meetcrawl.backup",
            "ProgramArguments": [sys.executable, str(Path(__file__).resolve()), "run",
                                 "--binary", args.binary, "--replica-dir", args.replica_dir,
                                 "--max-snapshots", str(args.max_snapshots), *options],
            "RunAtLoad": True,
            "StartInterval": 86400 if sources else 3600,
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
        failed = False
        for name, flags in sources:
            try:
                mode = [] if name in imports or name == "granola-mcp" else ["--files"]
                env = None
                if name == "granola-mcp":
                    env = dict(os.environ, GRANOLA_MCP_CONFIG=args.granola_mcp_config)
                scan = subprocess.run([*binary, "sync", "--source", name, *mode, *flags],
                                      capture_output=True, timeout=7200, env=env)
                data = json.loads(scan.stdout)
                complete = (scan.returncode == 0 and isinstance(data, dict) and
                            data.get("ok") is True and isinstance(data.get("result"), dict) and
                            (data["result"].get("state") == "complete" if mode else
                             data["result"].get("code") == "ok" and data["result"].get("artifacts", 0) > 0))
            except (subprocess.TimeoutExpired, ValueError, TypeError, OSError):
                complete = False
            if not complete:
                print(f"{name} capture incomplete", file=sys.stderr)
                failed = True
        backup = subprocess.run([*binary, "backup", "--if-due", "24h",
                               "--max-snapshots", str(args.max_snapshots),
                               "--replica-dir", args.replica_dir])
        return backup.returncode or int(failed)


if __name__ == "__main__":
    sys.exit(main())
