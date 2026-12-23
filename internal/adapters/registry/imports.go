package registry

import (
	"context"
	"github.com/TheAngryPit/meetcrawl/internal/adapters/imports"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

func registerImports() {
	for _, spec := range []struct {
		kind source.Kind
		db   func(ConfigView) string
	}{
		{source.KindOpenClaw, ConfigView.OpenClawArchiveDB},
		{source.KindForesight, ConfigView.ForesightArchiveDB},
		{source.KindChatGPTMeetings, ConfigView.ChatGPTMeetingsArchiveDB},
	} {
		Register(Entry{Name: Name(spec.kind), Kind: spec.kind, Scope: string(spec.kind) + " SQLite archive", ImportDirectory: true, ArchivePath: spec.db,
			Ready: func(context.Context, Deps) Readiness { return skip("select a meeting export with --source-dir") },
			NewAdapter: func(d Deps, o SyncOptions) source.Adapter {
				return imports.Adapter{Provider: spec.kind, DBPath: spec.db(d.Config), SourceDir: o.SourceDir, CrawlerVersion: d.CrawlerVersion}
			},
		})
	}
}
