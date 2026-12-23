import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("export", Path(__file__).with_name("export.py"))
export = importlib.util.module_from_spec(spec)
spec.loader.exec_module(export)


class Transport:
    def find_all(self, *, cursor):
        return {"notes": [{"id": "synthetic-1" if cursor is None else "synthetic-2"}],
                "next_cursor": "next" if cursor is None else None}

    def fetch(self, *, note_id):
        return {"id": note_id, "title": "Synthetic", "summary_status": "ready",
                "summary": "Synthetic notes", "transcript_status": "unavailable",
                "transcript": None, "extra": {"synthetic": True}}


class ExportTest(unittest.TestCase):
    def test_paginates_and_preserves_original(self):
        result = export.collect(Transport())
        self.assertTrue(result["complete"])
        self.assertEqual([x["id"] for x in result["notes"]], ["synthetic-1", "synthetic-2"])
        self.assertEqual(result["notes"][0]["source"]["extra"], {"synthetic": True})

    def test_repeated_cursor_rejected(self):
        class Bad(Transport):
            def find_all(self, *, cursor):
                return {"notes": [{"id": "synthetic"}], "next_cursor": "next"}
        with self.assertRaises(ValueError):
            export.collect(Bad())

    def test_inaccessible_does_not_use_stale_text(self):
        class Bad(Transport):
            def fetch(self, *, note_id):
                return {"id": note_id, "summary_status": "unavailable", "summary": "stale",
                        "transcript_status": "unavailable", "transcript": None}
        with self.assertRaises(ValueError):
            export.collect(Bad())

    def test_failure_after_first_page_fails_collection(self):
        class Bad(Transport):
            def find_all(self, *, cursor):
                if cursor is not None:
                    raise ValueError("second page unavailable")
                return super().find_all(cursor=cursor)
        with self.assertRaises(ValueError):
            export.collect(Bad())

    def test_command_writes_private_export_and_refuses_overwrite(self):
        with tempfile.TemporaryDirectory() as work:
            path = Path(work)
            transport = path / "transport.py"
            transport.write_text('''
def find_all(*, cursor):
    return {"notes": [{"id": "synthetic"}], "next_cursor": None}
def fetch(*, note_id):
    return {"id": note_id, "title": "Synthetic", "summary_status": "ready",
            "summary": "Synthetic note", "transcript_status": "unavailable", "transcript": None}
''')
            output = path / "chatgpt-meetings.json"
            command = [sys.executable, str(Path(export.__file__)), "--transport", str(transport), "--out", str(output)]
            first = subprocess.run(command, capture_output=True, check=False)
            self.assertEqual(first.returncode, 0, first.stderr)
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)
            saved = output.read_bytes()
            self.assertEqual(json.loads(saved)["notes"][0]["id"], "synthetic")
            second = subprocess.run(command, capture_output=True, check=False)
            self.assertNotEqual(second.returncode, 0)
            self.assertEqual(output.read_bytes(), saved)


if __name__ == "__main__":
    unittest.main()
