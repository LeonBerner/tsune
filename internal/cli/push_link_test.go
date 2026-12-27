package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestALinkInThePlaceOfAProtectedFolderHoldsThePushUntilAPersonAllowsIt(t *testing.T) {
	const place = "protected path .claude"
	control, remote := pushStep(t)
	shell(t, `mkdir -p tools/claude; echo '{}' > tools/claude/settings.json; ln -s tools/claude .claude; git add .; git commit -qm Tools`)
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	if said := lastLine(stderr); !strings.Contains(said, "Push held: ") || !strings.Contains(said, place) {
		t.Errorf("the last line is %q, want a held push that names %s", said, place)
	}
	var held runnerv1.PushHeld
	if body, err := os.ReadFile(filepath.Join(control, contract.PushHeldFile)); err != nil {
		t.Error(err)
	} else if err := json.Unmarshal(body, &held); err != nil || len(held.Findings) != 1 || !strings.Contains(held.Findings[0], place) {
		t.Errorf("push-held.json = %s, err = %v, want one finding that names %s", body, err, place)
	}
	if patch := savedChange(t, control); !strings.Contains(patch, "b/.claude") {
		t.Errorf("the work is not saved as a patch: %q", patch)
	}
	t.Setenv(contract.PushAllowedByEnv, "ana")
	if code, stdout, stderr = push(t); code != 0 || !strings.Contains(stdout, place) || pushedBranch(t, remote) != runGitCLI(t, ".", "rev-parse", "HEAD") {
		t.Errorf("code = %d, stdout = %s, stderr = %s, want the allowed push", code, stdout, stderr)
	}
}

func TestALinkIsComparedWithEachCommitWhereTheWorkLeftTheBase(t *testing.T) {
	const removed = `
mkdir -p tools/claude; echo '{}' > tools/claude/settings.json
git switch -q main; ln -s tools/claude .claude; git add .; git commit -qm Link
git switch -qc side; echo side > side.txt; git add .; git commit -qm Side
git switch -q main; git rm -q .claude; git commit -qm Remove; git tag start
git merge -q --no-ff --no-edit side; git push -q "$REMOTE" main
git switch -q -C tsune/j_1 start; echo work > work.txt; git add .; git commit -qm Work
`
	for _, test := range []struct {
		name, script string
		held         bool
	}{
		{"the link of an older base", removed + "ln -s tools/claude .claude; git add .; git commit -qm Back; git merge -q --no-ff --no-edit side", true},
		{"no link, as the base has it", removed + "git merge -q --no-ff --no-edit side", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, remote := pushStep(t)
			shell(t, test.script, "REMOTE="+remote)
			if forks := strings.Fields(runGitCLI(t, ".", "merge-base", "--all", "main", "HEAD")); len(forks) != 2 {
				t.Fatalf("the branch left the base at %v, want two commits", forks)
			}
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			if !test.held {
				if code != 0 || pushedBranch(t, remote) != runGitCLI(t, ".", "rev-parse", "HEAD") {
					t.Errorf("code = %d, stdout = %s, stderr = %s, want a push", code, stdout, stderr)
				}
				return
			}
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if said := lastLine(stderr); !strings.Contains(said, "protected path .claude") {
				t.Errorf("the last line is %q, want the protected path .claude", said)
			}
		})
	}
}
