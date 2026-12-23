package registry_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

func TestInterruptedTranscriptCommits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, filepath.Join(home, key))
	}
	cfg, _, err := config.Defaults()
	if err != nil {
		t.Fatal(err)
	}
	deps := registry.Deps{Config: config.ConfigView(cfg), CrawlerVersion: "test", Secrets: registry.MapSecrets{}}
	for _, name := range []registry.Name{"grain", "granola", "fireflies", "krisp", "circleback", "pocket", "fathom", "tldv", "zoom", "teams", "otter"} {
		t.Run(string(name), func(t *testing.T) {
			entry, _ := registry.EntryFor(name)
			path := entry.ArchivePath(deps.Config)
			if !entry.SupportsBackfill || !strings.HasPrefix(path, home+"/") {
				t.Fatal("missing opt-in or path outside temporary home")
			}
			if err := registry.EnsureSourceDirs(name, deps.Config); err != nil {
				t.Fatal(err)
			}
			a, err := registry.NewAdapter(name, deps, registry.SyncOptions{FixtureDir: filepath.Join("../../../testdata/fixtures", string(name), "supported")})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = a.Sync(t.Context()); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.Exec("create trigger interrupt before insert on sync_runs begin select raise(abort,'synthetic interruption'); end"); err != nil {
				t.Fatal(err)
			}
			ctx := history.RequestBackfill(t.Context())
			if _, err = a.Sync(ctx); err == nil || !strings.Contains(err.Error(), "synthetic interruption") {
				t.Fatalf("expected interruption, got %v", err)
			}
			check := func(wantPending, wantRuns int) {
				var pending, runs int
				if err := db.QueryRow("select (select count(*) from pending_transcripts),(select count(*) from sync_runs)").Scan(&pending, &runs); err != nil {
					t.Fatal(err)
				}
				if pending != wantPending || runs != wantRuns {
					t.Fatalf("pending=%d runs=%d", pending, runs)
				}
			}
			check(1, 1)
			if _, err = db.Exec("drop trigger interrupt"); err != nil {
				t.Fatal(err)
			}
			if _, err = a.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			check(0, 2)
		})
	}
}
