package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/source"
)

// StoredArtifact is the shared source archive shape for transcript adapters.
type StoredArtifact struct {
	Artifact        source.Artifact
	CalendarEventID string
	Participants    string
	Originals       []OriginalRecord
}

// TranscriptOriginal encodes a typed transcript segment slice for the originals archive.
func TranscriptOriginal[T any](sourceID, revision string, segments []T) (OriginalRecord, error) {
	if len(segments) == 0 {
		return OriginalRecord{}, fmt.Errorf("transcript segments are empty for source %q", sourceID)
	}
	content, err := json.Marshal(segments)
	if err != nil {
		return OriginalRecord{}, fmt.Errorf("marshal transcript segments for source %q: %w", sourceID, err)
	}
	return OriginalRecord{
		SourceID:    sourceID,
		Revision:    revision,
		ContentType: "application/json",
		Bytes:       content,
	}, nil
}

// ReplaceTranscriptArtifacts writes normalized artifacts and typed transcript originals atomically.
func ReplaceTranscriptArtifacts(ctx context.Context, tx *sql.Tx, artifacts []StoredArtifact, counts source.CaptureCounts, crawlerVersion string, finishedAt time.Time) error {
	if err := VerifyInventory(ctx, tx); err != nil {
		return err
	}
	updated := finishedAt.UTC().Format(time.RFC3339Nano)
	for _, stored := range artifacts {
		artifact := stored.Artifact
		if err := artifact.Validate(); err != nil {
			return err
		}
		provenance, err := source.ProvenanceForArtifact(artifact, crawlerVersion)
		if err != nil {
			return err
		}
		windowStart, windowEnd := "", ""
		if !artifact.Window.Start.IsZero() {
			windowStart = artifact.Window.Start.UTC().Format(time.RFC3339Nano)
		}
		if !artifact.Window.End.IsZero() {
			windowEnd = artifact.Window.End.UTC().Format(time.RFC3339Nano)
		}
		row := ArtifactRow{
			SourceID: artifact.SourceID, SourceRevision: artifact.SourceRevision,
			Fidelity: artifact.Fidelity.String(), PrivacyClass: string(artifact.Privacy),
			NormalizedText: artifact.NormalizedText, ContentHash: source.ContentHash(artifact.NormalizedText),
			ProvenanceHash: provenance, WindowStart: windowStart, WindowEnd: windowEnd,
			Language: artifact.Language, CalendarEventID: stored.CalendarEventID,
			Participants: stored.Participants, UpdatedAt: updated,
		}
		if err := UpsertArtifact(ctx, tx, row); err != nil {
			return err
		}
		if err := InsertOriginals(ctx, tx, stored.Originals, updated); err != nil {
			return err
		}
	}
	ids := make([]string, 0, len(artifacts))
	for _, a := range artifacts {
		ids = append(ids, a.Artifact.SourceID)
	}
	if _, err := tx.ExecContext(ctx, "delete from pending_transcripts"); err != nil {
		return err
	}
	return RecordCapture(ctx, tx, counts, ids, finishedAt)
}
