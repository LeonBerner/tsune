package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const exitCodeWithoutWork = 3

func forgeRefs(t *testing.T, remote string) string {
	t.Helper()
	return runGitCLI(t, remote, "for-each-ref", "--format=%(refname) %(objectname)")
}

func requireNothingPushed(t *testing.T, remote, before string, code int, stdout, stderr string) {
	t.Helper()
	if code == 0 || code == exitCodeWithoutWork {
		t.Errorf("code = %d, stdout = %s, stderr = %s, want a refusal", code, stdout, stderr)
	}
	if after := forgeRefs(t, remote); after != before {
		t.Errorf("the forge has\n%s\nwant\n%s", after, before)
	}
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}

func savedChange(t *testing.T, control string) string {
	t.Helper()
	patch, err := os.ReadFile(filepath.Join(control, contract.PatchFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(patch)
}

func shell(t *testing.T, script string, environment ...string) {
	t.Helper()
	if output, err := gittest.Shell(t, ".", script, environment...); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func inWorkspace(t *testing.T, script string) string {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return "cd '" + directory + "' || exit; export GIT_AUTHOR_NAME=tester GIT_AUTHOR_EMAIL=tester@example.test" +
		" GIT_COMMITTER_NAME=tester GIT_COMMITTER_EMAIL=tester@example.test; " + script
}

func TestAPushGoesOnlyToTheBranchOfTheJob(t *testing.T) {
	for _, test := range []struct{ name, script, found string }{
		{"the base branch", `git branch -M main`, "main"},
		{"another branch", `git switch -qc fix/other`, "fix/other"},
		{"the branch of another job", `git switch -qc tsune/j_2`, "tsune/j_2"},
		{"a longer name", `git branch -m tsune/j_1/more`, "tsune/j_1/more"},
		{"a name with other letters", `git update-ref refs/heads/tsune/J_1 HEAD; git symbolic-ref HEAD refs/heads/tsune/J_1`, "tsune/J_1"},
		{"no branch", `git switch -q --detach`, ""},
		{"a branch that names another one", `git branch -qf main HEAD; git symbolic-ref refs/heads/tsune/j_1 refs/heads/main`, "main"},
		{"the work is on the branch of the job", `git switch -q main`, "main"},
	} {
		for _, allowedBy := range []string{"", "ana"} {
			t.Run(test.name+map[bool]string{true: ", allowed"}[allowedBy != ""], func(t *testing.T) {
				control, remote := pushStep(t)
				shell(t, test.script)
				t.Setenv(contract.PushAllowedByEnv, allowedBy)
				before := forgeRefs(t, remote)
				code, stdout, stderr := push(t)
				requireNothingPushed(t, remote, before, code, stdout, stderr)
				said := lastLine(stderr)
				for _, want := range []string{"pushed nothing", "tsune/j_1", test.found, contract.PatchFile} {
					if !strings.Contains(said, want) {
						t.Errorf("the last line is %q, want %q in it", said, want)
					}
				}
				if patch := savedChange(t, control); !strings.Contains(patch, "b/work.txt") {
					t.Errorf("the work is not saved as a patch: %q", patch)
				}
				if _, err := os.Stat(filepath.Join(control, contract.PushHeldFile)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("push-held.json: %v, and a person cannot allow this push", err)
				}
			})
		}
	}
}

func TestAPushWithoutTheNameOfTheBranchSendsNothing(t *testing.T) {
	_, remote := pushStep(t)
	t.Setenv(contract.BranchEnv, "")
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	if !strings.Contains(stderr, contract.BranchEnv) {
		t.Errorf("stderr = %s, want the name of the variable", stderr)
	}
}

func TestAPushSendsTheCommitThatTheGuardChecked(t *testing.T) {
	const protected = `mkdir -p .github; echo x > .github/ci.yml; git add .; git commit -qm Later; `
	for name, script := range map[string]string{
		"a later commit":             protected,
		"a later commit and no work": protected + `git update-ref refs/remotes/origin/main HEAD`,
		"another branch":             `git switch -qc other; ` + protected,
		"no branch":                  `git switch -q --detach; ` + protected,
	} {
		t.Run(name, func(t *testing.T) {
			_, remote := pushStep(t)
			checked, base := runGitCLI(t, ".", "rev-parse", "HEAD"), forgeRefs(t, remote)
			setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = inWorkspace(t, script) })
			code, stdout, stderr := push(t)
			if later := runGitCLI(t, ".", "rev-parse", "HEAD"); later == checked {
				t.Fatalf("code = %d, the workspace did not change: %s%s", code, stdout, stderr)
			}
			if after := forgeRefs(t, remote); after != base && after != base+"\nrefs/heads/tsune/j_1 "+checked {
				t.Errorf("code = %d, the forge has\n%s\nwant only %s on the branch of the job\n%s%s", code, after, checked, stdout, stderr)
			}
		})
	}
}

func TestARefOfTheWorkspaceDoesNotChangeTheCommitThatIsPushed(t *testing.T) {
	const starter = "alice"
	for _, test := range []struct{ name, ref, save, startedBy string }{
		{"a branch", "refs/heads/$ID", `git update-ref "$ref" "$other"`, ""},
		{"a packed branch", "refs/heads/$ID", `git update-ref "$ref" "$other"; git pack-refs --all`, ""},
		{"a tag", "refs/tags/$ID", `git update-ref "$ref" "$other"`, ""},
		{"a packed tag", "refs/tags/$ID", `git update-ref "$ref" "$other"; git pack-refs --all`, ""},
		{"a name that git does not make", "refs/heads/$ID^{commit}", `mkdir -p .git/refs/heads; echo "$other" > ".git/$ref"`, ""},
		{"a branch, with the starter of the job in the commit", "refs/heads/$ID", `git update-ref "$ref" "$other"`, starter},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, remote := pushStep(t)
			runGitCLI(t, ".", "commit", "--quiet", "--amend", "--reset-author", "--no-edit")
			before, checked := forgeRefs(t, remote), runGitCLI(t, ".", "rev-parse", "HEAD")
			if test.startedBy != "" {
				t.Setenv(contract.StartedByEnv, test.startedBy)
				t.Setenv(contract.StartedByEmailEnv, test.startedBy+"@example.test")
				uncredited := checked
				if code, stdout, stderr := push(t); code != 0 {
					t.Fatalf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
				}
				if checked = pushedBranch(t, remote); checked == uncredited {
					t.Fatal("the commit does not name the starter")
				}
				runGitCLI(t, remote, "update-ref", "-d", "refs/heads/tsune/j_1")
				runGitCLI(t, ".", "update-ref", "-d", "refs/remotes/origin/tsune/j_1")
				runGitCLI(t, ".", "reset", "--quiet", "--hard", uncredited)
			}
			shell(t, `git switch -q --detach; echo other > other.txt; git add .; git commit -qm Other; other=$(git rev-parse HEAD); git switch -q tsune/j_1
ref="`+test.ref+`"; `+test.save, "ID="+checked)
			code, stdout, stderr := push(t)
			if after := forgeRefs(t, remote); (code != 0 || after != before+"\nrefs/heads/tsune/j_1 "+checked) && (code == 0 || after != before) {
				t.Errorf("code = %d, the forge has\n%s\nwant only %s on the branch of the job, or nothing new\n%s%s", code, after, checked, stdout, stderr)
			}
		})
	}
}

