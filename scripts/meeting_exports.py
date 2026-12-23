import json


def meeting_exports(root):
    folders = {key: root / key for key in ("foresight", "chatgpt-meetings", "openclaw")}
    for folder in folders.values():
        folder.mkdir()
    (folders["foresight"] / "meeting_notes.md").write_bytes(b"# Foresightsynthetic\r\nNotes.\r\n")
    (folders["foresight"] / "attachments").mkdir()
    (folders["foresight"] / "metadata.json").write_text("{}")
    note = {"id": "note-synthetic", "summary": "Chatgptsynthetic", "summary_status": "ready",
            "transcript": None, "transcript_status": "unavailable"}
    payload = {"format": "meetcrawl.chatgpt-meetings.v1", "complete": True, "notes": [dict(note, source=dict(note, response=note))]}
    (folders["chatgpt-meetings"] / "chatgpt-meetings.json").write_text(json.dumps(payload))
    session = folders["openclaw"] / "2026-01-02" / "session"
    session.mkdir(parents=True)
    (session / "metadata.json").write_text(json.dumps({
        "sessionId": "synthetic", "startedAt": "2026-01-02T03:04:05Z",
        "title": "Synthetic", "source": {"providerId": "google-meet"}}))
    (session / "transcript.jsonl").write_text('{"text":"Openclawsynthetic"}\n')
    silent = session.parent / "silent"
    silent.mkdir()
    (silent / "metadata.json").write_text((session / "metadata.json").read_text().replace('"synthetic"', '"silent"'))
    (silent / "transcript.jsonl").write_bytes(b"")
    return folders
