package cli

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestTheBaseCommandAsksTheForgeEachTime(t *testing.T) {
	for _, test := range []struct{ name, base, setup string }{
		{"the default branch", "", cloneStep},
		{"a base branch of the job in a shallow clone", "release/1.2", shallowStep},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, origin, served := servedStep(t, test.base, test.setup)
			commitWork(t, ".", "safe")
			branch := cmp.Or(test.base, "main")
			for _, person := range []string{"", "one\n"} {
				if person != "" {
					changeBase(t, origin, branch, "person.txt", person)
				}
				log := requireBase(t, runGitCLI(t, origin, "rev-parse", "refs/heads/"+branch))
				if want := "Get " + contract.ShownRef(contract.BaseRef(test.base)) + " from the forge\n"; !strings.Contains(log, want) {
					t.Errorf("stderr = %s, want %q", log, want)
				}
				if contacts := served.Contacts(); !slices.Equal(contacts, []string{"git-upload-pack"}) {
					t.Errorf("the forge was asked for %q, want the base once", contacts)
				}
			}
		})
	}
}

func TestAHeadWithNoCommitIsNotABranchWithNoWork(t *testing.T) {
	run := shippedScripts(t)
	step := func(t *testing.T) (control, remote string) {
		t.Helper()
		control, remote = checkedStep(t, "safe")
		runGitCLI(t, ".", "symbolic-ref", "HEAD", "refs/heads/none")
		return control, remote
	}
	for _, command := range []string{"push", "base"} {
		t.Run(command, func(t *testing.T) {
			_, remote := step(t)
			code, stdout, stderr := tsune(t, command)
			if code == 0 || code == noWorkCode || strings.Contains(stderr, "no work") || !strings.Contains(stderr, "HEAD") || pushedBranch(t, remote) != "" {
				t.Errorf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
		})
	}
	t.Run("publish.sh", func(t *testing.T) {
		control, _ := step(t)
		publish := run(t, "publish.sh", nil)
		if result := controlFile(t, control, "result.md"); publish.code == 0 || publish.agents != "" || publish.opened != 0 || result != "" || !strings.Contains(publish.output, "HEAD") {
			t.Errorf("publish.sh: %+v, result.md = %q", publish, result)
		}
	})
}
