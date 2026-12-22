package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/source"
)

// RecordCapture commits the listing counts in the same transaction as the payloads.
func RecordCapture(ctx context.Context, tx *sql.Tx, counts source.CaptureCounts, ids []string, finishedAt time.Time) error {
	if !counts.Valid() || counts.Captured > len(ids) {
		return errors.New("inconsistent source capture counts")
	}
	n, err := recordInventory(ctx, tx)
	if err != nil {
		return err
	}
	digest, err := currentDigest(ctx, tx)
	if err != nil {
		return err
	}
	detail, err := json.Marshal(captureDetail{CaptureCounts: counts, InventoryRows: n, CurrentState: digest})
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
insert into sync_runs(code,detail,artifact_count,finished_at) values ('ok',?,?,?)
`, string(detail), len(ids), finishedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `create table if not exists last_capture_ids (run_id integer not null, source_id text primary key not null)`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `delete from last_capture_ids`); err != nil {
		return err
	}
	for _, sourceID := range ids {
		if _, err = tx.ExecContext(ctx, `insert into last_capture_ids(run_id,source_id) values (?,?)`, id, sourceID); err != nil {
			return err
		}
	}
	return nil
}
