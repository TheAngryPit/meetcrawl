package material

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
)

var errCorrupt = errors.New("invalid file archive")

type Coverage struct {
	MetadataVerified int     `json:"metadata_verified"`
	Observed         int     `json:"observed_captures"`
	Retained         int     `json:"retained_captures"`
	Captures         int     `json:"captures"`
	Objects          int     `json:"objects"`
	VerifiedBytes    int64   `json:"verified_bytes"`
	Invalid          int     `json:"invalid"`
	LastSync         *Report `json:"last_sync"`
}

// Each supplies a verified stream per capture, including earlier revisions.
// The caller must consume every stream and hold publication until Each succeeds.
func Each(ctx context.Context, db *sql.DB, visit func(File, io.Reader) error) error {
	report, err := scan(ctx, db, visit)
	if err == nil && report != nil && report.Invalid != 0 {
		return errCorrupt
	}
	return err
}

func Inspect(ctx context.Context, db *sql.DB) (*Coverage, error) {
	return scan(ctx, db, nil)
}

func scan(ctx context.Context, db *sql.DB, visit func(File, io.Reader) error) (*Coverage, error) {
	r, files, err := loadManifest(ctx, db)
	if err != nil || r == nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, f := range files {
		r.Captures++
		if seen[f.SHA256] && visit == nil {
			continue
		}
		if err := verifyObject(ctx, db, f, visit); err != nil {
			if visit != nil || !errors.Is(err, errCorrupt) {
				return nil, err
			}
			r.Invalid++
		} else if !seen[f.SHA256] {
			r.VerifiedBytes += f.Size
		}
		seen[f.SHA256] = true
	}
	r.Objects = len(seen)
	return r, nil
}

func loadManifest(ctx context.Context, db *sql.DB) (*Coverage, []File, error) {
	var tables int
	if err := db.QueryRowContext(ctx, `select count(*) from sqlite_schema where type='table' and name in
('file_objects','file_chunks','file_captures','file_runs')`).Scan(&tables); err != nil {
		return nil, nil, err
	}
	if tables == 0 {
		var orphan bool
		if err := db.QueryRowContext(ctx, "select exists(select 1 from sqlite_schema where type='table' and name='file_receipts')").Scan(&orphan); err != nil {
			return nil, nil, err
		}
		if orphan {
			return nil, nil, errCorrupt
		}
		return nil, nil, nil
	}
	if tables != 4 {
		return nil, nil, errCorrupt
	}
	r := &Coverage{}
	var bad bool
	if err := db.QueryRowContext(ctx, `select exists(select 1 from file_chunks c where not exists(select 1 from file_objects o where o.sha256=c.sha256))
or exists(select 1 from file_objects o where not exists(select 1 from file_captures c where c.sha256=o.sha256))`).Scan(&bad); err != nil {
		return nil, nil, err
	}
	if bad {
		return nil, nil, errCorrupt
	}
	var detail string
	err := db.QueryRowContext(ctx, "select detail from file_runs order by run_id desc limit 1").Scan(&detail)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	if err == nil {
		var report Report
		if json.Unmarshal([]byte(detail), &report) != nil || (report.State != "complete" && report.State != "partial" && report.State != "failed" && report.State != "unfinished") ||
			report.Listed != report.Captured+report.Failed+report.Unsupported+report.Unavailable+report.Invalid ||
			min(report.Captured, report.Failed, report.Unsupported, report.Unavailable, report.Invalid, report.Unchanged) < 0 ||
			report.DownloadDenied < 0 || report.Missing < 0 || report.DownloadDenied > report.Unavailable-report.Missing ||
			report.Reused < 0 || report.Reused > report.Unchanged || report.Unchanged > report.Captured || report.Bytes < 0 {
			return nil, nil, errCorrupt
		}
		r.LastSync = &report
	}
	files, err := manifests(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	if err := reconcileFiles(ctx, db, files, r); err != nil {
		return nil, nil, err
	}
	return r, files, nil
}

func manifests(ctx context.Context, db *sql.DB) ([]File, error) {
	rows, err := db.QueryContext(ctx, `select c.source_id,c.asset_id,c.source_revision,c.sha256,c.kind,c.content_type,c.name,c.captured_at,coalesce(o.size,0)
from file_captures c left join file_objects o using (sha256)
order by c.source_id,c.asset_id,c.source_revision,c.sha256`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []File
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.SourceID, &f.AssetID, &f.Revision, &f.SHA256, &f.Kind, &f.ContentType, &f.Name, &f.capturedAt, &f.Size); err != nil {
			return nil, err
		}
		if !f.valid() || f.Size <= 0 || len(f.SHA256) != 64 {
			return nil, errCorrupt
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func verifyObject(ctx context.Context, db querier, f File, visit func(File, io.Reader) error) error {
	rows, err := db.QueryContext(ctx, `select ordinal,data from file_chunks where sha256=? order by ordinal`, f.SHA256)
	if err != nil {
		return err
	}
	defer rows.Close()
	r := &chunks{rows: rows, remaining: f.Size}
	h := sha256.New()
	if visit == nil {
		_, err = io.Copy(h, r)
	} else {
		err = visit(f, io.TeeReader(r, h))
	}
	if err != nil {
		return err
	}
	if r.remaining != 0 || len(r.data) != 0 || rows.Next() || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errCorrupt
	}
	return rows.Err()
}

type chunks struct {
	rows      *sql.Rows
	ordinal   int
	remaining int64
	data      sql.RawBytes
}

func (c *chunks) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		if !c.rows.Next() {
			if err := c.rows.Err(); err != nil {
				return 0, err
			}
			if c.remaining != 0 {
				return 0, errCorrupt
			}
			return 0, io.EOF
		}
		var number int
		if err := c.rows.Scan(&number, &c.data); err != nil {
			return 0, err
		}
		if number != c.ordinal || len(c.data) == 0 || int64(len(c.data)) != min(chunkSize, c.remaining) {
			return 0, errCorrupt
		}
		c.ordinal++
		c.remaining -= int64(len(c.data))
	}
	n := copy(p, c.data)
	c.data = c.data[n:]
	return n, nil
}
