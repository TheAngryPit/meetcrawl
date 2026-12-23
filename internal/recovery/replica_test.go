package recovery

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/meetcrawl/config"
)

func TestReplicateResumesAndProtectsSnapshots(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	c := config.Config{ExportcrawlDB: filepath.Join(root, "input.db")}
	db, err := sql.Open("sqlite", c.ExportcrawlDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table artifacts(normalized_text text, content_hash text)`); err != nil {
		t.Fatal(err)
	}
	repo, key, dest := filepath.Join(root, "repo"), filepath.Join(root, "identity"), filepath.Join(root, "remote")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	first, err := Create(t.Context(), c, repo, key)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Create(t.Context(), c, repo, key)
	if err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(dest, ".pending-replica-"+first)
	if err := os.Mkdir(partial, 0700); err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(repo, first, "inventory.age"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partial, "inventory.age"), append([]byte("damaged"), inventory[:12]...), 0600); err != nil {
		t.Fatal(err)
	}
	if names, err := List(dest); err != nil || len(names) != 0 {
		t.Fatalf("partial snapshot visible: %v %v", names, err)
	}
	extra := filepath.Join(repo, first, "extra.age")
	if err := os.WriteFile(extra, []byte("plaintext"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Replicate(t.Context(), repo, dest, key); err == nil {
		t.Fatal("accepted unreferenced file")
	}
	if names, err := List(dest); err != nil || len(names) != 1 || names[0] != second {
		t.Fatalf("expected only the independently valid snapshot: %v %v", names, err)
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := Replicate(t.Context(), repo, dest, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Fatal("interrupted stage was left behind")
	}
	for _, id := range []string{first, second} {
		if _, err := Recover(t.Context(), dest, id, key, "", false); err != nil {
			t.Fatal(err)
		}
	}
	if err := Replicate(t.Context(), repo, dest, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "identity")); !os.IsNotExist(err) {
		t.Fatal("key replicated")
	}
	target := filepath.Join(dest, second, "inventory.age")
	if err := os.WriteFile(target, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Replicate(t.Context(), repo, dest, key); err == nil || !strings.Contains(err.Error(), "not overwritten") {
		t.Fatalf("expected corruption error, got %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "corrupt" {
		t.Fatalf("replica overwritten: %q, %v", got, err)
	}
	if _, err := Recover(t.Context(), repo, second, key, "", false); err != nil {
		t.Fatal(err)
	}
}

func TestReplicateRejectsUnsafePaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	dest := filepath.Join(root, "dest")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReplicaPaths(repo, dest, filepath.Join(root, "DEST", "nested", "identity")); err == nil {
		t.Fatal("accepted recovery key under differently cased replica")
	}
	key := filepath.Join(root, "key")
	if err := os.WriteFile(key, []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(repo, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{repo, nested, filepath.Join(root, "missing")} {
		if err := Replicate(t.Context(), repo, target, key); err == nil {
			t.Fatalf("accepted %s", target)
		}
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(dest, alias); err != nil {
		t.Fatal(err)
	}
	if err := Replicate(t.Context(), repo, alias, key); err == nil {
		t.Fatal("accepted symlink")
	}
	if err := Replicate(t.Context(), repo, dest, filepath.Join(dest, "key")); err == nil {
		t.Fatal("accepted key inside replica")
	}
	if err := os.Chmod(dest, 0755); err != nil {
		t.Fatal(err)
	}
	if err := Replicate(t.Context(), repo, dest, key); err == nil {
		t.Fatal("accepted public destination")
	}
}
