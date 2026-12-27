package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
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
