package registry

import (
	"context"
	"fmt"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/circleback"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/exportfile"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/fathom"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/fireflies"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/gmeet"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/grain"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/granola"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/granolamcp"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/krisp"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/openwhispr"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/pocket"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/tldv"
	circlebackconfig "github.com/TheAngryPit/meetcrawl/internal/circleback/config"
	econfig "github.com/TheAngryPit/meetcrawl/internal/exportcrawl/config"
	fathomconfig "github.com/TheAngryPit/meetcrawl/internal/fathom/config"
	firefliesconfig "github.com/TheAngryPit/meetcrawl/internal/fireflies/config"
	gconfig "github.com/TheAngryPit/meetcrawl/internal/gmeet/config"
	grainconfig "github.com/TheAngryPit/meetcrawl/internal/grain/config"
	granolaconfig "github.com/TheAngryPit/meetcrawl/internal/granola/config"
	krispconfig "github.com/TheAngryPit/meetcrawl/internal/krisp/config"
	pocketconfig "github.com/TheAngryPit/meetcrawl/internal/pocket/config"
	"github.com/TheAngryPit/meetcrawl/internal/secret"
	"github.com/TheAngryPit/meetcrawl/internal/source"
	tldvconfig "github.com/TheAngryPit/meetcrawl/internal/tldv/config"
	wconfig "github.com/TheAngryPit/meetcrawl/internal/whisp/config"
)

// Name is the meetcrawl sync --source flag value for a registered adapter.
type Name string

func (n Name) String() string { return string(n) }

// SyncOptions are per-invocation flags for meetcrawl sync.
type SyncOptions struct {
	IncludePrivate bool
	SourceDB       string
	FixtureDir     string
	SourceDir      string
}

// Deps carries shared runtime dependencies for adapters.
type Deps struct {
	Config         ConfigView
	CrawlerVersion string
	Secrets        secret.Provider
}

type factory func(Deps, SyncOptions) source.Adapter

// Entry describes one registered source adapter.
type Entry struct {
	FileScope        string
	SupportsBackfill bool
	FileFixtures     bool
	ImportDirectory  bool
	FileDirectory    bool
	Name             Name
	Kind             source.Kind
	Scope            string
	ArchivePath      func(ConfigView) string
	EnsureDirs       func(ConfigView) error
	Ready            func(context.Context, Deps) Readiness
	NewAdapter       factory
}

var (
	byName   = map[Name]Entry{}
	regOrder []Name
)

// Register adds a source adapter. Shipped adapters register from init; tests may register synthetics.
func Register(e Entry) {
	if e.Name == "" || strings.TrimSpace(string(e.Kind)) == "" || e.NewAdapter == nil || e.ArchivePath == nil {
		panic("registry: invalid Entry")
	}
	if _, dup := byName[e.Name]; dup {
		panic(fmt.Sprintf("registry: duplicate name %q", e.Name))
	}
	for _, existing := range byName {
		if existing.Kind == e.Kind {
			panic(fmt.Sprintf("registry: duplicate kind %q", e.Kind))
		}
	}
	byName[e.Name] = e
	regOrder = append(regOrder, e.Name)
}

