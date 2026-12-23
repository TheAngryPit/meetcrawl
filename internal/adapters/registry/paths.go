package registry

import (
	"fmt"
	"os"
	"path/filepath"
)

func ValidatePaths(archives []SourceArchive, index, reads string) error {
	seen := map[string]string{}
	existing := map[string]os.FileInfo{}
	check := func(name, path string) error {
		if path == "" {
			return nil
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
			abs = filepath.Join(dir, filepath.Base(abs))
		}
		if other, found := seen[abs]; found {
			return fmt.Errorf("database path shared by %s and %s", other, name)
		}
		seen[abs] = name
		if info, err := os.Stat(abs); err == nil {
			for other, prior := range existing {
				if os.SameFile(info, prior) {
					return fmt.Errorf("database shared by %s and %s", other, name)
				}
			}
			existing[name] = info
		}
		return nil
	}
	if err := check("index", index); err != nil {
		return err
	}
	if err := check("reads", reads); err != nil {
		return err
	}
	for _, a := range archives {
		if err := check(a.Kind.String(), a.Path); err != nil {
			return err
		}
	}
	return nil
}
