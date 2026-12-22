package ingest

import (
	"context"
	"fmt"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/circleback/api"
	"github.com/TheAngryPit/meetcrawl/internal/circleback/archive"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type Options struct {
	CrawlerVersion string
}

func BuildArtifacts(ctx context.Context, client api.Client, opts Options) ([]archive.StoredArtifact, int, error) {
	meetings, err := client.ListMeetingsForSync(ctx)
	if err != nil {
		return nil, 0, err
	}
	if len(meetings) == 0 {
		return nil, 0, fmt.Errorf("no circleback meetings returned")
	}
	version := strings.TrimSpace(opts.CrawlerVersion)
	if version == "" {
		version = "circlebackcrawl-dev"
	}
	var out []archive.StoredArtifact
	skipped := 0
	for _, meeting := range meetings {
		meetingID := api.MeetingIDString(meeting.Summary.ID)
		items, err := history.FetchTranscript(ctx, meeting, meetingID, client.TranscriptItems)
		if err != nil {
			return nil, 0, err
		}
		if len(items) == 0 {
			skipped++
			continue
		}
		text, err := NormalizeTranscript(items)
		if err != nil {
			return nil, 0, err
		}
		start, end := meeting.Start, meeting.End
		if end.IsZero() {
			if wEnd, wErr := api.WindowEndFromTranscript(start, items); wErr == nil {
				end = wEnd
			}
		}
		revision := strings.TrimSpace(meeting.Revision)
		if revision == "" {
			revision = api.RevisionFromSummary(meeting.Summary)
		}
		original, err := history.TranscriptOriginal(meetingID, revision, items)
		if err != nil {
			return nil, 0, err
		}
		artifact := source.Artifact{
			Identity: source.Identity{
				Kind:     source.KindCircleback,
				SourceID: meetingID,
			},
			SourceRevision: revision,
			Fidelity:       source.FidelityTranscript,
			Privacy:        source.PrivacyPrivate,
			NormalizedText: text,
			Window:         source.Window{Start: start, End: end},
		}
		out = append(out, archive.StoredArtifact{
			Artifact:        artifact,
			Originals:       []history.OriginalRecord{original},
			CalendarEventID: strings.TrimSpace(meeting.CalendarEventID),
		})
		if err := history.StageTranscript(ctx, meeting, out[len(out)-1]); err != nil {
			return nil, 0, err
		}
	}
	if len(out) == 0 {
		return nil, 0, fmt.Errorf("none of the %d meetings has a transcript", len(meetings))
	}
	return out, skipped, nil
}

func NormalizeTranscript(items []api.TranscriptItem) (string, error) {
	var b strings.Builder
	for _, item := range items {
		line := strings.TrimSpace(item.Text)
		if line == "" {
			continue
		}
		if speaker := strings.TrimSpace(item.SpeakerDisplay); speaker != "" {
			line = speaker + ": " + line
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	text := strings.TrimSpace(b.String())
	if text == "" {
		return "", fmt.Errorf("transcript normalized to empty text")
	}
	return text, nil
}
