package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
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

type cloneDisk struct {
	root                *os.Root
	submodules, ignored map[string]bool
}

// openClone asks git about top, because git does not name an ignored link when it gets a path behind that link.
func openClone(ctx context.Context, clone, top string) (cloneDisk, error) {
	submodules, ignored, err := gitNames(ctx, clone, top)
	if err != nil {
		return cloneDisk{}, err
	}
	root, err := os.OpenRoot(clone)
	return cloneDisk{root, submodules, ignored}, err
}

func (d cloneDisk) close() { _ = d.root.Close() }

// folder refuses what Folder of forge.Forge refuses. A link never leads it to another file.
func (d cloneDisk) folder(ctx context.Context, folder string) (map[string][]byte, error) {
	folders, err := forge.FoldersTo(folder)
	if err != nil {
		return nil, err
	}
	for _, each := range folders {
		entry, found, err := d.find(each)
		if err != nil || !found {
			return nil, err
		}
		if err := forge.CheckFolder(each, entry); err != nil {
			return nil, err
		}
	}
	return d.read(ctx, folder)
}

// gitNames gives the submodules, which can be empty folders on the disk, and what no commit would have.
func gitNames(ctx context.Context, clone, top string) (submodules, ignored map[string]bool, err error) {
	git := gitClone{directory: clone}
	staged, err := git.git(ctx, "ls-files", "-z", "--stage", "--", top)
	if err != nil {
		return nil, nil, err
	}
	submodules, ignored = map[string]bool{}, map[string]bool{}
	for entry := range strings.SplitSeq(staged, "\x00") {
		if about, name, _ := strings.Cut(entry, "\t"); strings.HasPrefix(about, "160000 ") {
			submodules[name] = true
		}
	}
	left, err := git.git(ctx, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory", "--", top)
	for name := range strings.SplitSeq(left, "\x00") {
		ignored[strings.TrimSuffix(name, "/")] = true
	}
	return submodules, ignored, err
}

// find compares the exact name, because a Mac also finds a name in another case and a forge does not.
func (d cloneDisk) find(name string) (forge.TreeEntry, bool, error) {
	above, err := openFolder(d.root, path.Dir(name), path.Dir(name))
	if err != nil {
		return forge.TreeEntry{}, false, err
	}
	defer func() { _ = above.Close() }()
	entries, err := fs.ReadDir(above.FS(), ".")
	if err != nil {
		return forge.TreeEntry{}, false, errorAt(err, path.Dir(name))
	}
	for _, entry := range entries {
		if entry.Name() == path.Base(name) {
			found, ok := d.entry(above, name, entry.Type())
			return found, ok, nil
		}
	}
	return forge.TreeEntry{}, false, nil
}

// entry is what git would commit at name, which is in the open folder above, if it would commit something.
func (d cloneDisk) entry(above *os.Root, name string, kind fs.FileMode) (forge.TreeEntry, bool) {
	switch {
	case d.ignored[name]:
		return forge.TreeEntry{}, false
	case kind.IsDir():
		if _, err := above.Stat(path.Base(name) + "/.git"); err == nil || d.submodules[name] {
			return forge.TreeEntry{Type: "commit", Mode: "160000"}, true
		}
		return forge.TreeEntry{Type: "tree", Mode: "040000"}, true
	case kind&fs.ModeSymlink != 0:
		return forge.TreeEntry{Type: "blob", Mode: "120000"}, true
	}
	return forge.TreeEntry{Type: "blob", Mode: "100644"}, kind.IsRegular()
}

func (d cloneDisk) read(ctx context.Context, folder string) (map[string][]byte, error) {
	listing, files := forge.NewListing(folder), map[string][]byte{}
	// Each folder is opened from the one above it, because a path from the root costs a step for each level.
	var readBelow func(above *os.Root, base, name string) error
	readBelow = func(above *os.Root, base, name string) error {
		in, err := openFolder(above, base, name)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		entries, err := fs.ReadDir(in.FS(), ".")
		if err != nil {
			return errorAt(err, name)
		}
		for _, on := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := name + "/" + on.Name()
			entry, found := d.entry(in, name, on.Type())
			if !found {
				continue
			}
			entry.Path = strings.TrimPrefix(name, folder+"/")
			if on.Type().IsRegular() {
				content, size, err := contentOf(in, on.Name())
				if err != nil {
					return errorAt(err, name)
				}
				entry.Size, files[entry.Path] = size, content
			}
			if err := listing.Add(entry); err != nil {
				return err
			}
			if on.IsDir() {
				if err := readBelow(in, on.Name(), name); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := readBelow(d.root, folder, folder); err != nil {
		return nil, err
	}
	return files, nil
}

func openFolder(above *os.Root, base, name string) (*os.Root, error) {
	folder, err := above.OpenRoot(base)
	return folder, errorAt(err, name)
}

// errorAt gives an error the whole name in the clone, because a folder that is open knows only the last part.
func errorAt(err error, name string) error {
	if about, ok := errors.AsType[*fs.PathError](err); ok {
		return &fs.PathError{Op: about.Op, Path: name, Err: about.Err}
	}
	return err
}

// contentOf stops after the most bytes that a file can have, but size is that of the whole file.
func contentOf(folder *os.Root, name string) (content []byte, size int64, err error) {
	file, err := folder.Open(name)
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
