package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/calendar"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	ckstore "github.com/openclaw/crawlkit/store"
)

// ReadOnlyStore opens meetcrawl.db with crawlkit's read-only SQLite mode.
type ReadOnlyStore struct {
	inner *ckstore.Store
}

func OpenReadOnly(ctx context.Context, path string) (*ReadOnlyStore, error) {
	inner, err := ckstore.OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	var meetings int
	if err := inner.DB().QueryRowContext(ctx, `select count(*) from sqlite_master where type='table' and name='meetings'`).Scan(&meetings); err != nil {
		_ = inner.Close()
		return nil, err
	}
	if meetings == 0 {
		_ = inner.Close()
		return nil, fmt.Errorf("index database %s is missing meetings table (run meetcrawl index)", path)
	}
	for _, add := range addedColumns {
		has, err := hasColumn(ctx, inner.DB(), add.table, add.column)
		if err != nil {
			_ = inner.Close()
			return nil, err
		}
		if !has {
			_ = inner.Close()
			return nil, fmt.Errorf("index database %s was built by an older meetcrawl (run meetcrawl index)", path)
		}
	}
	return &ReadOnlyStore{inner: inner}, nil
}

func (s *ReadOnlyStore) Close() error {
	if s == nil || s.inner == nil {
		return nil
	}
	return s.inner.Close()
}

func (s *ReadOnlyStore) Status(ctx context.Context) (Status, error) {
	status := Status{DBPath: s.inner.Path()}
	var last sql.NullString
	err := s.inner.DB().QueryRowContext(ctx, `
select (select count(*) from meetings),
       (select count(*) from meeting_contents),
       (select count(*) from content_sources),
       (select max(finished_at) from index_runs)
`).Scan(&status.Meetings, &status.Contents, &status.Sources, &last)
	if err != nil {
		return Status{}, err
	}
	if last.Valid {
		if ts, err := time.Parse(time.RFC3339Nano, last.String); err == nil {
			status.LastIndex = ts
		}
	}
	return status, nil
}

type MeetingSummary struct {
	MeetingID    string `json:"meeting_id"`
	BestFidelity string `json:"best_fidelity"`
	PrivacyClass string `json:"privacy_class"`
	// StartUTC is the earliest start any source reports, when one does.
	StartUTC string `json:"start_utc,omitempty"`
}

type MeetingDetail struct {
	MeetingID     string           `json:"meeting_id"`
	BestFidelity  string           `json:"best_fidelity"`
	PrivacyClass  string           `json:"privacy_class"`
	ICalUID       string           `json:"ical_uid,omitempty"`
	EventStartUTC string           `json:"event_start_utc,omitempty"`
	StartUTC      string           `json:"start_utc,omitempty"`
	Fidelities    []string         `json:"fidelities"`
	Contents      []MeetingContent `json:"contents"`
}

type MeetingContent struct {
	ContentHash    string `json:"content_hash"`
	Fidelity       string `json:"fidelity"`
	Language       string `json:"language"`
	NormalizedText string `json:"normalized_text"`
	// Sources are the recorder records this text came from. A text that two
	// recorders captured identically lists both.
	Sources []ContentSource `json:"sources"`
}

// ContentSource is where one stored text came from. Participants is the
// source's own invite list, a claim and not proof of who attended or spoke.
type ContentSource struct {
	Source         string          `json:"source"`
	SourceID       string          `json:"source_id"`
	SourceRevision string          `json:"source_revision,omitempty"`
	StartUTC       string          `json:"start_utc,omitempty"`
	EndUTC         string          `json:"end_utc,omitempty"`
	Participants   json.RawMessage `json:"participants,omitempty"`
}

// participantsJSON returns the stored participants as JSON: as is when it
// already is JSON, otherwise as a JSON string. Empty stays absent.
func participantsJSON(raw string) json.RawMessage {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if json.Valid([]byte(raw)) {
		return json.RawMessage(raw)
	}
	quoted, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	return quoted
}

func (s *ReadOnlyStore) Search(ctx context.Context, query string, limit int, allow RestrictedAllowlist) ([]SearchHit, error) {
	filter, args := privacyFilterSQL(allow, "m")
	return s.search(ctx, query, limit, filter, args)
}

