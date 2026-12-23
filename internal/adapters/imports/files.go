package imports

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type record struct {
	id, title, text, mime string
	raw                   []byte
	transcript            bool
}

var errFile = errors.New("invalid or changing meeting export")

func readFile(root *os.Root, name string) ([]byte, error) {
	const limit = 32 << 20
	if !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return nil, errFile
	}
	for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
		info, err := root.Lstat(parent)
		if err != nil || !info.IsDir() {
			return nil, errFile
		}
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit || strings.ContainsAny(name, "\r\n") {
		return nil, errFile
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, errFile
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errFile
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errFile
	}
	after, err := root.Lstat(name)
	if err != nil || !os.SameFile(info, after) || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return nil, errFile
	}
	return data, nil
}
