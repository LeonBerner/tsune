package agentrunner

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// openWriteFolders gives the paths of sandbox.write that steps can use. It makes a folder for one that does not
// exist, because a step could put a link in its place.
func openWriteFolders(write []string, onlyCheck bool, log io.Writer) (open []string) {
	// The parent of a folder comes before it.
	write = slices.Compact(slices.Sorted(slices.Values(write)))
	var planned []string
	for _, path := range write {
		_, err := os.Lstat(path)
		if err == nil {
			open = append(open, path)
			continue
		}
		parent := filepath.Dir(path)
		if errors.Is(err, fs.ErrNotExist) && slices.Contains(planned, parent) {
			err = nil
		} else if errors.Is(err, fs.ErrNotExist) {
			_, err = os.Stat(parent)
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintf(log, "tsune: warning: sandbox.write: no step can write %s, because the folder %s does not exist. Make it, and start again\n", path, parent)
			continue
		case err == nil && onlyCheck:
			planned = append(planned, path)
			fmt.Fprintf(log, "tsune: sandbox.write: %s does not exist. The runner makes this folder when it starts, and the check does not\n", path)
			continue
		case err == nil:
			err = os.Mkdir(path, 0o700)
		}
		if err != nil {
			fmt.Fprintf(log, "tsune: warning: sandbox.write: no step can write %s: %v. Make it, and start again\n", path, err)
			continue
		}
		fmt.Fprintf(log, "tsune: sandbox.write: made the folder %s, because it did not exist\n", path)
		open = append(open, path)
	}
	return open
}
