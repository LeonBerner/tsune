package cli

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestASecretThatOnlyAMergeAddedHoldsThePush(t *testing.T) {
	const leak = `
git switch -qc side; echo side > side.txt; git add .; git commit -qm Side
git switch -q tsune/j_1; echo more > more.txt; git add .; git commit -qm More
git merge -q --no-ff --no-commit side; echo "$SECRET" > dev.env; git add .; git commit -qm Merge
git rm -q dev.env; git commit -qm Undo`
	for _, test := range []struct {
		name, allowedBy string
	}{{"held", ""}, {"allowed", "ana"}} {
		t.Run(test.name, func(t *testing.T) {
			control, remote := pushStep(t)
			shell(t, leak, "SECRET="+strings.TrimSpace(stepSecretLine))
			t.Setenv(contract.PushAllowedByEnv, test.allowedBy)
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			if !strings.Contains(stdout, secretChange+" at dev.env:1 in commit "+runGitCLI(t, ".", "rev-parse", "HEAD~1")[:7]) {
				t.Errorf("stdout = %s, want %q", stdout, secretChange)
			}
			if test.allowedBy != "" {
				if code != 0 || pushedBranch(t, remote) != runGitCLI(t, ".", "rev-parse", "HEAD") {
					t.Errorf("code = %d, stdout = %s, stderr = %s, want the allowed push", code, stdout, stderr)
				}
				return
			}
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if patch := savedChange(t, control); !strings.Contains(patch, "b/more.txt") {
				t.Errorf("the work is not saved as a patch: %q", patch)
			}
		})
	}
}

func TestASecretThatAnotherBranchOfTheForgeHasIsNotNew(t *testing.T) {
	_, remote := pushStep(t)
	shell(t, `
git switch -qc side; echo "$SECRET" > dev.env; git add .; git commit -qm Leak; git rm -q dev.env; git commit -qm Undo
git commit -q --allow-empty -m Later; git push -q "$REMOTE" side; git update-ref refs/remotes/origin/side side
git switch -q tsune/j_1; git merge -q --no-ff --no-edit side~1; git branch -qD side`, "REMOTE="+remote, "SECRET="+strings.TrimSpace(stepSecretLine))
	if code, stdout, stderr := push(t); code != 0 || pushedBranch(t, remote) != runGitCLI(t, ".", "rev-parse", "HEAD") {
		t.Errorf("code = %d, stdout = %s, stderr = %s, want a push", code, stdout, stderr)
	}
}
