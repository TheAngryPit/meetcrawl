package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/gmeet/api"
	gconfig "github.com/TheAngryPit/meetcrawl/internal/gmeet/config"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/split"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type StoredRow struct {
	Artifact        source.Artifact
	CalendarEventID string
	Participants    string
	IngestFlags     string
}

type DriveRecord struct {
	FileID              string
	RevisionID          string
	ModifiedTime        string
	OriginalBytes       []byte
	OriginalContentType string
}

func BuildArtifacts(
	ctx context.Context,
	client api.Client,
	cfg gconfig.Config,
	crawlerVersion string,
) ([]StoredRow, []DriveRecord, error) {
	docs, err := client.ListDocs(ctx, cfg.MeetFolderRoots)
	if err != nil {
		return nil, nil, err
	}
	var rows []StoredRow
	var driveRows []DriveRecord
	for _, doc := range docs {
		parsed, original, contentType, err := parseExport(ctx, client, doc.ID)
		if err != nil {
			return nil, nil, err
		}
		window := source.Window{Start: doc.ModifiedTime}
		calendarID := ""
		participants := ""
		revision := doc.RevisionID
		if revision == "" {
			revision = doc.ModifiedTime.UTC().Format(time.RFC3339Nano)
		}
		flags := strings.Join(parsed.Flags, ",")
		notesRow, err := artifactRow(doc.ID, revision, source.FidelityNotes, parsed.NotesText, window, calendarID, participants, flags, crawlerVersion)
		if err != nil {
			return nil, nil, err
		}
		rows = append(rows, notesRow)
		if parsed.TranscriptText != "" {
			transRow, err := artifactRow(doc.ID, revision, source.FidelityTranscript, parsed.TranscriptText, window, calendarID, participants, flags, crawlerVersion)
			if err != nil {
				return nil, nil, err
			}
			rows = append(rows, transRow)
		}
		driveRows = append(driveRows, DriveRecord{
			FileID:              doc.ID,
			RevisionID:          revision,
			ModifiedTime:        doc.ModifiedTime.UTC().Format(time.RFC3339Nano),
			OriginalBytes:       original,
			OriginalContentType: contentType,
		})
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("no Meet/Gemini docs matched ingest rules")
	}
	return rows, driveRows, nil
}

func parseExport(ctx context.Context, client api.Client, fileID string) (split.Result, []byte, string, error) {
	md, plain, err := client.ExportDocument(ctx, fileID)
	if err == nil {
		parsed, format, parseErr := split.ParseWithFormat(md, plain)
		if parseErr == nil || strings.TrimSpace(plain) != "" {
			raw, contentType := []byte(md), "text/markdown"
			if format == "plain" {
				raw, contentType = []byte(plain), "text/plain"
			}
			return parsed, raw, contentType, parseErr
		}
		err = parseErr
	}
	if ctx.Err() != nil {
		return split.Result{}, nil, "", ctx.Err()
	}
	plain, plainErr := client.ExportPlainText(ctx, fileID)
	if plainErr != nil {
		return split.Result{}, nil, "", errors.Join(err, plainErr)
	}
	parsed, parseErr := split.Parse("", plain)
	return parsed, []byte(plain), "text/plain", parseErr
}

func artifactRow(
	docID, revision string,
	fidelity source.Fidelity,
	text string,
	window source.Window,
	calendarID, participants, flags, crawlerVersion string,
) (StoredRow, error) {
	sourceID := docID + "#" + fidelity.String()
	artifact := source.Artifact{
		Identity: source.Identity{
			Kind:     source.KindGMeetGemini,
			SourceID: sourceID,
		},
		SourceRevision: revision,
		Fidelity:       fidelity,
		Privacy:        source.PrivacyPrivate,
		NormalizedText: text,
		Window:         window,
		Language:       "und",
	}
	if err := artifact.Validate(); err != nil {
		return StoredRow{}, err
	}
	if _, err := source.ProvenanceForArtifact(artifact, crawlerVersion); err != nil {
		return StoredRow{}, err
	}
	return StoredRow{
		Artifact:        artifact,
		CalendarEventID: calendarID,
		Participants:    participants,
		IngestFlags:     flags,
	}, nil
}
