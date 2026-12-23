package teams

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	fixturesafe "github.com/TheAngryPit/meetcrawl/internal/adapters/fixture"
	"github.com/TheAngryPit/meetcrawl/internal/exportcrawl/parse"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/secret"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	"github.com/TheAngryPit/meetcrawl/internal/transcriptarchive"
)

const graphEndpoint = "https://graph.microsoft.com/v1.0"
const maxTranscript = 32 << 20

type Adapter struct {
	DBPath, TokenRef, FixtureDir, CrawlerVersion string
	MeetingIDs                                   []string
	Secrets                                      secret.Provider
	client                                       *http.Client
	endpoint                                     string
}

type item struct {
	ID       string `json:"id"`
	Created  string `json:"createdDateTime"`
	Modified string `json:"lastModifiedDateTime"`
}

type page struct {
	Value *[]item `json:"value"`
	Next  string  `json:"@odata.nextLink"`
}

type fixture struct {
	Meetings map[string]fixtureMeeting `json:"meetings"`
}

type fixtureMeeting struct {
	Transcripts *[]fixtureTranscript `json:"transcripts"`
	Recordings  *[]fixtureRecording  `json:"recordings"`
}

type fixtureTranscript struct {
	item
	VTT string `json:"vtt"`
}

type fixtureRecording struct {
	item
	Data []byte `json:"data"`
}

type graph struct {
	client          *http.Client
	endpoint, token string
	fixture         *fixture
	meetings        []string
}

var errUnsupported = errors.New("teams: unsupported transcript or fixture schema")

func (a Adapter) Kind() source.Kind { return source.KindTeams }

func (a Adapter) graph(ctx context.Context) (*graph, error) {
	if strings.TrimSpace(a.DBPath) == "" || a.DBPath == ":memory:" || strings.HasPrefix(a.DBPath, "file:") {
		return nil, errors.New("teams: archive filesystem path required")
	}
	meetings := append([]string(nil), a.MeetingIDs...)
	var fixtureData *fixture
	if a.FixtureDir != "" {
		raw, err := fixturesafe.Read(a.FixtureDir, "meetings.json", maxTranscript)
		if err != nil {
			return nil, errUnsupported
		}
		var f fixture
		if json.Unmarshal(raw, &f) != nil || f.Meetings == nil {
			return nil, errUnsupported
		}
		fixtureData = &f
		if len(meetings) == 0 {
			for id := range f.Meetings {
				meetings = append(meetings, id)
			}
			sort.Strings(meetings)
		}
	}
	if len(meetings) == 0 {
		return nil, errors.New("teams: explicit online meeting IDs required; other meetings are unknown")
	}
	seen := map[string]bool{}
	for _, id := range meetings {
		if !validID(id) || seen[id] {
			return nil, errors.New("teams: invalid or duplicate meeting ID")
		}
		seen[id] = true
	}
	if fixtureData != nil {
		return &graph{fixture: fixtureData, meetings: meetings}, nil
	}
	if a.Secrets == nil || strings.TrimSpace(a.TokenRef) == "" {
		return nil, errors.New("teams: secret provider and token reference required")
	}
	token, err := a.Secrets.Resolve(ctx, a.TokenRef)
	if err != nil || strings.TrimSpace(token) == "" {
		return nil, errors.New("teams: cannot resolve access token")
	}
	endpoint := graphEndpoint
	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: time.Minute, TLSHandshakeTimeout: 15 * time.Second, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if a.client != nil {
		client = a.client
	}
	if a.endpoint != "" {
		endpoint = a.endpoint
	}
	return &graph{endpoint: endpoint, client: client, token: token, meetings: meetings}, nil
}