func TestTheBranchOfTheJobIsPushedAndFollowsTheForge(t *testing.T) {
	for name, script := range map[string]string{
		"a clone":                   `:`,
		"a tag with the same name":  `git tag tsune/j_1 HEAD~1`,
		"a folder below the top":    `mkdir -p a/b`,
		"another branch beside it":  `git branch fix/other`,
		"files with no commit":      `echo more >> work.txt; echo new > new.txt`,
		"packed refs":               `git pack-refs --all`,
		"an earlier push by a step": `git push -q "$REMOTE" HEAD:tsune/j_1; git commit -q --allow-empty -m More`,
	} {
		t.Run(name, func(t *testing.T) {
			_, remote := pushStep(t)
			shell(t, script, "REMOTE="+remote)
			head := runGitCLI(t, ".", "rev-parse", "HEAD")
			if name == "a folder below the top" {
				t.Chdir("a/b")
			}
			if code, stdout, stderr := push(t); code != 0 || pushedBranch(t, remote) != head {
				t.Fatalf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, remote), head)
			}
			if follows := runGitCLI(t, ".", "for-each-ref", "--format=%(upstream) %(upstream:track)", "refs/heads/tsune/j_1"); follows != "refs/remotes/origin/tsune/j_1" {
				t.Errorf("the branch follows %q", follows)
			}
			if known := runGitCLI(t, ".", "rev-parse", "refs/remotes/origin/tsune/j_1"); known != head {
				t.Errorf("origin/tsune/j_1 is at %s, want %s", known, head)
			}
		})
	}
}
