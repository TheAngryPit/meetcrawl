package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	calprovider "github.com/TheAngryPit/meetcrawl/internal/calendar/provider"
	"github.com/TheAngryPit/meetcrawl/internal/history"
	"github.com/TheAngryPit/meetcrawl/internal/index/build"
	"github.com/TheAngryPit/meetcrawl/internal/index/reads"
	mcpserver "github.com/TheAngryPit/meetcrawl/internal/mcp"
	"github.com/TheAngryPit/meetcrawl/internal/meet/buildinfo"
	mconfig "github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/doctor"
	mruntime "github.com/TheAngryPit/meetcrawl/internal/meetcrawl/runtime"
	"github.com/TheAngryPit/meetcrawl/internal/source"
)

const usage = `meetcrawl — local meetings index (source adapters)

Usage:
  meetcrawl [--json] [--config <path>] <command> [args]

Commands:
  init       Create config, reads.db schema, and data directories
  backup     [list|verify] [--repo DIR] [--key FILE] [--snapshot ID]
             --if-due DURATION [--max-snapshots N] checks a seeded repository
             --replica-dir DIR copies verified encrypted snapshots to a private mounted directory
             export --source NAME --out NEW_DIR writes private plaintext copies
  restore    [--repo DIR] [--key FILE] [--snapshot ID] into a fresh installation
  doctor     Check source archive paths and index database
  sync       Sync one source adapter, or every source that is set up (--source all|openwhispr|gmeet|export-file|grain|granola|fireflies|fathom|krisp|circleback|tldv|pocket|zoom|teams|otter|openclaw|foresight|chatgpt-meetings|granola-mcp)
             granola-mcp reads the last 30 days through mcporter using GRANOLA_MCP_CONFIG
             OpenClaw, Foresight and ChatGPT Meetings require --source-dir DIR
             --backfill resumes interrupted API transcript scans
             --files captures MP4 recordings from circleback, tldv, zoom or teams
             --files --source fireflies captures audio and video from Fireflies
             --files --source otter captures MP3 recordings
             --files --source grain captures accessible Grain MP4 recordings
             --files --source gmeet captures MP4 files under configured Drive roots
             --files --source pocket or fathom downloads available recordings
             --files --cloud downloads Krisp notes or Granola notes and images (Granola --include-private opts in to private notes)
             --files --source-dir DIR reads local files for export-file, openwhispr, krisp or granola
  index      Rebuild meetcrawl.db from registered source archives (optional --calendar-fixture or --reuse-calendar;
             per-source archive overrides: --openwhispr-db / --whispcrawl-db, --gmeet-db /
             --gmeetcrawl-db, --export-file-db / --exportcrawl-db)
  status     Show index status or inspect local source archives with --coverage
  search     Full-text search indexed meeting content (--limit N, default 50)
  metadata   Emit crawlkit.control.v1 manifest (--json)
  mcp        Read-only MCP server on stdio
  auth       Google OAuth for gmeet (optional --client, --manual)

Global flags:
  --json       JSON output (place before the command)
  --config     Path to config.toml (default: ~/.config/meetcrawl/config.toml on Linux,
               ~/Library/Application Support/meetcrawl/config.toml on macOS)
  --version    Print version and exit
`

type App struct {
	Stdout io.Writer
	Stderr io.Writer
}

