package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/recovery"
)

func runRecovery(ctx context.Context, w io.Writer, g GlobalFlags, cmd string, args []string) error {
	c, path, err := config.Load(g.ConfigPath)
	if err != nil {
		return err
	}
	if cmd == "backup" && len(args) > 0 && args[0] == "export" {
		return runExport(ctx, w, g, c, args[1:])
	}
	if cmd == "backup" && len(args) > 0 && (args[0] == "list" || args[0] == "verify") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	repo := fs.String("repo", filepath.Join(filepath.Dir(c.DBPath), "backups"), "snapshot directory")
	key := filepath.Join(filepath.Dir(path), "recovery.agekey")
	if cmd != "list" {
		fs.StringVar(&key, "key", key, "age identity")
	}
	var id string
	if cmd == "verify" || cmd == "restore" {
		fs.StringVar(&id, "snapshot", "", "snapshot ID")
	}
	if err = fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *repo == "" || key == "" {
		return fmt.Errorf("invalid %s arguments", cmd)
	}
	if cmd == "list" {
		names, err := recovery.List(*repo)
		if err != nil {
			return err
		}
		if g.JSON {
			return writeEnvelope(w, names)
		}
		for _, name := range names {
			fmt.Fprintln(w, name)
		}
		return nil
	}
	if cmd == "backup" {
		id, err = recovery.Create(ctx, c, *repo, key)
	} else {
		id, err = recovery.Recover(ctx, *repo, id, key, path, cmd == "restore")
	}
	if err != nil {
		return err
	}
	if g.JSON {
		return writeEnvelope(w, map[string]string{"snapshot": id, "repo": *repo, "key": key, "action": cmd})
	}
	printKV(w, "snapshot", id)
	printKV(w, "repo", *repo)
	printKV(w, "key", key)
	if cmd == "backup" {
		fmt.Fprintln(w, "Keep a separate secure copy of the key. Recovery requires it.")
	}
	return nil
}
