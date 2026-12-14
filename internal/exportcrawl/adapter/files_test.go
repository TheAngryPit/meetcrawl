package adapter

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	econfig "github.com/TheAngryPit/meetcrawl/internal/exportcrawl/config"
	"github.com/TheAngryPit/meetcrawl/internal/material"
	ckstore "github.com/openclaw/crawlkit/store"
)

var (
	testPDF = []byte("%PDF-1.7\nsynthetic agenda\n%%EOF\n")
	testWAV = []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00" +
		"\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
)

func testFileAdapter(t *testing.T) Adapter {
	t.Helper()
	return Adapter{
		Config:    econfig.Config{DBPath: filepath.Join(t.TempDir(), "archive", "export.db")},
		SourceDir: t.TempDir(),
	}
}

func createTestFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSyncFilesCapturesBinaryOriginalsWithoutText(t *testing.T) {
	a := testFileAdapter(t)
	written := map[string][]byte{"agenda.PDF": testPDF, "recording.wav": testWAV}
	revision := time.Date(2026, 12, 14, 11, 0, 0, 0, time.FixedZone("test", 3600))
	for name, data := range written {
		path := createTestFile(t, a.SourceDir, name, data)
		if err := os.Chtimes(path, revision, revision); err != nil {
			t.Fatal(err)
		}
	}
	createTestFile(t, a.SourceDir, ".hidden.pdf", testPDF)
	createTestFile(t, a.SourceDir, "ignored.txt", []byte("synthetic text"))
	nested := filepath.Join(a.SourceDir, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	createTestFile(t, nested, "ignored.pdf", testPDF)
	if err := os.Symlink("agenda.PDF", filepath.Join(a.SourceDir, "link.pdf")); err != nil {
		t.Fatal(err)
	}
	want := material.Report{
		State: "complete", Listed: 6, Captured: 2, Unsupported: 4, Bytes: int64(len(testPDF) + len(testWAV)),
	}
	for i := 0; i < 2; i++ {
		report, err := a.SyncFiles(t.Context())
		if err != nil || report != want {
			t.Fatalf("sync %d: %+v, %v; want %+v", i, report, err, want)
		}
		want.Unchanged = want.Captured
	}
	db, err := ckstore.OpenReadOnly(t.Context(), a.Config.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var artifacts int
	if err := db.DB().QueryRowContext(t.Context(), "select count(*) from artifacts").Scan(&artifacts); err != nil || artifacts != 0 {
		t.Fatalf("text artifacts: %d, %v", artifacts, err)
	}
	seen := map[string]bool{}
	if err := material.Each(t.Context(), db.DB(), func(f material.File, r io.Reader) error {
		info := map[string][2]string{"agenda.PDF": {"attachment", "application/pdf"}, "recording.wav": {"recording", "audio/wav"}}
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if seen[f.Name] || !bytes.Equal(data, written[f.Name]) ||
			f.SourceID != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(f.Name))) ||
			f.SHA256 != fmt.Sprintf("%x", sha256.Sum256(written[f.Name])) ||
			f.AssetID != "original" || f.Revision != "2026-12-14T10:00:00Z" ||
			f.Size != int64(len(written[f.Name])) || [2]string{f.Kind, f.ContentType} != info[f.Name] {
			t.Errorf("unexpected archived original metadata or bytes: %+v", f)
		}
		seen[f.Name] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, want := range written {
		got, err := os.ReadFile(filepath.Join(a.SourceDir, name))
		if !seen[name] || err != nil || !bytes.Equal(want, got) {
			t.Fatalf("%s: capture or source integrity check failed: %v", name, err)
		}
	}
}

func TestSyncFilesCountsInvalidPayloadsWithoutLeakingNames(t *testing.T) {
	a := testFileAdapter(t)
	createTestFile(t, a.SourceDir, "nonpublic.exe.pdf", []byte("MZ synthetic invalid magic"))
	createTestFile(t, a.SourceDir, "nonpublic.pdf", []byte("%PDF-1.7\nmissing end marker"))
	createTestFile(t, a.SourceDir, "nonpublic.wav", testWAV[:len(testWAV)-1])
	createTestFile(t, a.SourceDir, "valid.pdf", testPDF)
	report, err := a.SyncFiles(t.Context())
	if err == nil || strings.Contains(err.Error(), "nonpublic") || strings.Contains(err.Error(), a.SourceDir) {
		t.Fatalf("expected a redacted error, got %v", err)
	}
	want := material.Report{State: "failed", Listed: 4, Invalid: 3, Captured: 1, Bytes: int64(len(testPDF))}
	if report != want {
		t.Fatalf("report: %+v, want %+v", report, want)
	}
}

func TestSyncFilesRejectsImplicitAndOverlappingSources(t *testing.T) {
	tests := map[string]func(*testing.T, *Adapter){
		"config fallback": func(t *testing.T, a *Adapter) {
			a.Config.SourceDir, a.SourceDir = a.SourceDir, ""
		},
		"fixture": func(t *testing.T, a *Adapter) {
			a.FixtureDir = a.SourceDir
		},
		"source symlink": func(t *testing.T, a *Adapter) {
			alias := filepath.Join(t.TempDir(), "alias")
			if err := os.Symlink(a.SourceDir, alias); err != nil {
				t.Fatal(err)
			}
			a.SourceDir = alias
		},
		"archive nested under source": func(t *testing.T, a *Adapter) {
			a.Config.DBPath = filepath.Join(a.SourceDir, "nested", "export.db")
		},
		"archive symlink into nested source": func(t *testing.T, a *Adapter) {
			target := filepath.Join(a.SourceDir, "nested")
			if err := os.Mkdir(target, 0o700); err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(t.TempDir(), "alias")
			if err := os.Symlink(target, alias); err != nil {
				t.Fatal(err)
			}
			a.Config.DBPath = filepath.Join(alias, "future", "export.db")
		},
		"cache inside source": func(t *testing.T, a *Adapter) {
			a.Config.CacheDir = filepath.Join(a.SourceDir, "cache")
		},
	}
	for name, prepare := range tests {
		t.Run(name, func(t *testing.T) {
			a := testFileAdapter(t)
			createTestFile(t, a.SourceDir, "agenda.pdf", testPDF)
			prepare(t, &a)
			if report, err := a.SyncFiles(t.Context()); err == nil || report != (material.Report{}) {
				t.Fatalf("expected refusal before capture: %+v, %v", report, err)
			}
			if _, err := os.Stat(a.Config.DBPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("archive was touched: %v", err)
			}
		})
	}
}

func TestLocalFileReaderRejectsChangeBeforeEOF(t *testing.T) {
	dir := t.TempDir()
	path := createTestFile(t, dir, "moving.pdf", testPDF)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, err := root.Lstat("moving.pdf")
	if err != nil {
		t.Fatal(err)
	}
	file, err := root.Open("moving.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader := &localFileReader{file: file, root: root, name: "moving.pdf", info: info}
	if _, err := io.ReadFull(reader, make([]byte, len(testPDF))); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(dir, "old.pdf")); err != nil {
		t.Fatal(err)
	}
	createTestFile(t, dir, "moving.pdf", testPDF)
	if _, err := io.ReadAll(reader); err == nil {
		t.Fatal("reader accepted a replaced source file")
	}
}
