"""Only a Gemini document can match a Drive attachment outside the event window."""
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile


def check(home, source, folder, attachment):
    home.mkdir()
    fixtures = Path(__file__).resolve().parents[1] / "testdata/fixtures"
    event = {
        "id": "calendar-scope-event",
        "iCalUID": "calendar-scope-series",
        "start": "2026-01-10T14:00:00Z",
        "end": "2026-01-10T14:30:00Z",
        "attachmentFileIds": [attachment],
    }
    (home / "events.json").write_text(json.dumps({"version": 1, "events": [event]}))

    def run(*args):
        subprocess.run([sys.argv[1], *args], check=True, capture_output=True,
                       env={"HOME": str(home), "PATH": os.environ["PATH"]})

    def associations():
        db, = home.rglob("meetcrawl.db")
        with sqlite3.connect(db.as_uri() + "?mode=ro", uri=True) as conn:
            return dict(conn.execute(
                "select source_id, ical_uid from content_sources join meetings using(meeting_id)"
            ))

    run("init")
    run("sync", "--source", source, "--fixture", str(fixtures / folder / "supported"))
    run("index")
    before = associations()
    run("index", "--calendar-fixture", str(home))
    after = associations()
    if source == "grain":
        assert attachment in before and before == after, (before, after)
    else:
        for suffix in ("#notes", "#transcript"):
            assert before[attachment + suffix] != event["iCalUID"]
            assert after[attachment + suffix] == event["iCalUID"]


with tempfile.TemporaryDirectory() as work:
    check(Path(work) / "grain", "grain", "grain", "synthetic-grain-001")
    check(Path(work) / "gemini", "gmeet", "gdrive", "gdrive-combined-001")
print("Calendar attachment scope passed")
