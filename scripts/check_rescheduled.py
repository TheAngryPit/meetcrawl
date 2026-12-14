"""Rescheduling preserves a recording grant. Editing the recording invalidates it."""
import json
import os
from pathlib import Path
import selectors
import shutil
import sqlite3
import subprocess
import sys
import tempfile


def execute(home, *args):
    return subprocess.check_output(
        [sys.argv[1], *args], text=True, timeout=30,
        env={"HOME": str(home), "PATH": os.environ["PATH"]},
    )


def run(home, *args):
    return json.loads(execute(home, "--json", *args))["result"]


def visibility(home, mid, visible):
    for name, args in [("list_meetings", {}), ("search_meetings", {"query": "standup"}),
                       ("get_meeting", {"meeting_id": mid})]:
        requests = [
            {"id": 1, "method": "initialize", "params": {
                "protocolVersion": "2025-06-18", "capabilities": {},
                "clientInfo": {"name": "probe", "version": "1"}}},
            {"method": "notifications/initialized"},
            {"id": 2, "method": "tools/call", "params": {"name": name, "arguments": args}},
        ]
        with subprocess.Popen([sys.argv[1], "mcp"], text=True, stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE, env={"HOME": str(home), "PATH": os.environ["PATH"]}) as proc:
            try:
                with selectors.DefaultSelector() as selector:
                    selector.register(proc.stdout, selectors.EVENT_READ)
                    for request in requests:
                        print(json.dumps(dict(request, jsonrpc="2.0")), file=proc.stdin, flush=True)
                        if "id" in request:
                            assert selector.select(15), name
                            reply = json.loads(proc.stdout.readline())
                            assert reply["id"] == request["id"], reply
                            result = reply["result"]
            finally:
                proc.stdin.close()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    raise
        marker = "Synthetic standup" if name == "get_meeting" else mid
        assert (marker in json.dumps(result)) == visible, (name, result)
        if not visible:
            assert "synthetic standup" not in json.dumps(result).lower(), result


def occurrence(home, start):
    path, = home.rglob("meetcrawl.db")
    with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as db:
        row, = db.execute("select meeting_id,event_start_utc,privacy_class from meetings "
                          "where ical_uid='cal-synthetic-001'")
    assert row[1:] == (start, "restricted"), row
    return row[0]


with tempfile.TemporaryDirectory() as work:
    root = Path(work).resolve()
    home, fresh = root / "live", root / "fresh"
    home.mkdir()
    fresh.mkdir()
    fixtures = Path(__file__).resolve().parents[1] / "testdata/fixtures"
    drive = shutil.copytree(fixtures / "gdrive/supported", root / "drive")
    calendar = json.loads((fixtures / "calendar/synthetic/events.json").read_text())
    event = calendar["events"][0]
    event["originalStartTime"] = {"dateTime": event["start"]}
    config = Path(run(home, "init")["config_path"])
    restricted = config.read_text().replace(
        "rules = []", 'rules = [{source = "gmeet-gemini", class = "restricted"}]')
    config.write_text(restricted)
    run(home, "sync", "--source", "gmeet", "--fixture", str(drive))

    def index_day(day):
        event["start"] = f"2026-01-{day}T14:00:00Z"
        event["end"] = f"2026-01-{day}T14:30:00Z"
        (root / "events.json").write_text(json.dumps(calendar))
        run(home, "index", "--calendar-fixture", str(root))
        return occurrence(home, event["start"])

    def grant(mid):
        config.write_text(restricted.replace("restricted_allowlist = []",
                                             f'restricted_allowlist = ["{mid}"]'))

    anchor = event.pop("originalStartTime")
    legacy = index_day(15)
    grant(legacy)
    event["originalStartTime"] = anchor
    original = index_day(15)
    moved = index_day(16)
    assert moved == original, "rescheduling changed the meeting ID"
    assert legacy != original
    visibility(home, original, False)
    grant(original)
    assert index_day(15) == original
    assert index_day(16) == original
    visibility(home, original, True)
    other = dict(event, id="other-instance", originalStartTime={"dateTime": "2026-01-08T14:00:00Z"})
    (root / "events.json").write_text(json.dumps({"events": [other, event]}))
    failed = subprocess.run([sys.argv[1], "index", "--calendar-fixture", str(root)],
                            capture_output=True, text=True, timeout=30,
                            env={"HOME": str(home), "PATH": os.environ["PATH"]})
    assert failed.returncode and "ambiguous recurring" in failed.stderr, failed
    assert occurrence(home, event["start"]) == original
    backup = run(home, "backup")
    run(fresh, "restore", "--repo", backup["repo"], "--key", backup["key"])
    restored_config, = fresh.rglob("config.toml")
    restored_config.write_text(restricted)
    run(fresh, "index", "--reuse-calendar")
    assert occurrence(fresh, event["start"]) == original
    visibility(fresh, original, False)
    doc = drive / "exports/combined.md"
    doc.write_text(doc.read_text().replace("fixture ingest", "changed fixture"))
    run(home, "sync", "--source", "gmeet", "--fixture", str(drive))
    changed = index_day(16)
    assert run(home, "search", "changed")["hits"]
    assert changed != original, "changed content inherited approval"
    visibility(home, original, False)
    visibility(home, changed, False)
    grant(changed)
    visibility(home, changed, True)
    print("Rescheduled occurrence, offline recovery and MCP reapproval passed")
