package cli

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// partialStep is a step in a partial clone whose forge has a newer main. Work runs in the clone.
func partialStep(t *testing.T, newer, work string) (directory, origin string) {
	t.Helper()
	_, origin = gittest.Repository(t)
	served := gittest.NewForge(t, origin)
	run := func(directory, script string) {
		t.Helper()
		if output, err := gittest.Shell(t, directory, script, append(served.Environment, "ORIGIN="+origin)...); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
	}
	person := t.TempDir()
	run(person, `git clone -q "$ORIGIN" .; echo later > README.md; echo before > held_test.go; git add .; git commit -qm Later; git push -q origin main`)
	directory = gittest.PartialClone(t, origin)
	run(directory, `git remote set-url origin `+gittest.ForgeURL)
	run(person, newer)
	run(directory, `git fetch -q; `+work)
	for _, entry := range served.Environment {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}
	for name, value := range map[string]string{
		"TSUNE_DIR": t.TempDir(), "TSUNE_JOB_ID": "j_1", contract.BranchEnv: "tsune/j_1", "TSUNE_REPO": gittest.ForgeRepository, "TSUNE_BASE_BRANCH": "main", "TSUNE_REPLAY_PR": "3",
		"GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test", contract.BaseSHAEnv: "",
		contract.BaseRefEnv: contract.BaseRef("main"), contract.PushGuardEnv: "", contract.PushAllowedByEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(directory)
	return directory, origin
}

func TestAPartialCloneIsPushed(t *testing.T) {
	const branch = `git push -q origin main~1:refs/heads/tsune/j_1; `
	for _, test := range []struct{ name, newer, work string }{
		{"a changed file", `:`, `git switch -qc tsune/j_1; echo changed > README.md; git commit -qam Change`},
		{"work on a base that it left", `:`, `git switch -qc tsune/j_1; git reset -q --soft HEAD~1; git commit -qm Squash`},
		{
			"a branch that moved", branch + `git switch -qc tsune/j_1 main~1; echo person > README.md; git commit -qam Person; git push -q origin HEAD`,
			`git switch -q tsune/j_1; git reset -q --hard HEAD~1; echo work > work.txt; git add .; git commit -qm Work; git update-ref refs/remotes/origin/tsune/j_1 HEAD~1`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory, origin := partialStep(t, test.newer, test.work)
			if code, stdout, stderr := push(t); code != 0 {
				t.Fatalf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
			}
			if head, pushed := runGitCLI(t, directory, "rev-parse", "HEAD"), runGitCLI(t, origin, "rev-parse", "refs/heads/tsune/j_1"); head != pushed {
				t.Errorf("the forge has %s, want %s", pushed, head)
			}
		})
	}
}

func TestACommandReadsWhatAPartialCloneDoesNotHaveYet(t *testing.T) {
	const newer = `mkdir .tsune; printf 'checks:\n  - name: newer\n    command: echo ran the newer check\n' > .tsune/checks.yaml
echo newer > README.md; git add .; git commit -qm Checks; git push -q origin main; echo after > held_test.go; git commit -qam Change; git push -q origin HEAD:refs/pull/3/head`
	for _, test := range []struct {
		arguments  []string
		work, want string
	}{
		{[]string{"check"}, `git switch -qc tsune/j_1; echo work > work.txt; git add .; git commit -qm Work`, "ran the newer check"},
		{[]string{"holdout", "--", "cat", "held_test.go"}, `:`, "after"},
		{[]string{"checkout"}, `:`, ""},
	} {
		t.Run(test.arguments[0], func(t *testing.T) {
			directory, _ := partialStep(t, newer, test.work)
			if test.arguments[0] == "holdout" {
				t.Setenv(contract.BaseSHAEnv, runGitCLI(t, directory, "rev-parse", "refs/remotes/origin/main"))
				runGitCLI(t, directory, "reset", "-q", "--hard", "refs/remotes/origin/main")
			}
			var output strings.Builder
			if code := Execute(t.Context(), test.arguments, strings.NewReader(""), &output, &output, "test"); code != 0 || !strings.Contains(output.String(), test.want) {
				t.Fatalf("code = %d, output = %s", code, output.String())
			}
			if test.arguments[0] == "checkout" {
				if body := runGitCLI(t, directory, "show", "HEAD:README.md"); body != "newer" {
					t.Errorf("README.md has %q", body)
				}
			}
		})
	}
}
