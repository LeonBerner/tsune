package cli

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

// cloneAround uses no Git, so that no file of the repository decides where the clone starts.
func cloneAround(directory string) (string, error) {
	info, err := os.Stat(directory)
	if err != nil {
		return "", wrongUse(err)
	}
	if !info.IsDir() {
		return "", wrongUse(fmt.Errorf("%s is not a folder", directory))
	}
	top, err := withoutLinks(directory)
	if err != nil {
		return "", wrongUse(err)
	}
	for {
		if _, err := os.Lstat(filepath.Join(top, ".git")); err == nil {
			return top, nil
		}
		if top == filepath.Dir(top) {
			return "", wrongUse(fmt.Errorf("%s is not in a clone of a repository: no folder up to the root holds .git", directory))
		}
		top = filepath.Dir(top)
	}
}

// withoutLinks follows each link before it takes "..", as the system does and filepath.Abs does not.
func withoutLinks(directory string) (string, error) {
	found, err := filepath.EvalSymlinks(directory)
	if err != nil || filepath.IsAbs(found) {
		return found, err
	}
	present, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if present, err = filepath.EvalSymlinks(present); err != nil {
		return "", err
	}
	return filepath.Join(present, found), nil
}

// cloneFolder reads a folder of a clone from the disk, and refuses what Folder of forge.Forge refuses. A link never
// leads it to another file.
func cloneFolder(ctx context.Context, clone, folder string) (map[string][]byte, error) {
	folders, err := forge.FoldersTo(folder)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(clone)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	disk := cloneDisk{files: root.FS()}
	if disk.submodules, disk.ignored, err = gitNames(ctx, clone, folders[0]); err != nil {
		return nil, err
	}
	for _, each := range folders {
		entry, found, err := disk.find(each)
		if err != nil || !found {
			return nil, err
		}
		if err := forge.CheckFolder(each, entry); err != nil {
			return nil, err
		}
	}
	return disk.read(folder)
}

// gitNames gives the submodules, which can be empty folders on the disk, and what no commit would have.
func gitNames(ctx context.Context, clone, folder string) (submodules, ignored map[string]bool, err error) {
	git := blameClone{directory: clone}
	// safe.bareRepository is a second wall, so that no file in .tsune/ makes Git take a folder for a repository.
	safe := []string{"-c", "safe.bareRepository=explicit", "ls-files", "-z"}
	staged, err := git.git(ctx, append(slices.Clone(safe), "--stage", "--", folder)...)
	if err != nil {
		return nil, nil, err
	}
	submodules, ignored = map[string]bool{}, map[string]bool{}
	for entry := range strings.SplitSeq(staged, "\x00") {
		if about, name, _ := strings.Cut(entry, "\t"); strings.HasPrefix(about, "160000 ") {
			submodules[name] = true
		}
	}
	left, err := git.git(ctx, append(slices.Clone(safe), "--others", "--ignored", "--exclude-standard", "--directory", "--", folder)...)
	for name := range strings.SplitSeq(left, "\x00") {
		ignored[strings.TrimSuffix(name, "/")] = true
	}
	return submodules, ignored, err
}

type cloneDisk struct {
	files               fs.FS
	submodules, ignored map[string]bool
}

// find compares the exact name, because a Mac also finds a name in another case and a forge does not.
func (d cloneDisk) find(name string) (forge.TreeEntry, bool, error) {
	entries, err := fs.ReadDir(d.files, path.Dir(name))
	if err != nil {
		return forge.TreeEntry{}, false, err
	}
	for _, entry := range entries {
		if entry.Name() == path.Base(name) {
			found, ok := d.entry(name, entry.Type())
			return found, ok, nil
		}
	}
	return forge.TreeEntry{}, false, nil
}

// entry is what git would commit at name, if it would commit something.
func (d cloneDisk) entry(name string, kind fs.FileMode) (forge.TreeEntry, bool) {
	switch {
	case d.ignored[name]:
		return forge.TreeEntry{}, false
	case kind.IsDir():
		if _, err := fs.Stat(d.files, name+"/.git"); err == nil || d.submodules[name] {
			return forge.TreeEntry{Type: "commit", Mode: "160000"}, true
		}
		return forge.TreeEntry{Type: "tree", Mode: "040000"}, true
	case kind&fs.ModeSymlink != 0:
		return forge.TreeEntry{Type: "blob", Mode: "120000"}, true
	}
	return forge.TreeEntry{Type: "blob", Mode: "100644"}, kind.IsRegular()
}

func (d cloneDisk) read(folder string) (map[string][]byte, error) {
	listing, files := forge.NewListing(folder), map[string][]byte{}
	err := fs.WalkDir(d.files, folder, func(name string, on fs.DirEntry, err error) error {
		if err != nil || name == folder {
			return err
		}
		entry, found := d.entry(name, on.Type())
		if !found {
			if on.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		entry.Path = strings.TrimPrefix(name, folder+"/")
		if on.Type().IsRegular() {
			content, size, err := d.content(name)
			if err != nil {
				return err
			}
			entry.Size, files[entry.Path] = size, content
		}
		return listing.Add(entry)
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// content stops after the most bytes that a file can have, but size is that of the whole file.
func (d cloneDisk) content(name string) (content []byte, size int64, err error) {
	file, err := d.files.Open(name)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	content, err = io.ReadAll(io.LimitReader(file, forge.MaxFolderFileBytes+1))
	return content, max(info.Size(), int64(len(content))), err
}
