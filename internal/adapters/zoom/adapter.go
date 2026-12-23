package zoom

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	fixtureio "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/exportcrawl/parse"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/secret"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	"github.com/TheAngryPit/meetcrawl/internal/transcriptarchive"
)

// Adapter lists one user's cloud recordings in a bounded UTC date interval.
type Adapter struct {
	DBPath, TokenRef, FixtureDir, CrawlerVersion, From, To string
	Secrets                                                secret.Provider
	client                                                 *http.Client
}

type meeting struct {
	UUID                  string      `json:"uuid"`
	Start                 string      `json:"start_time"`
	Files                 []recording `json:"recording_files"`
	ParticipantAudioFiles []recording `json:"participant_audio_files"`
	RecordingCount        *int        `json:"recording_count"`
}

type recording struct {
	ID          string `json:"id"`
	FileType    string `json:"file_type"`
	Extension   string `json:"file_extension"`
	Status      string `json:"status"`
	DownloadURL string `json:"download_url"`
	Size        int64  `json:"file_size"`
}

type page struct {
	Meetings []meeting `json:"meetings"`
	Next     string    `json:"next_page_token"`
	Total    *int      `json:"total_records"`
}

type fixture struct {
	Meetings []meeting `json:"meetings"`
}

func (a Adapter) Kind() source.Kind { return source.KindZoom }

func (a Adapter) version() string {
	if strings.TrimSpace(a.CrawlerVersion) == "" {
		return "meetcrawl-zoom"
	}
	return a.CrawlerVersion
}

func (a Adapter) validate() error {
	if strings.TrimSpace(a.DBPath) == "" || a.DBPath == ":memory:" || strings.HasPrefix(a.DBPath, "file:") {
		return errors.New("zoom requires an archive filesystem path")
	}
	if a.FixtureDir != "" && a.From == "" && a.To == "" {
		return nil
	}
	from, e1 := time.Parse("2006-01-02", a.From)
	to, e2 := time.Parse("2006-01-02", a.To)
	nextMonthLastDay := time.Date(from.Year(), from.Month()+2, 0, 0, 0, 0, 0, time.UTC).Day()
	day := min(from.Day(), nextMonthLastDay)
	end := time.Date(from.Year(), from.Month()+1, day, 0, 0, 0, 0, time.UTC)
	if e1 != nil || e2 != nil || to.Before(from) || to.After(end) {
		return errors.New("zoom requires a UTC date range of at most one month")
	}
	return nil
}

func (a Adapter) token(ctx context.Context) (string, error) {
	if a.FixtureDir != "" {
		return "", nil
	}
	if a.Secrets == nil || strings.TrimSpace(a.TokenRef) == "" {
		return "", errors.New("zoom requires an OAuth token reference")
	}
	token, err := a.Secrets.Resolve(ctx, a.TokenRef)
	if err != nil || strings.TrimSpace(token) == "" {
		return "", errors.New("zoom OAuth token unavailable")
	}
	return token, nil
}

func cleanID(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n\x00") && !strings.Contains(s, "://")
}

