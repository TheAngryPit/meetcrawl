package provider_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/calendar/provider"
	"github.com/TheAngryPit/meetcrawl/internal/gmeet/oauth"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

type syntheticCalendar struct{}

func (syntheticCalendar) RoundTrip(req *http.Request) (*http.Response, error) {
	const body = `{"items":[{"iCalUID":"synthetic-series","start":{"dateTime":"2026-02-01T10:00:00Z"}}]}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func TestListEventsWithOnlyKeychain(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	var warn bytes.Buffer
	opts := provider.Options{
		OAuthClientPath: filepath.Join(dir, "client.json"),
		TokenPath:       filepath.Join(dir, "token.json"),
		Warn:            &warn,
	}
	client := `{"installed":{"client_id":"synthetic","redirect_uris":["http://127.0.0.1"]}}`
	if err := os.WriteFile(opts.OAuthClientPath, []byte(client), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: syntheticCalendar{}})
	if events, err := provider.ListEvents(ctx, opts); err != nil || len(events) != 0 || warn.Len() != 0 {
		t.Fatalf("no login: events=%v err=%v warnings=%q", events, err, warn.String())
	}
	store := oauth.DefaultTokenStore(opts.TokenPath)
	if where, err := store.Save(&oauth2.Token{AccessToken: "synthetic"}); err != nil || where != "keychain" {
		t.Fatalf("save to mock keychain: %q, %v", where, err)
	}
	events, err := provider.ListEvents(ctx, opts)
	if err != nil || len(events) != 1 || events[0].ICalUID != "synthetic-series" || warn.Len() != 0 {
		t.Fatalf("keychain login: events=%v err=%v warnings=%q", events, err, warn.String())
	}
}

func TestListEventsNoAuthDegrades(t *testing.T) {
	t.Parallel()
	events, err := provider.ListEvents(context.Background(), provider.Options{
		OAuthClientPath: filepath.Join(t.TempDir(), "missing-client.json"),
		TokenPath:       filepath.Join(t.TempDir(), "missing-token.json"),
	})
	if err != nil {
		t.Fatalf("ListEvents() err = %v", err)
	}
	if events != nil {
		t.Fatalf("ListEvents() = %#v, want nil without auth", events)
	}
}

func TestListEventsAuthPresentWarnsOnClientFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	clientPath := filepath.Join(dir, "oauth-client.json")
	tokenPath := filepath.Join(dir, "token.json")
	if err := os.WriteFile(clientPath, []byte("not-valid-oauth-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	events, err := provider.ListEvents(context.Background(), provider.Options{
		OAuthClientPath: clientPath,
		TokenPath:       tokenPath,
		Warn:            &warn,
	})
	if err != nil {
		t.Fatalf("ListEvents() err = %v", err)
	}
	if events != nil {
		t.Fatalf("ListEvents() = %#v, want nil on client failure", events)
	}
	msg := warn.String()
	if msg == "" {
		t.Fatal("expected warning on stderr when auth files exist but client fails")
	}
	if strings.Contains(msg, "token") && strings.Contains(strings.ToLower(msg), "secret") {
		t.Fatalf("warning must not include secrets: %q", msg)
	}
	if !strings.Contains(msg, "calendar enrichment skipped") {
		t.Fatalf("warning = %q, want skip prefix", msg)
	}
}

func TestListEventsFixtureDir(t *testing.T) {
	t.Parallel()
	repo := mustRepoRoot(t)
	dir := filepath.Join(repo, "testdata", "fixtures", "calendar", "synthetic")
	events, err := provider.ListEvents(context.Background(), provider.Options{FixtureDir: dir})
	if err != nil {
		t.Fatalf("ListEvents() err = %v", err)
	}
	if len(events) != 1 || events[0].ICalUID != "cal-synthetic-001" {
		t.Fatalf("events = %#v, want one synthetic event", events)
	}
}

func mustRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
