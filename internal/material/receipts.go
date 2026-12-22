package material

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

func receipt(f File) [32]byte {
	data, _ := json.Marshal([]string{f.SourceID, f.AssetID, f.Revision, f.SHA256})
	return sha256.Sum256(data)
}

func metadataReceipt(f File) [32]byte {
	data, _ := json.Marshal([]string{f.SourceID, f.AssetID, f.Revision, f.SHA256, f.Name, f.Kind, f.ContentType, f.capturedAt})
	return sha256.Sum256(data)
}

func hasMetadataColumn(ctx context.Context, db *sql.DB) (bool, error) {
	var present bool
	err := db.QueryRowContext(ctx, "select exists(select 1 from pragma_table_info('file_receipts') where name='metadata')").Scan(&present)
	return present, err
}

type recorder interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (c *Capture) record(db recorder, f File) error {
	err := db.QueryRowContext(c.ctx, `select captured_at from file_captures
 where source_id=? and asset_id=? and source_revision=? and sha256=? and name=? and kind=? and content_type=?`,
		f.SourceID, f.AssetID, f.Revision, f.SHA256, f.Name, f.Kind, f.ContentType).Scan(&f.capturedAt)
	if err == sql.ErrNoRows {
		return errCorrupt
	}
	if err != nil {
		return err
	}
	key, meta := receipt(f), metadataReceipt(f)
	_, err = db.ExecContext(c.ctx, "insert into file_receipts(run_id,ordinal,identity,metadata) values(?,?,?,?)", c.runID, c.report.Captured, key[:], meta[:])
	return err
}

func reconcileFiles(ctx context.Context, db *sql.DB, files []File, coverage *Coverage) error {
	var present bool
	if err := db.QueryRowContext(ctx, "select exists(select 1 from sqlite_schema where type='table' and name='file_receipts')").Scan(&present); err != nil {
		return err
	}
	if !present {
		if coverage.LastSync != nil && coverage.LastSync.Tracked {
			return errCorrupt
		}
		return nil
	}
	type entry struct {
		size     int64
		metadata [32]byte
		verified bool
	}
	keys := make(map[[32]byte]entry, len(files))
	for _, f := range files {
		keys[receipt(f)] = entry{size: f.Size, metadata: metadataReceipt(f)}
	}
	var orphan bool
	if err := db.QueryRowContext(ctx, `select exists(select 1 from file_receipts p left join file_runs r using(run_id) where r.run_id is null)`).Scan(&orphan); err != nil {
		return err
	}
	if orphan {
		return errCorrupt
	}
	hasMetadata, err := hasMetadataColumn(ctx, db)
	if err != nil {
		return err
	}
	column := "null"
	if hasMetadata {
		column = "p.metadata"
	}
	rows, err := db.QueryContext(ctx, `select r.run_id,r.detail,p.ordinal,p.identity,`+column+`
 from file_runs r left join file_receipts p using(run_id)
 order by r.run_id,p.ordinal`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var current int64
	var run Report
	var count int
	var size int64
	var observed map[[32]byte]bool
	matches := func() bool {
		return !run.Tracked || run.State == "unfinished" || (count == run.Captured && size == run.Bytes)
	}
	for rows.Next() {
		var id int64
		var detail string
		var ordinal sql.NullInt64
		var key, meta []byte
		if err := rows.Scan(&id, &detail, &ordinal, &key, &meta); err != nil {
			return err
		}
		if id != current {
			if !matches() {
				return errCorrupt
			}
			run = Report{}
			if json.Unmarshal([]byte(detail), &run) != nil {
				return errCorrupt
			}
			current, count, size = id, 0, 0
			observed = map[[32]byte]bool{}
		}
		if !ordinal.Valid {
			continue
		}
		if !run.Tracked || ordinal.Int64 != int64(count) || len(key) != 32 {
			return errCorrupt
		}
		hash := [32]byte(key)
		e, ok := keys[hash]
		if !ok {
			return errCorrupt
		}
		if run.MetadataTracked || meta != nil {
			if !bytes.Equal(meta, e.metadata[:]) {
				return errCorrupt
			}
			if !e.verified {
				coverage.MetadataVerified++
				e.verified = true
				keys[hash] = e
			}
		}
		observed[hash] = true
		count++
		size += e.size
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !matches() {
		return errCorrupt
	}
	if run.Tracked {
		coverage.Observed = len(observed)
		coverage.Retained = len(keys) - len(observed)
	}
	return nil
}
