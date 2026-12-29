package sandbox

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Changeable says which paths a step can change, because they are in a folder that a step can write.
type Changeable struct{ folders []string }

func NewChangeable(folders []string) Changeable { return Changeable{folders: follow(folders)} }

// Folder gives the folder through which a step can change what path names, or nothing. A link on the way counts too.
func (c Changeable) Folder(path string) string { return c.look().folder(path) }

func (c Changeable) look() *look {
	l := &look{Changeable: c, known: map[string]string{}}
	for _, folder := range c.folders {
		info, _ := os.Stat(folder)
		l.files = append(l.files, info)
	}
	return l
}

// look remembers each folder, because a folder of PATH can have thousands of links to the same places.
type look struct {
	Changeable
	files []os.FileInfo
	known map[string]string
}

func (l *look) folder(path string) string {
	if len(l.folders) == 0 {
		return ""
	}
	resolved, links, _ := Follow(path)
	return cmp.Or(l.of(links), l.around(resolved))
}

func (l *look) of(links []string) string {
	for _, link := range links {
		if folder := l.around(filepath.Dir(link)); folder != "" {
			return folder
		}
	}
	return ""
}

// open resolves path like filepath.EvalSymlinks, and refuses one that a step can change.
func (l *look) open(path string) (resolved string, ok bool) {
	resolved, links, err := Follow(path)
	if err != nil || len(l.folders) > 0 && cmp.Or(l.of(links), l.around(resolved)) != "" {
		return "", false
	}
	_, err = os.Stat(resolved)
	return resolved, err == nil
}

// around also compares files, because one folder can have two names, such as with a mount.
func (l *look) around(path string) string {
	if folder, ok := l.known[path]; ok {
		return folder
	}
	info, err := os.Stat(path)
	found := ""
	for index, folder := range l.folders {
		if within(path, folder) || err == nil && l.files[index] != nil && os.SameFile(info, l.files[index]) {
			found = folder
			break
		}
	}
	if found == "" && path != filepath.Dir(path) {
		found = l.around(filepath.Dir(path))
	}
	l.known[path] = found
	return found
}

// Programs finds the programs that Tsune starts itself, and takes none that a step can change.
type Programs struct {
	folders    []string
	leftOut    []string
	changeable Changeable
}

// NewPrograms leaves out each entry of path that is empty or relative too, because it names a folder of the workspace.
func NewPrograms(path string, changeable Changeable) *Programs {
	p := &Programs{changeable: changeable}
	look := changeable.look()
	for _, folder := range filepath.SplitList(path) {
		switch {
		case !filepath.IsAbs(folder):
		case look.folder(folder) != "":
			p.leftOut = append(p.leftOut, folder)
		default:
			p.folders = append(p.folders, folder)
		}
	}
	// Git reads an empty PATH as the present folder.
	if len(p.folders) == 0 {
		p.folders = []string{"/usr/bin", "/bin"}
	}
	return p
}

// Path is the PATH for what such a program starts. It is never empty.
func (p *Programs) Path() string { return strings.Join(p.folders, string(os.PathListSeparator)) }

// LeftOut has the folders of PATH that a step can change.
func (p *Programs) LeftOut() []string { return slices.Clone(p.leftOut) }

// Changeable has the folders that a step can change.
func (p *Programs) Changeable() []string { return slices.Clone(p.changeable.folders) }

// A ChangeableError is about a program that is there, and that a step can change.
type ChangeableError struct{ Program, Folder string }

func (e *ChangeableError) Error() string {
	return fmt.Sprintf("%s is in %s, where a step can change it", e.Program, e.Folder)
}

func (p *Programs) Check(program string) error {
	if folder := p.changeable.Folder(program); folder != "" {
		return &ChangeableError{Program: program, Folder: folder}
	}
	return nil
}

// Find looks for name in PATH. Without one that no step can change, the error is a ChangeableError or exec.ErrNotFound.
func (p *Programs) Find(name string) (string, error) {
	var refused error
	for _, folder := range slices.Concat(p.folders, p.leftOut) {
		program, err := exec.LookPath(filepath.Join(folder, name))
		if err != nil {
			continue
		}
		if err := p.Check(program); err != nil {
			refused = cmp.Or(refused, err)
			continue
		}
		return program, nil
	}
	if refused != nil {
		return "", refused
	}
	return "", fmt.Errorf("%s is not on PATH: %w", name, exec.ErrNotFound)
}