func (s *ReadOnlyStore) SearchOwner(ctx context.Context, query string, limit int) ([]SearchHit, error) {
	var indexed bool
	if err := s.inner.DB().QueryRowContext(ctx, `select exists(select 1 from index_runs)`).Scan(&indexed); err != nil {
		return nil, err
	}
	if !indexed {
		return nil, fmt.Errorf("index database %s has no completed run (run meetcrawl index)", s.inner.Path())
	}
	return s.search(ctx, query, limit, "1 = 1", nil)
}

func (s *ReadOnlyStore) search(ctx context.Context, query string, limit int, filter string, args []any) ([]SearchHit, error) {
	if limit <= 0 {
		limit = 50
	}
	ftsQuery := ckstore.FTS5TokenQuery(query)
	if ftsQuery == "" {
		return nil, fmt.Errorf("empty search query")
	}
	args = append([]any{ftsQuery}, args...)
	args = append(args, limit)
	rows, err := s.inner.DB().QueryContext(ctx, fmt.Sprintf(`
select c.meeting_id, snippet(meeting_contents_fts, 0, '', '', '…', 32)
from meeting_contents_fts
join meeting_contents c on c.rowid = meeting_contents_fts.rowid
join meetings m on m.meeting_id = c.meeting_id
where meeting_contents_fts match ?
  and %s
limit ?
`, filter), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []SearchHit
	for rows.Next() {
		var hit SearchHit
		if err := rows.Scan(&hit.MeetingID, &hit.Snippet); err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

func (s *ReadOnlyStore) ListMeetings(ctx context.Context, limit int, allow RestrictedAllowlist) ([]MeetingSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	filter, args := privacyFilterSQL(allow, "m")
	args = append(args, limit)
	rows, err := s.inner.DB().QueryContext(ctx, fmt.Sprintf(`
select m.meeting_id, m.best_fidelity, m.privacy_class,
  (select min(s.window_start) from content_sources s
    where s.meeting_id = m.meeting_id and s.window_start != '')
from meetings m
where %s
order by m.meeting_id
limit ?
`, filter), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MeetingSummary
	for rows.Next() {
		var item MeetingSummary
		var start sql.NullString
		if err := rows.Scan(&item.MeetingID, &item.BestFidelity, &item.PrivacyClass, &start); err != nil {
			return nil, err
		}
		item.StartUTC = start.String
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *ReadOnlyStore) GetMeeting(ctx context.Context, meetingID string, allow RestrictedAllowlist) (MeetingDetail, error) {
	meetingID = strings.TrimSpace(meetingID)
	if meetingID == "" {
		return MeetingDetail{}, fmt.Errorf("meeting_id is required")
	}
	var detail MeetingDetail
	var ical, start sql.NullString
	err := s.inner.DB().QueryRowContext(ctx, `
select meeting_id, best_fidelity, privacy_class, ical_uid, event_start_utc
from meetings where meeting_id = ?
`, meetingID).Scan(&detail.MeetingID, &detail.BestFidelity, &detail.PrivacyClass, &ical, &start)
	if err == sql.ErrNoRows {
		return MeetingDetail{}, fmt.Errorf("meeting not found")
	}
	if err != nil {
		return MeetingDetail{}, err
	}
	if ical.Valid {
		detail.ICalUID = ical.String
	}
	if start.Valid {
		detail.EventStartUTC = start.String
	}
	if !allow.Visible(source.PrivacyClass(detail.PrivacyClass), detail.MeetingID) {
		return MeetingDetail{}, fmt.Errorf("meeting not found")
	}
	fRows, err := s.inner.DB().QueryContext(ctx, `
select fidelity from meeting_fidelities where meeting_id = ? order by fidelity
`, meetingID)
	if err != nil {
		return MeetingDetail{}, err
	}
	defer fRows.Close()
	for fRows.Next() {
		var fidelity string
		if err := fRows.Scan(&fidelity); err != nil {
			return MeetingDetail{}, err
		}
		detail.Fidelities = append(detail.Fidelities, fidelity)
	}
	if err := fRows.Err(); err != nil {
		return MeetingDetail{}, err
	}
	cRows, err := s.inner.DB().QueryContext(ctx, `
select content_hash, fidelity, language, normalized_text
from meeting_contents where meeting_id = ? order by fidelity, content_hash
`, meetingID)
	if err != nil {
		return MeetingDetail{}, err
	}
	defer cRows.Close()
	for cRows.Next() {
		var c MeetingContent
		if err := cRows.Scan(&c.ContentHash, &c.Fidelity, &c.Language, &c.NormalizedText); err != nil {
			return MeetingDetail{}, err
		}
		detail.Contents = append(detail.Contents, c)
	}
	if err := cRows.Err(); err != nil {
		return MeetingDetail{}, err
	}
	sRows, err := s.inner.DB().QueryContext(ctx, `
select content_hash, source, source_id, source_revision, window_start, window_end, participants
from content_sources where meeting_id = ? order by source, source_id
`, meetingID)
	if err != nil {
		return MeetingDetail{}, err
	}
	defer sRows.Close()
	byHash := map[string]int{}
	for i := range detail.Contents {
		detail.Contents[i].Sources = []ContentSource{}
		byHash[detail.Contents[i].ContentHash] = i
	}
	for sRows.Next() {
		var hash, participants string
		var src ContentSource
		if err := sRows.Scan(&hash, &src.Source, &src.SourceID, &src.SourceRevision, &src.StartUTC, &src.EndUTC, &participants); err != nil {
			return MeetingDetail{}, err
		}
		src.Participants = participantsJSON(participants)
		if i, ok := byHash[hash]; ok {
			detail.Contents[i].Sources = append(detail.Contents[i].Sources, src)
		}
		if src.StartUTC != "" && (detail.StartUTC == "" || src.StartUTC < detail.StartUTC) {
			detail.StartUTC = src.StartUTC
		}
	}
	return detail, sRows.Err()
}

// RestrictedAllowlist lists meeting_ids that may surface despite restricted class.
type RestrictedAllowlist map[string]struct{}

func NewRestrictedAllowlist(ids []string) RestrictedAllowlist {
	out := make(RestrictedAllowlist, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func (a RestrictedAllowlist) Visible(class source.PrivacyClass, meetingID string) bool {
	if class != source.PrivacyRestricted {
		return true
	}
	_, ok := a[meetingID]
	return ok
}

func privacyFilterSQL(allow RestrictedAllowlist, alias string) (string, []any) {
	col := alias + ".privacy_class"
	idCol := alias + ".meeting_id"
	if len(allow) == 0 {
		return col + ` != ?`, []any{string(source.PrivacyRestricted)}
	}
	placeholders := make([]string, 0, len(allow))
	args := []any{string(source.PrivacyRestricted)}
	for id := range allow {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	return fmt.Sprintf(`(%s != ? or %s in (%s))`, col, idCol, strings.Join(placeholders, ",")), args
}

// SavedOccurrences returns the last indexed schedule for unchanged source rows.
func (s *ReadOnlyStore) SavedOccurrences(ctx context.Context) (map[[3]string]calendar.Event, error) {
	hasOriginalStart, err := hasColumn(ctx, s.inner.DB(), "meetings", "original_start_utc")
	if err != nil {
		return nil, err
	}
	originalExpr := "''"
	if hasOriginalStart {
		originalExpr = "coalesce(original_start_utc,'')"
	}
	query := `select source,source_id,provenance_hash,ical_uid,event_start_utc,` + originalExpr + `
 from content_sources join meetings using(meeting_id)
 where coalesce(ical_uid,'') <> '' and coalesce(event_start_utc,'') <> ''`
	rows, err := s.inner.DB().QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[[3]string]calendar.Event{}
	for rows.Next() {
		var key [3]string
		var uid, start, originalStart string
		if err := rows.Scan(&key[0], &key[1], &key[2], &uid, &start, &originalStart); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, start)
		if err != nil {
			return nil, err
		}
		event := calendar.Event{ICalUID: uid, Start: t.UTC()}
		if originalStart != "" {
			original, err := time.Parse(time.RFC3339Nano, originalStart)
			if err != nil {
				return nil, err
			}
			event.OriginalStart = original.UTC()
		}
		result[key] = event
	}
	return result, rows.Err()
}
