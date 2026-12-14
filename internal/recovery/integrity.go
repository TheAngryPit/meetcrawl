package recovery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	ck "github.com/openclaw/crawlkit/backup"
)

// A valid SQLite file and intact encrypted chunks can still contain damaged
// content. Check each stored digest against the bytes from the snapshot.
func checkContents(ctx context.Context, db *sql.DB, name string) error {
	switch name {
	case "reads":
		return nil
	case "index":
		var bad bool
		if err := db.QueryRowContext(ctx, "select exists(select 1 from pragma_foreign_key_check)").Scan(&bad); err != nil {
			return err
		}
		if bad {
			return errors.New("broken index references")
		}
		return checkHashes(ctx, db, "meeting_contents", "normalized_text")
	}
	if err := checkHashes(ctx, db, "artifacts", "normalized_text"); err != nil {
		return err
	}
	// Older archives predate original capture and revision history.
	for _, payload := range []struct{ table, column string }{
		{"originals", "content"},
		{"artifact_revisions", "normalized_text"},
	} {
		var present bool
		if err := db.QueryRowContext(ctx, "select exists(select 1 from sqlite_schema where type='table' and name=?)", payload.table).Scan(&present); err != nil {
			return err
		}
		if present {
			if err := checkHashes(ctx, db, payload.table, payload.column); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkHashes(ctx context.Context, db *sql.DB, table, column string) error {
	rows, err := db.QueryContext(ctx, "select "+column+", content_hash from "+table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var data sql.RawBytes
		var digest string
		if err := rows.Scan(&data, &digest); err != nil {
			return err
		}
		if ck.SHA256Hex(data) != digest {
			return fmt.Errorf("%s content hash mismatch", table)
		}
	}
	return rows.Err()
}

// Match rows, not just provider names. An index may have been built from a
// temporary --*-db override while a different default archive still exists.
func checkSourceLinks(ctx context.Context, index, name string) error {
	db, err := database(filepath.Join(filepath.Dir(index), name))
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	u := url.URL{Scheme: "file", Path: index, RawQuery: "mode=ro"}
	if _, err = conn.ExecContext(ctx, "attach database ? as idx", u.String()); err != nil {
		return err
	}
	var missing bool
	if err := conn.QueryRowContext(ctx, `
select exists (
  select 1 from idx.content_sources s
  where s.source=? and not exists (
    select 1 from main.artifacts a
    where a.source_id=s.source_id and a.source_revision=s.source_revision
      and a.content_hash=s.content_hash and a.provenance_hash=s.provenance_hash
  )
)`, name).Scan(&missing); err != nil {
		return err
	}
	if missing {
		return fmt.Errorf("indexed records do not match the %s archive; check configured paths and run meetcrawl index", name)
	}
	return nil
}
