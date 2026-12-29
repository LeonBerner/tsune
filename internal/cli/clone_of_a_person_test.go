package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func linkTo(t *testing.T, target string) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	return link
}

func blameIn(t *testing.T, folder, file string) (*blamePlane, commandRun) {
	t.Helper()
	t.Chdir(folder)
	plane := serveBlame(t)
	return plane, runWithInput(t, unreadInput{t}, "blame", "--url", plane.URL, "--token", "reader", "--", file)
}

func requireBlames(t *testing.T, folder, file, repository, commit string) {
	t.Helper()
	plane, got := blameIn(t, folder, file)
	if got.code != 0 || len(plane.asked) != 1 {
		t.Fatalf("tsune blame %s in %s gives %+v and asks %d times, want exit code 0 and one question", file, folder, got, len(plane.asked))
	}
	if asked := plane.asked[0]; asked.Repository != repository || !slices.Equal(asked.Commits, []string{commit}) {
		t.Errorf("tsune blame %s in %s asks for %v of %s, want %s of %s", file, folder, asked.Commits, asked.Repository, commit, repository)
	}
}

func startsFrom(t *testing.T, folder string) (*startsPlane, commandRun) {
	t.Helper()
	t.Chdir(folder)
	plane := &startsPlane{connected: []string{"owner/repo", "owner/inner", "owner/submodule", "stranger/repo"}}
	return plane, runStart(t, plane.serve(t).URL, unreadInput{t}, "Fix it")
}

func requireStartsIn(t *testing.T, folder, repository string) {
	t.Helper()
	plane, got := startsFrom(t, folder)
	requireAnswer(t, got)
	if asked := plane.one(t); asked.Repository != repository {
		t.Errorf("tsune job start in %s starts a job in %s, want %s", folder, asked.Repository, repository)
	}
}

func requireRanNothing(t *testing.T, started func() string) {
	t.Helper()
	if line := started(); line != "" {
		t.Errorf("a git setting of the repository ran a program: %q", line)
	}
}

func TestBlameUsesNoGitSettingFromTheFilesOfARepository(t *testing.T) {
	for root, path := range map[string]string{"its own root": ".", "another root": t.TempDir()} {
		program, started := gittest.Program(t)
		clone := plantedClone(t, program, path)
		commit, folder := forgetest.Git(t, clone, "rev-parse", "HEAD"), filepath.Join(clone, ".tsune")
		for form, at := range map[string]struct{ folder, file string }{
			"from the clone":            {clone, ".tsune/agents/a.md"},
			"from outside":              {t.TempDir(), filepath.Join(folder, "agents", "a.md")},
			"from the folder":           {folder, "agents/a.md"},
			"from below":                {filepath.Join(folder, "agents"), "a.md"},
			"with a link to the folder": {t.TempDir(), filepath.Join(linkTo(t, folder), "agents", "a.md")},
			"in a linked folder":        {linkTo(t, filepath.Join(folder, "agents")), "a.md"},
		} {
			t.Run(root+" "+form, func(t *testing.T) {
				defer requireRanNothing(t, started)
				requireBlames(t, at.folder, at.file, "owner/repo", commit)
			})
		}
	}
}

func TestStartUsesNoGitSettingFromTheFilesOfARepository(t *testing.T) {
	for root, path := range map[string]string{"its own root": ".", "another root": t.TempDir()} {
		program, started := gittest.Program(t)
		clone := plantedClone(t, program, path)
		folder := filepath.Join(clone, ".tsune")
		for form, at := range map[string]string{
			"from the clone":     clone,
			"from the folder":    folder,
			"from below":         filepath.Join(folder, "agents"),
			"in a linked folder": linkTo(t, folder),
		} {
			t.Run(root+" "+form, func(t *testing.T) {
				defer requireRanNothing(t, started)
				requireStartsIn(t, at, "owner/repo")
			})
		}
	}
}

