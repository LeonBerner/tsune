package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestARefWithTheNameOfTheBaseChangesNothing(t *testing.T) {
	const checks = "checks:\n  - name: unit\n    command: \"%s\"\n"
	for _, command := range []struct {
		name, path, body, want string
		arguments              []string
	}{
		{"push of a protected path", ".github/workflows/ci.yml", "on: push\n", "changes protected path .github/workflows/ci.yml", []string{"push"}},
		{"push of a secret", "dev.env", "KEY=not-a-known-shape-0123456789\n", "adds what looks like the value of MY_API_KEY", []string{"push"}},
		{"gate", ".github/workflows/ci.yml", "on: push\n", "Tripwire: ", []string{"gate", "--tripwire"}},
		{"check", ".tsune/checks.yaml", strings.ReplaceAll(checks, "%s", "true"), "1 of 1 repository checks failed: unit", []string{"check"}},
	} {
		for _, ref := range []struct{ name, kind, base string }{
			{"a tag", "refs/tags/", contract.BaseRef("main")},
			{"a tag and the default branch", "refs/tags/", ""},
			{"a branch", "refs/heads/", contract.BaseRef("main")},
			{"another ref", "refs/", contract.BaseRef("main")},
		} {
			t.Run(command.name+"/"+ref.name, func(t *testing.T) {
				control, remote := pushWorkspace(t, "work.txt", "work\n")
				write := func(name, body string) {
					t.Helper()
					if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				runGitCLI(t, ".", "switch", "--quiet", "main")
				write(".tsune/checks.yaml", strings.ReplaceAll(checks, "%s", "false"))
				runGitCLI(t, ".", "add", ".tsune")
				runGitCLI(t, ".", "commit", "--quiet", "-m", "Declare a check")
				runGitCLI(t, ".", "push", "--quiet", "origin", "main")
				runGitCLI(t, ".", "remote", "set-head", "origin", "main")
				runGitCLI(t, ".", "switch", "--quiet", "tsune/j_1")
				runGitCLI(t, ".", "rebase", "--quiet", "main")
				write(command.path, command.body)
				runGitCLI(t, ".", "add", ".")
				runGitCLI(t, ".", "commit", "--quiet", "-m", "Change")
				for _, name := range []string{"origin/main", "origin/HEAD"} {
					runGitCLI(t, ".", "update-ref", ref.kind+name, "HEAD")
				}
				write(filepath.Join(control, contract.GateFile), `{"decision":"approve","risk":"low","reason":"Small"}`)
				t.Setenv(contract.BaseRefEnv, ref.base)

				var output bytes.Buffer
				Execute(t.Context(), command.arguments, strings.NewReader(""), &output, &output, "test")
				if !strings.Contains(output.String(), command.want) {
					t.Errorf("output = %s, want %q", output.String(), command.want)
				}
				if _, err := os.Stat(filepath.Join(remote, "refs", "heads", "tsune", "j_1")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the branch was pushed: %v", err)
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

func TestAMessageNamesTheBaseInShort(t *testing.T) {
	for _, base := range []struct{ branch, want string }{{"main", "origin/main"}, {"", "origin/HEAD"}} {
		for name, test := range map[string]struct {
			arguments []string
			work      func(t *testing.T)
		}{
			"check": {[]string{"check"}, func(t *testing.T) {
				commitFile(t, ".", ".tsune/checks.yaml", "checks: [\n")
				runGitCLI(t, ".", "push", "--quiet", "origin", "HEAD:refs/heads/main")
				commitFile(t, ".", "more.txt", "more\n")
			}},
			"push": {[]string{"push"}, func(t *testing.T) {
				runGitCLI(t, ".", "switch", "--quiet", "-c", "other")
				commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
				runGitCLI(t, ".", "switch", "--quiet", "tsune/j_1")
				runGitCLI(t, ".", "merge", "--quiet", "--no-ff", "--no-edit", "other")
			}},
		} {
			t.Run(name+"/"+base.want, func(t *testing.T) {
				pushStep(t)
				t.Setenv(contract.BaseBranchEnv, base.branch)
				t.Setenv(contract.BaseRefEnv, contract.BaseRef(base.branch))
				test.work(t)
				var output bytes.Buffer
				code := Execute(t.Context(), test.arguments, strings.NewReader(""), &output, &output, "test")
				if said := output.String(); code == 0 || !strings.Contains(said, base.want) || strings.Contains(said, "refs/") {
					t.Errorf("code = %d, output = %s, want %s in short", code, said, base.want)
				}
			})
		}
	}
}
