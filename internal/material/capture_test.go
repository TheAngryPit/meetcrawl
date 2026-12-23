package material

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func archive(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func video() File {
	return File{SourceID: "one", AssetID: "primary", Revision: "1", ContentType: "video/mp4", Kind: "recording", Size: -1}
}

func TestRepeatedAndRevisedFiles(t *testing.T) {
	ctx := t.Context()
	db := archive(t)
	if old, err := Inspect(ctx, db); err != nil || old != nil {
		t.Fatal(old, err)
	}
	data := bytes.Repeat([]byte{1, 2, 3, 4, 5}, chunkSize+1)
	first := video()
	second := first
	second.Revision = "2"
	third := second
	third.SourceID = "another"
	report, err := Run(ctx, db, func(c *Capture) error {
		for _, f := range []File{first, first, second, third} {
			if err := c.Add(f, bytes.NewReader(data)); err != nil {
				return err
			}
		}
		return c.Add(third, bytes.NewReader([]byte("edited")))
	})
	if err != nil || report.Captured != 5 || report.Unchanged != 1 || report.Listed != 5 {
		t.Fatal(report, err)
	}
	r, err := Inspect(ctx, db)
	if err != nil || r.Captures != 4 || r.Objects != 2 || r.VerifiedBytes != int64(len(data)+6) || r.Invalid != 0 {
		t.Fatal(r, err)
	}
	var count int
	err = Each(ctx, db, func(f File, r io.Reader) error {
		raw, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(raw)
		if f.SHA256 != hex.EncodeToString(digest[:]) || f.Size != int64(len(raw)) {
			t.Fatal(f)
		}
		count++
		return nil
	})
	if err != nil || count != 4 {
		t.Fatal(err, count)
	}
	if err := Each(ctx, db, func(File, io.Reader) error { return nil }); err == nil {
		t.Fatal("accepted undrained file")
	}
}

type interrupted struct{}

func (interrupted) Read([]byte) (int, error) { return 0, errors.New("synthetic transfer failure") }

func TestNoPartialFiles(t *testing.T) {
	for _, mode := range []string{"cancel", "truncated", "long", "digest", "empty", "interrupted", "oversized", "bad-name", "transaction"} {
		t.Run(mode, func(t *testing.T) {
			db := archive(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f := video()
			var stream io.Reader = bytes.NewBufferString("abc")
			if mode == "transaction" {
				if _, err := db.ExecContext(ctx, schema); err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(ctx, `create trigger reject before insert on file_captures begin select raise(abort,'synthetic write failure'); end`); err != nil {
					t.Fatal(err)
				}
			}
			r, err := Run(ctx, db, func(c *Capture) error {
				switch mode {
				case "cancel":
					cancel()
				case "truncated":
					f.Size = 4
				case "long":
					f.Size = 2
				case "digest":
					f.SHA256 = "bad"
				case "empty":
					stream = bytes.NewReader(nil)
				case "interrupted":
					stream = io.MultiReader(stream, interrupted{})
				case "oversized":
					f.Size = MaxSize + 1
				case "bad-name":
					f.Name = "../escape"
				}
				return c.Add(f, stream)
			})
			if err == nil || r.Failed != 1 || r.State != "failed" {
				t.Fatal(r, err)
			}
			coverage, err := Inspect(t.Context(), db)
			if err != nil || coverage.Captures != 0 || coverage.Objects != 0 || coverage.LastSync.Failed != 1 {
				t.Fatal(coverage, err)
			}
		})
	}
}

func TestRejectDamagedObjects(t *testing.T) {
	for _, stmt := range []string{
		"delete from file_chunks where ordinal=0",
		"update file_chunks set data=zeroblob(length(data))",
		"update file_chunks set ordinal=99 where ordinal=1",
		"update file_objects set size=size+1",
		"delete from file_captures",
		"delete from file_receipts",
		"update file_receipts set metadata=null",
		"update file_receipts set metadata=zeroblob(32)",
		"alter table file_receipts drop column metadata",
		"delete from file_runs",
		"drop table file_receipts",
		"update file_captures set source_id='wrong'",
		"delete from file_objects",
		"drop table file_chunks",
		"update file_runs set detail='not a report'",
	} {
		t.Run(stmt, func(t *testing.T) {
			db := archive(t)
			_, err := Run(t.Context(), db, func(c *Capture) error { return c.Add(video(), bytes.NewReader(bytes.Repeat([]byte{1}, chunkSize+1))) })
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
			if err := Each(t.Context(), db, nil); err == nil {
				t.Fatal("accepted damage")
			}
		})
	}
}

func TestReuseRequiresVerifiedLocalContent(t *testing.T) {
	ctx, db := t.Context(), archive(t)
	body := []byte("synthetic original")
	sum := sha256.Sum256(body)
	f := video()
	f.Size = int64(len(body))
	f.SHA256 = hex.EncodeToString(sum[:])
	if _, err := Run(ctx, db, func(s *Capture) error { return s.Add(f, bytes.NewReader(body)) }); err != nil {
		t.Fatal(err)
	}
	retry := func(s *Capture) error {
		different := f
		different.Revision = "2"
		if ok, err := s.Reuse(different); ok || err != nil {
			t.Fatalf("new revision reused: %v %v", ok, err)
		}
		ok, err := s.Reuse(f)
		if !ok && err == nil {
			t.Fatal("checkpoint disappeared")
		}
		return err
	}
	if r, err := Run(ctx, db, retry); err != nil || r.Reused != 1 {
		t.Fatal(r, err)
	}
	if _, err := db.Exec("update file_chunks set data=zeroblob(length(data))"); err != nil {
		t.Fatal(err)
	}
	if r, err := Run(ctx, db, retry); !errors.Is(err, errCorrupt) || r.Reused != 0 || r.Failed != 1 {
		t.Fatal(r, err)
	}
}

func TestMetadataReceiptsUpgradeOnRecapture(t *testing.T) {
	ctx, db := t.Context(), archive(t)
	f := video()
	f.Name = "old.mp4"
	add := func(c *Capture) error { return c.Add(f, bytes.NewReader([]byte("synthetic original"))) }
	if _, err := Run(ctx, db, add); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`alter table file_receipts drop column metadata;
 update file_runs set detail=json_remove(detail,'$.metadata_tracked')`); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		report, err := Inspect(ctx, db)
		if err != nil || report.MetadataVerified != want || report.Captures != 1 || report.Objects != 1 {
			t.Fatalf("metadata coverage: %+v, %v", report, err)
		}
	}
	check(0)
	f.Name = "different.mp4"
	if _, err := Run(ctx, db, add); !errors.Is(err, errCorrupt) {
		t.Fatalf("same identity with conflicting name: %v", err)
	}
	check(0)
	f.Name = "old.mp4"
	for range 2 {
		if r, err := Run(ctx, db, add); err != nil || r.Unchanged != 1 {
			t.Fatalf("repeat capture: %+v, %v", r, err)
		}
		check(1)
	}
}

func TestInterruptedRecordingPassRotatesWithoutDroppingWork(t *testing.T) {
	db := archive(t)
	var seen []string
	stop := errors.New("interrupted")
	pass := func(interrupt bool) error {
		_, err := Run(t.Context(), db, func(c *Capture) error {
			return VisitRecordings(c, []string{"c", "a", "b"}, func(id string) string { return id }, func(id string) error {
				seen = append(seen, id)
				if interrupt {
					return stop
				}
				f := video()
				f.SourceID = id
				return c.Add(f, bytes.NewReader([]byte(id)))
			})
		})
		return err
	}
	if !errors.Is(pass(true), stop) {
		t.Fatal("interruption lost")
	}
	if err := pass(false); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 || seen[0] != "a" || seen[1] != "b" || seen[2] != "c" || seen[3] != "a" {
		t.Fatal(seen)
	}
}
