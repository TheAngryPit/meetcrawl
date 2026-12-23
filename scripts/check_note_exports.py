"""Drive local meeting folders and API fixtures through the installed binary."""
import base64
import json
from pathlib import Path
import tempfile
import wave

from check_backup_continuity import run


def export(home, source, target):
    run(home, "backup", "export", "--source", source, "--out", target)
    entries = json.loads((target / "manifest.json").read_text())
    return [(e, (target / e["file"]).read_bytes()) for e in entries]


def check(root):
    home = root / "home"
    home.mkdir()
    run(home, "init")
    meetings = root / "Krisp Meetings"
    wanted = []
    for i in range(2):
        folder = meetings / f"meeting-{i}"
        folder.mkdir(parents=True)
        with wave.open(str(folder / "recording.wav"), "wb") as w:
            w.setparams((1, 2, 16000, 0, "NONE", "NONE"))
            w.writeframes(bytes([i]) * 32000)
        (folder / "transcript.md").write_text(f"Synthetic transcript {i}")
        wanted.extend(path.read_bytes() for path in folder.iterdir())
    local = ("sync", "--source", "krisp", "--files", "--source-dir", meetings)
    for count in (0, 4):
        result = run(home, *local)
        assert result["captured"] == 4 and result["unchanged"] == count, result
    assert sorted(wanted) == sorted(p.read_bytes() for p in meetings.glob("*/*"))
    fixtures = Path(__file__).resolve().parents[1] / "testdata/fixtures"
    for name in ("granola", "krisp"):
        folder = fixtures / name / "supported"
        base = ("sync", "--source", name, "--files")
        for extra in ((), ("--cloud", "--fixture", folder), ("--cloud", "--source-dir", meetings),
                      ("--fixture", folder, "--source-dir", meetings), ("--source-dir", meetings, "--include-private")):
            run(home, *base, *extra, fail=True)
        result = run(home, *base, "--fixture", folder)
        assert result["state"] == "complete", result
    granola = fixtures / "granola/supported"
    note = json.loads(next(granola.glob("note-*.json")).read_text())
    default = export(home, "granola", root / "default")
    assert len(default) == 4 and not any(e["asset_id"].startswith("private-notes") for e, _ in default)
    for key in ("private_notes_markdown", "private_notes_text"):
        assert note[key].encode() not in [b for _, b in default]
    run(home, "sync", "--source", "granola", "--files", "--fixture", granola, "--include-private")
    snap = run(home, "backup")
    restored = root / "restored"
    restored.mkdir()
    run(restored, "restore", "--repo", snap["repo"], "--key", snap["key"])
    krisp = export(restored, "krisp", root / "krisp")
    expected = json.loads(next((fixtures / "krisp/supported").glob("notes-*.json")).read_text())
    assert [json.loads(b) for e, b in krisp if e["content_type"] == "application/json"] == [expected["notes"]]
    assert sorted(b for e, b in krisp if e["content_type"] != "application/json") == sorted(wanted)
    for i in range(2):
        members = {e["name"]: b for e, b in krisp if e["asset_id"] == f"folder:meeting-{i}"}
        assert members == {p.name: p.read_bytes() for p in (meetings / f"meeting-{i}").iterdir()}
    assert len({e["source_id"] for e, _ in krisp if e["kind"] == "recording"}) == 2
    saved = export(restored, "granola", root / "granola")
    expected = [note[key].encode() for key in ("summary_markdown", "summary_text", "private_notes_markdown", "private_notes_text")]
    expected.extend(base64.b64decode(image.read_bytes()) for image in granola.glob("image-*.b64"))
    assert sorted(b for e, b in saved if e["content_type"] != "application/json") == sorted(expected)
    metadata = [{k: v for k, v in a.items() if k not in ("url", "object")} for a in note["attachments"]]
    assert [json.loads(b) for e, b in saved if e["content_type"] == "application/json"] == metadata
    assert all(a["url"].encode() not in b for a in note["attachments"] for _, b in saved)
    print("Krisp meeting folders, API notes, Granola opt-in, attachments and recovery passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as work:
        check(Path(work).resolve())
