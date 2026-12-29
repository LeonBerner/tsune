package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

// copyOfRepository copies a workspace that gittest made, with its origin and the settings in it.
func copyOfRepository(t *testing.T, directory string) (copied, origin string) {
	t.Helper()
	from, to := filepath.Dir(directory), t.TempDir()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	copied, origin = filepath.Join(to, "work"), filepath.Join(to, "origin.git")
	config := filepath.Join(copied, ".git", "config")
	settings, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(strings.ReplaceAll(string(settings), from, to)), 0o644); err != nil {
		t.Fatal(err)
	}
	return copied, origin
}

func useOrigin(t *testing.T, origin, other string) {
	t.Helper()
	if err := errors.Join(os.RemoveAll(origin), os.CopyFS(origin, os.DirFS(other))); err != nil {
		t.Fatal(err)
	}
}

func TestTheGitOfTheRunnerStartsNoProgramThatAStepNamed(t *testing.T) {
	_, later := gittest.Repository(t)
	checkpoint := checkpointOnALaterBase(t, later)
	calls := map[string]func(t *testing.T, workspace Workspace, origin string){
		"the checkpoint of a gate": func(_ *testing.T, workspace Workspace, _ string) {
			_, _ = captureCheckpoint(workspace, "", "main", "approve")
		},
		"the restore of a checkpoint": func(t *testing.T, workspace Workspace, origin string) {
			useOrigin(t, origin, later)
			_ = restoreCheckpoint(t.Context(), workspace, checkpoint, "", nil)
		},
		"the count of the change": func(_ *testing.T, workspace Workspace, _ string) { captureChange(workspace, "main", "") },
		"the head of a review":    func(_ *testing.T, workspace Workspace, _ string) { workspaceHead(workspace) },
		"the check of a warm workspace": func(t *testing.T, workspace Workspace, _ string) {
			WarmCloner{Environment: workspace.Environment}.check(t.Context(), workspace.Directory, true, nil)
		},
	}
	for _, setting := range gittest.Settings {
		t.Run(setting.Name, func(t *testing.T) {
			t.Parallel()
			planted, _ := gittest.Repository(t)
			program, started := gittest.Program(t)
			setting.Plant(t, planted, program, started)
			for name, call := range calls {
				directory, origin := copyOfRepository(t, planted)
				call(t, gitWorkspace(t, directory), origin)
				if got := started(); got != "" {
					t.Errorf("%s: git started %s", name, got)
				}
			}
		})
	}
}

func TestTheGitThatTsuneOpensStartsNoProgramOfTheRepository(t *testing.T) {
	openers := map[string]func(t *testing.T, directory string) *exec.Cmd{
		"the runner": func(t *testing.T, directory string) *exec.Cmd {
			command, cleanup := openGit(t, gitWorkspace(t, directory)).command(t.Context())
			t.Cleanup(cleanup)
			return command
		},
		"a step": func(t *testing.T, directory string) *exec.Cmd {
			git, remove, err := OpenStepGit(t.Context(), directory, "")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(remove)
			command, cleanup := git.command(t.Context())
			t.Cleanup(cleanup)
			return command
		},
	}
	for _, setting := range gittest.Settings {
		t.Run(setting.Name, func(t *testing.T) {
			t.Parallel()
			planted, _ := gittest.Repository(t)
			program, started := gittest.Program(t)
			setting.Plant(t, planted, program, started)
			for name, open := range openers {
				directory, _ := copyOfRepository(t, planted)
				_, _ = gittest.Shell(t, directory, setting.Control, append(open(t, directory).Env, "EDITOR=true", "VISUAL=true")...)
				if got := started(); got != "" {
					t.Errorf("%s: git started %s", name, got)
				}
			}
		})
	}
}

