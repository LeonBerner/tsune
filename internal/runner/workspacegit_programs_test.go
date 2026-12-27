package runner

import (
	"os"
	"os/exec"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

func TestTheGitOfTheRunnerStartsNoProgramThatAStepNamed(t *testing.T) {
	calls := map[string]func(t *testing.T, origin string) func(Workspace){
		"the checkpoint of a gate": func(*testing.T, string) func(Workspace) {
			return func(workspace Workspace) { _, _ = captureCheckpoint(workspace, "", "main", "approve") }
		},
		"the restore of a checkpoint": func(t *testing.T, origin string) func(Workspace) {
			checkpoint := checkpointOnALaterBase(t, origin)
			return func(workspace Workspace) { _ = restoreCheckpoint(t.Context(), workspace, checkpoint, "", nil) }
		},
		"the count of the change": func(*testing.T, string) func(Workspace) {
			return func(workspace Workspace) { captureChange(workspace, "main", "") }
		},
		"the head of a review": func(*testing.T, string) func(Workspace) {
			return func(workspace Workspace) { workspaceHead(workspace) }
		},
		"the check of a warm workspace": func(t *testing.T, _ string) func(Workspace) {
			return func(workspace Workspace) {
				checkWarm(t.Context(), workspace.Directory, true, workspace.Environment, nil)
			}
		},
	}
	for name, prepare := range calls {
		for _, setting := range gittest.Settings {
			t.Run(name+"/"+setting.Name, func(t *testing.T) {
				t.Parallel()
				directory, origin := gittest.Repository(t)
				call := prepare(t, origin)
				program, started := gittest.Program(t)
				setting.Plant(t, directory, program, started)
				call(Workspace{Directory: directory, Control: t.TempDir(), Environment: append(os.Environ(), "HOME="+t.TempDir())})
				if got := started(); got != "" {
					t.Errorf("git started %s", got)
				}
			})
		}
	}
}

func TestTheGitThatTsuneOpensStartsNoProgramOfTheRepository(t *testing.T) {
	for name, open := range map[string]func(t *testing.T, directory string) *exec.Cmd{
		"the runner": func(t *testing.T, directory string) *exec.Cmd {
			return openGit(t, gitWorkspace(t, directory)).command(t.Context())
		},
		"a step": func(t *testing.T, directory string) *exec.Cmd {
			git, remove, err := OpenStepGit(t.Context(), directory, "")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(remove)
			return git.command(t.Context())
		},
	} {
		for _, setting := range gittest.Settings {
			t.Run(name+"/"+setting.Name, func(t *testing.T) {
				t.Parallel()
				directory, _ := gittest.Repository(t)
				program, started := gittest.Program(t)
				setting.Plant(t, directory, program, started)
				_, _ = gittest.Shell(t, directory, setting.Control, append(open(t, directory).Env, "EDITOR=true", "VISUAL=true")...)
				if got := started(); got != "" {
					t.Errorf("git started %s", got)
				}
			})
		}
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