func (a App) Run(ctx context.Context, args []string) error {
	stdout := a.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	flags, rest := parseGlobalFlags(args)
	if flags.Version {
		return a.runVersion(stdout, flags)
	}
	if flags.Help || len(rest) == 0 {
		_, err := io.WriteString(stdout, usage)
		return err
	}
	cmd, cmdArgs := rest[0], rest[1:]
	switch cmd {
	case "backup", "restore":
		if err := runRecovery(ctx, stdout, flags, cmd, cmdArgs); err != nil {
			return reportError(stdout, flags, err)
		}
		return nil
	case "init":
		return a.runInit(stdout, flags)
	case "doctor":
		return a.runDoctor(stdout, flags)
	case "sync":
		return a.runSync(ctx, stdout, flags, cmdArgs)
	case "auth":
		return a.runAuth(ctx, stdout, flags, cmdArgs)
	case "index":
		return a.runIndex(ctx, stdout, flags, cmdArgs)
	case "status":
		if len(cmdArgs) == 1 && cmdArgs[0] == "--coverage" {
			return runCoverage(ctx, stdout, flags)
		}
		if len(cmdArgs) != 0 {
			return reportError(stdout, flags, fmt.Errorf("usage: meetcrawl status [--coverage]"))
		}
		return a.runStatus(ctx, stdout, flags)
	case "search":
		return a.runSearch(ctx, stdout, flags, cmdArgs)
	case "metadata":
		return a.runMetadata(ctx, stdout, flags)
	case "mcp":
		return mcpserver.Run(ctx, mcpserver.Options{ConfigPath: flags.ConfigPath})
	case "help":
		_, err := io.WriteString(stdout, usage)
		return err
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func (a App) runVersion(w io.Writer, flags GlobalFlags) error {
	info := buildinfo.Current()
	if flags.JSON {
		return writeEnvelope(w, info)
	}
	printKV(w, "name", info.Name)
	printKV(w, "version", info.Version)
	return nil
}

func (a App) runInit(w io.Writer, flags GlobalFlags) error {
	cfg, defaultPath, err := mconfig.Defaults()
	if err != nil {
		return err
	}
	path, err := mconfig.App().ResolveConfigPath(flags.ConfigPath)
	if err != nil {
		return err
	}
	if path == "" {
		path = defaultPath
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("config already exists at %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := mconfig.EnsureDirs(cfg); err != nil {
		return err
	}
	if err := reads.EnsureSchema(context.Background(), cfg.ReadsDBPath); err != nil {
		return err
	}
	if err := mconfig.Save(path, cfg); err != nil {
		return err
	}
	result := map[string]string{
		"config_path": path,
		"db_path":     cfg.DBPath,
		"reads_db":    cfg.ReadsDBPath,
	}
	if flags.JSON {
		return writeEnvelope(w, result)
	}
	printKV(w, "config", path)
	printKV(w, "database", cfg.DBPath)
	printKV(w, "reads_db", cfg.ReadsDBPath)
	return nil
}

func (a App) runMetadata(ctx context.Context, w io.Writer, flags GlobalFlags) error {
	_ = ctx
	cfg, configPath, err := mconfig.Load(flags.ConfigPath)
	if err != nil {
		return err
	}
	manifest := ControlManifest(configPath, cfg)
	if err := ValidateManifest(manifest); err != nil {
		return err
	}
	if flags.JSON {
		return writeJSON(w, manifest)
	}
	printKV(w, "id", manifest.ID)
	printKV(w, "binary", manifest.Binary.Name)
	return nil
}

func (a App) runDoctor(w io.Writer, flags GlobalFlags) error {
	cfg, configPath, err := mconfig.Load(flags.ConfigPath)
	if err != nil {
		return err
	}
	report := doctor.Run(cfg, configPath)
	if flags.JSON {
		return writeEnvelope(w, report)
	}
	printKV(w, "config", report.ConfigPath)
	for _, src := range report.Sources {
		printKV(w, src.Name+"_archive", src.Exists)
	}
	printKV(w, "index_db", report.Archives.Index.Exists)
	return nil
}

func (a App) runSync(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	var sourceRaw string
	var opts registry.SyncOptions
	values := map[string]*string{"--source": &sourceRaw, "--source-dir": &opts.SourceDir, "--source-db": &opts.SourceDB, "--fixture": &opts.FixtureDir}
	var files, backfill, cloud bool
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--files", "--files=true":
			if files {
				return reportError(w, flags, fmt.Errorf("duplicate --files"))
			}
			files = true
			continue
		case "--cloud", "--include-private":
			target := &cloud
			if args[i] == "--include-private" {
				target = &opts.IncludePrivate
			}
			if *target {
				return reportError(w, flags, fmt.Errorf("duplicate %s", args[i]))
			}
			*target = true
			continue
		case "--backfill":
			if backfill {
				return reportError(w, flags, fmt.Errorf("duplicate --backfill"))
			}
			backfill = true
			continue
		}
		key, value, inline := strings.Cut(args[i], "=")
		target := values[key]
		if target == nil || *target != "" {
			return reportError(w, flags, fmt.Errorf("unknown or repeated sync option"))
		}
		if !inline && i+1 < len(args) {
			i++
			value = args[i]
		}
		value = strings.TrimSpace(value)
		if value == "" || strings.HasPrefix(value, "-") {
			return reportError(w, flags, fmt.Errorf("%s requires a value", key))
		}
		*target = value
	}
	if sourceRaw == "" {
		return reportError(w, flags, fmt.Errorf("usage: meetcrawl sync --source NAME [flags]"))
	}
	syncAll := sourceRaw == syncAllSource
	var name registry.Name
	if !syncAll {
		var err error
		if name, err = registry.ParseName(sourceRaw); err != nil {
			return err
		}
	}
	entry, _ := registry.EntryFor(name)
	if name == "granola-mcp" && (opts != (registry.SyncOptions{}) || backfill || cloud || files) {
		return reportError(w, flags, fmt.Errorf("use sync --source granola-mcp without additional sync options"))
	}
	dual := name == "krisp" || name == "granola"
	if cloud && (!dual || !files || opts.SourceDir != "" || opts.FixtureDir != "") {
		return reportError(w, flags, fmt.Errorf("--cloud requires Krisp or Granola --files without local inputs"))
	}
	if opts.IncludePrivate && (name != "granola" || !files || !(cloud || opts.FixtureDir != "")) {
		return reportError(w, flags, fmt.Errorf("--include-private requires Granola file downloads"))
	}
	if files && dual && !cloud && opts.FixtureDir == "" && opts.SourceDir == "" {
		return reportError(w, flags, fmt.Errorf("choose --cloud or --source-dir DIR for file sync"))
	}
	if entry.ImportDirectory && (opts.SourceDir == "" || files || opts.FixtureDir != "") {
		return reportError(w, flags, fmt.Errorf("meeting exports require --source-dir DIR without --files or --fixture"))
	}
	if opts.SourceDB != "" && name != "openwhispr" || opts.SourceDir != "" && name != "export-file" && !entry.ImportDirectory && !(files && entry.FileDirectory) {
		return reportError(w, flags, fmt.Errorf("local source path does not apply to this adapter"))
	}
	cfg, _, err := mconfig.Load(flags.ConfigPath)
	if err != nil {
		return err
	}
	secrets, err := cfg.SecretProvider()
	if err != nil {
		return err
	}
	deps := registry.Deps{
		Config:         mconfig.ConfigView(cfg),
		CrawlerVersion: buildinfo.Current().Version,
		Secrets:        secrets,
	}
	if backfill {
		entry, ok := registry.EntryFor(name)
		if !ok || !entry.SupportsBackfill || files || opts != (registry.SyncOptions{}) || len(args) != 3 {
			return reportError(w, flags, fmt.Errorf("usage: meetcrawl sync --source <transcript API> --backfill"))
		}
		ctx = history.RequestBackfill(ctx)
	}
	if files {
		if syncAll || opts.SourceDB != "" {
			return reportError(w, flags, fmt.Errorf("invalid file sync arguments"))
		}
		return runFiles(ctx, w, flags, deps, name, opts)
	}
	if name == "openwhispr" && opts.FixtureDir != "" {
		return reportError(w, flags, fmt.Errorf("openwhispr fixtures require --source-db"))
	}
	if syncAll {
		if opts != (registry.SyncOptions{}) {
			return fmt.Errorf("--source-db, --fixture and --source-dir apply to one source, not %q", syncAllSource)
		}
		return a.runSyncAll(ctx, w, flags, deps)
	}
	outcome, err := syncSource(ctx, name, deps, opts)
	payload := syncPayload(name, opts, outcome)
	if err != nil && outcome.Code == source.OutcomeUnsupportedSchema {
		if flags.JSON {
			_ = writeJSON(w, Envelope{OK: false, Result: payload, Error: string(outcome.Code)})
		} else {
			printKV(w, "code", outcome.Code)
			printKV(w, "detail", outcome.Detail)
		}
		return err
	}
	if err != nil {
		return reportError(w, flags, err)
	}
	if flags.JSON {
		return writeEnvelope(w, payload)
	}
	printKV(w, "code", outcome.Code)
	printKV(w, "artifacts", len(outcome.Artifacts))
	printKV(w, "source", name)
	if outcome.Detail != "" {
		printKV(w, "detail", outcome.Detail)
	}
	return nil
}

// syncAllSource is the --source value that syncs every source that is set up.
const syncAllSource = "all"

func syncSource(ctx context.Context, name registry.Name, deps registry.Deps, opts registry.SyncOptions) (source.SyncOutcome, error) {
	if err := registry.EnsureSourceDirs(name, deps.Config); err != nil {
		return source.SyncOutcome{}, err
	}
	adapter, err := registry.NewAdapter(name, deps, opts)
	if err != nil {
		return source.SyncOutcome{}, err
	}
	return adapter.Sync(ctx)
}

type syncAllStatus string

const (
	syncAllOK      syncAllStatus = "ok"
	syncAllSkipped syncAllStatus = "skipped"
	syncAllFailed  syncAllStatus = "failed"
)

type syncAllItem struct {
	Capture   *source.CaptureCounts `json:"capture,omitempty"`
	Source    registry.Name         `json:"source"`
	Status    syncAllStatus         `json:"status"`
	Artifacts int                   `json:"artifacts,omitempty"`
	Reason    string                `json:"reason,omitempty"`
	Detail    string                `json:"detail,omitempty"`
}

// runSyncAll syncs each source that is set up and skips the rest. It fails
// only when a source that is set up fails, so a scheduler can run it on a
// machine that uses a few of the sources.
func (a App) runSyncAll(ctx context.Context, w io.Writer, flags GlobalFlags, deps registry.Deps) error {
	var items []syncAllItem
	failed := 0
	for _, name := range registry.Names() {
		if r := registry.ReadyFor(ctx, name, deps); !r.Ready {
			items = append(items, syncAllItem{Source: name, Status: syncAllSkipped, Reason: r.Reason})
			continue
		}
		outcome, err := syncSource(ctx, name, deps, registry.SyncOptions{})
		switch {
		case err != nil:
			failed++
			items = append(items, syncAllItem{Source: name, Status: syncAllFailed, Reason: err.Error()})
		default:
			items = append(items, syncAllItem{Source: name, Status: syncAllOK, Capture: outcome.Capture, Artifacts: len(outcome.Artifacts), Detail: outcome.Detail})
		}
	}
	var err error
	if failed > 0 {
		err = fmt.Errorf("%d of %d sources failed", failed, len(items))
	}
	if flags.JSON {
		payload := map[string]any{"sources": items}
		if err != nil {
			_ = writeJSON(w, Envelope{OK: false, Result: payload, Error: err.Error()})
			return err
		}
		return writeEnvelope(w, payload)
	}
	for _, item := range items {
		line := fmt.Sprintf("%s: %s", item.Source, item.Status)
		switch item.Status {
		case syncAllOK:
			line += fmt.Sprintf(" (%d artifacts)", item.Artifacts)
			if item.Detail != "" {
				line += ", " + item.Detail
			}
		case syncAllSkipped, syncAllFailed:
			line += " (" + item.Reason + ")"
		}
		fmt.Fprintln(w, line)
	}
	return err
}

func syncPayload(name registry.Name, opts registry.SyncOptions, outcome source.SyncOutcome) map[string]any {
	payload := map[string]any{
		"code":      outcome.Code,
		"artifacts": len(outcome.Artifacts),
		"source":    name,
	}
	if outcome.Capture != nil {
		payload["capture"] = outcome.Capture
	}
	if outcome.Detail != "" {
		payload["detail"] = outcome.Detail
	}
	if opts.SourceDB != "" {
		payload["source_db"] = opts.SourceDB
	}
	if opts.FixtureDir != "" {
		payload["fixture"] = opts.FixtureDir
	}
	if opts.SourceDir != "" {
		payload["source_dir"] = opts.SourceDir
	}
	return payload
}

func (a App) runIndex(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	cfg, _, err := mconfig.Load(flags.ConfigPath)
	if err != nil {
		return err
	}
	if err := mconfig.EnsureDirs(cfg); err != nil {
		return err
	}
	if err := reads.EnsureSchema(ctx, cfg.ReadsDBPath); err != nil {
		return err
	}
	calendarOpts := calprovider.Options{
		FixtureDir:      cfg.Calendar.FixtureDir,
		OAuthClientPath: cfg.Calendar.OAuthClientPath,
		TokenPath:       cfg.Calendar.TokenPath,
	}
	if override, ok := flagValue(args, "--calendar-fixture"); ok {
		calendarOpts.FixtureDir = override
	}
	if class := cfg.ExportFile.PrivacyClass; class != "" && class != string(source.PrivacyPrivate) {
		err := fmt.Errorf("index: [export_file] privacy_class is not supported because the index takes classes from privacy rules; set it to %q and add a rule with source = %q and class = %q", source.PrivacyPrivate, source.KindExportFile, class)
		return reportError(w, flags, err)
	}
	archives := registry.IndexArchives(mconfig.ConfigView(cfg), parseArchiveOverrides(args))
	if err := registry.ValidatePaths(archives, cfg.DBPath, cfg.ReadsDBPath); err != nil {
		return reportError(w, flags, err)
	}
	result, err := build.Run(ctx, build.Options{
		IndexDBPath:   cfg.DBPath,
		Privacy:       cfg.Privacy,
		Calendar:      calendarOpts,
		ReuseCalendar: hasFlag(args, "--reuse-calendar"),
		Sources:       toBuildSources(archives),
	})
	if err != nil {
		return reportError(w, flags, err)
	}
	if flags.JSON {
		return writeEnvelope(w, result)
	}
	printKV(w, "meetings", result.Meetings)
	printKV(w, "contents", result.Contents)
	printKV(w, "source_links", result.SourceLinks)
	printKV(w, "database", cfg.DBPath)
	for _, path := range result.SkippedSources {
		if a.Stderr == nil {
			break
		}
		fmt.Fprintf(a.Stderr, "skipped (not synced yet): %s\n", path)
	}
	return nil
}

func (a App) runStatus(ctx context.Context, w io.Writer, flags GlobalFlags) error {
	rt, err := mruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return reportError(w, flags, err)
	}
	defer rt.Close()
	status, err := rt.Status(ctx)
	if err != nil {
		return reportError(w, flags, err)
	}
	if flags.JSON {
		return writeEnvelope(w, status)
	}
	printKV(w, "database", status.DBPath)
	printKV(w, "meetings", status.Meetings)
	printKV(w, "contents", status.Contents)
	printKV(w, "sources", status.Sources)
	return nil
}

