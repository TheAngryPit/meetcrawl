#!/usr/bin/env python3
"""Collect a complete Meetings export using a connector-enabled transport."""

import argparse
import importlib.util
import json
import os
from pathlib import Path
import sys

FORMAT = "meetcrawl.chatgpt-meetings.v1"
MAX_BYTES = 32 << 20
MAX_PAGES = 10000


def collect(transport):
    notes = []
    ids = set()
    cursors = set()
    cursor = None
    while True:
        if len(cursors) >= MAX_PAGES:
            raise ValueError("pagination limit exceeded")
        page = transport.find_all(cursor=cursor)
        if not isinstance(page, dict) or not isinstance(page.get("notes"), list) or "next_cursor" not in page:
            raise ValueError("unsupported list response")
        next_cursor = page["next_cursor"]
        if next_cursor is not None and (not isinstance(next_cursor, str) or not next_cursor or next_cursor in cursors):
            raise ValueError("invalid or repeated pagination cursor")
        if next_cursor is not None and not page["notes"]:
            raise ValueError("empty page has a continuation")
        for listed in page["notes"]:
            if not isinstance(listed, dict) or not isinstance(listed.get("id"), str) or not listed["id"].strip() or listed["id"] in ids:
                raise ValueError("invalid or duplicate note identity")
            note_id = listed["id"]
            ids.add(note_id)
            detail = transport.fetch(note_id=note_id)
            if not isinstance(detail, dict) or detail.get("id") != note_id:
                raise ValueError("missing or mismatched note")
            note = {"id": note_id, "title": detail.get("title", ""), "source": detail}
            if not isinstance(note["title"], str):
                raise ValueError("invalid note title")
            for name in ("summary", "transcript"):
                status = detail.get(name + "_status")
                value = detail.get(name)
                if status == "ready" and isinstance(value, str):
                    note[name], note[name + "_status"] = value, status
                elif status == "unavailable" and value is None:
                    note[name], note[name + "_status"] = None, status
                else:
                    raise ValueError("unsupported content status")
            notes.append(note)
        if next_cursor is None:
            break
        cursors.add(next_cursor)
        cursor = next_cursor
    return {"format": FORMAT, "complete": True, "notes": notes}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--transport", required=True, help="Python connector transport module")
    parser.add_argument("--out", required=True, type=Path, help="new chatgpt-meetings.json file")
    args = parser.parse_args()
    if args.out.name != "chatgpt-meetings.json":
        parser.error("--out must name chatgpt-meetings.json")
    spec = importlib.util.spec_from_file_location("meetings_transport", args.transport)
    if spec is None or spec.loader is None:
        parser.error("cannot load transport")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    payload = json.dumps(collect(module), ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    if len(payload) > MAX_BYTES:
        raise ValueError("export exceeds importer limit")
    fd = os.open(args.out, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    try:
        with os.fdopen(fd, "wb") as stream:
            stream.write(payload)
    except BaseException:
        args.out.unlink(missing_ok=True)
        raise


if __name__ == "__main__":
    try:
        main()
    except Exception:
        sys.exit("ChatGPT Meetings export failed. No export was saved.")
