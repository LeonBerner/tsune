package cli

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

var madeFolders string

// madeOnce gives the folder that fill makes for name. The tests of a process share it, so a test copies
// it, and no file in it can have the path of the folder.
func madeOnce(t *testing.T, name string, fill func(folder string)) string {
	t.Helper()
	kept := filepath.Join(madeFolders, url.QueryEscape(name))
	if _, err := os.Stat(kept); err == nil {
		return kept
	}
	made := t.TempDir()
	fill(made)
	if err := os.CopyFS(kept, gittest.FilesOf(t, made)); err != nil {
		t.Fatal(err)
	}
	return kept
}

func copyOf(t *testing.T, folder string) string {
	t.Helper()
	made := t.TempDir()
	if err := os.CopyFS(made, os.DirFS(folder)); err != nil {
		t.Fatal(err)
	}
	return made
}
