package recovery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/source"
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
	if err := history.VerifyInventory(ctx, db); err != nil {
		return err
	}
	var pending bool
	if err := db.QueryRowContext(ctx, "select exists(select 1 from sqlite_schema where type='table' and name='pending_transcripts')").Scan(&pending); err != nil {
		return err
	}
	if pending {
		var invalid bool
		if err := db.QueryRowContext(ctx, `select exists(select 1 from pending_transcripts p
 left join originals o using(source_id,source_revision,content_hash)
 where o.source_id is null or length(p.summary_hash)!=64 or p.summary_hash glob '*[^0-9a-f]*'
 or o.content_type!='application/json' or not json_valid(o.content,1))`).Scan(&invalid); err != nil {
			return err
		}
		if invalid {
			return errors.New("invalid transcript checkpoint")
		}
	}
	var tracked bool
	if err := db.QueryRowContext(ctx, "select exists(select 1 from sqlite_schema where type='table' and name='last_capture_ids')").Scan(&tracked); err != nil {
		return err
	}
	if tracked {
		var run, count int
		var detail string
		if err := db.QueryRowContext(ctx, "select id,artifact_count,detail from sync_runs where code=? order by id desc limit 1", source.OutcomeOK).Scan(&run, &count, &detail); err != nil {
			return err
		}
		r, err := reconcileCapture(ctx, db, source.Kind(name), run, count, source.ParseCaptureCounts(detail), count)
		if err != nil {
			return err
		}
		if r.State != "complete" {
			return errors.New("inconsistent captured identities")
		}
	}
	return material.Each(ctx, db, nil)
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
	var history bool
	if err := conn.QueryRowContext(ctx, "select exists(select 1 from main.sqlite_schema where name='artifact_revisions' and type='table')").Scan(&history); err != nil {
		return err
	}
	// A later sync can move an indexed record to history before the next rebuild.
	const fields = "source_id, source_revision, content_hash, provenance_hash"
	query := "select " + fields + " from idx.content_sources where source=? except select " + fields + " from main.artifacts"
	if history {
		query += " except select " + fields + " from main.artifact_revisions"
	}
	var missing bool
	if err := conn.QueryRowContext(ctx, "select exists("+query+")", name).Scan(&missing); err != nil {
		return err
	}
	if missing {
		return fmt.Errorf("indexed records do not match the %s archive; check configured paths and run meetcrawl index", name)
	}
	return nil
}
