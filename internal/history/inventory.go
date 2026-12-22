package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type Inventory struct {
	Expected int `json:"expected"`
	Missing  int `json:"missing"`
}

type captureDetail struct {
	source.CaptureCounts
	CurrentState  string `json:"current_state,omitempty"`
	InventoryRows int    `json:"inventory_rows"`
}

type inventoryReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// A current version can move into revision history, but its source identity
// must remain present in the current archive even after a narrower listing.
const inventoryKeys = `
select 'identity', source_id, '', '', '' from artifacts
union all select 'version',source_id,source_revision,content_hash,'' from artifacts
union all select 'version',source_id,source_revision,content_hash,'' from artifact_revisions
union all select 'revision',source_id,source_revision,content_hash,state_hash from artifact_revisions
union all select 'original',source_id,source_revision,content_hash,content_type from originals`

func InspectInventory(ctx context.Context, db inventoryReader) (*Inventory, error) {
	var runs, tracked bool
	if err := db.QueryRowContext(ctx, `select exists(select 1 from sqlite_schema where type='table' and name='sync_runs'),
 exists(select 1 from sqlite_schema where type='table' and name='transcript_inventory')`).Scan(&runs, &tracked); err != nil {
		return nil, err
	}
	if !runs && !tracked {
		return nil, nil
	}
	var detail string
	if runs {
		// Older writers append a sync result without replacing the inventory.
		err := db.QueryRowContext(ctx, `select detail from sync_runs where code=?
 and case when json_valid(detail) then json_type(detail,'$.inventory_rows') is not null else 0 end
 order by id desc limit 1`, source.OutcomeOK).Scan(&detail)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	var last captureDetail
	if json.Unmarshal([]byte(detail), &last) != nil || last.InventoryRows <= 0 {
		if tracked {
			return nil, errors.New("missing transcript inventory count")
		}
		return nil, nil
	}
	r := &Inventory{Expected: last.InventoryRows}
	if !tracked {
		r.Missing = r.Expected
		return r, nil
	}
	var n int
	if err := db.QueryRowContext(ctx, `select count(*) from transcript_inventory`).Scan(&n); err != nil {
		return nil, err
	}
	if n > r.Expected {
		return nil, errors.New("unexpected transcript inventory entries")
	}
	if err := db.QueryRowContext(ctx, `select count(*) from (
 select * from transcript_inventory except select * from (`+inventoryKeys+`))`).Scan(&r.Missing); err != nil {
		return nil, err
	}
	r.Missing += r.Expected - n
	return r, nil
}

func VerifyInventory(ctx context.Context, db inventoryReader) error {
	r, err := InspectInventory(ctx, db)
	if err != nil {
		return err
	}
	if r != nil && r.Missing != 0 {
		return fmt.Errorf("incomplete transcript inventory: %d missing entries", r.Missing)
	}
	check, err := InspectState(ctx, db)
	if err != nil {
		return err
	}
	if check.CurrentStateValid != nil && !*check.CurrentStateValid {
		return errors.New("current transcript state mismatch")
	}
	if check.InvalidRevisions != 0 {
		return errors.New("invalid transcript revision state")
	}
	return nil
}

func recordInventory(ctx context.Context, tx *sql.Tx) (int, error) {
	if _, err := tx.ExecContext(ctx, `create table if not exists transcript_inventory (
 category text not null, source_id text not null, source_revision text not null,
 content_hash text not null, discriminator text not null,
 primary key(category,source_id,source_revision,content_hash,discriminator)
 ) without rowid`); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `insert or ignore into transcript_inventory `+inventoryKeys); err != nil {
		return 0, err
	}
	var count int
	err := tx.QueryRowContext(ctx, "select count(*) from transcript_inventory").Scan(&count)
	return count, err
}
