package factory

import (
	"fmt"
	"io/fs"
	"strings"

	tsuneexamples "github.com/LeonBerner/tsune/examples"
)

// Shipped has the built-in factory files.
func Shipped() fs.FS {
	files, err := fs.Sub(tsuneexamples.Files, "factory")
	if err != nil {
		panic(err)
	}
	return files
}

func readShippedFiles(shipped fs.FS) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(shipped, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		body, err := fs.ReadFile(shipped, path)
		if err != nil {
			return fmt.Errorf("read shipped %s: %w", path, err)
		}
		files[path] = body
		return nil
	})
	return files, err
}

func shippedMode(rel string) fs.FileMode {
	if strings.HasPrefix(rel, "scripts/") {
		return 0o700
	}
	return 0o600
}