func (g *graph) request(ctx context.Context, address, accept string) (*http.Response, error) {
	u, e := url.Parse(address)
	base, b := url.Parse(g.endpoint)
	if e != nil || b != nil || u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil || u.Fragment != "" {
		return nil, errors.New("teams: invalid Graph URL")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if e != nil {
		return nil, errors.New("teams: invalid Graph request")
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Accept", accept)
	r, e := g.client.Do(req)
	if e != nil {
		return nil, errors.New("teams: Graph request failed")
	}
	return r, nil
}

func (g *graph) list(ctx context.Context, meeting, kind string) ([]item, error) {
	if g.fixture != nil {
		f, ok := g.fixture.Meetings[meeting]
		if !ok {
			return nil, errUnsupported
		}
		var out []item
		if kind == "transcripts" {
			if f.Transcripts == nil {
				return nil, errUnsupported
			}
			for _, t := range *f.Transcripts {
				out = append(out, t.item)
			}
		} else {
			if f.Recordings == nil {
				return nil, errUnsupported
			}
			for _, t := range *f.Recordings {
				out = append(out, t.item)
			}
		}
		return validateItems(out)
	}
	address := g.endpoint + "/me/onlineMeetings/" + url.PathEscape(meeting) + "/" + kind
	first, _ := url.Parse(address)
	firstPath := first.EscapedPath()
	visited := map[string]bool{}
	ids := map[string]bool{}
	var all []item
	for address != "" {
		if len(visited) >= 10000 || visited[address] {
			return nil, errors.New("teams: invalid pagination")
		}
		visited[address] = true
		u, err := url.Parse(address)
		if err != nil || u.EscapedPath() != firstPath {
			return nil, errors.New("teams: invalid pagination path")
		}
		resp, err := g.request(ctx, address, "application/json")
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("teams: Graph listing HTTP %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
		resp.Body.Close()
		if err != nil || len(body) > 8<<20 {
			return nil, errors.New("teams: invalid Graph listing")
		}
		var p page
		if json.Unmarshal(body, &p) != nil || p.Value == nil {
			return nil, errors.New("teams: unsupported Graph listing")
		}
		for _, x := range *p.Value {
			if !validID(x.ID) || ids[x.ID] {
				return nil, errors.New("teams: invalid or duplicate item ID")
			}
			ids[x.ID] = true
			all = append(all, x)
		}
		address = p.Next
	}
	return all, nil
}

func validateItems(xs []item) ([]item, error) {
	seen := map[string]bool{}
	for _, x := range xs {
		if !validID(x.ID) || seen[x.ID] {
			return nil, errors.New("teams: invalid or duplicate item ID")
		}
		seen[x.ID] = true
	}
	return xs, nil
}

func validID(s string) bool {
	return s != "" && s != "." && s != ".." && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\r\n\x00")
}

func sourceID(meeting, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(meeting)) + "." + base64.RawURLEncoding.EncodeToString([]byte(id))
}

func (g *graph) content(ctx context.Context, meeting, kind, id string) (io.ReadCloser, int64, int, error) {
	if g.fixture != nil {
		f := g.fixture.Meetings[meeting]
		if kind == "transcripts" {
			for _, t := range *f.Transcripts {
				if t.ID == id {
					return io.NopCloser(strings.NewReader(t.VTT)), int64(len(t.VTT)), 200, nil
				}
			}
		} else {
			for _, r := range *f.Recordings {
				if r.ID == id {
					return io.NopCloser(bytes.NewReader(r.Data)), int64(len(r.Data)), 200, nil
				}
			}
		}
		return nil, 0, 404, nil
	}
	address := g.endpoint + "/me/onlineMeetings/" + url.PathEscape(meeting) + "/" + kind + "/" + url.PathEscape(id) + "/content"
	accept := "text/vtt"
	if kind == "recordings" {
		accept = "video/mp4"
	}
	resp, err := g.request(ctx, address, accept)
	if err != nil {
		return nil, 0, 0, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, 0, resp.StatusCode, nil
	}
	if resp.Header.Get("Content-Range") != "" {
		resp.Body.Close()
		return nil, 0, 0, errors.New("teams: partial content refused")
	}
	return resp.Body, resp.ContentLength, 200, nil
}

func (g *graph) transcript(ctx context.Context, meeting, id string) ([]byte, string, int, error) {
	if g.fixture != nil {
		r, _, status, err := g.content(ctx, meeting, "transcripts", id)
		if err != nil || status != 200 {
			return nil, "", status, err
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, maxTranscript+1))
		if len(b) > maxTranscript {
			return nil, "", 0, errors.New("teams: transcript too large")
		}
		return b, "text/vtt", status, err
	}
	address := g.endpoint + "/me/onlineMeetings/" + url.PathEscape(meeting) + "/transcripts/" + url.PathEscape(id) + "/content"
	resp, err := g.request(ctx, address, "text/vtt")
	if err != nil {
		return nil, "", 0, err
	}
	contentType := "text/vtt"
	if resp.StatusCode == http.StatusForbidden {
		body, e := io.ReadAll(io.LimitReader(resp.Body, 65537))
		resp.Body.Close()
		var envelope struct {
			Error struct {
				Inner struct {
					Code string `json:"code"`
				} `json:"innerError"`
			} `json:"error"`
		}
		if e != nil || len(body) > 65536 || json.Unmarshal(body, &envelope) != nil || envelope.Error.Inner.Code != "SpeakerAttributionNotAllowed" {
			return nil, "", http.StatusForbidden, nil
		}
		resp, err = g.request(ctx, address, "application/vnd.microsoft.graph.transcript+text")
		if err != nil {
			return nil, "", 0, err
		}
		contentType = "text/plain"
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", resp.StatusCode, nil
	}
	if resp.Header.Get("Content-Range") != "" {
		return nil, "", 0, errors.New("teams: partial content refused")
	}
	if contentType == "text/plain" {
		typ, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || typ != "application/vnd.microsoft.graph.transcript+text" {
			return nil, "", 0, errUnsupported
		}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxTranscript+1))
	if err != nil || len(raw) > maxTranscript {
		return nil, "", 0, errors.New("teams: transcript read failed")
	}
	return raw, contentType, 200, nil
}

