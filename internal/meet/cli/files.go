package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/adapters/registry"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/recovery"
)

type fileAdapter interface {
	SyncFiles(context.Context) (material.Report, error)
}

func runFiles(ctx context.Context, w io.Writer, g GlobalFlags, deps registry.Deps, args []string) error {
	fs := flag.NewFlagSet("sync --files", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var fixture string
	fs.Func("fixture", "synthetic recording directory", func(value string) error {
		if fixture != "" || strings.TrimSpace(value) == "" {
			return errors.New("invalid or duplicate fixture")
		}
		fixture = value
		return nil
	})
	enabled := fs.Bool("files", false, "capture recordings and attachments")
	source := fs.String("source", "", "one source")
	dir := fs.String("source-dir", "", "explicit directory to read")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || !*enabled {
		return reportError(w, g, errors.New("invalid file sync arguments"))
	}
	name, err := registry.ParseName(*source)
	if err != nil {
		return reportError(w, g, err)
	}
	if (name == "export-file") != (*dir != "") {
		return reportError(w, g, errors.New("--source-dir is required for export-file and is only valid for local files"))
	}
	entry, _ := registry.EntryFor(name)
	if fixture != "" && !entry.FileFixtures {
		return reportError(w, g, errors.New("invalid or unsupported file fixture"))
	}
	adapter, err := registry.NewAdapter(name, deps, registry.SyncOptions{SourceDir: *dir, FixtureDir: fixture})
	if err != nil {
		return reportError(w, g, err)
	}
	files, ok := adapter.(fileAdapter)
	if !ok {
		return reportError(w, g, errors.New("this source does not support file sync"))
	}
	result, err := files.SyncFiles(ctx)
	if err != nil && result.State == "" {
		return reportError(w, g, err)
	}
	if g.JSON {
		out := Envelope{OK: err == nil, Result: result}
		if err != nil {
			out.Error = "file sync incomplete"
		}
		if writeErr := writeJSON(w, out); writeErr != nil {
			return writeErr
		}
	} else {
		printFileReport(w, result)
	}
	return err
}

func printFileReport(w io.Writer, r material.Report) {
	if r.Reused > 0 {
		fmt.Fprintf(w, "Verified %d archived files without downloading them again.\n", r.Reused)
	}
	if r.ListingFailed {
		fmt.Fprintln(w, "File listing incomplete. Total available files unknown.")
	}
	if r.DownloadDenied+r.Missing > 0 {
		fmt.Fprintf(w, "Unavailable files include %d denied downloads and %d missing files.\n", r.DownloadDenied, r.Missing)
	}
	fmt.Fprintf(w, "File sync %s: %d/%d captured (%d unchanged), %d bytes, %d unsupported, %d unavailable, %d invalid, %d failed\n", r.State, r.Captured, r.Listed, r.Unchanged, r.Bytes, r.Unsupported, r.Unavailable, r.Invalid, r.Failed)
}

func runExport(ctx context.Context, w io.Writer, g GlobalFlags, c config.Config, args []string) error {
	fs := flag.NewFlagSet("backup export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	source := fs.String("source", "", "one source")
	out := fs.String("out", "", "new private directory")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *out == "" {
		return errors.New("usage: meetcrawl backup export --source NAME --out NEW_DIR")
	}
	name, err := registry.ParseName(*source)
	if err != nil {
		return err
	}
	entry, _ := registry.EntryFor(name)
	count, err := recovery.Export(ctx, entry.ArchivePath(config.ConfigView(c)), *out)
	if err != nil {
		return err
	}
	if g.JSON {
		return writeEnvelope(w, map[string]int{"files": count})
	}
	printKV(w, "files", count)
	return nil
}
