import fcntl
import json
import os
from pathlib import Path
import plistlib
import subprocess
import sys
import tempfile

CLIENT = r'''#!/usr/bin/env python3
import json, sys
from pathlib import Path
a = sys.argv[1:]
assert "--no-oauth" in a
config = json.loads(Path(a[a.index("--config")+1]).read_text())
assert config["imports"] == [] and config["mcpServers"]["granola"]["url"] == "https://mcp.granola.ai/mcp"
args = json.loads(a[a.index("--args")+1])
tool = next(x for x in a if x.startswith("granola."))
mode = Path(__file__).with_name("mode").read_text()
if mode == "limited":
    print(json.dumps({"issue": {"statusCode": 429, "message": "syntheticfailuresecret"}}))
    sys.exit(1)
if mode == "expired":
    sys.exit("syntheticfailuresecret")
if tool == "granola.get_account_info":
    if Path(__file__).with_name("block-cleanup").exists():
        for checkpoint in Path.home().glob("**/granola-mcp-progress/*.json"):
            checkpoint.rename(checkpoint.with_suffix(".saved"))
            checkpoint.mkdir()
            (checkpoint / "keep").touch()
    reply = dict(email="second@example.test" if mode == "other" else "synthetic@example.test")
elif tool == "granola.search_meetings":
    assert "from_date" in args and "to_date" in args
    if mode == "large":
        if not args.get("cursor"):
            reply = dict(meetings=[dict(id=str(i)) for i in range(50)], next_cursor="next")
        else:
            reply = dict(meetings=[dict(id=str(i)) for i in range(50,101)], completion_status="complete")
    elif mode == "changed":
        reply = dict(meetings=[dict(id="c")], completion_status="complete")
    elif mode == "empty":
        reply = dict(meetings=[], completion_status="complete")
    elif mode == "move":
        reply = dict(meetings=[dict(id="new")], completion_status="complete")
    elif mode == "pending":
        reply = dict(meetings=[dict(id=str(n)) for n in range(11)], completion_status="complete")
    elif mode == "partial":
        reply = dict(meetings=[], completion_status="incomplete")
    elif not args.get("cursor"):
        reply = dict(meetings=[], next_cursor="next")
    else:
        reply = dict(meetings=[dict(id="a", duplicate_recordings=dict(other_ids=["b"]))], completion_status="complete")
elif tool == "granola.get_meetings":
    ids = args["meeting_ids"]
    if mode == "move" or (mode == "pending" and len(ids) != 10):
        print(json.dumps({"issue": {"statusCode": 429}}))
        sys.exit(1)
    if mode == "pending":
        print(json.dumps(dict(meetings=[dict(id=i, title="Synthetic", summary="Onlycopyprobe") for i in ids])))
        sys.exit(0)
    if mode == "large":
        assert 1 <= len(ids) <= 10
        with Path(__file__).with_name("calls").open("a") as log:
            print(*ids, file=log)
    else:
        assert set(ids) == ({"c"} if mode == "changed" else {"a", "b"})
    reply = dict(meetings=[dict(id=mid, title="Synthetic "+mid, meeting_at="2026-01-15T14:00:00Z",
                 summary="Granolasynth "+mode+mid, private_notes="syntheticprivatemarker", url="https://invalid.test/signedmarker")
                 for mid in reversed(ids)])
    if mode == "missing":
        reply["meetings"].pop()
else:
    raise ValueError("unexpected tool")
print(json.dumps(reply))
'''


def synthetic_client(root):
    client = root / "mcporter"
    client.write_text(CLIENT)
    client.chmod(0o700)
    (root / "node").symlink_to(sys.executable)
    config = root / "synthetic.json"
    config.write_text(json.dumps({"imports": [], "mcpServers": {"granola": {"url": "https://mcp.granola.ai/mcp"}}}))
    return {"GRANOLA_MCP_CONFIG": str(config), "PATH": str(root) + os.pathsep + os.environ["PATH"]}


