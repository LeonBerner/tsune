package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestAPushIsHeldBesideRefsWithTheNameOfTheBase(t *testing.T) {
	for _, change := range []struct{ name, path, body, want string }{
		{"a protected path", ".github/workflows/ci.yml", "on: push\n", "changes protected path .github/workflows/ci.yml"},
		{"a secret", "dev.env", "KEY=not-a-known-shape-0123456789\n", "adds what looks like the value of MY_API_KEY"},
	} {
		for _, base := range []string{"main", ""} {
			t.Run(change.name+"/"+contract.ShownRef(contract.BaseRef(base)), func(t *testing.T) {
				_, remote := checkedStep(t, "safe")
				t.Setenv(contract.BaseBranchEnv, base)
				t.Setenv(contract.BaseRefEnv, contract.BaseRef(base))
				commitFile(t, ".", change.path, change.body)
				moveRef(t, namesOfTheBase)
				if code, stdout, stderr := push(t); code == 0 || !strings.Contains(stderr, change.want) || pushedBranch(t, remote) != "" {
					t.Errorf("code = %d, stdout = %s, stderr = %s, want %q", code, stdout, stderr, change.want)
				}
			})
		}
	}
}

func TestAWarmCheckoutFollowsTheBranchAndNoOtherRefOfItsName(t *testing.T) {
	clone, remote := warmClone(t)
	runGitCLI(t, clone, "tag", "origin/main")
	var output bytes.Buffer
	if code := Execute(t.Context(), []string{"checkout"}, strings.NewReader(""), &output, &output, "test"); code != 0 {
		t.Fatalf("code = %d, output = %s", code, output.String())
	}
	if head, tip := runGitCLI(t, clone, "rev-parse", "HEAD"), runGitCLI(t, remote, "rev-parse", "main"); head != tip {
		t.Errorf("HEAD = %s, want origin's main %s", head, tip)
	}
}

func TestAPullRequestClosesItsIssueBesideARefWithTheNameOfTheBase(t *testing.T) {
	for _, kind := range []string{"refs/tags/", "refs/heads/"} {
		github := fakegh.Install(t, "tsune-bot")
		stepOnBranch(t)
		runGitCLI(t, ".", "commit", "--quiet", "--allow-empty", "-m", "Start")
		for _, ref := range []string{"refs/remotes/origin/main", kind + "origin/main"} {
			runGitCLI(t, ".", "update-ref", ref, "HEAD")
		}
		runGitCLI(t, ".", "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
		t.Setenv(contract.BaseBranchEnv, "main")
		t.Setenv(contract.IssueEnv, "#12")
		openPR(t)
		if body := github.PRBody(7); !strings.Contains(body, "Closes #12") {
			t.Errorf("with %sorigin/main, body = %q, want that it closes the issue", kind, body)
		}
	}
}

func TestAHeldPushNamesTheBaseInShort(t *testing.T) {
	for _, base := range []struct{ branch, want string }{{"main", "origin/main"}, {"", "origin/HEAD"}} {
		t.Run(base.want, func(t *testing.T) {
			checkedStep(t, "safe")
			t.Setenv(contract.BaseBranchEnv, base.branch)
			t.Setenv(contract.BaseRefEnv, contract.BaseRef(base.branch))
			runGitCLI(t, ".", "switch", "--quiet", "-c", "other")
			commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
			runGitCLI(t, ".", "switch", "--quiet", "tsune/j_1")
			runGitCLI(t, ".", "merge", "--quiet", "--no-ff", "--no-edit", "other")
			code, stdout, stderr := push(t)
			if said := stdout + stderr; code == 0 || !strings.Contains(said, base.want) || strings.Contains(said, "refs/") {
				t.Errorf("code = %d, output = %s, want %s in short", code, said, base.want)
			}
		})
	}
}
