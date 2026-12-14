package build

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/calendar/enrich"
	calprovider "github.com/TheAngryPit/meetcrawl/internal/calendar/provider"
	"github.com/TheAngryPit/meetcrawl/internal/index"
	"github.com/TheAngryPit/meetcrawl/internal/index/archive"
	"github.com/TheAngryPit/meetcrawl/internal/index/crawler"
	"github.com/TheAngryPit/meetcrawl/internal/index/privacy"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

type SourceArchive struct {
	Kind source.Kind
	Path string
}

type Options struct {
	IndexDBPath   string
	Sources       []SourceArchive
	Privacy       privacy.Config
	Calendar      calprovider.Options
	ReuseCalendar bool
}

type Result struct {
	Meetings    int `json:"meetings"`
	Contents    int `json:"contents"`
	SourceLinks int `json:"source_links"`
	// SkippedSources lists archive paths that do not exist yet (source never synced).
	SkippedSources []string `json:"skipped_sources,omitempty"`
}

func Run(ctx context.Context, opts Options) (Result, error) {
	if err := opts.Privacy.Validate(); err != nil {
		return Result{}, err
	}
	var rows []crawler.Row
	var skipped []string
	for _, src := range opts.Sources {
		if !registry.RegisteredKind(src.Kind) {
			return Result{}, fmt.Errorf("index: unregistered source kind %q", src.Kind)
		}
		if _, err := os.Stat(src.Path); errors.Is(err, fs.ErrNotExist) {
			skipped = append(skipped, src.Path)
			continue
		}
		loaded, err := crawler.LoadArtifacts(ctx, src.Path, src.Kind)
		if err != nil {
			return Result{}, err
		}
		rows = append(rows, loaded...)
	}
	if len(rows) == 0 {
		return Result{}, fmt.Errorf("index: no artifacts in crawler archives")
	}
	if opts.ReuseCalendar {
		prior, err := archive.OpenReadOnly(ctx, opts.IndexDBPath)
		if err != nil {
			return Result{}, err
		}
		saved, err := prior.SavedOccurrences(ctx)
		prior.Close()
		if err != nil {
			return Result{}, err
		}
		for i, r := range rows {
			if event, ok := saved[[3]string{string(r.Source), r.SourceID, r.ProvenanceHash}]; ok {
				rows[i].Scheduled = &event
			}
		}
	} else {
		events, err := calprovider.ListEvents(ctx, opts.Calendar)
		if err != nil {
			return Result{}, fmt.Errorf("index: calendar enrichment: %w", err)
		}
		if err := enrich.ApplyRows(rows, events); err != nil {
			return Result{}, err
		}
	}
	meetingIDs, err := index.AssignMeetingIDs(rows)
	if err != nil {
		return Result{}, err
	}
	for i := range rows {
		rows[i].Privacy = opts.Privacy.ClassFor(rows[i])
	}
	meetings, contents, err := assemble(rows, meetingIDs)
	if err != nil {
		return Result{}, err
	}
	store, err := archive.Open(ctx, opts.IndexDBPath)
	if err != nil {
		return Result{}, err
	}
	defer store.Close()
	finishedAt := time.Now().UTC()
	if err := store.ReplaceIndex(ctx, meetings, contents, finishedAt); err != nil {
		return Result{}, err
	}
	sourceLinks := 0
	for _, content := range contents {
		sourceLinks += len(content.Sources)
	}
	return Result{
		Meetings:    len(meetings),
		Contents:    len(contents),
		SourceLinks: sourceLinks,

		SkippedSources: skipped,
	}, nil
}

