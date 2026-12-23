package registry

import (
	"context"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/otter"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/teams"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/zoom"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func registerCloud() {
	Register(Entry{
		Name: "zoom", Kind: source.KindZoom, Scope: "zoom SQLite archive", FileScope: "Zoom cloud MP4 recordings",
		SupportsBackfill: true, FileFixtures: true,
		ArchivePath: ConfigView.ZoomArchiveDB,
		Ready: func(ctx context.Context, d Deps) Readiness {
			ref, from, to := d.Config.ZoomConfig()
			if from == "" || to == "" {
				return skip("Zoom date range is not configured")
			}
			return tokenRefReady(ctx, d, ref)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			ref, from, to := d.Config.ZoomConfig()
			return zoom.Adapter{DBPath: d.Config.ZoomArchiveDB(), TokenRef: ref, From: from, To: to, Secrets: d.Secrets, FixtureDir: o.FixtureDir, CrawlerVersion: d.CrawlerVersion}
		},
	})
	Register(Entry{
		Name: "teams", Kind: source.KindTeams, Scope: "teams SQLite archive", FileScope: "Teams meeting MP4 recordings",
		SupportsBackfill: true, FileFixtures: true,
		ArchivePath: ConfigView.TeamsArchiveDB,
		Ready: func(ctx context.Context, d Deps) Readiness {
			ref, ids := d.Config.TeamsConfig()
			if len(ids) == 0 {
				return skip("Teams meeting IDs are not configured")
			}
			return tokenRefReady(ctx, d, ref)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			ref, ids := d.Config.TeamsConfig()
			return teams.Adapter{DBPath: d.Config.TeamsArchiveDB(), TokenRef: ref, MeetingIDs: ids, Secrets: d.Secrets, FixtureDir: o.FixtureDir, CrawlerVersion: d.CrawlerVersion}
		},
	})
	Register(Entry{
		Name: "otter", Kind: source.KindOtter, Scope: "otter SQLite archive", FileScope: "Otter MP3 recordings",
		SupportsBackfill: true, FileFixtures: true,
		ArchivePath: ConfigView.OtterArchiveDB,
		Ready:       func(ctx context.Context, d Deps) Readiness { return tokenRefReady(ctx, d, d.Config.OtterTokenRef()) },
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			return otter.Adapter{DBPath: d.Config.OtterArchiveDB(), TokenRef: d.Config.OtterTokenRef(), Secrets: d.Secrets, FixtureDir: o.FixtureDir, CrawlerVersion: d.CrawlerVersion}
		},
	})
}

func tokenRefReady(ctx context.Context, d Deps, ref string) Readiness {
	if strings.TrimSpace(ref) == "" {
		return skip("token reference is not configured")
	}
	if d.Secrets == nil {
		return skip("secret provider is unavailable")
	}
	if token, err := d.Secrets.Resolve(ctx, ref); err != nil || strings.TrimSpace(token) == "" {
		return skip("access token unavailable")
	}
	return ready()
}
