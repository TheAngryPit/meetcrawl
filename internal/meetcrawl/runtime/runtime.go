package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/TheAngryPit/meetcrawl/internal/index/archive"
	"github.com/TheAngryPit/meetcrawl/internal/index/reads"
	mconfig "github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

type Runtime struct {
	indexPath string
	readsPath string
	store     *archive.ReadOnlyStore
}

func Open(ctx context.Context, configPath string) (*Runtime, error) {
	cfg, _, err := mconfig.Load(configPath)
	if err != nil {
		return nil, err
	}
	rt := &Runtime{indexPath: cfg.DBPath, readsPath: cfg.ReadsDBPath}
	if _, err := os.Stat(cfg.DBPath); os.IsNotExist(err) {
		return rt, nil
	} else if err != nil {
		return nil, err
	}
	store, err := archive.OpenReadOnly(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}
	rt.store = store
	return rt, nil
}

func (rt *Runtime) Status(ctx context.Context) (archive.Status, error) {
	if rt.store == nil {
		return archive.Status{DBPath: rt.indexPath}, nil
	}
	return rt.store.Status(ctx)
}

func (rt *Runtime) Search(ctx context.Context, query string, limit int) ([]archive.SearchHit, error) {
	if rt.store == nil {
		return nil, fmt.Errorf("index database %s does not exist (run meetcrawl index)", rt.indexPath)
	}
	hits, err := rt.store.SearchOwner(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(query))
	if err := reads.Append(ctx, rt.readsPath, reads.Entry{
		Surface: reads.SurfaceCLI, Tool: "search", QueryHash: hex.EncodeToString(hash[:]),
	}); err != nil {
		return nil, err
	}
	return hits, nil
}

func (rt *Runtime) Close() error {
	if rt == nil || rt.store == nil {
		return nil
	}
	return rt.store.Close()
}
