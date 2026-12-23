package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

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
	var interval time.Duration
	var maximum int
	var replica string
	if cmd == "backup" {
		fs.DurationVar(&interval, "if-due", 0, "back up changed databases or when this interval passes")
		fs.IntVar(&maximum, "max-snapshots", 0, "stop at this many snapshots without deleting any")
		fs.StringVar(&replica, "replica-dir", "", "replicate encrypted snapshots to an existing private directory")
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
	if fs.Lookup("if-due") != nil {
		invalid := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "if-due" && interval <= 0 || f.Name == "max-snapshots" && maximum <= 0 {
				invalid = true
			}
			if f.Name == "replica-dir" && replica == "" {
				invalid = true
			}
		})
		if invalid {
			return fmt.Errorf("backup interval and limit must be positive")
		}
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
	// Scheduled runs require an existing repository and key. Do not touch the volume before the local backup.
	if replica != "" && interval == 0 {
		if err := recovery.ValidateReplicaPaths(*repo, replica, key); err != nil {
			return err
		}
	}
	if cmd == "backup" && interval == 0 && maximum == 0 {
		id, err = recovery.Create(ctx, c, *repo, key)
	} else if cmd == "backup" {
		var created bool
		id, created, err = recovery.CreateDue(ctx, c, *repo, key, interval, maximum)
		if err == nil && !created {
			cmd = "current"
		}
	} else {
		id, err = recovery.Recover(ctx, *repo, id, key, path, cmd == "restore")
	}
	if replica != "" {
		replicaErr := recovery.Replicate(ctx, *repo, replica, key)
		if replicaErr != nil {
			replicaErr = fmt.Errorf("replication incomplete: %w", replicaErr)
		}
		err = errors.Join(err, replicaErr)
		if err != nil && id != "" {
			return fmt.Errorf("local snapshot %s: %w", id, err)
		}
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
