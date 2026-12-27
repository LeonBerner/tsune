package runner

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
)

// brokenSandbox does not start the command with the number broken, from 1, nor a command with the argument never.
type brokenSandbox struct {
	broken, asked int
	never         string
	command       []string
	// says stands in for a start that fails in a process, with its exit code. Without it, Wrap refuses.
	says string
}

func (s *brokenSandbox) Wrap(command []string, files []*os.File) ([]string, []*os.File, func(), error) {
	if s.asked++; s.asked == s.broken || slices.Contains(command, cmp.Or(s.never, "no such argument")) {
		s.command = command
		if s.says == "" {
			return nil, nil, nil, fmt.Errorf("the sandbox does not start: %w", exec.Command("/bin/sh", "-c", "exit 1").Run())
		}
		command = []string{"/bin/sh", "-c", s.says}
	}
	return command, files, func() {}, nil
}

func (s *brokenSandbox) WrapStep(_ context.Context, command []string, files []*os.File) ([]string, []*os.File, func(), error) {
	return s.Wrap(command, files)
}

func (s *brokenSandbox) Watch() func(bool) string { return func(bool) string { return "" } }

const bubblewrapFails = "echo 'bwrap: no' >&2; exit 1"

func TestAGitThatDoesNotStartGivesNoAnswer(t *testing.T) {
	directory, _ := gittest.Repository(t)
	git := openGit(t, gitWorkspace(t, directory))
	question := []string{"show-ref", "--verify", "--quiet", "refs/heads/nowhere"}
	if yes, _, err := git.answer(t.Context(), question...); yes || err != nil {
		t.Fatalf("git says %v, %v, want no", yes, err)
	}
	for name, says := range map[string]string{
		"the runner refuses":      "",
		"bwrap fails":             bubblewrapFails,
		"the hand-over fails":     "echo 'tsune: no' >&2; exit 125",
		"a signal ends the start": "kill -9 $$",
	} {
		git.sandbox = &brokenSandbox{broken: 1, says: says}
		if yes, _, err := git.answer(t.Context(), question...); err == nil {
			t.Errorf("%s: the answer is %v, want an error", name, yes)
		}
	}
}

func TestACheckpointIsAnErrorWhenOneOfItsGitCommandsDoesNotStart(t *testing.T) {
	directory, _ := gittest.Repository(t)
	shell(t, directory, "echo work > work.txt && git add work.txt && git commit -qm Work && echo more >> work.txt")
	workspace := gitWorkspace(t, directory)
	for name, call := range map[string]func(sandbox Sandbox) error{
		"save": func(sandbox Sandbox) error {
			workspace := workspace
			workspace.Sandbox = sandbox
			_, err := captureCheckpoint(workspace, "", "main", "")
			return err
		},
		"empty the submodules": func(sandbox Sandbox) error {
			git := openGit(t, workspace)
			git.sandbox = sandbox
			return emptySubmodules(t.Context(), git, "HEAD^{tree}")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whole := &brokenSandbox{}
			if err := call(whole); err != nil {
				t.Fatal(err)
			}
			for number := range whole.asked {
				sandbox := &brokenSandbox{broken: number + 1, says: bubblewrapFails}
				if err := call(sandbox); err == nil {
					t.Errorf("no error without %q", strings.Join(sandbox.command[1:], " "))
				}
			}
		})
	}
	// Both the base and the checkpoint ask this, so two failed starts must not look like a folder without a repository.
	broken := workspace
	broken.Sandbox = &brokenSandbox{never: "--is-inside-work-tree", says: bubblewrapFails}
	if checkpoint, err := captureCheckpoint(broken, "", "main", ""); err == nil {
		t.Errorf("no error, and the checkpoint has %d bytes", checkpoint.SizeBytes())
	}
}