func (a Adapter) Sync(ctx context.Context) (source.SyncOutcome, error) {
	fail := func(err error) (source.SyncOutcome, error) {
		return source.SyncOutcome{Code: source.OutcomeFailed}, err
	}
	g, err := a.graph(ctx)
	if err != nil {
		if errors.Is(err, errUnsupported) {
			return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema}, err
		}
		return fail(err)
	}
	version := a.CrawlerVersion
	if version == "" {
		version = "meetcrawl-dev"
	}
	ctx, finish, err := history.BeginBackfill(ctx, a.DBPath, archive.Open)
	if err != nil {
		return fail(err)
	}
	defer finish()
	var rows []history.StoredArtifact
	emptyMeetings := 0
	for _, meeting := range g.meetings {
		listingCtx, cancelListing := context.WithTimeout(ctx, 5*time.Minute)
		items, err := g.list(listingCtx, meeting, "transcripts")
		cancelListing()
		if err != nil {
			if g.fixture != nil {
				return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema}, err
			}
			return fail(err)
		}
		if len(items) == 0 {
			emptyMeetings++
		}
		for _, entry := range items {
			id := sourceID(meeting, entry.ID)
			pending, err := history.PendingOriginal(ctx, entry, id)
			if err != nil {
				return fail(err)
			}
			var raw []byte
			contentType := "text/vtt"
			if pending != nil {
				raw = pending.Bytes
				contentType = pending.ContentType
			} else {
				requestCtx, cancel := context.WithTimeout(ctx, time.Minute)
				var status int
				raw, contentType, status, err = g.transcript(requestCtx, meeting, entry.ID)
				cancel()
				if errors.Is(err, errUnsupported) {
					return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema}, err
				}
				if err != nil {
					return fail(err)
				}
				if status != 200 {
					return fail(fmt.Errorf("teams: transcript HTTP %d", status))
				}
			}
			var text string
			fidelity := source.FidelityTranscript
			switch contentType {
			case "text/vtt":
				text, fidelity, err = parse.Normalize(parse.FormatVTT, raw)
			case "text/plain":
				if !utf8.Valid(raw) || strings.TrimSpace(string(raw)) == "" {
					err = errors.New("invalid plain transcript")
				} else {
					text = strings.TrimSpace(string(raw))
				}
			default:
				err = errors.New("unknown transcript format")
			}
			if err != nil {
				return source.SyncOutcome{Code: source.OutcomeUnsupportedSchema}, errors.New("teams: unsupported transcript schema")
			}

			rev := source.ContentHash(string(raw))
			artifact := source.Artifact{Identity: source.Identity{Kind: a.Kind(), SourceID: id}, SourceRevision: rev, Fidelity: fidelity, Privacy: source.PrivacyPrivate, NormalizedText: text}
			row := history.StoredArtifact{Artifact: artifact, Originals: []history.OriginalRecord{{SourceID: id, Revision: rev, ContentType: contentType, Bytes: raw}}}
			if err := history.StageTranscript(ctx, entry, row); err != nil {
				return fail(err)
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return fail(errors.New("teams: no transcripts found in configured meeting IDs"))
	}
	counts := source.CaptureCounts{Listed: len(rows) + emptyMeetings, Captured: len(rows), NoTranscript: emptyMeetings}
	artifacts := make([]source.Artifact, len(rows))
	for i := range rows {
		artifacts[i] = rows[i].Artifact
	}
	outcome := source.SyncOutcome{Code: source.OutcomeOK, Capture: &counts, Artifacts: artifacts, Detail: "Counts cover returned transcripts and explicitly configured meeting IDs without transcripts. Other meetings are unknown."}
	if err = outcome.Validate(); err != nil {
		return fail(err)
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return fail(err)
	}
	defer store.Close()
	if err = store.ReplaceArtifacts(ctx, rows, counts, version, time.Now().UTC()); err != nil {
		return fail(err)
	}
	return outcome, nil
}

