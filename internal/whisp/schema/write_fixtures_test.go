package schema_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/whisp/schema"
	_ "modernc.org/sqlite"
)

const desktopFixtureSQL = `
create table notes (
  id integer primary key autoincrement,
  content text not null default '',
  enhanced_content text,
  note_type text not null default 'personal',
  transcript text,
  created_at text not null default '2026-01-15T14:00:00Z',
  updated_at text not null default '2026-01-15T14:30:00Z',
  calendar_event_id text,
  participants text,
  deleted_at text
);
insert into notes (
  content, enhanced_content, note_type, transcript, calendar_event_id, participants
) values
  ('Synthetic standup notes body.', 'Synthetic standup summary.', 'meeting',
   'Synthetic standup transcript for fixture ingest.', 'cal-synthetic-001', 'speaker-a, speaker-b'),
  ('Personal scratch pad.', '', 'personal', '', null, null);
`

const iosFixtureSQL = `
create table notes (
  id integer primary key autoincrement,
  title text not null default 'Untitled',
  content text not null default '',
  folder_id integer,
  note_type text default 'personal',
  source_file text,
  audio_duration_seconds real,
  enhanced_content text,
  enhancement_prompt text,
  enhanced_at_content_hash text,
  transcript text,
  diarization_enabled integer not null default 0,
  expected_speaker_count integer,
  transcription_status text default 'idle',
  calendar_event_id text,
  participants text,
  client_note_id text,
  remote_id text,
  deleted_at text,
  pending_sync integer not null default 0,
  is_private integer not null default 0,
  space_id integer,
  owner_user_id text,
  updated_by_user_id text,
  cloud_updated_at text,
  conflict_server_note text,
  left_team integer not null default 0,
  created_at text default '2026-01-15T14:00:00Z',
  updated_at text default '2026-01-15T14:30:00Z'
);
insert into notes (
  title, content, enhanced_content, note_type, transcript,
  calendar_event_id, participants, client_note_id, remote_id, deleted_at
) values
  ('Synthetic ios meeting title', 'Synthetic ios meeting notes body.', 'Synthetic ios meeting summary.',
   'meeting', '{"segments":[{"text":"Synthetic ios transcript for fixture ingest."}]}',
   'cal-synthetic-001', 'participant-alpha, participant-beta', 'client-note-synthetic-001', 'remote-synthetic-001', null),
  ('Deleted ios meeting', 'Should not ingest.', '', 'meeting', 'Synthetic deleted row transcript.',
   null, null, 'client-note-deleted-001', 'remote-deleted-001', '2026-01-15T15:00:00Z'),
  ('Personal ios note', 'Non-meeting scratch.', '', 'personal', '', null, null, 'client-note-personal-001', null, null);
`

const unsupportedFixtureSQL = `
create table notes (
  id integer primary key autoincrement,
  content text not null default '',
  enhanced_content text,
  note_type text not null default 'personal',
  created_at text not null default '2026-01-15T14:00:00Z',
  updated_at text not null default '2026-01-15T14:30:00Z',
  calendar_event_id text,
  participants text,
  deleted_at text
);
insert into notes (content, note_type) values ('Legacy meeting without transcript column.', 'meeting');
`

func writeFixtureDB(t *testing.T, path, ddl string, wantSupported bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), ddl); err != nil {
		t.Fatal(err)
	}
	err = schema.ValidateNotesTable(context.Background(), db)
	if wantSupported && err != nil {
		t.Fatalf("%s failed schema validation: %v", path, err)
	}
	if !wantSupported && err == nil {
		t.Fatalf("%s unexpectedly passed schema validation", path)
	}
}

func TestWriteRepoFixtures(t *testing.T) {
	if os.Getenv("MEETCRAWL_WRITE_FIXTURES") != "1" {
		t.Skip("set MEETCRAWL_WRITE_FIXTURES=1 to regenerate testdata fixtures")
	}
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "openwhispr")
	writeFixtureDB(t, filepath.Join(root, "supported", "transcriptions.db"), desktopFixtureSQL, true)
	writeFixtureDB(t, filepath.Join(root, "ios-supported", "transcriptions.db"), iosFixtureSQL, true)
	writeFixtureDB(t, filepath.Join(root, "unsupported", "transcriptions.db"), unsupportedFixtureSQL, false)
}
