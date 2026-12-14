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
func RecordCapture(ctx context.Context, tx *sql.Tx, counts source.CaptureCounts, artifacts int, finishedAt time.Time) error {
	if !counts.Valid() || counts.Captured > artifacts {
		return errors.New("inconsistent source capture counts")
	}
	detail, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
insert into sync_runs(code,detail,artifact_count,finished_at) values ('ok',?,?,?)
`, string(detail), artifacts, finishedAt.UTC().Format(time.RFC3339Nano))
	return err
}