func assemble(rows []crawler.Row, meetingIDs map[int]string) ([]archive.MeetingRecord, []archive.ContentRecord, error) {
	byMeeting := map[string][]int{}
	for i := range rows {
		id := meetingIDs[i]
		byMeeting[id] = append(byMeeting[id], i)
	}
	meetingKeys := sortedKeys(byMeeting)
	var meetings []archive.MeetingRecord
	var contents []archive.ContentRecord
	for _, meetingID := range meetingKeys {
		idxs := byMeeting[meetingID]
		meetingRows := make([]crawler.Row, len(idxs))
		for j, idx := range idxs {
			meetingRows[j] = rows[idx]
		}
		fidelitySet := map[source.Fidelity]struct{}{}
		privacyClasses := make([]source.PrivacyClass, len(meetingRows))
		for i, row := range meetingRows {
			fidelitySet[row.Fidelity] = struct{}{}
			privacyClasses[i] = row.Privacy
		}
		privacyClass := index.StrictestPrivacy(privacyClasses)
		if privacyClass == source.PrivacyRestricted && hasOriginalStart(meetingRows) {
			meetingID = restrictedAnchorMeetingID(meetingID, meetingRows)
		}
		var fidelities []source.Fidelity
		for f := range fidelitySet {
			fidelities = append(fidelities, f)
		}
		sort.Slice(fidelities, func(i, j int) bool {
			return fidelities[i].Rank() < fidelities[j].Rank()
		})
		ical, eventStart, originalStart := calendarFields(meetingID, meetingRows)
		meetings = append(meetings, archive.MeetingRecord{
			MeetingID:        meetingID,
			BestFidelity:     index.BestMeetingFidelity(meetingRows),
			Privacy:          privacyClass,
			ICalUID:          ical,
			EventStartUTC:    eventStart,
			OriginalStartUTC: originalStart,
			Fidelities:       fidelities,
		})
		contentGroups := map[string][]int{}
		for _, idx := range idxs {
			hash := rows[idx].ContentHash
			contentGroups[hash] = append(contentGroups[hash], idx)
		}
		for _, hash := range sortedKeys(contentGroups) {
			group := contentGroups[hash]
			sort.Slice(group, func(i, j int) bool {
				a, b := rows[group[i]], rows[group[j]]
				if a.Source.String() != b.Source.String() {
					return a.Source.String() < b.Source.String()
				}
				return a.SourceID < b.SourceID
			})
			first := rows[group[0]]
			content := archive.ContentRecord{
				MeetingID:      meetingID,
				ContentHash:    hash,
				NormalizedText: first.NormalizedText,
				Fidelity:       bestContentFidelity(group, rows),
				Language:       first.Language,
			}
			for _, idx := range group {
				row := rows[idx]
				content.Sources = append(content.Sources, archive.SourceLink{
					Source:         row.Source.String(),
					SourceID:       row.SourceID,
					SourceRevision: row.SourceRevision,
					ProvenanceHash: row.ProvenanceHash,
					Fidelity:       row.Fidelity,
					WindowStart:    formatUTC(row.WindowStart),
					WindowEnd:      formatUTC(row.WindowEnd),
					Participants:   row.Participants,
				})
			}
			contents = append(contents, content)
		}
	}
	sort.Slice(contents, func(i, j int) bool {
		if contents[i].MeetingID != contents[j].MeetingID {
			return contents[i].MeetingID < contents[j].MeetingID
		}
		return contents[i].ContentHash < contents[j].ContentHash
	})
	return meetings, contents, nil
}

func hasOriginalStart(rows []crawler.Row) bool {
	for _, row := range rows {
		if !row.Occurrence().OriginalStart.IsZero() {
			return true
		}
	}
	return false
}

// restrictedAnchorMeetingID binds an allowlist entry to the archived source
// content and metadata. Calendar schedule fields are deliberately excluded so
// a reschedule does not invalidate permission for an unchanged recording.
func restrictedAnchorMeetingID(meetingID string, rows []crawler.Row) string {
	type sourceFingerprint struct {
		Kind         string `json:"kind"`
		SourceID     string `json:"source_id"`
		ContentHash  string `json:"content_hash"`
		Revision     string `json:"revision"`
		Fidelity     string `json:"fidelity"`
		Language     string `json:"language"`
		WindowStart  string `json:"window_start"`
		WindowEnd    string `json:"window_end"`
		Participants string `json:"participants"`
	}
	encoded := make([]string, 0, len(rows))
	for _, row := range rows {
		data, _ := json.Marshal(sourceFingerprint{
			Kind:         row.Source.String(),
			SourceID:     row.SourceID,
			ContentHash:  row.ContentHash,
			Revision:     row.SourceRevision,
			Fidelity:     row.Fidelity.String(),
			Language:     row.Language,
			WindowStart:  formatUTC(row.WindowStart),
			WindowEnd:    formatUTC(row.WindowEnd),
			Participants: row.Participants,
		})
		encoded = append(encoded, string(data))
	}
	sort.Strings(encoded)
	payload, _ := json.Marshal(encoded)
	sum := sha256.Sum256(append([]byte("restricted-calendar-occurrence-v1|"+meetingID+"|"), payload...))
	return hex.EncodeToString(sum[:])
}

func formatUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func calendarFields(meetingID string, rows []crawler.Row) (string, string, string) {
	if strings.HasPrefix(meetingID, "adhoc:") {
		return "", "", ""
	}
	var earliest calendar.Event
	for _, row := range rows {
		ev := row.Occurrence()
		if ev.ICalUID == "" || ev.Start.IsZero() {
			continue
		}
		preferOriginal := ev.Start.Equal(earliest.Start) && earliest.OriginalStart.IsZero() && !ev.OriginalStart.IsZero()
		if earliest.Start.IsZero() || ev.Start.Before(earliest.Start) || preferOriginal {
			earliest = ev
		}
	}
	return earliest.ICalUID, formatUTC(earliest.Start), formatUTC(earliest.OriginalStart)
}

func bestContentFidelity(idxs []int, rows []crawler.Row) source.Fidelity {
	var best source.Fidelity
	for _, idx := range idxs {
		best = source.BestFidelity(best, rows[idx].Fidelity)
	}
	return best
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
