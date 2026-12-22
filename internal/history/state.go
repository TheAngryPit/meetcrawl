package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type StateCheck struct {
	CurrentStateValid *bool `json:"current_state_valid"`
	InvalidRevisions  int   `json:"invalid_revisions"`
}

const stateFields = `source_id,source_revision,fidelity,privacy_class,normalized_text,content_hash,
provenance_hash,coalesce(window_start,''),coalesce(window_end,''),language,
coalesce(calendar_event_id,''),coalesce(participants,'')`

func readState(rows *sql.Rows) (ArtifactRow, string, error) {
	var a ArtifactRow
	var digest string
	err := rows.Scan(&a.SourceID, &a.SourceRevision, &a.Fidelity, &a.PrivacyClass, &a.NormalizedText,
		&a.ContentHash, &a.ProvenanceHash, &a.WindowStart, &a.WindowEnd, &a.Language, &a.CalendarEventID,
		&a.Participants, &a.IngestFlags, &digest)
	return a, digest, err
}

func currentDigest(ctx context.Context, db inventoryReader) (string, error) {
	var hasFlags bool
	if err := db.QueryRowContext(ctx, "select exists(select 1 from pragma_table_info('artifacts') where name='ingest_flags')").Scan(&hasFlags); err != nil {
		return "", err
	}
	flags := "''"
	if hasFlags {
		flags = "coalesce(ingest_flags,'')"
	}
	rows, err := db.QueryContext(ctx, "select "+stateFields+","+flags+",'' from artifacts order by source_id")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	h := sha256.New()
	encoder := json.NewEncoder(h)
	for rows.Next() {
		a, _, err := readState(rows)
		if err != nil {
			return "", err
		}
		if err = encoder.Encode([2]string{a.SourceID, stateHash(a)}); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), rows.Err()
}

func InspectState(ctx context.Context, db inventoryReader) (StateCheck, error) {
	var check StateCheck
	var runs, revisions bool
	if err := db.QueryRowContext(ctx, `select exists(select 1 from sqlite_schema where type='table' and name='sync_runs'),
 exists(select 1 from sqlite_schema where type='table' and name='artifact_revisions')`).Scan(&runs, &revisions); err != nil {
		return check, err
	}
	if runs {
		// An older writer can legitimately change current rows after a tracked sync.
		var detail string
		err := db.QueryRowContext(ctx, "select coalesce(detail,'') from sync_runs where code=? order by id desc limit 1", source.OutcomeOK).Scan(&detail)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return check, err
		}
		var last struct {
			CurrentState json.RawMessage `json:"current_state"`
		}
		if json.Unmarshal([]byte(detail), &last) == nil && last.CurrentState != nil {
			var expected string
			if json.Unmarshal(last.CurrentState, &expected) != nil || expected == "" {
				return check, errors.New("invalid current transcript state digest")
			}
			digest, err := currentDigest(ctx, db)
			if err != nil {
				return check, err
			}
			valid := digest == expected
			check.CurrentStateValid = &valid
		}
	}
	if !revisions {
		return check, nil
	}
	rows, err := db.QueryContext(ctx, "select "+stateFields+",ingest_flags,state_hash from artifact_revisions")
	if err != nil {
		return check, err
	}
	defer rows.Close()
	for rows.Next() {
		a, digest, err := readState(rows)
		if err != nil {
			return check, err
		}
		if stateHash(a) != digest || source.ContentHash(a.NormalizedText) != a.ContentHash {
			check.InvalidRevisions++
		}
	}
	return check, rows.Err()
}
