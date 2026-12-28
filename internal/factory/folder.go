package factory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/strictyaml"
	"golang.org/x/text/unicode/norm"
)

// OldFolder was the default folder, beside config.yaml.
const OldFolder = "factory"

// Folder is the factory folder. NamedBy is the setting or the flag with which a
// person named it, and is empty for the default folder, which can be missing.
type Folder struct {
	Path    string
	NamedBy string
	// Shared is true for the folder of the settings, which also holds files that are not of the factory.
	Shared bool
	Places []Place
}

// Place is a path that a setting names. Nothing that the loader reads may hold a private one.
type Place struct {
	Setting string
	Path    string
	Private bool
}

// TopNames are the names that the loader reads at the top of the folder.
func TopNames() []string {
	var names []string
	for _, kind := range sourceKinds {
		names = append(names, kind.name())
	}
	slices.Sort(names)
	return names
}

// Paths are the paths that decide what is in the factory.
func (f Folder) Paths() []string {
	if !f.Shared {
		return []string{f.Path}
	}
	return f.topPaths()
}

func (f Folder) topPaths() []string {
	var paths []string
	for _, name := range TopNames() {
		paths = append(paths, filepath.Join(f.Path, name))
	}
	return paths
}

// folderProblem is about the folder, and not about a file in it. onPage names no folder of the host.
type folderProblem struct {
	error
	onPage string
}

func (p folderProblem) Unwrap() error { return p.error }

// ProblemText names a file by its path in the folder, and gives a path of the folder itself in full.
func ProblemText(err error, directory string) string {
	if _, ofFolder := errors.AsType[folderProblem](err); ofFolder {
		return err.Error()
	}
	return WithoutDirectory(err, directory)
}

// PageText is for each reader of a page, so it names no folder of the host.
func PageText(err error, directory string) string {
	if problem, ofFolder := errors.AsType[folderProblem](err); ofFolder {
		return problem.onPage
	}
	return strings.ReplaceAll(WithoutDirectory(err, directory), filepath.Dir(directory)+string(filepath.Separator), "")
}

// CheckPlaces refuses a setting that puts a secret, a database or a run where the loader reads, because
// each run would get the file.
func (f Folder) CheckPlaces() error {
	closed := f.Paths()
	if !f.Shared {
		// A folder in the named one can be a link to another place.
		closed = append(closed, f.topPaths()...)
	}
	for _, place := range f.Places {
		if !place.Private {
			continue
		}
		for _, path := range closed {
			if within(place.Path, path) {
				in := "the factory folder"
				if path != f.Path {
					in = filepath.Base(path) + "/"
				}
				return folderProblem{
					fmt.Errorf("%s: %s is in %s, which holds factory files, so a run could get it or change it. Name a path outside it", place.Setting, place.Path, path),
					place.Setting + " is in " + in + ", which holds factory files, so a run could get it or change it",
				}
			}
		}
	}
	return nil
}

func (f Folder) check() error {
	if _, err := os.Lstat(f.Path); !f.Shared && errors.Is(err, fs.ErrNotExist) {
		return f.missing()
	}
	if err := f.CheckPlaces(); err != nil || !f.Shared {
		return err
	}
	old := filepath.Join(f.Path, OldFolder)
	if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	hasFiles, err := holdsFiles(old)
	if err != nil {
		return folderProblem{
			fmt.Errorf("%s was the factory folder before, and Tsune cannot tell if it still has files: %w", old, err),
			OldFolder + "/ was the factory folder before, and Tsune cannot tell if it still has files",
		}
	}
	if hasFiles {
		const problem = " still has files, and they would not count. Move its factory files one folder up, beside config.yaml, and delete the old folder. Or set server.factory: factory in config.yaml to keep it"
		return folderProblem{errors.New(old + problem), OldFolder + "/" + problem}
	}
	return nil
}

var errHasFile = errors.New("has a file")

func holdsFiles(folder string) (bool, error) {
	// The walk does not follow a folder that is itself a link.
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false, err
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return false, err
	}
	err = filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			return errHasFile
		}
		return err
	})
	if errors.Is(err, errHasFile) {
		return true, nil
	}
	return false, err
}

// names says that a setting names the entry of the folder or a path in it.
func (f Folder) names(entry string) bool {
	return slices.ContainsFunc(f.Places, func(place Place) bool { return within(place.Path, filepath.Join(f.Path, entry)) })
}

// within compares files where it can, because one folder can have two names.
func within(path, folder string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	top, names := existing(strictyaml.Followed(folder))
	return holds(top, names, path) || holds(top, names, strictyaml.Followed(path))
}

// existing splits path into its deepest folder or file that exists and the names after it.
func existing(path string) (top fs.FileInfo, names []string) {
	for ; ; path = filepath.Dir(path) {
		if info, err := os.Stat(path); err == nil || path == filepath.Dir(path) {
			return info, names
		}
		names = slices.Insert(names, 0, filepath.Base(path))
	}
}

func holds(top fs.FileInfo, names []string, path string) bool {
	var after []string
	for ; ; path = filepath.Dir(path) {
		if info, err := os.Stat(path); err == nil && os.SameFile(top, info) && len(after) >= len(names) && slices.EqualFunc(names, after[:len(names)], sameName) {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
		after = slices.Insert(after, 0, filepath.Base(path))
	}
}

// sameName ignores case and the form of an accent, because a disk can take the two names for one file.
func sameName(a, b string) bool { return strings.EqualFold(norm.NFD.String(a), norm.NFD.String(b)) }

// Warning is empty if Tsune knows each name in the folder.
func (f FolderFiles) Warning() string {
	if len(f.Unknown) == 0 {
		return ""
	}
	return fmt.Sprintf("nothing reads these names in %s, so check them for a mistake: %s", f.Path, inOneLine(strings.Join(f.Unknown, ", ")))
}

// inOneLine stops a newline in a file name, which could forge a line of a log or of a check.
func inOneLine(text string) string { return strings.ReplaceAll(text, "\n", `\n`) }

func (f Folder) missing() error {
	switch {
	case f.NamedBy == "":
		return nil
	case strings.HasPrefix(f.NamedBy, "--"):
		return fmt.Errorf("%s: the factory folder %s %w", f.NamedBy, f.Path, ErrFolderMissing)
	}
	return fmt.Errorf("%s: the factory folder %s %w: correct the path or create the folder, or remove %s from the configuration to use the default folder", f.NamedBy, f.Path, ErrFolderMissing, f.NamedBy)
}
