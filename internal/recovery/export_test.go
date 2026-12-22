package recovery_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheAngryPit/meetcrawl/internal/material"
	"github.com/TheAngryPit/meetcrawl/internal/recovery"
)

const exportArchiveSchema = `
create table artifacts(source_id text primary key);
create table originals(
  source_id text not null,
  source_revision text not null,
  content_type text not null,
  content blob not null,
  content_hash text not null,
  primary key (source_id, source_revision, content_hash)
);`

func TestExportOriginals(t *testing.T) {
	root := exportTestRoot(t)
	archive := filepath.Join(root, "archive.db")
	db := coverageFixture(t, archive, exportArchiveSchema)

	type original struct {
		revision, contentType string
		payload               []byte
	}
	versions := []original{
		{"r1", "text/plain", []byte("first\r\n")},
		{"r2", "application/json", []byte(`{"fixture":true}`)},
		{"r2", "text/plain; charset=utf-8", []byte("second revision\x00\n")},
	}
	const sourceID = "../synthetic"
	expected := make(map[string]original)
	for _, version := range versions {
		sum := sha256.Sum256(version.payload)
		digest := hex.EncodeToString(sum[:])
		expected[digest] = version
		if _, err := db.ExecContext(t.Context(), "insert into originals values (?,?,?,?,?)",
			sourceID, version.revision, version.contentType, version.payload, digest); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(root, "out")
	count, err := recovery.Export(t.Context(), archive, out)
	if err != nil || count != len(versions) {
		t.Fatalf("export returned %d, %v", count, err)
	}
	outInfo, err := os.Lstat(out)
	if err != nil || !outInfo.IsDir() || outInfo.Mode().Perm() != 0700 {
		t.Fatalf("expected private export directory, got %v, %v", outInfo, err)
	}
	data := readPrivateExportFile(t, filepath.Join(out, "manifest.json"))
	var manifest []struct {
		Path        string `json:"file"`
		Digest      string `json:"sha256"`
		SourceID    string `json:"source_id"`
		Revision    string `json:"source_revision"`
		ContentType string `json:"content_type"`
		Name        string `json:"name"`
		AssetID     string `json:"asset_id"`
		Kind        string `json:"kind"`
		Size        int64  `json:"size"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || len(manifest) != len(versions) {
		t.Fatalf("expected manifest for all versions, got %s, %v", data, err)
	}
	for _, entry := range manifest {
		version, ok := expected[entry.Digest]
		if !ok || entry.SourceID != sourceID || entry.Revision != version.revision ||
			entry.ContentType != version.contentType || entry.Kind != "original" ||
			entry.Name != "" || entry.AssetID != "" || entry.Size != int64(len(version.payload)) {
			t.Fatalf("unexpected manifest entry: %+v", entry)
		}
		delete(expected, entry.Digest)
		ext := ".txt"
		if version.contentType == "application/json" {
			ext = ".json"
		}
		if filepath.Base(entry.Path) != entry.Path || !strings.HasPrefix(entry.Path, "original-") || filepath.Ext(entry.Path) != ext {
			t.Fatalf("unexpected export path %q", entry.Path)
		}
		got := readPrivateExportFile(t, filepath.Join(out, entry.Path))
		if !bytes.Equal(got, version.payload) {
			t.Fatalf("bytes differ for %s", entry.Path)
		}
	}
	children, err := os.ReadDir(out)
	if err != nil || len(children) != len(versions)+1 {
		t.Fatalf("unexpected export directory contents: %v, %v", children, err)
	}

	before := readPrivateExportFile(t, filepath.Join(out, "manifest.json"))
	if count, err := recovery.Export(t.Context(), archive, out); err == nil || count != 0 {
		t.Fatalf("existing directory was accepted: %d, %v", count, err)
	}
	if after := readPrivateExportFile(t, filepath.Join(out, "manifest.json")); !bytes.Equal(before, after) {
		t.Fatal("existing manifest changed")
	}

	link := filepath.Join(root, "link")
	if err := os.Symlink(out, link); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{link, filepath.Join(link, "child")} {
		if count, err := recovery.Export(t.Context(), archive, target); err == nil || count != 0 {
			t.Fatalf("destination link was accepted: %d, %v", count, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(out, "child")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("export wrote through a destination link: %v", err)
	}
}

func TestExportCorruptOriginal(t *testing.T) {
	for _, test := range []struct {
		name, digest string
		asBlob       bool
	}{
		{name: "bad digest", digest: "wrong", asBlob: true},
		{name: "wrong storage", digest: "559aead08264d5795d3909718cdd05abd49572e84fe55590eef31a88a08fdffd"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := exportTestRoot(t)
			archive := filepath.Join(root, "archive.db")
			db := coverageFixture(t, archive, exportArchiveSchema)
			data := []byte("A")
			sum := sha256.Sum256(data)
			if _, err := db.ExecContext(t.Context(), "insert into originals values ('first','r1','text/plain',?,?)", data, hex.EncodeToString(sum[:])); err != nil {
				t.Fatal(err)
			}
			var corrupt any = "A"
			if test.asBlob {
				corrupt = data
			}
			if _, err := db.ExecContext(t.Context(), "insert into originals values ('last','r1','text/plain',?,?)", corrupt, test.digest); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}

			out := filepath.Join(root, "out")
			if count, err := recovery.Export(t.Context(), archive, out); err == nil || count != 0 {
				t.Fatalf("corrupt original was accepted: %d, %v", count, err)
			}
			files, err := os.ReadDir(root)
			if err != nil || len(files) != 1 || files[0].Name() != "archive.db" {
				t.Fatalf("failed export left files: %v, %v", files, err)
			}
		})
	}
}

func TestExportCorruptRecoveredFile(t *testing.T) {
	const pdf = "%PDF-1.6\nsynthetic attachment\n%%EOF\n"
	root := exportTestRoot(t)
	archive := filepath.Join(root, "archive.db")
	db := coverageFixture(t, archive, exportArchiveSchema)
	if _, err := material.Run(t.Context(), db, func(c *material.Capture) error {
		return c.Add(material.File{
			SourceID: "doc", AssetID: "attachment", Revision: "r1", Kind: "attachment",
			Name: "sample.pdf", ContentType: "application/pdf", Size: int64(len(pdf)),
		}, strings.NewReader(pdf))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "update file_chunks set data = ?", []byte(strings.Replace(pdf, "synthetic", "SYNTHETIC", 1))); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(root, "out")
	if count, err := recovery.Export(t.Context(), archive, out); err == nil || count != 0 {
		t.Fatalf("corrupt recovered file was accepted: %d, %v", count, err)
	}
	if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed export left a destination: %v", err)
	}
}

func exportTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func readPrivateExportFile(t *testing.T, path string) []byte {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("expected private regular export file, got %v, %v", info, err)
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}
