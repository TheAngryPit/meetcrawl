package localfiles

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

var testPDF = []byte("synthetic original")

func createTestFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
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