func (a Adapter) SyncFiles(ctx context.Context) (material.Report, error) {
	g, err := a.graph(ctx)
	if err != nil {
		return material.Report{}, err
	}
	store, err := archive.Open(ctx, a.DBPath)
	if err != nil {
		return material.Report{}, err
	}
	defer store.Close()
	return store.CaptureFiles(ctx, func(sink *material.Capture) error {
		for _, meeting := range g.meetings {
			listingCtx, cancelListing := context.WithTimeout(ctx, 5*time.Minute)
			items, err := g.list(listingCtx, meeting, "recordings")
			cancelListing()
			if err != nil {
				sink.ListingFailed()
				return err
			}
			for _, entry := range items {
				downloadCtx, cancel := context.WithTimeout(ctx, 2*time.Hour)
				r, size, status, err := g.content(downloadCtx, meeting, "recordings", entry.ID)
				if err != nil {
					cancel()
					sink.Skip(material.Failed)
					continue
				}
				if status != 200 {
					cancel()
					switch status {
					case 403:
						sink.Skip(material.DownloadDenied)
					case 404:
						sink.Skip(material.Missing)
					default:
						sink.Skip(material.Failed)
					}
					continue
				}
				reader := bufio.NewReader(r)
				head, e := reader.Peek(12)
				if e != nil || string(head[4:8]) != "ftyp" {
					r.Close()
					cancel()
					sink.Skip(material.Invalid)
					continue
				}
				rev := entry.Modified
				if rev == "" {
					rev = entry.Created
				}
				if rev == "" {
					rev = "provider-unspecified"
				}
				if size < 0 {
					size = -1
				}
				err = sink.Add(material.File{SourceID: sourceID(meeting, entry.ID), AssetID: entry.ID, Revision: rev, Kind: "recording", ContentType: "video/mp4", Size: size}, reader)
				r.Close()
				cancel()
				if err != nil {
					continue
				}
			}
		}
		return nil
	})
}
