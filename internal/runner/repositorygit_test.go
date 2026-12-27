package runner

import (
	"encoding/base64"
	"fmt"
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

func TestAShallowCloneHasItsWholeHistoryOrAnError(t *testing.T) {
	_, origin := gittest.Repository(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	shell(t, filepath.Dir(shallow), `git clone -q --depth=1 "file://$ORIGIN" shallow`, "ORIGIN="+origin)
	want := shell(t, origin, `git rev-list --count main`)
	git := openGit(t, gitWorkspace(t, shallow))
	if err := os.Chmod(git.folder, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(git.folder, 0o755) })
	err := git.unshallow(t.Context())
	if got := shell(t, shallow, `git rev-list --count HEAD`); err == nil && got != want {
		t.Errorf("the clone has %s commits and no error, want %s", got, want)
	}
}

func TestACloneOfAShallowOriginStaysReadable(t *testing.T) {
	_, origin := gittest.Repository(t)
	directory := t.TempDir()
	shell(t, directory, `git clone -q "$ORIGIN" work; cd work; for next in 1 2 3; do git commit -q --allow-empty -m "$next"; done; git push -q origin HEAD; cd ..
git clone -q --bare --depth=2 "file://$ORIGIN" part; git clone -q --depth=1 "file://$PWD/part" shallow`, "ORIGIN="+origin)
	shallow := filepath.Join(directory, "shallow")
	if err := openGit(t, gitWorkspace(t, shallow)).unshallow(t.Context()); err == nil {
		t.Error("the runner took a part of the history for the whole")
	}
	shell(t, shallow, `git log --oneline HEAD; git fsck --connectivity-only`)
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
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"the folder of the job":            "$SCRIPTS:$GIT",
		"an empty entry at the start":      ":$SCRIPTS:$GIT",
		"an empty entry before git":        "$SCRIPTS::$GIT",
		"an empty entry after git":         "$SCRIPTS:$GIT:",
		"the current folder before git":    "$SCRIPTS:.:$GIT",
		"the current folder after git":     "$SCRIPTS:$GIT:.",
		"a relative folder before git":     "$SCRIPTS:bin:$GIT",
		"a relative folder after git":      "$SCRIPTS:$GIT:bin",
		"a relative folder with a dot too": "$SCRIPTS:./bin:$GIT:../work",
		"no folder with an absolute path":  "$SCRIPTS:.",
	} {
		t.Run(name, func(t *testing.T) {
			control, programs := t.TempDir(), t.TempDir()
			scripts, started := filepath.Join(control, "scripts"), filepath.Join(control, "started")
			directory, _ := gittest.Repository(t)
			shell(t, directory, `git stash -q -u; git config filter.lfs.required true; mkdir -p .git/info; echo '*.txt filter=lfs' > .git/info/attributes`)
			for _, folder := range []string{scripts, directory, filepath.Join(directory, "bin")} {
				for _, program := range []string{"git", "git-lfs"} {
					writeExecutable(t, filepath.Join(folder, program), "#!/bin/sh\necho \"$0\" >> '"+started+"'\nexit 1\n")
				}
			}
			if err := os.Symlink(real, filepath.Join(programs, "git")); err != nil {
				t.Fatal(err)
			}
			head := shell(t, directory, `git rev-parse HEAD`)

			t.Setenv("PATH", strings.NewReplacer("$SCRIPTS:", "", "$GIT", programs).Replace(path))
			runner := openGit(t, gitWorkspace(t, directory))
			for _, folder := range filepath.SplitList(runner.variable("PATH")) {
				if !filepath.IsAbs(folder) {
					t.Errorf("the git of the runner finds programs in %q", folder)
				}
			}

			t.Setenv("PATH", strings.NewReplacer("$SCRIPTS", scripts, "$GIT", programs).Replace(path))
			t.Setenv("TSUNE_DIR", control)
			t.Chdir(directory)
			git, remove, err := OpenStepGit(t.Context(), directory, "")
			if err != nil {
				started, _ := os.ReadFile(started)
				t.Fatalf("%v; a step chose the program: %s", err, started)
			}
			defer remove()
			var got strings.Builder
			if _, err := git.Run(t.Context(), &got, "rev-parse", "HEAD"); err != nil || strings.TrimSpace(got.String()) != head {
				t.Errorf("HEAD = %q, err = %v, want %s", got.String(), err, head)
			}
			_, _ = git.Run(t.Context(), nil, "switch", "--quiet", "--force-create", "other", "HEAD~1")
			_, _ = git.Run(t.Context(), nil, "switch", "--quiet", "tsune/j_1")
			if body, err := os.ReadFile(started); err == nil {
				t.Errorf("a step chose the program:\n%s", body)
			}
		})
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
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, place := range map[string]string{
		"for the user": ".gitconfig", "in the folder for settings": ".config/git/config", "for the machine": "machine", "nowhere": "",
	} {
		t.Run(name, func(t *testing.T) {
			directory, _ := gittest.Repository(t)
			shell(t, directory, `git switch -qc other; echo '*.bin filter=lfs' > .gitattributes; echo pointer > file.bin; git add .; git commit -qm Files; git switch -q -`)
			home, programs := t.TempDir(), t.TempDir()
			asked := filepath.Join(programs, "asked")
			writeExecutable(t, filepath.Join(programs, "git-lfs"), "#!/bin/sh\necho \"$@\" >> '"+asked+"'\nexit 1\n")
			machine := filepath.Join(home, "machine")
			writeExecutable(t, machine, "")
			writeExecutable(t, filepath.Join(programs, "git"), "#!/bin/sh\nGIT_CONFIG_SYSTEM='"+machine+"' exec '"+real+"' \"$@\"\n")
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

func TestARunNamesTheSettingsThatItLeavesOut(t *testing.T) {
	for name, test := range map[string]struct {
		settings string
		want     int
	}{"settings that do not count": {gittest.LeftOut, 1}, "the settings of a clone": {":\n", 0}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bare := seedRemote(t, "", "")
			repo := gateRepository{checkout: checkoutScript(bare) + "\n" + test.settings}
			request, data := stepsRequest(repo.steps(bare, "echo e > e\n")...), t.TempDir()
			if result := RunSteps(t.Context(), request, prepare(t, request), data); result.State != StateWaiting {
				t.Fatalf("the run to the gate = %s %q", result.State, result.Error)
			}
			var output strings.Builder
			for _, event := range readEvents(t, filepath.Join(data, "runs", request.RunID, "events.jsonl")) {
				said, _ := base64.StdEncoding.DecodeString(event.Data)
				fmt.Fprintf(&output, "%s%s\n", event.Message, said)
			}
			if lines, complete := gittest.LinesOnSettings(output.String()); len(lines) != test.want || !complete {
				t.Errorf("lines on settings = %q, want %d with each name", lines, test.want)
			}
			if strings.Contains(output.String(), gittest.Hidden) {
				t.Errorf("the log has a value:\n%s", output.String())
			}
		})
	}
}

func TestGitUsesNoReplacementAndNoCommitGraph(t *testing.T) {
	openers := map[string]func(t *testing.T, directory string) func(args ...string) (string, error){
		"the runner": func(t *testing.T, directory string) func(args ...string) (string, error) {
			git := openGit(t, gitWorkspace(t, directory))
			return func(args ...string) (string, error) { return git.output(t.Context(), args...) }
		},
		"a step": func(t *testing.T, directory string) func(args ...string) (string, error) {
			git, remove, err := OpenStepGit(t.Context(), directory, "")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(remove)
			return func(args ...string) (string, error) {
				var output strings.Builder
				_, err := git.Run(t.Context(), &output, args...)
				return strings.TrimSpace(output.String()), err
			}
		},
	}
	script := func(replace string) func(t *testing.T, directory string) {
		return func(t *testing.T, directory string) { shell(t, directory, replace) }
	}
	for name, change := range map[string]func(t *testing.T, directory string){
		"a commit": script(`git replace HEAD "$(git commit-tree -p HEAD~1 -m Other 'HEAD~1^{tree}')"`),
		"a parent": script(`git replace --graft HEAD`),
		"a tree":   script(`git replace 'HEAD^{tree}' 'HEAD~1^{tree}'`),
		"a file":   script(`git replace HEAD:feature.txt HEAD:README.md`),
		"the graph": func(t *testing.T, directory string) {
			gittest.GraphWithOtherTree(t, directory, "HEAD", "HEAD~1^{tree}")
		},
	} {
		for opener, open := range openers {
			t.Run(name+"/"+opener, func(t *testing.T) {
				t.Parallel()
				directory, _ := gittest.Repository(t)
				const history = `git log --format='%H %T %s' --patch HEAD`
				want := shell(t, directory, history)
				change(t, directory)
				if shell(t, directory, history) == want {
					t.Fatal("plain git shows the same history")
				}
				if got, err := open(t, directory)("log", "--format=%H %T %s", "--patch", "HEAD"); err != nil || got != want {
					t.Errorf("err = %v, git shows\n%s\nwant\n%s", err, got, want)
				}
			})
		}
	}
}
