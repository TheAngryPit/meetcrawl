package recovery

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

func TestCommittedWALAndMultipleChunks(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	c := config.Config{ExportcrawlDB: filepath.Join(root, "input.db")}
	db, err := sql.Open("sqlite", c.ExportcrawlDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	_, err = db.ExecContext(ctx, `pragma journal_mode=wal; pragma wal_autocheckpoint=0;
 create table artifacts(normalized_text text, content_hash text);
 create table padding(content blob); insert into padding values(zeroblob(4500000))`)
	if err != nil {
		t.Fatal(err)
	}
	repo, key := filepath.Join(root, "repo"), filepath.Join(root, "identity")
	if _, err := Create(ctx, c, repo, filepath.Join(repo, "key")); err == nil {
		t.Fatal("key inside backup accepted")
	}
	id, err := Create(ctx, c, repo, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Recover(ctx, repo, id, key, "", false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, id)
	chunk, err := os.ReadFile(filepath.Join(dir, part("export-file", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, part("export-file", 0)), chunk, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Recover(ctx, repo, id, key, "", false); err == nil {
		t.Fatal("replaced chunk accepted")
	}
	if _, err = Create(ctx, c, repo, filepath.Join(root, "missing")); err == nil {
		t.Fatal("generated a replacement key for an existing repository")
	}
}