func TestAFolderWhoseGitFolderIsEmptyIsNoClone(t *testing.T) {
	configured(t)
	program, started := gittest.Program(t)
	folder := filepath.Join(plantedClone(t, program, "."), ".tsune")
	if err := os.Mkdir(filepath.Join(folder, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Run("blame", func(t *testing.T) {
		defer requireRanNothing(t, started)
		plane, got := blameIn(t, folder, "agents/a.md")
		requireTextError(t, got, 2)
		if len(plane.asked) != 0 {
			t.Errorf("tsune blame asks about %v, want no question", plane.asked)
		}
	})
	t.Run("setup check", func(t *testing.T) {
		defer requireRanNothing(t, started)
		requireTextError(t, runCommand(t, "setup", "check", "--repository", folder), 2)
	})
	t.Run("job start", func(t *testing.T) {
		defer requireRanNothing(t, started)
		plane, got := startsFrom(t, folder)
		requireTextError(t, got, 2)
		requireSays(t, got.stderr, "--repo")
		plane.requireNoJob(t)
	})
}

func TestABareRepositoryIsNoClone(t *testing.T) {
	clone := newBlamedClone(t)
	clone.commit("one")
	bare := filepath.Join(t.TempDir(), "bare.git")
	clone.git("clone", "--quiet", "--bare", clone.directory, bare)
	forgetest.Git(t, bare, "remote", "set-url", "origin", "git@github.com:owner/repo.git")
	t.Run("blame", func(t *testing.T) {
		plane, got := blameIn(t, bare, "upload.go")
		requireTextError(t, got, 2)
		requireSays(t, got.stderr, "not in a clone")
		if len(plane.asked) != 0 {
			t.Errorf("tsune blame asks about %v, want no question", plane.asked)
		}
	})
	t.Run("job start", func(t *testing.T) {
		plane, got := startsFrom(t, bare)
		requireTextError(t, got, 2)
		requireSays(t, got.stderr, "--repo")
		plane.requireNoJob(t)
	})
}

// personsClones has a clone with a worktree, a submodule and another clone in it. A commit is that of the file with its name.
type personsClones struct {
	clone, worktree, submodule, inner string
	commits                           map[string]string
}

func newPersonsClones(t *testing.T) personsClones {
	t.Helper()
	made := personsClones{clone: newBlamedClone(t).directory, worktree: filepath.Join(t.TempDir(), "worktree"), commits: map[string]string{}}
	commit := func(directory, name string) {
		forgetest.Git(t, directory, "add", "--all")
		forgetest.Git(t, directory, "commit", "--quiet", "-m", "Add "+name)
		made.commits[name] = forgetest.Git(t, directory, "rev-parse", "HEAD")
	}
	for _, name := range []string{"top.go", "pkg/a.go", "pkg/with space.go", "pkg/-dash.go"} {
		writeConfigFile(t, made.clone, name, name+"\n")
		commit(made.clone, name)
	}
	if err := os.Symlink("a.go", filepath.Join(made.clone, "pkg", "link.go")); err != nil {
		t.Fatal(err)
	}
	commit(made.clone, "pkg/link.go")
	forgetest.Git(t, made.clone, "worktree", "add", "--quiet", "--detach", made.worktree)

	other := newBlamedClone(t).directory
	writeConfigFile(t, other, "other.go", "other\n")
	commit(other, "other.go")
	made.submodule, made.inner = filepath.Join(made.clone, "submodule"), filepath.Join(made.clone, "inner")
	forgetest.Git(t, made.clone, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", other, "submodule")
	forgetest.Git(t, made.clone, "clone", "--quiet", other, "inner")
	forgetest.Git(t, made.submodule, "remote", "set-url", "origin", "git@github.com:owner/submodule.git")
	forgetest.Git(t, made.inner, "remote", "set-url", "origin", "git@github.com:owner/inner.git")
	return made
}

func TestBlameFindsTheCloneOfAFileInEachForm(t *testing.T) {
	made := newPersonsClones(t)
	outside, pkg := t.TempDir(), filepath.Join(made.clone, "pkg")
	for name, test := range map[string]struct{ folder, file, repository, blamed string }{
		"a file at the top":                 {made.clone, "top.go", "owner/repo", "top.go"},
		"a file in a subfolder":             {made.clone, "pkg/a.go", "owner/repo", "pkg/a.go"},
		"a file beside the person":          {pkg, "a.go", "owner/repo", "pkg/a.go"},
		"a file above the person":           {pkg, "../top.go", "owner/repo", "top.go"},
		"a whole path":                      {outside, filepath.Join(pkg, "a.go"), "owner/repo", "pkg/a.go"},
		"a name with a space":               {made.clone, "pkg/with space.go", "owner/repo", "pkg/with space.go"},
		"a name that starts with -":         {pkg, "-dash.go", "owner/repo", "pkg/-dash.go"},
		"a worktree":                        {made.worktree, "pkg/a.go", "owner/repo", "pkg/a.go"},
		"a submodule from the clone":        {made.clone, "submodule/other.go", "owner/submodule", "other.go"},
		"a submodule from inside":           {made.submodule, "other.go", "owner/submodule", "other.go"},
		"a clone in a clone":                {made.clone, "inner/other.go", "owner/inner", "other.go"},
		"a link to a clone":                 {outside, filepath.Join(linkTo(t, made.clone), "pkg", "a.go"), "owner/repo", "pkg/a.go"},
		"a link to a subfolder":             {outside, filepath.Join(linkTo(t, pkg), "a.go"), "owner/repo", "pkg/a.go"},
		"a file in a linked subfolder":      {linkTo(t, pkg), "a.go", "owner/repo", "pkg/a.go"},
		"a file above a linked subfolder":   {linkTo(t, pkg), "../top.go", "owner/repo", "top.go"},
		"a link of the clone, not its file": {made.clone, "pkg/link.go", "owner/repo", "pkg/link.go"},
	} {
		t.Run(name, func(t *testing.T) {
			requireBlames(t, test.folder, test.file, test.repository, made.commits[test.blamed])
		})
	}
	t.Run("a file that is only in the index", func(t *testing.T) {
		writeConfigFile(t, made.clone, "pkg/new.go", "new\n")
		forgetest.Git(t, made.clone, "add", "pkg/new.go")
		if plane, got := blameIn(t, made.clone, "pkg/new.go"); requireAnswer(t, got) != "1  not committed yet\n" || len(plane.asked) != 0 {
			t.Errorf("tsune blame gives %+v and asks about %v, want a line that nobody committed", got, plane.asked)
		}
	})
}

func TestStartFindsTheCloneOfAFolderInEachForm(t *testing.T) {
	made := newPersonsClones(t)
	pkg := filepath.Join(made.clone, "pkg")
	for name, test := range map[string]struct{ folder, repository string }{
		"a clone":               {made.clone, "owner/repo"},
		"a subfolder":           {pkg, "owner/repo"},
		"a worktree":            {made.worktree, "owner/repo"},
		"a submodule":           {made.submodule, "owner/submodule"},
		"a clone in a clone":    {made.inner, "owner/inner"},
		"a link to a clone":     {linkTo(t, made.clone), "owner/repo"},
		"a link to a subfolder": {linkTo(t, pkg), "owner/repo"},
	} {
		t.Run(name, func(t *testing.T) { requireStartsIn(t, test.folder, test.repository) })
	}
}