func init() {
	Register(Entry{
		Name:          "openwhispr",
		FileDirectory: true,
		FileScope:     "recordings and attachments in the selected local directory only",
		Kind:          source.KindOpenWhispr,
		Scope:         "openwhispr SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.OpenWhisprArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return wconfig.EnsureDirs(c.WhispConfig())
		},
		Ready: func(_ context.Context, d Deps) Readiness {
			return fileReady(d.Config.WhispConfig().SourceDB, "OpenWhispr database")
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.WhispConfig()
			return openwhispr.Adapter{
				SourceDir:      o.SourceDir,
				Config:         cfg,
				SourceDB:       o.SourceDB,
				CrawlerVersion: d.CrawlerVersion,
			}
		},
	})
	Register(Entry{
		Name:      "gmeet",
		FileScope: "Drive MP4 files and opted-in PDF attachments under configured roots",
		Kind:      source.KindGMeetGemini,
		Scope:     "gmeet-gemini SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.GMeetArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return gconfig.EnsureDirs(c.GMeetConfig())
		},
		Ready: func(_ context.Context, d Deps) Readiness {
			return tokenReady(d.Config.GMeetConfig().TokenPath)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.GMeetConfig()
			return gmeet.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
			}
		},
	})
	Register(Entry{
		Name:          "export-file",
		FileDirectory: true,
		FileScope:     "supported local recordings and attachments",
		Kind:          source.KindExportFile,
		Scope:         "export-file SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.ExportFileArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return econfig.EnsureDirs(c.ExportFileConfig())
		},
		Ready: func(_ context.Context, d Deps) Readiness {
			return fileReady(d.Config.ExportFileConfig().SourceDir, "export-file source_dir")
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.ExportFileConfig()
			return exportfile.Adapter{
				Config:         cfg,
				SourceDir:      o.SourceDir,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
			}
		},
	})
	Register(Entry{
		Name:             "grain",
		FileScope:        "Grain MP4 recordings",
		SupportsBackfill: true,
		Kind:             source.KindGrain,
		Scope:            "grain SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.GrainArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return grainconfig.EnsureDirs(c.GrainConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.GrainConfig().PATRef, secret.AccountGrainPAT)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.GrainConfig()
			return grain.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "granola",
		FileFixtures:     true,
		FileDirectory:    true,
		FileScope:        "recordings and attachments in the selected local directory only",
		SupportsBackfill: true,
		Kind:             source.KindGranola,
		Scope:            "granola SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.GranolaArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return granolaconfig.EnsureDirs(c.GranolaConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.GranolaConfig().APIKeyRef, secret.AccountGranolaAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.GranolaConfig()
			return granola.Adapter{
				IncludePrivate: o.IncludePrivate,
				SourceDir:      o.SourceDir,
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "fireflies",
		FileScope:        "Fireflies audio and video",
		SupportsBackfill: true,
		Kind:             source.KindFireflies,
		Scope:            "fireflies SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.FirefliesArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return firefliesconfig.EnsureDirs(c.FirefliesConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.FirefliesConfig().APIKeyRef, secret.AccountFirefliesAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.FirefliesConfig()
			return fireflies.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "fathom",
		FileFixtures:     true,
		FileScope:        "Fathom downloadable recordings",
		SupportsBackfill: true,
		Kind:             source.KindFathom,
		Scope:            "fathom SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.FathomArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return fathomconfig.EnsureDirs(c.FathomConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.FathomConfig().APIKeyRef, secret.AccountFathomAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.FathomConfig()
			return fathom.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "krisp",
		FileFixtures:     true,
		FileDirectory:    true,
		FileScope:        "Krisp local meeting folders",
		SupportsBackfill: true,
		Kind:             source.KindKrisp,
		Scope:            "krisp SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.KrispArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return krispconfig.EnsureDirs(c.KrispConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.KrispConfig().APIKeyRef, secret.AccountKrispAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.KrispConfig()
			return krisp.Adapter{
				SourceDir:      o.SourceDir,
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "circleback",
		FileScope:        "Circleback MP4 recordings",
		SupportsBackfill: true,
		Kind:             source.KindCircleback,
		Scope:            "circleback SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.CirclebackArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return circlebackconfig.EnsureDirs(c.CirclebackConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.CirclebackConfig().APIKeyRef, secret.AccountCirclebackAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.CirclebackConfig()
			return circleback.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "tldv",
		FileScope:        "tl;dv MP4 recordings",
		SupportsBackfill: true,
		Kind:             source.KindTldv,
		Scope:            "tldv SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.TldvArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return tldvconfig.EnsureDirs(c.TldvConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.TldvConfig().APIKeyRef, secret.AccountTldvAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.TldvConfig()
			return tldv.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	Register(Entry{
		Name:             "pocket",
		FileFixtures:     true,
		FileScope:        "Pocket recording audio",
		SupportsBackfill: true,
		Kind:             source.KindPocket,
		Scope:            "pocket SQLite archive",
		ArchivePath: func(c ConfigView) string {
			return c.PocketArchiveDB()
		},
		EnsureDirs: func(c ConfigView) error {
			return pocketconfig.EnsureDirs(c.PocketConfig())
		},
		Ready: func(ctx context.Context, d Deps) Readiness {
			return secretReady(ctx, d, d.Config.PocketConfig().APIKeyRef, secret.AccountPocketAPIKey)
		},
		NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
			cfg := d.Config.PocketConfig()
			return pocket.Adapter{
				Config:         cfg,
				FixtureDir:     o.FixtureDir,
				CrawlerVersion: d.CrawlerVersion,
				Secrets:        d.Secrets,
			}
		},
	})
	registerCloud()
	registerImports()
	Register(Entry{
		Name: "granola-mcp", Kind: source.KindGranolaMCP, Scope: "granola-mcp SQLite archive",
		ArchivePath: ConfigView.GranolaMCPArchiveDB,
		Ready: func(context.Context, Deps) Readiness {
			return skip("use explicit --source granola-mcp for the connected account")
		},
		NewAdapter: func(d Deps, _ SyncOptions) source.Adapter {
			return granolamcp.Adapter{DBPath: d.Config.GranolaMCPArchiveDB(), CrawlerVersion: d.CrawlerVersion}
		},
	})
}

// Names returns registered adapter names in stable registration order.
func Names() []Name {
	out := make([]Name, len(regOrder))
	copy(out, regOrder)
	return out
}

// EntryFor returns one registration.
func EntryFor(name Name) (Entry, bool) {
	e, ok := byName[name]
	return e, ok
}

// ParseName resolves a --source flag value.
func ParseName(raw string) (Name, error) {
	n := Name(strings.TrimSpace(raw))
	if _, ok := byName[n]; ok {
		return n, nil
	}
	return "", fmt.Errorf("registry: unknown source %q", raw)
}

// RegisteredKind reports whether kind belongs to a registered adapter.
func RegisteredKind(kind source.Kind) bool {
	for _, e := range byName {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

// LocalOnlyScopes returns crawlbar privacy.local_only_scopes entries.
func LocalOnlyScopes() []string {
	scopes := make([]string, 0, len(regOrder)+1)
	for _, name := range regOrder {
		scopes = append(scopes, byName[name].Scope)
	}
	scopes = append(scopes, "meetcrawl index SQLite archive")
	return scopes
}

// EnsureSourceDirs creates the archive, cache and log dirs for one adapter.
func EnsureSourceDirs(name Name, cfg ConfigView) error {
	e, ok := byName[name]
	if !ok {
		return fmt.Errorf("registry: unknown source %q", name)
	}
	if e.EnsureDirs == nil {
		return nil
	}
	if err := e.EnsureDirs(cfg); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// SourceArchive is one registered adapter archive passed to meetcrawl index.
type SourceArchive struct {
	Kind source.Kind
	Path string
}

// IndexArchives builds the source list for meetcrawl index from registrations and optional path overrides.
func IndexArchives(cfg ConfigView, overrides map[Name]string) []SourceArchive {
	out := make([]SourceArchive, 0, len(regOrder))
	for _, name := range regOrder {
		e := byName[name]
		path := e.ArchivePath(cfg)
		if override, ok := overrides[name]; ok && strings.TrimSpace(override) != "" {
			path = strings.TrimSpace(override)
		}
		out = append(out, SourceArchive{Kind: e.Kind, Path: path})
	}
	return out
}

// NewAdapter constructs a source.Adapter for name.
func NewAdapter(name Name, deps Deps, opts SyncOptions) (source.Adapter, error) {
	e, ok := byName[name]
	if !ok {
		return nil, fmt.Errorf("registry: unknown source %q", name)
	}
	return e.NewAdapter(deps, opts), nil
}
