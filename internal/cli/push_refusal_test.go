package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestThePatchHasTheWorkOfTheBranchThatIsCheckedOut(t *testing.T) {
	for name, test := range map[string]struct{ script, want, not string }{
		"work of its own": {`git switch -qc other main; echo other > other.txt; git add .; git commit -qm Other`, "b/other.txt", "b/work.txt"},
		"no work":         {`git switch -qc other main`, "b/work.txt", "b/other.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := pushStep(t)
			shell(t, test.script)
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if patch := savedChange(t, control); !strings.Contains(patch, test.want) || strings.Contains(patch, test.not) {
				t.Errorf("the patch has %q, want %s and not %s", patch, test.want, test.not)
			}
		})
	}
}

func TestABranchThatMovedAfterTheCheckIsNotRebased(t *testing.T) {
	_, remote := pushStep(t)
	person := filepath.Join(t.TempDir(), "person")
	shell(t, `git push -q "$REMOTE" HEAD:tsune/j_1; git fetch -q "$REMOTE" "+refs/heads/tsune/j_1:refs/remotes/origin/tsune/j_1"
echo more > more.txt; git add .; git commit -qm More
git clone -q --branch tsune/j_1 "$REMOTE" "$PERSON"; cd "$PERSON"; echo person > person.txt; git add .; git commit -qm Person; git push -q origin HEAD`, "REMOTE="+remote, "PERSON="+person)
	setPolicy(t, func(policy *runnerv1.PushGuard) {
		policy.Scanner = `echo later > later.txt; git add .; git commit -qm Later`
	})
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	if !strings.Contains(stdout, "was not rebased: the branch moved") {
		t.Errorf("stdout = %s, want the reason", stdout)
	}
}

func TestAStoppedPushLeavesNoFolderBehind(t *testing.T) {
	_, remote := pushStep(t)
	temporary, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
	t.Setenv("TMPDIR", temporary)
	setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = `touch '` + started + `'; exec sleep 60` })
	before := forgeRefs(t, remote)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				stop()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	var stdout, stderr strings.Builder
	code := Execute(ctx, []string{"push"}, strings.NewReader(""), &stdout, &stderr, "test")
	requireNothingPushed(t, remote, before, code, stdout.String(), stderr.String())
	if left, err := os.ReadDir(temporary); err != nil || len(left) != 0 {
		t.Errorf("left = %v, err = %v", left, err)
	}
}

func TestAPersonCanAllowAChangeWithTheBranchOfTheJob(t *testing.T) {
	_, remote := pushStep(t)
	commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
	t.Setenv(contract.PushAllowedByEnv, "ana")
	if code, stdout, stderr := push(t); code != 0 || pushedBranch(t, remote) != runGitCLI(t, ".", "rev-parse", "HEAD") {
		t.Errorf("code = %d, stdout = %s, stderr = %s, want a push", code, stdout, stderr)
	}
}

func TestARefusalNamesTheObjectThatIsNotGenuine(t *testing.T) {
	for name, object := range map[string][2]string{
		"a file":           {"HEAD:docs/new.txt", "other:apart.txt"},
		"the first folder": {"HEAD^{tree}", "other^{tree}"},
	} {
		t.Run(name, func(t *testing.T) {
			_, remote := pushStep(t)
			commitFile(t, ".", "docs/new.txt", "new\n")
			shell(t, `git switch -q --orphan other; echo apart > apart.txt; git add .; git commit -qm Other; git switch -q tsune/j_1`)
			id := runGitCLI(t, ".", "rev-parse", object[0])
			gittest.ObjectWithOtherContent(t, ".", id, runGitCLI(t, ".", "rev-parse", object[1]))
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if want := "object " + id[:7]; !strings.Contains(stderr, want) || !strings.Contains(stderr, "is not genuine") {
				t.Errorf("stderr = %s, want %s", stderr, want)
			}
		})
	}
}

func TestARefusalSaysThatTheHistoryIsNotGenuine(t *testing.T) {
	_, remote := pushStep(t)
	shell(t, `git switch -q main; for n in 1 2 3; do echo "$n" > n.txt; git add .; git commit -qm "$n"; done; git push -q "$REMOTE" main
git switch -q tsune/j_1; git merge -q --no-edit main`, "REMOTE="+remote)
	gittest.ObjectWithOtherContent(t, ".", runGitCLI(t, ".", "rev-parse", "main~2"), runGitCLI(t, ".", "commit-tree", "-m", "Other", "main^{tree}"))
	before := forgeRefs(t, remote)
	code, stdout, stderr := push(t)
	requireNothingPushed(t, remote, before, code, stdout, stderr)
	if !strings.Contains(stderr, "a commit of the history is not genuine") {
		t.Errorf("stderr = %s, want the reason", stderr)
	}
}

func TestAProtectedFileIsHeldWithTheTextOfEachOlderCommit(t *testing.T) {
	for _, text := range []string{"first", "second"} {
		t.Run(text, func(t *testing.T) {
			_, remote := pushStep(t)
			shell(t, `save() { mkdir -p .github/workflows; echo "$1" > .github/workflows/ci.yml; git add .; git commit -qm "$1" --allow-empty; }
git switch -q -c one main; save first; git switch -q -c two main; save second
git switch -q main; git merge -q --no-ff --no-edit one; git merge -q --no-edit -s ours two; save third; git push -q "$REMOTE" main
git switch -q tsune/j_1; git merge -q --no-edit one; git merge -q --no-edit -s ours two; save "$TEXT"`, "REMOTE="+remote, "TEXT="+text)
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			if !strings.Contains(lastLine(stderr), protectedChange) {
				t.Errorf("stderr = %s, want %q", stderr, protectedChange)
			}
		})
	}
}

func TestTheCommitWithTheStarterIsCheckedAndPushed(t *testing.T) {
	_, remote := pushStep(t)
	runGitCLI(t, ".", "commit", "--quiet", "--amend", "--reset-author", "--no-edit")
	t.Setenv(contract.StartedByEnv, "alice")
	t.Setenv(contract.StartedByEmailEnv, "alice@example.test")
	code, stdout, stderr := push(t)
	pushed := pushedBranch(t, remote)
	if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushed != head {
		t.Fatalf("code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushed, head)
	}
	if message := runGitCLI(t, remote, "log", "-1", "--format=%B", pushed); !strings.Contains(message, "Co-authored-by: alice <alice@example.test>") {
		t.Errorf("the forge has the message %q, want the starter", message)
	}
}

func TestAReplacementInTheWorkspaceDoesNotCount(t *testing.T) {
	for _, object := range []string{"HEAD", "HEAD^{tree}", "HEAD:dev.env"} {
		t.Run(object, func(t *testing.T) {
			_, remote := pushStep(t)
			commitFile(t, ".", "dev.env", stepSecretLine)
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			shell(t, `git config core.useReplaceRefs true
case "$OBJECT" in HEAD) now=main;; *:*) now=HEAD:work.txt;; *) now=main^{tree};; esac
git replace "$(git rev-parse "$OBJECT")" "$(git rev-parse "$now")"`, "OBJECT="+object)
			before := forgeRefs(t, remote)
			code, stdout, stderr := push(t)
			requireNothingPushed(t, remote, before, code, stdout, stderr)
			for _, want := range []string{secretChange, protectedChange} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr = %s, want %q", stderr, want)
				}
			}
		})
	}
}