func (a Adapter) meetings(ctx context.Context, token string) ([]meeting, error) {
	var rows []meeting
	if a.FixtureDir != "" {
		raw, err := fixtureio.Read(a.FixtureDir, "manifest.json", 16<<20)
		if err != nil || len(raw) > 16<<20 {
			return nil, errors.New("zoom unsupported fixture")
		}
		var f fixture
		if json.Unmarshal(raw, &f) != nil || f.Meetings == nil {
			return nil, errors.New("zoom unsupported fixture")
		}
		rows = f.Meetings
	} else {
		var err error
		rows, err = a.list(ctx, token)
		if err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	for _, m := range rows {
		if !cleanID(m.UUID) || seen[m.UUID] || m.Files == nil {
			return nil, errors.New("zoom invalid meeting listing")
		}
		if m.RecordingCount != nil && (*m.RecordingCount < 0 || *m.RecordingCount != len(m.Files)+len(m.ParticipantAudioFiles)) {
			return nil, errors.New("zoom incomplete recording listing")
		}
		seen[m.UUID] = true
		if _, err := time.Parse(time.RFC3339, m.Start); err != nil {
			return nil, errors.New("zoom invalid meeting time")
		}
		ids := map[string]bool{}
		for _, f := range m.Files {
			supported := strings.EqualFold(f.FileType, "TRANSCRIPT") || strings.EqualFold(f.FileType, "MP4")
			if f.ID == "" && !supported {
				continue
			}
			if !cleanID(f.ID) || ids[f.ID] {
				return nil, errors.New("zoom invalid recording identity")
			}
			ids[f.ID] = true
		}
	}
	return rows, nil
}

func (a Adapter) fixtureFile(name string) ([]byte, error) {
	return fixtureio.Read(a.FixtureDir, name, 16<<20)
}

func (a Adapter) readTranscript(ctx context.Context, token string, f recording) ([]byte, error) {
	if a.FixtureDir != "" {
		b, err := a.fixtureFile(f.DownloadURL)
		if err != nil || f.Size > 0 && int64(len(b)) != f.Size {
			return nil, errors.New("zoom transcript size mismatch")
		}
		return b, nil
	}
	res, err := a.download(ctx, token, f.DownloadURL)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" {
		return nil, errors.New("zoom transcript unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, (16<<20)+1))
	if err != nil || len(b) > 16<<20 || f.Size > 0 && int64(len(b)) != f.Size {
		return nil, errors.New("zoom transcript download failed")
	}
	return b, nil
}

func (a Adapter) Sync(ctx context.Context) (source.SyncOutcome, error) {
	fail := func(err error) (source.SyncOutcome, error) {
		return source.SyncOutcome{Code: source.OutcomeFailed, Detail: err.Error()}, err
	}
	if err := a.validate(); err != nil {
		return fail(err)
	}
	token, err := a.token(ctx)
	if err != nil {
		return fail(err)
	}
	rows, err := a.meetings(ctx, token)
	if err != nil {
		if a.FixtureDir != "" {
			return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema, Detail: err.Error()}, err
		}
		return fail(err)
	}
	ctx, finish, err := history.BeginBackfill(ctx, a.DBPath, archive.Open)
	if err != nil {
		return fail(err)
	}
	defer finish()
	var artifacts []history.StoredArtifact
	counts := source.CaptureCounts{Listed: len(rows)}
	for _, m := range rows {
		var transcript *recording
		unsupportedTranscript := false
		for i := range m.Files {
			f := &m.Files[i]
			if strings.EqualFold(f.FileType, "TRANSCRIPT") && !strings.EqualFold(f.Extension, "VTT") {
				unsupportedTranscript = true
			}
			if strings.EqualFold(f.FileType, "TRANSCRIPT") && strings.EqualFold(f.Extension, "VTT") {
				if transcript != nil {
					return fail(errors.New("zoom multiple transcripts require explicit reconciliation"))
				}
				transcript = f
			}
		}
		if transcript == nil {
			if unsupportedTranscript {
				counts.Unsupported++
			} else {
				counts.NoTranscript++
			}
			continue
		}
		if !strings.EqualFold(transcript.Status, "completed") || transcript.DownloadURL == "" {
			return fail(errors.New("zoom transcript unavailable"))
		}
		summary := *transcript
		summary.DownloadURL = ""
		raw, e := history.PendingTranscript(ctx, summary, m.UUID)
		if e == nil && raw == nil {
			raw, e = a.readTranscript(ctx, token, *transcript)
		}
		if e != nil {
			return fail(e)
		}
		text, _, e := parse.Normalize(parse.FormatVTT, raw)
		if e != nil {
			return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema}, errors.New("zoom invalid VTT transcript")
		}
		hash := sha256.Sum256(raw)
		rev := hex.EncodeToString(hash[:])
		start, _ := time.Parse(time.RFC3339, m.Start)
		artifact := source.Artifact{Identity: source.Identity{Kind: a.Kind(), SourceID: m.UUID}, SourceRevision: rev, Fidelity: source.FidelityTranscript, Privacy: source.PrivacyPrivate, NormalizedText: text, Window: source.Window{Start: start}, Language: "und"}
		row := history.StoredArtifact{Artifact: artifact, Originals: []history.OriginalRecord{{SourceID: m.UUID, Revision: rev, ContentType: "text/vtt", Bytes: raw}}}
		if err := history.StageTranscript(ctx, summary, row); err != nil {
			return fail(err)
		}
		artifacts = append(artifacts, row)
		counts.Captured++
	}
	if len(artifacts) == 0 {
		return fail(errors.New("zoom no transcript captured"))
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	if err = store.ReplaceArtifacts(ctx, artifacts, counts, a.version(), time.Now().UTC()); err != nil {
		return fail(err)
	}
	out := source.SyncOutcome{Code: source.OutcomeOK, Capture: &counts}
	for _, row := range artifacts {
		out.Artifacts = append(out.Artifacts, row.Artifact)
	}
	return out, nil
}

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	if err := a.validate(); err != nil {
		return material.Report{}, err
	}
	token, err := a.token(ctx)
	if err != nil {
		return material.Report{}, err
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return material.Report{}, err
	}
	defer store.Close()
	return store.CaptureFiles(ctx, func(sink *material.Capture) error {
		rows, e := a.meetings(ctx, token)
		if e != nil {
			sink.ListingFailed()
			return e
		}
		for _, m := range rows {
			for range m.ParticipantAudioFiles {
				sink.Skip(material.Unsupported)
			}
			for _, f := range m.Files {
				if !strings.EqualFold(f.FileType, "MP4") || !strings.EqualFold(f.Extension, "MP4") {
					sink.Skip(material.Unsupported)
					continue
				}
				if !strings.EqualFold(f.Status, "completed") || f.DownloadURL == "" {
					sink.Skip(material.Unavailable)
					continue
				}
				var body io.ReadCloser
				size := f.Size
				if a.FixtureDir != "" {
					raw, e := a.fixtureFile(f.DownloadURL)
					if e == nil && strings.HasSuffix(f.DownloadURL, ".b64") {
						raw, e = base64.StdEncoding.DecodeString(string(raw))
					}
					if e != nil {
						sink.Skip(material.Failed)
						continue
					}
					body = io.NopCloser(bytes.NewReader(raw))
					if size > 0 && int64(len(raw)) != size {
						sink.Skip(material.Invalid)
						continue
					}
					size = int64(len(raw))
				} else {
					res, e := a.download(ctx, token, f.DownloadURL)
					if e != nil {
						sink.Skip(material.Failed)
						continue
					}
					if res.StatusCode == http.StatusNotFound {
						res.Body.Close()
						sink.Skip(material.Missing)
						continue
					}
					if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
						res.Body.Close()
						sink.Skip(material.DownloadDenied)
						continue
					}
					if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" {
						res.Body.Close()
						sink.Skip(material.Failed)
						continue
					}
					body = res.Body
					if size <= 0 {
						size = res.ContentLength
					}
				}
				r := bufio.NewReader(body)
				head, e := r.Peek(12)
				if e != nil || string(head[4:8]) != "ftyp" {
					body.Close()
					sink.Skip(material.Invalid)
					continue
				}
				rev := f.ID
				if f.Size > 0 {
					rev = fmt.Sprintf("%s:%d", f.ID, f.Size)
				}
				e = sink.Add(material.File{SourceID: m.UUID, AssetID: f.ID, Revision: rev, Kind: "recording", ContentType: "video/mp4", Size: size}, r)
				body.Close()
				if e != nil {
					continue
				}
			}
		}
		return ctx.Err()
	})
}
