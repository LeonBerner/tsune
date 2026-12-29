package forge

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// The two sizes are those that a factory folder can have. MaxFolderFiles bounds
// the calls to the forge, because a file can take a call of its own.
const (
	MaxFolderFiles     = 100
	MaxFolderFileBytes = 1 << 20
	MaxFolderBytes     = 4 << 20
)

// TreeEntry is one name in a tree of git, with git's own words for its type and
// its mode.
type TreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Mode string `json:"mode"`
	ID   string `json:"sha"`
	Size int64  `json:"size"`
}

func (e TreeEntry) isFolder() bool { return e.Type == "tree" }

func (e TreeEntry) isFile() bool { return e.Type == "blob" && strings.HasPrefix(e.Mode, "100") }

func (e TreeEntry) kind() string {
	switch {
	case e.Type == "commit":
		return "a submodule"
	case e.Mode == "120000":
		return "a link"
	case e.isFile():
		return "a file"
	}
	return fmt.Sprintf("a %s with the mode %s", e.Type, e.Mode)
}

// Holds reports whether content is the whole file, by the ID that git gives it.
func (e TreeEntry) Holds(content []byte) bool {
	if int64(len(content)) != e.Size {
		return false
	}
	object := append(fmt.Appendf(nil, "blob %d\x00", len(content)), content...)
	if len(e.ID) == hex.EncodedLen(sha256.Size) {
		return fmt.Sprintf("%x", sha256.Sum256(object)) == e.ID
	}
	return fmt.Sprintf("%x", sha1.Sum(object)) == e.ID
}

// FoldersTo returns each folder on the way to path, with path itself last.
func FoldersTo(path string) ([]string, error) {
	if path == "." || !fs.ValidPath(path) {
		return nil, RefusePath(path, "is not the path of a folder in a repository")
	}
	var folders []string
	for index, letter := range path {
		if letter == '/' {
			folders = append(folders, path[:index])
		}
	}
	return append(folders, path), nil
}

// CheckFolder refuses what is at path if it is not a folder.
func CheckFolder(path string, entry TreeEntry) error {
	if entry.isFolder() {
		return nil
	}
	return RefusePath(path, "is "+entry.kind()+" and not a folder")
}

// Listing collects the files of a folder before anybody reads them, and stops at
// the first one that Tsune does not read.
type Listing struct {
	folder string
	files  []TreeEntry
	seen   map[string]bool
	bytes  int64
}

func NewListing(folder string) *Listing {
	return &Listing{folder: folder, seen: map[string]bool{}}
}

// Add takes an entry with its path below the folder.
func (l *Listing) Add(entry TreeEntry) error {
	path := l.folder + "/" + entry.Path
	switch {
	case !fs.ValidPath(entry.Path) || entry.Path == ".":
		return RefusePath(path, "is not a path that Tsune can read")
	case entry.isFolder():
		return nil
	case !entry.isFile():
		return RefusePath(path, "is "+entry.kind()+" and not a file")
	case l.seen[entry.Path]:
		return RefusePath(path, "is in the list of the forge twice")
	case entry.Size > MaxFolderFileBytes:
		return RefusePath(path, fmt.Sprintf("has %d bytes, and Tsune reads at most %d MiB of a file", entry.Size, MaxFolderFileBytes>>20))
	case len(l.files) == MaxFolderFiles:
		return RefusePath(l.folder, fmt.Sprintf("has more than %d files", MaxFolderFiles))
	}
	if l.bytes += entry.Size; l.bytes > MaxFolderBytes {
		return Classify(Permanent, &PathError{"the files in ", l.folder, fmt.Sprintf("have more than %d MiB together", MaxFolderBytes>>20)})
	}
	l.seen[entry.Path] = true
	l.files = append(l.files, entry)
	return nil
}

// Blobs returns the files to read. Files with the same content are there once.
func (l *Listing) Blobs() []TreeEntry {
	var blobs []TreeEntry
	listed := map[string]bool{}
	for _, file := range l.files {
		if !listed[file.ID] {
			listed[file.ID] = true
			blobs = append(blobs, file)
		}
	}
	return blobs
}

// Files gives each path its content from read, which has the contents by blob ID.
func (l *Listing) Files(read map[string][]byte) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, file := range l.files {
		content := read[file.ID]
		if !file.Holds(content) {
			return nil, RefusePath(l.folder+"/"+file.Path, "is not whole in the answer of the forge")
		}
		files[file.Path] = content
	}
	return files, nil
}

// PathError says why Tsune does not read what is at a path. A stranger can choose the path.
type PathError struct{ what, path, problem string }

func (e *PathError) Error() string { return e.Text(strconv.Quote) }

// Text takes how to show the path.
func (e *PathError) Text(show func(path string) string) string {
	return e.what + show(e.path) + " " + e.problem
}

// RefusePath takes a problem that has no text of a stranger.
func RefusePath(path, problem string) error {
	return Classify(Permanent, &PathError{path: path, problem: problem})
}
