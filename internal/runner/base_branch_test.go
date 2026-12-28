package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func TestStepEnvironmentBaseBranchVars(t *testing.T) {
	t.Run("default base branch", func(t *testing.T) {
		req := stepsRequest(runnerv1.Step{
			Name: "env",
			Run:  `printf '%s|%s' "$TSUNE_BASE_BRANCH" "$TSUNE_BASE_REF" > out`,
		})
		res, ws := run(t, req)
		if res.State != StateSucceeded {
			t.Fatalf("result = %+v", res)
		}
		got, err := os.ReadFile(filepath.Join(ws.Directory, "out"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "|refs/remotes/origin/HEAD" {
			t.Fatalf("env output = %q, want |refs/remotes/origin/HEAD", got)
		}
	})

	t.Run("custom base branch", func(t *testing.T) {
		req := stepsRequest(runnerv1.Step{
			Name: "env",
			Run:  `printf '%s|%s' "$TSUNE_BASE_BRANCH" "$TSUNE_BASE_REF" > out`,
		})
		req.BaseBranch = "release/1.2"
		res, ws := run(t, req)
		if res.State != StateSucceeded {
			t.Fatalf("result = %+v", res)
		}
		got, err := os.ReadFile(filepath.Join(ws.Directory, "out"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "release/1.2|refs/remotes/origin/release/1.2" {
			t.Fatalf("env output = %q, want release/1.2|refs/remotes/origin/release/1.2", got)
		}
	})

	t.Run("invalid base branch rejected", func(t *testing.T) {
		req := stepsRequest(runnerv1.Step{Name: "env", Run: "true"})
		req.BaseBranch = "-bad"
		root := t.TempDir()
		if _, err := PrepareWorkspace(WorkspaceOptions{
			Request:     req,
			Root:        root,
			GitHubToken: "tok",
			Home:        filepath.Join(root, "home"),
		}); err == nil {
			t.Fatal("expected PrepareWorkspace to reject invalid BaseBranch")
		}
	})
}

func TestCheckpointUsesCustomBaseBranch(t *testing.T) {
	bare := initBareRemote(t)
	seed := t.TempDir()
	runTestGit(t, seed, "clone", "--quiet", bare, ".")
	runTestGit(t, seed, "switch", "-c", "release/1.2")
	if err := os.WriteFile(filepath.Join(seed, "release-only.txt"), []byte("on release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, seed, "add", "release-only.txt")
	runTestGit(t, seed, "commit", "-m", "Release branch commit")
	runTestGit(t, seed, "push", "-u", "origin", "release/1.2")

	checkout := `git clone --quiet '` + bare + `' . && git fetch --quiet origin "+refs/heads/$TSUNE_BASE_BRANCH:refs/remotes/origin/$TSUNE_BASE_BRANCH" && git switch --no-track -c "$TSUNE_BRANCH" "$TSUNE_BASE_REF"`
	req1 := stepsRequest(
		runnerv1.Step{Name: "checkout", Run: checkout},
		runnerv1.Step{Name: "implement", Run: `
echo "job change" > job.txt
git add job.txt
git commit -m "Job commit"
`},
		runnerv1.Step{Name: "review", Run: "exit 1"},
	)
	req1.BaseBranch = "release/1.2"
	res1, _ := run(t, req1)
	if res1.State != StateFailed || res1.Checkpoint == nil {
		t.Fatalf("res1 = %+v, want failed with checkpoint", res1)
	}
	if res1.Checkpoint.BaseRef != "refs/remotes/origin/release/1.2" {
		t.Fatalf("Checkpoint.BaseRef = %q, want refs/remotes/origin/release/1.2", res1.Checkpoint.BaseRef)
	}
	if strings.Contains(string(res1.Checkpoint.Patch), "Release branch commit") {
		t.Fatalf("checkpoint patch must not include commits already on release/1.2:\n%s", res1.Checkpoint.Patch)
	}
	if !strings.Contains(string(res1.Checkpoint.Patch), "Job commit") {
		t.Fatalf("checkpoint patch missing Job commit:\n%s", res1.Checkpoint.Patch)
	}

	req2 := stepsRequest(
		runnerv1.Step{Name: "checkout", Run: checkout},
		runnerv1.Step{Name: "implement", Run: "exit 99"},
		runnerv1.Step{Name: "review", Run: `
test "$(git rev-list --count "$TSUNE_BASE_REF..HEAD")" = "1"
test -f release-only.txt
test -f job.txt
`},
	)
	req2.BaseBranch = "release/1.2"
	req2.ResumeFromStep = "review"
	req2.Checkpoint = res1.Checkpoint
	res2, _ := run(t, req2)
	if res2.State != StateSucceeded {
		t.Fatalf("res2 = %+v", res2)
	}
}

func TestOnlyTheBaseBranchOfTheJobCountsAsItsBase(t *testing.T) {
	bare := seedRemote(t, "", twoCommitsOnMain)
	runTestShell(t, t.TempDir(), "git clone --quiet '"+bare+"' . && git push --quiet origin HEAD~1:refs/heads/release")
	for name, test := range map[string]struct{ fetch, base string }{
		"the checkout gets it":         {" && git fetch --quiet origin +refs/heads/release:refs/remotes/origin/release", originBranches + "release"},
		"the checkout does not get it": {" && git update-ref -d refs/remotes/origin/release", ""},
	} {
		t.Run(name, func(t *testing.T) {
			request := stepsRequest(gateRepository{checkout: checkoutScript(bare) + test.fetch}.steps(bare, "echo work > work.txt\n"+commitAll)...)
			request.BaseBranch = "release"
			done, _ := runWithForge(t, request, bare)
			if done.State != StateWaiting || done.Checkpoint == nil {
				t.Fatalf("done = %+v", done)
			}
			if got := done.Checkpoint.BaseRef; got != test.base {
				t.Errorf("the base is %q, want %q", got, test.base)
			}
			if done.Checkpoint.BaseSHA == "" {
				t.Error("the checkpoint says that it lists each commit")
			}
		})
	}
}

func TestACheckpointNamesNoCommitItBuildsOnWhenItListsEachOne(t *testing.T) {
	bare := seedRemote(t, "", "")
	work := "git switch --quiet --orphan own\necho own > own.txt\n" + commitAll
	if saved := (gateRepository{work: work}).saved(t, bare, ""); saved.HeadSHA == "" || saved.BaseSHA != "" {
		t.Fatalf("the checkpoint of %q builds on %q, want no commit", saved.HeadSHA, saved.BaseSHA)
	}
}

func TestACheckoutOfOnlyTheJobsBranchCanAddTheDefaultBranchOfTheForge(t *testing.T) {
	bare := seedRemote(t, "", "")
	runTestShell(t, bare, "git branch develop main && git branch tsune/j_1 main && git symbolic-ref HEAD refs/heads/develop")
	checkout := `git clone --quiet --single-branch --branch tsune/j_1 "$REMOTE" . && git fetch --quiet origin "+refs/heads/develop:refs/remotes/origin/develop" && git remote set-head origin --auto`
	if saved := (gateRepository{checkout: strings.ReplaceAll(checkout, "$REMOTE", "file://"+bare)}).saved(t, bare, ""); saved.BaseRef != originHead {
		t.Fatalf("the base is %q, want the default branch of the forge", saved.BaseRef)
	}
}