func (a App) runSearch(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	query, limit, err := parseSearchArgs(args)
	if err != nil {
		return reportError(w, flags, err)
	}
	rt, err := mruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return reportError(w, flags, err)
	}
	defer rt.Close()
	hits, err := rt.Search(ctx, query, limit)
	if err != nil {
		return reportError(w, flags, err)
	}
	if flags.JSON {
		return writeEnvelope(w, map[string]any{"query": query, "hits": hits})
	}
	for _, hit := range hits {
		fmt.Fprintf(w, "%s\t%s\n", hit.MeetingID, hit.Snippet)
	}
	return nil
}

func parseSearchArgs(args []string) (string, int, error) {
	terms := make([]string, 0, len(args))
	var limit int
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		if name != "--limit" {
			terms = append(terms, args[i])
			continue
		}
		if !joined && i+1 < len(args) {
			i++
			value = args[i]
		}
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return "", 0, fmt.Errorf("--limit requires a positive integer")
		}
		if limit == 0 {
			limit = n
		}
	}
	query := strings.TrimSpace(strings.Join(terms, " "))
	if query == "" {
		return "", 0, fmt.Errorf("usage: meetcrawl search <query> [--limit <n>]")
	}
	if limit == 0 {
		limit = 50
	}
	return query, limit, nil
}
