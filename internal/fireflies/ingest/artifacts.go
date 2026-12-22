package ingest

import (
	"context"
	"fmt"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/fireflies/api"
	"github.com/TheAngryPit/meetcrawl/internal/fireflies/archive"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type Options struct {
	CrawlerVersion string
}

func BuildArtifacts(ctx context.Context, client api.Client, opts Options) ([]archive.StoredArtifact, int, error) {
	transcripts, err := client.ListTranscriptsForSync(ctx)
	if err != nil {
		return nil, 0, err
	}
	if len(transcripts) == 0 {
		return nil, 0, fmt.Errorf("no fireflies transcripts returned")
	}
	version := strings.TrimSpace(opts.CrawlerVersion)
	if version == "" {
		version = "fireflyescrawl-dev"
	}
	var out []archive.StoredArtifact
	skipped := 0
	for _, summary := range transcripts {
		tr := summary.Summary
		sentences, err := history.FetchTranscript(ctx, summary, tr.ID, client.Sentences)
		if err != nil {
			return nil, 0, err
		}
		if len(sentences) == 0 {
			skipped++
			continue
		}
		text, err := NormalizeTranscript(sentences)
		if err != nil {
			return nil, 0, err
		}
		start, end := summary.Start, summary.End
		if start.IsZero() {
			detail := api.TranscriptDetail{
				ID:         tr.ID,
				Date:       tr.Date,
				DateString: tr.DateString,
				Duration:   0,
			}
			start, end, err = api.WindowFromDetail(detail, sentences)
			if err != nil {
				return nil, 0, err
			}
		} else if end.IsZero() {
			if _, wEnd, wErr := api.WindowFromDetail(api.TranscriptDetail{ID: tr.ID, Date: tr.Date, DateString: tr.DateString}, sentences); wErr == nil {
				end = wEnd
			}
		}
		revision := strings.TrimSpace(summary.Revision)
		if revision == "" {
			revision = api.RevisionFromDetail(api.TranscriptDetail{Date: tr.Date, DateString: tr.DateString})
		}
		original, err := history.TranscriptOriginal(tr.ID, revision, sentences)
		if err != nil {
			return nil, 0, err
		}
		artifact := source.Artifact{
			Identity: source.Identity{
				Kind:     source.KindFireflies,
				SourceID: tr.ID,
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
			CalendarEventID: summary.CalendarID,
		})
		if err := history.StageTranscript(ctx, summary, out[len(out)-1]); err != nil {
			return nil, 0, err
		}
	}
	if len(out) == 0 {
		return nil, 0, fmt.Errorf("none of the %d meetings has a transcript", len(transcripts))
	}
	return out, skipped, nil
}

func NormalizeTranscript(sentences []api.Sentence) (string, error) {
	var b strings.Builder
	for _, item := range sentences {
		line := strings.TrimSpace(item.Text)
		if line == "" {
			continue
		}
		if speaker := strings.TrimSpace(item.SpeakerName); speaker != "" {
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
