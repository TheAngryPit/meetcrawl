package reads

import (
	"context"

	"github.com/openclaw/crawlkit/state"
	ckstore "github.com/openclaw/crawlkit/store"
)

// EnsureSchema creates reads.db with the append-only read_log table when missing.
func EnsureSchema(ctx context.Context, path string) error {
	store, err := open(ctx, path)
	if err != nil {
		return err
	}
	return store.Close()
}

func open(ctx context.Context, path string) (*ckstore.Store, error) {
	store, err := ckstore.Open(ctx, ckstore.Options{
		Path:          path,
		Schema:        Schema,
		SchemaVersion: SchemaVersion,
		MaxOpenConns:  1,
		MaxIdleConns:  1,
	})
	if err != nil {
		return nil, err
	}
	if err := state.EnsureSchema(ctx, store.DB()); err != nil {
		_ = store.Close()
		return nil, err
	}
	return store, nil
}
