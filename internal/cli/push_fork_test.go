package cli

import (
	"strings"
	"testing"
)

func TestAChangeIsComparedWithEachCommitWhereItLeftTheBase(t *testing.T) {
	const both = oldWorkflow + "git merge -q --no-ff --no-edit side\n"
	for _, test := range []struct {
		name, script string
		held         bool
	}{
		{"an old text of a protected file", both, true},
		{"an old text of a protected file, in another order", oldWorkflow + "git switch -q --detach side; git merge -q --no-ff --no-edit -X theirs tsune/j_1; git branch -qf tsune/j_1 HEAD; git switch -q tsune/j_1\n", true},
		{"a new text of a protected file", both + "save .github/workflows/ci.yml 'on: other' Other", true},
		{"the text that the base has", both + "save .github/workflows/ci.yml 'on: new' Back", false},
		{"a removed protected file", both + "git rm -q .github/workflows/ci.yml; git commit -qm Remove", true},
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
				if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushedBranch(t, remote) != head {
					t.Errorf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, remote), head)
				}
				return
			}
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if !strings.Contains(lastLine(stderr), protectedChange) {
				t.Errorf("stderr = %s, want %q", stderr, protectedChange)
			}
		})
	}
}