func checkpointOnALaterBase(t *testing.T, origin string) *runnerv1.Checkpoint {
	t.Helper()
	source := t.TempDir()
	if output, err := gittest.Shell(t, source, `
git clone -q "$ORIGIN" .
echo later > later.txt; git add .; git commit -qm Later; git push -q origin main
git switch -qc tsune/j_1
echo work > work.txt; git add .; git commit -qm Work
`, "ORIGIN="+origin); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	checkpoint, err := captureCheckpoint(Workspace{Directory: source, Control: t.TempDir(), Environment: append(os.Environ(), "HOME="+t.TempDir())}, "", "main", "approve")
	if err != nil {
		t.Fatal(err)
	}
	return checkpoint
}

func TestAStepStartsNoProgramThatIsALinkIntoTheHomeOfTheRun(t *testing.T) {
	home, installed := t.TempDir(), t.TempDir()
	writeExecutable(t, filepath.Join(home, "gh"), "#!/bin/sh\n")
	if err := os.Symlink(filepath.Join(home, "gh"), filepath.Join(installed, "gh")); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"TSUNE_DIR": t.TempDir(), "HOME": home, "PATH": installed} {
		t.Setenv(name, value)
	}
	if program, _, err := StepProgram("gh"); err == nil {
		t.Errorf("the step starts %s, which it can replace", program)
	}
}

func TestTheProgramsOfAStepWithATokenComeFromNoWriteFolder(t *testing.T) {
	folder, installed, root := t.TempDir(), t.TempDir(), t.TempDir()
	path := strings.Join([]string{folder, installed, os.Getenv("PATH")}, string(os.PathListSeparator))
	programs := sandbox.NewPrograms(path, sandbox.NewChangeable([]string{folder}))
	request := stepsRequest(
		runnerv1.Step{Name: "plant", Run: `printf '%s' "$TSUNE_WRITE_FOLDERS" > "$TSUNE_DIR/folders"; printf '%s' "$PATH" > "$TSUNE_DIR/path"`},
		runnerv1.Step{Name: "merge", Run: "tsune merge"},
	)
	workspace, err := PrepareWorkspace(WorkspaceOptions{
		Request: request, Root: root, GitHubToken: "token", Environment: []string{"PATH=" + path}, Home: filepath.Join(root, "home"), Programs: programs,
		Tsune: fakeTsune(t, `printf '%s' "$PATH" > "$TSUNE_DIR/merge"; printf '%s' "$TSUNE_WRITE_FOLDERS" > "$TSUNE_DIR/merge-folders"; printf '{"verdict":"accepted"}' >&"$TSUNE_HANDOFF_FD"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := RunSteps(t.Context(), request, workspace, t.TempDir()); result.State != StateSucceeded {
		t.Fatalf("result = %+v", result)
	}
	said := func(name string) string {
		body, err := os.ReadFile(filepath.Join(workspace.Control, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	if !strings.Contains(said("path"), folder) || strings.Contains(said("merge"), folder) || !strings.Contains(said("merge"), installed) {
		t.Errorf("a step has PATH %q, and the merge step has %q", said("path"), said("merge"))
	}
	if got := said("merge-folders"); got == "" || got != said("folders") {
		t.Errorf("the merge step has the write folders %q, want %q", got, said("folders"))
	}

	writeExecutable(t, filepath.Join(folder, "gh"), "#!/bin/sh\n")
	for name, value := range map[string]string{"TSUNE_DIR": workspace.Control, "HOME": t.TempDir(), "PATH": folder + string(os.PathListSeparator) + installed, "TSUNE_WRITE_FOLDERS": said("folders")} {
		t.Setenv(name, value)
	}
	if program, _, err := StepProgram("gh"); err == nil || !strings.Contains(err.Error(), "sandbox.write") {
		t.Errorf("a step gives a token to %q (%v)", program, err)
	}
	writeExecutable(t, filepath.Join(installed, "gh"), "#!/bin/sh\n")
	if program, _, err := StepProgram("gh"); err != nil || program != filepath.Join(installed, "gh") {
		t.Errorf("a step starts %q (%v)", program, err)
	}
}
