package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func shell(t *testing.T, directory, script string, environment ...string) string {
	t.Helper()
	output, err := gittest.Shell(t, directory, script, environment...)
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	return strings.TrimSpace(output)
}

func gitWorkspace(t *testing.T, directory string) Workspace {
	t.Helper()
	return Workspace{Directory: directory, Control: t.TempDir(), Environment: append(os.Environ(), "HOME="+t.TempDir())}
}

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func openGit(t *testing.T, workspace Workspace) workspaceGit {
	t.Helper()
	git, remove, err := openWorkspaceGit(t.Context(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	return git
}

func TestAShallowCloneGetsItsWholeHistory(t *testing.T) {
	_, origin := gittest.Repository(t)
	directory := t.TempDir()
	shell(t, directory, `git clone -q "$ORIGIN" work; cd work; git commit -q --allow-empty -m Later; git push -q origin HEAD; cd ..
git clone -q --depth=1 "file://$ORIGIN" shallow`, "ORIGIN="+origin)
	shallow := filepath.Join(directory, "shallow")
	want := shell(t, origin, `git rev-list --count main`)
	if got := shell(t, shallow, `git rev-list --count HEAD`); got != "1" || want == "1" {
		t.Fatalf("the clone has %s commits, and its origin %s", got, want)
	}
	if err := ensureCommit(t.Context(), openGit(t, gitWorkspace(t, shallow)), strings.Repeat("a", 40)); err == nil {
		t.Fatal("a commit that no repository has was found")
	}
	if got := shell(t, shallow, `git rev-list --count HEAD; git rev-parse --is-shallow-repository`); got != want+"\nfalse" {
		t.Errorf("the clone has %q, want %s commits and the end of shallow", got, want)
	}
}

func TestTheHistoryOfAShallowCloneRemovesNoFileOutsideTheWorkspace(t *testing.T) {
	_, origin := gittest.Repository(t)
	directory := t.TempDir()
	shell(t, directory, `git clone -q "$ORIGIN" work; cd work; git commit -q --allow-empty -m Later; git push -q origin HEAD; cd ..
git clone -q --depth=1 "file://$ORIGIN" shallow; mv shallow/.git outside; ln -s ../outside shallow/.git`, "ORIGIN="+origin)
	git := openGit(t, gitWorkspace(t, filepath.Join(directory, "shallow")))
	if err := git.unshallow(t.Context()); err == nil {
		t.Error("the runner followed the link out of the workspace")
	}
	if _, err := os.Stat(filepath.Join(directory, "outside", "shallow")); err != nil {
		t.Error(err)
	}
}

func TestTheGitOfTsuneKeepsTheFormOfTheRepository(t *testing.T) {
	for name, prepare := range map[string]string{
		"a linked worktree":            `git clone -q "$ORIGIN" main; git -C main worktree add -q -b tsune/j_1 "$PWD/work"`,
		"a linked worktree of its own": `git clone -q "$ORIGIN" main; git -C main config extensions.worktreeConfig true; git -C main worktree add -q -b tsune/j_1 "$PWD/work"`,
		"a sparse checkout":            `git clone -q "$ORIGIN" work; cd work; git switch -qc tsune/j_1; mkdir kept left; echo a > kept/a; echo b > left/b; git add .; git commit -qm Folders; git sparse-checkout set kept`,
		"refs in tables":               `git clone -q --ref-format=reftable "$ORIGIN" work; git -C work switch -qc tsune/j_1`,
		"refs in one file":             `git clone -q "$ORIGIN" work; git -C work switch -qc tsune/j_1; git -C work pack-refs --all`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, origin := gittest.Repository(t)
			parent := t.TempDir()
			shell(t, parent, prepare, "ORIGIN="+origin)
			directory := filepath.Join(parent, "work")
			state := `git status --porcelain; git rev-parse HEAD; git branch --show-current; git for-each-ref`
			before := shell(t, directory, state)
			git := openGit(t, gitWorkspace(t, directory))
			if status, err := git.output(t.Context(), "status", "--porcelain"); err != nil || status != "" {
				t.Errorf("status = %q, err = %v, want nothing", status, err)
			}
			head := shell(t, directory, `git rev-parse HEAD`)
			tree := shell(t, directory, `git rev-parse 'HEAD^{tree}'`)
			commit, err := git.output(t.Context(), "commit-tree", tree, "-p", head, "-m", "Next")
			if err != nil {
				t.Fatal(err)
			}
			if err := git.run(t.Context(), nil, "update-ref", "HEAD", commit); err != nil {
				t.Fatal(err)
			}
			if got, want := shell(t, directory, state), strings.ReplaceAll(before, head+" commit\trefs/heads/tsune/j_1", commit+" commit\trefs/heads/tsune/j_1"); got != strings.Replace(want, head, commit, 1) {
				t.Errorf("the repository has\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestARepositoryWithAnUnknownFormIsRefused(t *testing.T) {
	directory, _ := gittest.Repository(t)
	shell(t, directory, `git config extensions.other 'a b'`)
	if _, _, err := openWorkspaceGit(t.Context(), gitWorkspace(t, directory)); err == nil || !strings.Contains(err.Error(), "extension") {
		t.Errorf("err = %v, want the extension named", err)
	}
}

func TestTheGitOfTsuneIsNotTheOneInTheFolderOfTheJob(t *testing.T) {
	control := t.TempDir()
	scripts := filepath.Join(control, "scripts")
	t.Setenv("TSUNE_DIR", control)
	t.Setenv("PATH", scripts+string(os.PathListSeparator)+os.Getenv("PATH"))
	directory, _ := gittest.Repository(t)
	started := filepath.Join(t.TempDir(), "started")
	writeExecutable(t, filepath.Join(scripts, "git"), "#!/bin/sh\ntouch '"+started+"'\n")
	git, remove, err := OpenStepGit(t.Context(), directory, "")
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	if _, err := git.Run(t.Context(), nil, "rev-parse", "HEAD"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(started); err == nil {
		t.Error("git came from the folder of the job, which a step can write")
	}
}

func TestAGitThatFailsLeavesNoFolderAndEndsNoRunner(t *testing.T) {
	directory, _ := gittest.Repository(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, failing := range []string{"config", "rev-parse"} {
		t.Run(failing, func(t *testing.T) {
			programs, temporary := t.TempDir(), t.TempDir()
			script := "#!/bin/sh\ncase \" $* \" in *' " + failing + " '*) echo 'no space left' >&2; exit 128;; esac\nexec '" + real + "' \"$@\"\n"
			writeExecutable(t, filepath.Join(programs, "git"), script)
			t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))
			workspace := gitWorkspace(t, directory)
			workspace.Environment = append(workspace.Environment, "TMPDIR="+temporary)
			if _, err := saveCheckpoint(workspace, &gateBase{}, "approve"); err == nil {
				t.Error("the runner saved a change that git could not read")
			}
			if left, err := os.ReadDir(temporary); err != nil || len(left) != 0 {
				t.Errorf("left = %v, err = %v, want an empty folder", left, err)
			}
		})
	}
}

func TestGitLFSCountsWhereverAPersonInstalledIt(t *testing.T) {
	const installed = "[filter \"lfs\"]\n\tprocess = false\n\trequired = true\n"
	for name, place := range map[string]string{"for the user": ".gitconfig", "in the folder for settings": ".config/git/config", "nowhere": ""} {
		t.Run(name, func(t *testing.T) {
			directory, _ := gittest.Repository(t)
			shell(t, directory, `git switch -qc other; echo '*.bin filter=lfs' > .gitattributes; echo pointer > file.bin; git add .; git commit -qm Files; git switch -q -`)
			home, programs := t.TempDir(), t.TempDir()
			asked := filepath.Join(programs, "asked")
			writeExecutable(t, filepath.Join(programs, "git-lfs"), "#!/bin/sh\necho \"$@\" >> '"+asked+"'\nexit 1\n")
			if place != "" {
				writeExecutable(t, filepath.Join(home, place), installed)
			}
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))
			git, remove, err := OpenStepGit(t.Context(), directory, "")
			if err != nil {
				t.Fatal(err)
			}
			defer remove()
			_, err = git.Run(t.Context(), nil, "switch", "--quiet", "other")
			got, _ := os.ReadFile(asked)
			if want := place != ""; (err != nil) != want || (string(got) == "filter-process\n") != want {
				t.Errorf("err = %v, git-lfs was asked %q, want it asked: %t", err, got, want)
			}
		})
	}
}

func TestTheRepositoryKeepsOnlyWhichBranchABranchFollows(t *testing.T) {
	directory, _ := gittest.Repository(t)
	git, remove, err := OpenStepGit(t.Context(), directory, "")
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	for _, setting := range [][]string{{"branch.work.merge", "refs/heads/work"}, {"core.editor", "true"}} {
		if stderr, err := git.Run(t.Context(), nil, "config", setting[0], setting[1]); err != nil {
			t.Fatalf("%v\n%s", err, stderr)
		}
	}
	shell(t, directory, `[ "$(git config branch.work.merge)" = refs/heads/work ] && ! git config --local core.editor`)
}
