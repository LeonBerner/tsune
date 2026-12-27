package cli

import (
	"strings"
	"testing"
)

func TestAChangeIsComparedWithEachCommitWhereItLeftTheBase(t *testing.T) {
	const both = oldWorkflow + "git merge -q --no-ff --no-edit side\n"
	const oldLink = `
git switch -q main; ln -s tools .claude; git add .; git commit -qm Link; git switch -qc side; git commit -q --allow-empty -m Side
git switch -q main; git rm -q .claude; git commit -qm Remove; git tag start; git merge -q --no-ff --no-edit side; git push -q "$REMOTE" main
git switch -q -C tsune/j_1 start; ln -s tools .claude; git add .; git commit -qm Back; git merge -q --no-ff --no-edit side
`
	for _, test := range []struct{ name, script, want string }{
		{"an old text of a protected file", both, protectedChange},
		{"an old text of a protected file, in another order", oldWorkflow + "git switch -q --detach side; git merge -q --no-ff --no-edit -X theirs tsune/j_1; git branch -qf tsune/j_1 HEAD; git switch -q tsune/j_1\n", protectedChange},
		{"a new text of a protected file", both + "save .github/workflows/ci.yml 'on: other' Other", protectedChange},
		{"the text that the base has", both + "save .github/workflows/ci.yml 'on: new' Back", ""},
		{"a removed protected file", both + "git rm -q .github/workflows/ci.yml; git commit -qm Remove", protectedChange},
		{"an old link in the place of a protected folder", oldLink, "changes protected path .claude"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, remote := pushStep(t)
			shell(t, test.script, "REMOTE="+remote)
			if forks := strings.Fields(runGitCLI(t, ".", "merge-base", "--all", "main", "HEAD")); len(forks) != 2 {
				t.Fatalf("the branch left the base at %v, want two commits", forks)
			}
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			if test.want == "" {
				if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushedBranch(t, remote) != head {
					t.Errorf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, remote), head)
				}
				return
			}
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if !strings.Contains(lastLine(stderr), test.want) {
				t.Errorf("stderr = %s, want %q", stderr, test.want)
			}
		})
	}
}
