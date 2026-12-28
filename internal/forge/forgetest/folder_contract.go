package forgetest

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
)

type FolderHost interface {
	Forge() forge.Forge
	Repo() forge.RepoRef
	SetRemote(path string)
	// FailLookups makes every lookup fail from now on, as a forge's gateway does.
	FailLookups()
}

// FolderContract is a part of Contract. The forge of this package keeps it too.
func FolderContract(t *testing.T, newHost func(t *testing.T) FolderHost) {
	t.Helper()
	for _, each := range folderCases {
		t.Run(each.name, func(t *testing.T) { each.check(t, newHost(t)) })
	}
}

var folderCases = []struct {
	name  string
	check func(t *testing.T, h FolderHost)
}{
	{"FolderReadsEachFileBelowAPathAtOneCommit", folderFiles},
	{"FolderIsEmptyWhenTheCommitDoesNotHaveIt", noFolder},
	{"FolderRefusesALinkASubmoduleAndAFile", folderKinds},
	{"FolderRefusesATooLargeFileTooManyFilesAndATooLargeSum", folderLimits},
	{"FolderTellsAMissingCommitFromAForgeThatDoesNotAnswer", folderErrors},
}

// repository is one that a case fills and then shows to the forge.
type repository struct {
	t            *testing.T
	remote, work string
}

func newRepository(t *testing.T) repository {
	remote, work := newRemote(t)
	return repository{t: t, remote: remote, work: work}
}

