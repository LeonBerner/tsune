package cli

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func gitCommands(t *testing.T, agent, name string) []string {
	t.Helper()
	body, err := fs.ReadFile(factory.Shipped(), "agents/"+agent+".md")
	if err != nil {
		t.Fatal(err)
	}
	var commands []string
	for _, found := range regexp.MustCompile("`(git "+name+" [^`]+)`").FindAllStringSubmatch(string(body), -1) {
		commands = append(commands, found[1])
	}
	return commands
}

func TestAnAgentThatDecidesReadsTheWholeDiff(t *testing.T) {
	for agent, count := range map[string]int{"merge-gate": 2, "review": 1} {
		commands := gitCommands(t, agent, "diff")
		if len(commands) != count {
			t.Errorf("%s.md has %q, want %d diffs", agent, commands, count)
		}
		for _, command := range commands {
			for _, flag := range []string{"--no-ext-diff", "--no-textconv", "--ignore-submodules=none"} {
				if !strings.Contains(command, " "+flag+" ") {
					t.Errorf("%s.md reads %q without %s", agent, command, flag)
				}
			}
		}
		if body, err := fs.ReadFile(factory.Shipped(), "agents/"+agent+".md"); err != nil || !strings.Contains(string(body), "If git shows a text file as binary") {
			t.Errorf("%s.md does not say what a text file is that git shows as binary, err = %v", agent, err)
		}
	}
}

func TestTheJudgeSeesTheWorkWhateverGitSettingsAStepWrote(t *testing.T) {
	for name, change := range map[string]string{
		"another program for a diff":  "git config diff.external true",
		"another text for a file":     "git config diff.none.textconv true; mkdir -p .git/info; echo '* diff=none' > .git/info/attributes",
		"another parent for a commit": `mkdir -p .git/info; echo "$(git rev-parse refs/remotes/origin/main) $(git rev-parse HEAD)" > .git/info/grafts`,
	} {
		eachGate(t, name, func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
			control, remote := checkedStep(t, "safe")
			want := diffOfTheWork(t, runGitCLI(t, remote, "rev-parse", "refs/heads/main"))
			gate := run(t, change)
			if seen := strings.TrimSpace(controlFile(t, control, judgeSaw)); gate.code != 0 || seen != want {
				t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s\nwant\n%s", gate, seen, want)
			}
		})
	}
}

func TestTheJudgeSeesASubmoduleThatChanged(t *testing.T) {
	eachGate(t, "a submodule", func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
		control, _ := checkedStep(t, "safe")
		runGitCLI(t, ".", "update-index", "--add", "--cacheinfo", "160000,"+runGitCLI(t, ".", "rev-parse", "HEAD")+",library")
		runGitCLI(t, ".", "commit", "--quiet", "-m", "Library")
		gate := run(t, "git config diff.ignoreSubmodules all")
		if seen := controlFile(t, control, judgeSaw); gate.code != 0 || !strings.Contains(seen, "+Subproject commit ") {
			t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s", gate, seen)
		}
	})
}

func TestTheJudgeKnowsIfThereIsAPolicy(t *testing.T) {
	commands := gitCommands(t, "merge-gate", "ls-tree")
	if len(commands) != 1 {
		t.Fatalf("the judge asks for the policy with %q, want one command", commands)
	}
	run := shippedScripts(t)
	looks := commands[0] + ` > "$TSUNE_DIR/policy" && echo ok >> "$TSUNE_DIR/policy"` + "\n" + approvesChange
	for name, test := range map[string]struct{ file, want string }{
		"a policy":  {".tsune/merge-policy.md", ".tsune/merge-policy.md\nok\n"},
		"no policy": {"other.txt", "ok\n"},
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			changeBase(t, remote, "main", test.file, strictPolicy)
			commitFile(t, ".", ".tsune/merge-policy.md", otherPolicy)
			gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": looks})
			if policy := controlFile(t, control, "policy"); gate.code != 0 || policy != test.want {
				t.Errorf("merge-gate.sh: %+v, the judge saw %q, want %q", gate, policy, test.want)
			}
		})
	}
	t.Run("no commit for the policy", func(t *testing.T) {
		checkedStep(t, "safe")
		commitFile(t, ".", ".tsune/merge-policy.md", otherPolicy)
		for _, command := range append(gitCommands(t, "merge-gate", "show"), commands...) {
			if output, err := gittest.Shell(t, ".", command, "TSUNE_POLICY_REF="); err == nil || strings.Contains(output, strings.TrimSpace(otherPolicy)) {
				t.Errorf("%s gives %q, want an error", command, output)
			}
		}
	})
}

func TestTheDefaultBranchCanBeAnotherThanTheBase(t *testing.T) {
	_, origin, served := servedStep(t, "release/1.2", cloneStep)
	main, release := runGitCLI(t, origin, "rev-parse", "refs/heads/main"), runGitCLI(t, origin, "rev-parse", "refs/heads/release/1.2")
	if main == release {
		changeBase(t, origin, "main", "person.txt", "person\n")
		main = runGitCLI(t, origin, "rev-parse", "refs/heads/main")
	}
	runGitCLI(t, ".", "update-ref", "--no-deref", "refs/remotes/origin/HEAD", emptyCommit(t))
	served.Contacts()
	if code, stdout, stderr := tsune(t, "base", "--default-branch"); code != 0 || stdout != main+"\n" || len(served.Contacts()) != 1 {
		t.Errorf("code = %d, stdout = %q, stderr = %s, want %s", code, stdout, stderr, main)
	}
	t.Setenv(contract.BaseSHAEnv, release)
	if code, stdout, stderr := tsune(t, "base", "--default-branch"); code != 0 || stdout != release+"\n" || len(served.Contacts()) != 0 {
		t.Errorf("in an eval job: code = %d, stdout = %q, stderr = %s, want %s", code, stdout, stderr, release)
	}
}
