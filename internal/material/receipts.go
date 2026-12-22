package material

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

func receipt(f File) [32]byte {
	data, _ := json.Marshal([]string{f.SourceID, f.AssetID, f.Revision, f.SHA256})
	return sha256.Sum256(data)
}

type recorder interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (c *Capture) record(db recorder, f File) error {
	key := receipt(f)
	_, err := db.ExecContext(c.ctx, "insert into file_receipts(run_id,ordinal,identity) values(?,?,?)", c.runID, c.report.Captured, key[:])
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
	keys := make(map[[32]byte]int64, len(files))
	for _, f := range files {
		keys[receipt(f)] = f.Size
	}
	var orphan bool
	if err := db.QueryRowContext(ctx, `select exists(select 1 from file_receipts p left join file_runs r using(run_id) where r.run_id is null)`).Scan(&orphan); err != nil {
		return err
	}
	if orphan {
		return errCorrupt
	}
	rows, err := db.QueryContext(ctx, `select r.run_id,r.detail,p.ordinal,p.identity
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
		var key []byte
		if err := rows.Scan(&id, &detail, &ordinal, &key); err != nil {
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
		n, ok := keys[hash]
		if !ok {
			return errCorrupt
		}
		observed[hash] = true
		count++
		size += n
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