func (r repository) write(files map[string]string) {
	r.t.Helper()
	for path, content := range files {
		target := filepath.Join(r.work, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r repository) push(branch string) string {
	r.t.Helper()
	Git(r.t, r.work, "add", "--all")
	return r.pushIndex(branch)
}

func (r repository) pushIndex(branch string) string {
	r.t.Helper()
	Git(r.t, r.work, "commit", "--quiet", "--allow-empty", "-m", "change")
	Git(r.t, r.work, "push", "--quiet", "--force", r.remote, "HEAD:refs/heads/"+branch)
	return Git(r.t, r.work, "rev-parse", "HEAD")
}

// RemoteWith returns a remote with files on main.
func RemoteWith(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := newRepository(t)
	repo.write(files)
	repo.push("main")
	return repo.remote
}

func sameFiles(got map[string][]byte, want map[string]string) bool {
	return maps.EqualFunc(got, want, func(a []byte, b string) bool { return string(a) == b })
}

func folderFiles(t *testing.T, h FolderHost) {
	repo := newRepository(t)
	before := map[string]string{
		"setup.yaml":                "run: npm ci\n",
		"agents/implement.md":       "Say \"yes\" \\ no.\n\n",
		"skills/core/SKILL.md":      "# Größe\n",
		"skills/core/a b/deep/x.sh": "exit 0",
		"skills/copy/SKILL.md":      "# Größe\n",
		"skills/core/empty":         "",
		"skills/core/binary":        "\x89PNG\x00\x01\xff",
		"skills/core/latin-1":       "Gr\xf6\xdfe\n",
	}
	// The neighbours have names that begin as the folder does.
	outside := map[string]string{".tsune.yaml": "no", ".tsune-old/agents/x.md": "no", "sub/.tsune/y.md": "sub"}
	for path, content := range before {
		outside[".tsune/"+path] = content
	}
	repo.write(outside)
	old := repo.push("main")
	repo.write(map[string]string{".tsune/setup.yaml": "run: make\n"})
	tip := repo.push("main")
	h.SetRemote(repo.remote)

	after := maps.Clone(before)
	after["setup.yaml"] = "run: make\n"
	for _, read := range []struct {
		ref, path, commit string
		want              map[string]string
	}{
		{"refs/heads/main", ".tsune", tip, after},
		{tip, ".tsune", tip, after},
		{old, ".tsune", old, before},
		{old, ".tsune/agents", old, map[string]string{"implement.md": before["agents/implement.md"]}},
		{old, "sub/.tsune", old, map[string]string{"y.md": "sub"}},
	} {
		commit, files, err := h.Forge().Folder(t.Context(), h.Repo(), read.ref, read.path)
		if err != nil || commit != read.commit || !sameFiles(files, read.want) {
			t.Errorf("Folder(%s at %s) = %s, %q, %v; want %s, %q", read.path, read.ref, commit, files, err, read.commit, read.want)
		}
	}
}

func noFolder(t *testing.T, h FolderHost) {
	repo := newRepository(t)
	repo.write(map[string]string{"sub/a.md": "a"})
	tip := repo.push("main")
	h.SetRemote(repo.remote)
	for _, path := range []string{".tsune", "sub/.tsune", "none/at/all"} {
		if commit, files, err := h.Forge().Folder(t.Context(), h.Repo(), "refs/heads/main", path); err != nil || commit != tip || len(files) > 0 {
			t.Errorf("Folder(%s) = %s, %q, %v; want no files at %s", path, commit, files, err, tip)
		}
	}
}

func folderKinds(t *testing.T, h FolderHost) {
	repo := newRepository(t)
	repo.write(map[string]string{"real/skills/x.md": "x", "file": "f"})
	good := repo.push("main")
	link := func(target, path string) func() {
		return func() {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(repo.work, path)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(repo.work, path)); err != nil {
				t.Fatal(err)
			}
			Git(t, repo.work, "add", path)
		}
	}
	submodule := func(path string) func() {
		return func() { Git(t, repo.work, "update-index", "--add", "--cacheinfo", "160000,"+good+","+path) }
	}
	for index, each := range []struct {
		set        func()
		path, says string
		kind       string
	}{
		{link("../../file", ".tsune/skills/x.md"), ".tsune", ".tsune/skills/x.md", "a link"},
		{link("../real", ".tsune/skills"), ".tsune", ".tsune/skills", "a link"},
		{link("real", ".tsune"), ".tsune", ".tsune", "a link"},
		{link("real", "above"), "above/skills", "above", "a link"},
		{link("nowhere", "above"), "above/skills", "above", "a link"},
		{submodule(".tsune/skills/kit"), ".tsune", ".tsune/skills/kit", "a submodule"},
		{submodule(".tsune"), ".tsune", ".tsune", "a submodule"},
		{submodule("above"), "above/skills", "above", "a submodule"},
		{func() {}, "file", "file", "a file"},
	} {
		Git(t, repo.work, "reset", "--quiet", "--hard", good)
		each.set()
		branch := fmt.Sprintf("case-%d", index)
		repo.pushIndex(branch)
		h.SetRemote(repo.remote)
		_, files, err := h.Forge().Folder(t.Context(), h.Repo(), "refs/heads/"+branch, each.path)
		if !forge.IsPermanent(err) || !strings.Contains(err.Error(), fmt.Sprintf("%q is %s", each.says, each.kind)) || files != nil {
			t.Errorf("Folder(%s) = %q, %v; want an error that %q is %s", each.path, files, err, each.says, each.kind)
		}
	}
}

func folderLimits(t *testing.T, h FolderHost) {
	repo := newRepository(t)
	big := strings.Repeat("a", forge.MaxFolderFileBytes)
	files := map[string]string{"one/file": big + "a"}
	for index := range forge.MaxFolderFiles + 1 {
		files[fmt.Sprintf("many/f%d", index)] = "a"
	}
	for index := range forge.MaxFolderBytes/forge.MaxFolderFileBytes + 1 {
		files[fmt.Sprintf("large/f%d", index)] = big
	}
	repo.write(files)
	repo.push("main")
	h.SetRemote(repo.remote)
	for folder, says := range map[string]string{"many": `"many" has more than 100 files`, "large": `"large" have more than 4 MiB`, "one": `"one/file" has 1048577 bytes`} {
		if _, files, err := h.Forge().Folder(t.Context(), h.Repo(), "refs/heads/main", folder); !forge.IsPermanent(err) || !strings.Contains(err.Error(), says) || files != nil {
			t.Errorf("Folder(%s) gave %d files and %v, want an error with %s", folder, len(files), err, says)
		}
	}
}

func folderErrors(t *testing.T, h FolderHost) {
	repo := newRepository(t)
	repo.write(map[string]string{".tsune/setup.yaml": "run: make\n"})
	repo.push("main")
	h.SetRemote(repo.remote)
	for _, ref := range []string{"refs/heads/none", strings.Repeat("0123456789", 4)} {
		if _, files, err := h.Forge().Folder(t.Context(), h.Repo(), ref, ".tsune"); !forge.IsNotFound(err) || files != nil {
			t.Errorf("Folder at %s = %q, %v; want not found", ref, files, err)
		}
	}
	for _, path := range []string{"", ".", "../x", "/x", "x/"} {
		if _, _, err := h.Forge().Folder(t.Context(), h.Repo(), "refs/heads/main", path); !forge.IsPermanent(err) {
			t.Errorf("Folder(%q) err = %v, want a refusal", path, err)
		}
	}
	h.FailLookups()
	if _, files, err := h.Forge().Folder(t.Context(), h.Repo(), "refs/heads/main", ".tsune"); !forge.IsTransient(err) || files != nil {
		t.Errorf("Folder from a forge that does not answer = %q, %v; want a transient error", files, err)
	}
}