def mcp_call(binary, env, name, arguments):
    requests = [
        {"id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "proof", "version": "1"}}},
        {"method": "notifications/initialized", "params": {}},
        {"id": 2, "method": "tools/call", "params": {"name": name, "arguments": arguments}},
    ]
    with subprocess.Popen([binary, "mcp"], env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as proc:
        for request in requests:
            print(json.dumps(dict(request, jsonrpc="2.0")), file=proc.stdin, flush=True)
            if "id" in request:
                reply = json.loads(proc.stdout.readline())
                assert reply["id"] == request["id"]
        proc.stdin.close()
        assert proc.wait(timeout=10) == 0
    assert not reply["result"].get("isError"), name
    return reply["result"]["structuredContent"]


def check(root):
    home = root / "home"
    home.mkdir()
    client_env = synthetic_client(root)
    config = Path(client_env["GRANOLA_MCP_CONFIG"])
    env = {"HOME": str(home), "PATH": client_env["PATH"]}
    binary = Path(sys.argv[1]).resolve()

    def run(*args, fail=False):
        proc = subprocess.run([binary, "--json", *args], env=env, capture_output=True, timeout=40)
        assert b"syntheticfailuresecret" not in proc.stdout + proc.stderr
        assert (proc.returncode != 0) == fail, (args, proc.stdout[:300], proc.stderr[:150])
        if fail:
            return proc.stderr
        return json.loads(proc.stdout)["result"]

    name = "granola-mcp"
    sync = ("sync", "--source", name)
    cfg = Path(run("init")["config_path"])
    assert b"GRANOLA_MCP_CONFIG" in run(*sync, fail=True)
    env["GRANOLA_MCP_CONFIG"] = str(config)
    env["PATH"] = str(home)
    assert b"mcporter executable not found" in run(*sync, fail=True)
    env["PATH"] = client_env["PATH"]
    mode = root / "mode"
    mode.write_text("limited")
    assert b"quota" in run(*sync, fail=True)
    mode.write_text("first")
    for args in (("--files",), ("--fixture", root), ("--backfill",), ("--source-dir", root), ("--cloud",)):
        run(*sync, *args, fail=True)
    block = root / "block-cleanup"
    block.touch()
    committed = run(*sync)
    assert committed["capture"]["captured"] == 2
    assert "checkpoint could not be removed" in committed["detail"]
    block.unlink()
    checkpoint, = home.glob("**/granola-mcp-progress/*.json")
    (checkpoint / "keep").unlink()
    checkpoint.rmdir()
    saved = checkpoint.with_suffix(".saved")
    checkpoint.write_bytes(saved.read_bytes())
    checkpoint.chmod(0o600)
    assert run(*sync)["capture"]["captured"] == 2
    run("index")
    assert run("search", "Granolasynth")["hits"]
    before = run("status", "--coverage")
    for failure in ("other", "missing", "partial", "expired"):
        mode.write_text(failure)
        run(*sync, fail=True)
        assert run("status", "--coverage") == before
    mode.write_text("second")
    del env["GRANOLA_MCP_CONFIG"]
    script = Path(__file__).resolve().parents[1] / "contrib/backup/schedule.py"
    replica = root / "replica"
    replica.mkdir(mode=0o700)
    env["XDG_DATA_HOME"] = str(home / "data")
    job = plistlib.loads(subprocess.check_output([sys.executable, script, "plist", "--binary", binary,
                        "--granola-mcp-config", config, "--replica-dir", replica], env=env))
    assert job["EnvironmentVariables"]["XDG_DATA_HOME"] == env.pop("XDG_DATA_HOME")
    assert job["StartInterval"] == 86400
    run("backup")
    tick = subprocess.run(job["ProgramArguments"], env=dict(env, **job["EnvironmentVariables"]), check=False,
                   capture_output=True, timeout=60)
    assert tick.returncode == 0, (tick.stdout[:200], tick.stderr[:200])
    snap = run("backup")
    fresh = root / "fresh"
    fresh.mkdir()
    env["HOME"] = str(fresh)
    run("restore", "--repo", replica, "--key", snap["key"])
    dest = root / "export"
    run("backup", "export", "--source", name, "--out", dest)
    entries = json.loads((dest / "manifest.json").read_text())
    content = [(dest / e["file"]).read_text() for e in entries]
    assert len(entries) == 4, len(entries)
    assert all("syntheticprivatemarker" not in s and "signedmarker" not in s and "@example.test" not in s for s in content)
    assert {json.loads(s)["summary"] for s in content} == {"Granolasynth "+v+i for i in "ab" for v in ("first", "second")}
    env["HOME"] = str(home)
    cfg.write_text(cfg.read_text().replace("rules = []", 'rules = [{source="granola", class="restricted"}]'))
    run("index")
    assert not mcp_call(binary, env, "search_meetings", {"query": "Granolasynth"})["hits"]
    env["GRANOLA_MCP_CONFIG"] = str(config)
    mode.write_text("other")
    run(*sync, fail=True)
    mode.write_text("large")
    before = run("status", "--coverage")
    run(*sync, fail=True)
    assert run("status", "--coverage") == before
    calls = root / "calls"
    assert len(calls.read_text().splitlines()) == 10
    assert run(*sync)["capture"]["captured"] == 101
    ids = calls.read_text().split()
    assert len(ids) == len(set(ids)) == 101
    saved.rename(checkpoint)
    mode.write_text("changed")
    result = run(*sync)
    assert result["capture"]["captured"] == 1 and "unlisted" in result["detail"]
    unlisted, = checkpoint.parent.glob("unlisted-*.json")
    assert "Granolasynth first" in unlisted.read_text()
    recovery_checks(root, binary)
    print("Granola MCP retry, revisions, privacy, scheduled replica and offline restore passed")


def recovery_checks(root, binary):
    case = root / "recovery-case"
    case.mkdir()
    pilot = case / "home"
    pilot.mkdir()
    env = dict(HOME=str(pilot), **synthetic_client(case))
    mode = case / "mode"

    def run(*args, fail=False):
        proc = subprocess.run([binary, "--json", *args], env=env, capture_output=True, timeout=40)
        assert (proc.returncode != 0) == fail, (args, proc.stderr[:300])
        return proc.stderr if fail else json.loads(proc.stdout)["result"]

    run("init")
    sync = ("sync", "--source", "granola-mcp")
    mode.write_text("pending")
    assert b"quota" in run(*sync, fail=True).lower()
    checkpoint, = pilot.glob("**/granola-mcp-progress/*.json")
    pending = checkpoint.read_bytes()
    assert pending.count(b"Onlycopyprobe") == 10
    mode.write_text("empty")
    run(*sync, fail=True)
    assert checkpoint.read_bytes() == pending
    mode.write_text("move")
    fd = os.open(checkpoint.parent, os.O_RDONLY)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX)
        assert b"lock" in run(*sync, fail=True).lower()
        assert checkpoint.read_bytes() == pending
    finally:
        os.close(fd)
    error = run(*sync, fail=True).lower()
    assert b"quota" in error and b"unlisted" in error and b"outside backups" in error
    assert not checkpoint.exists()
    recovery, = checkpoint.parent.glob("unlisted-*.json")
    assert recovery.read_bytes() == pending
    assert recovery.stat().st_mode & 0o077 == 0
    recovery.unlink()
    run(*sync, fail=True)
    assert not checkpoint.exists()
    assert not list(checkpoint.parent.glob("unlisted-*.json"))
    mode.write_text("pending")
    assert b"quota" in run(*sync, fail=True).lower()
    os.utime(checkpoint, (1, 1))
    mode.write_text("changed")
    assert "stale" in run(*sync)["detail"]
    stale, = checkpoint.parent.glob("stale-*.json")
    assert stale.read_bytes() == pending and stale.stat().st_mode & 0o077 == 0
    os.utime(stale, (1, 1))
    run(*sync)
    assert stale.exists()
    checkpoint.write_bytes(b"{")
    checkpoint.chmod(0o600)
    err = run(*sync, fail=True).lower()
    assert b"checkpoint" in err and b"oauth" not in err


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
