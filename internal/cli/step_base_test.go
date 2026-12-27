package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

func TestTheBaseCommandGivesTheCommitThatTheForgeHas(t *testing.T) {
	for _, test := range movedRefs {
		t.Run(test.name, func(t *testing.T) {
			_, remote := checkedStep(t, "safe")
			t.Setenv(contract.BaseBranchEnv, test.base)
			t.Setenv(contract.BaseRefEnv, "HEAD")
			moveRef(t, test.script)
			before := runGitCLI(t, ".", "for-each-ref")
			code, stdout, stderr := tsune(t, "base")
			if want := runGitCLI(t, remote, "rev-parse", "refs/heads/main"); code != 0 || stdout != want+"\n" {
				t.Errorf("code = %d, stdout = %q, stderr = %s, want %s", code, stdout, stderr, want)
			}
			if after := runGitCLI(t, ".", "for-each-ref"); after != before {
				t.Errorf("the refs were\n%s\nand are\n%s", before, after)
			}
		})
	}
}

func TestTheBaseCommandAsksTheForgeEachTime(t *testing.T) {
	for _, test := range []struct{ name, base, setup string }{
		{"a clone", "main", cloneStep},
		{"the default branch", "", cloneStep},
		{"a shallow clone", "main", shallowStep},
		{"a base branch of the job", "release/1.2", cloneStep},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, origin, served := servedStep(t, test.base, test.setup)
			commitWork(t, "safe")
			branch := "main"
			if test.base != "" {
				branch = test.base
			}
			for _, person := range []string{"", "one\n", "two\n"} {
				if person != "" {
					changeBase(t, origin, branch, "person.txt", person)
				}
				code, stdout, stderr := tsune(t, "base")
				if want := runGitCLI(t, origin, "rev-parse", "refs/heads/"+branch); code != 0 || stdout != want+"\n" {
					t.Errorf("code = %d, stdout = %q, stderr = %s, want %s", code, stdout, stderr, want)
				}
				if want := "Get " + contract.ShownRef(contract.BaseRef(test.base)) + " from the forge\n"; !strings.Contains(stderr, want) {
					t.Errorf("stderr = %s, want %q", stderr, want)
				}
				if contacts := served.Contacts(); !slices.Equal(contacts, []string{"git-upload-pack"}) {
					t.Errorf("the forge was asked for %q, want the base once", contacts)
				}
			}
		})
	}
}

func TestTheBaseCommandOfAnEvalJobGivesItsFixedCommit(t *testing.T) {
	_, origin, served := servedStep(t, "main", cloneStep)
	base := runGitCLI(t, ".", "rev-parse", "HEAD")
	commitWork(t, "safe")
	changeBase(t, origin, "main", "person.txt", "person\n")
	t.Setenv(contract.BaseSHAEnv, base)
	t.Setenv(contract.BaseRefEnv, "HEAD")
	served.Contacts()
	if code, stdout, stderr := tsune(t, "base"); code != 0 || stdout != base+"\n" || len(served.Contacts()) != 0 {
		t.Errorf("code = %d, stdout = %q, stderr = %s, want %s and no question to the forge", code, stdout, stderr, base)
	}
}

func TestTheBaseCommandSaysThatThereIsNoWork(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, origin string){
		"no commit": func(*testing.T, string) {},
		"work that the base has": func(t *testing.T, origin string) {
			commitWork(t, "safe")
			runGitCLI(t, ".", "push", "--quiet", origin, "HEAD:refs/heads/main")
		},
		"a base that moved on": func(t *testing.T, origin string) {
			changeBase(t, origin, "main", "person.txt", "person\n")
		},
		"another commit": func(t *testing.T, _ string) { moveRef(t, "update-ref refs/remotes/origin/main EMPTY") },
		"an eval job": func(t *testing.T, _ string) {
			t.Setenv(contract.BaseSHAEnv, runGitCLI(t, ".", "rev-parse", "HEAD"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, origin, _ := servedStep(t, "main", cloneStep)
			change(t, origin)
			if code, stdout, stderr := tsune(t, "base"); code != noWorkCode || stdout != "" || !strings.Contains(stderr, "the branch has no work beyond ") {
				t.Errorf("code = %d, stdout = %q, stderr = %s, want %d and no commit", code, stdout, stderr, noWorkCode)
			}
		})
	}
}

func TestTheBaseCommandFailsWithoutTheBaseFromTheForge(t *testing.T) {
	for answer, fail := range forgesWithoutTheBase {
		t.Run(answer, func(t *testing.T) {
			_, remote := checkedStep(t, "safe")
			fail(t, remote)
			code, stdout, stderr := tsune(t, "base")
			if code == 0 || code == noWorkCode || stdout != "" || !strings.Contains(stderr, "the forge did not give the base branch origin/main: ") {
				t.Errorf("code = %d, stdout = %q, stderr = %s, want that the forge did not give the base", code, stdout, stderr)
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
