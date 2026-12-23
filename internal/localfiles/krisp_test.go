package localfiles_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/exportcrawl/archive"
	"github.com/TheAngryPit/meetcrawl/internal/localfiles"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	ckstore "github.com/openclaw/crawlkit/store"
)

func TestKrispMeetingFoldersRetainDistinctFilesAndRevisions(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(t.TempDir(), "archive.db")
	wav := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
	data := map[string][]byte{"alpha/recording.wav": wav, "beta/recording.wav": wav, "alpha/transcript.md": []byte("# Synthetic alpha\n"), "beta/transcript.md": []byte("# Synthetic beta\n"), "flat.txt": []byte("Synthetic flat\n")}
	for name, content := range data {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("alpha", filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("recording.wav", filepath.Join(root, "alpha", "linked.wav")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "alpha", "deeper"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "alpha", "deeper", "ignored.txt"), []byte("deeper"), 0600); err != nil {
		t.Fatal(err)
	}
	open := func() (localfiles.Store, error) { return archive.Open(context.Background(), db) }
	scan := func() (material.Report, error) {
		return localfiles.ScanKrisp(t.Context(), root, localfiles.Paths{DBPath: db}, open)
	}
	for i := 0; i < 2; i++ {
		report, err := scan()
		if err != nil || report.Captured != len(data) || report.Unchanged != i*len(data) || report.Unsupported != 3 {
			t.Fatalf("pass %d: %+v, %v", i, report, err)
		}
	}
	store, err := ckstore.OpenReadOnly(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seen := map[string]bool{}
	if err := material.Each(t.Context(), store.DB(), func(f material.File, r io.Reader) error {
		b, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		for name, want := range data {
			id := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(name)))
			if f.SourceID == id {
				if f.Name != filepath.Base(name) || !bytes.Equal(b, want) {
					t.Errorf("unexpected capture %q", name)
				}
				seen[name] = true
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != len(data) {
		t.Fatalf("got %v", seen)
	}
	for name, want := range data {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !bytes.Equal(b, want) {
			t.Fatalf("source changed: %s %v", name, err)
		}
	}
}

func TestKrispRejectsInvalidTextAndLinkedArchive(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "meeting")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "bad.txt"), []byte{'a', 0, 'b'}, 0600); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "archive.db")
	open := func() (localfiles.Store, error) { return archive.Open(context.Background(), db) }
	report, err := localfiles.ScanKrisp(t.Context(), root, localfiles.Paths{DBPath: db}, open)
	if err == nil || report.Invalid != 1 || report.Captured != 0 {
		t.Fatalf("invalid text: %+v %v", report, err)
	}
	if err := os.Link(db, filepath.Join(folder, "copied.db")); err != nil {
		t.Fatal(err)
	}
	if _, err := localfiles.ScanKrisp(t.Context(), root, localfiles.Paths{DBPath: db}, open); err == nil {
		t.Fatal("archive hard link accepted")
	}
}

func TestKrispHandlesManyMeetingFolders(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(t.TempDir(), "archive.db")
	for i := 0; i < 96; i++ {
		folder := filepath.Join(root, fmt.Sprintf("meeting-%03d", i))
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "transcript.txt"), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	open := func() (localfiles.Store, error) { return archive.Open(context.Background(), db) }
	report, err := localfiles.ScanKrisp(t.Context(), root, localfiles.Paths{DBPath: db}, open)
	if err != nil || report.Captured != 96 {
		t.Fatalf("report %+v: %v", report, err)
	}
}

func TestKrispFailsIfMeetingFolderChangesDuringListing(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "meeting")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "one.txt"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "archive.db")
	open := func() (localfiles.Store, error) {
		if err := os.WriteFile(filepath.Join(folder, "two.txt"), []byte("synthetic"), 0600); err != nil {
			return nil, err
		}
		return archive.Open(context.Background(), db)
	}
	report, err := localfiles.ScanKrisp(t.Context(), root, localfiles.Paths{DBPath: db}, open)
	if err == nil || !report.ListingFailed {
		t.Fatalf("changed listing: %+v %v", report, err)
	}
}
