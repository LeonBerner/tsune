package gittest

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
)

type filled struct {
	mu    sync.Mutex
	files fstest.MapFS
}

var folders sync.Map

// CopyOf gives a test its own copy of the folder that fill makes. The tests of a process fill it once
// for each name, so no file in it can have the path of the folder.
func CopyOf(t *testing.T, name string, fill func(folder string)) (folder string) {
	t.Helper()
	found, _ := folders.LoadOrStore(name, &filled{})
	kept := found.(*filled)
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if kept.files == nil {
		made := t.TempDir()
		fill(made)
		kept.files = FilesOf(t, made)
	}
	folder = t.TempDir()
	if err := os.CopyFS(folder, kept.files); err != nil {
		t.Fatal(err)
	}
	return folder
}

// FilesOf reads the files of a folder. It leaves out the lock that a git in the background can remove at any moment.
func FilesOf(t *testing.T, folder string) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == "maintenance.lock" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(folder, path)
		if err != nil {
			return err
		}
		file := &fstest.MapFile{Mode: info.Mode()}
		switch info.Mode().Type() {
		case 0:
			file.Data, err = os.ReadFile(path)
		case fs.ModeSymlink:
			var target string
			target, err = os.Readlink(path)
			file.Data = []byte(target)
		}
		files[name] = file
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
