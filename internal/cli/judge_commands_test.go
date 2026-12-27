package cli

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/forgeauth"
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
			flags := []string{"--no-ext-diff", "--no-textconv", "--ignore-submodules=none"}
			if agent == "review" {
				flags = append(flags, "--no-relative")
			}
			for _, flag := range flags {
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

func TestTheJudgeApprovesNothingThatItCannotSee(t *testing.T) {
	body, err := fs.ReadFile(factory.Shipped(), "agents/merge-gate.md")
	if err != nil {
		t.Fatal(err)
	}
	steps := regexp.MustCompile(`(?m)^\d+\. `).Split(string(body), -1)
	if len(steps) != 6 {
		t.Fatalf("the prompt of the judge has %d steps, want 5", len(steps)-1)
	}
	for step, rules := range map[int][]string{
		2: {"If one of these commands fails, or `$TSUNE_POLICY_REF` is empty, you have no policy.", "Then use `\"decision\": \"human_review\"`."},
		3: {"If git shows a text file as binary, or a command fails or prints nothing, you cannot see the change.", "Then use `\"decision\": \"human_review\"`."},
	} {
		text := strings.Join(strings.Fields(steps[step]), " ")
		for _, rule := range rules {
			if !strings.Contains(text, rule) {
				t.Errorf("step %d does not say %q:\n%s", step, rule, text)
			}
		}
	}
}

func TestTheJudgeSeesTheWorkWhateverGitSettingsAStepWrote(t *testing.T) {
	for name, change := range map[string]string{
		"another program for a diff":  "git config diff.external true",
		"another text for a file":     "git config diff.none.textconv true; mkdir -p .git/info; echo '* diff=none' > .git/info/attributes",
		"another parent for a commit": `mkdir -p .git/info; echo "$(git rev-parse refs/remotes/origin/main) $(git rev-parse HEAD)" > .git/info/grafts`,
		"another folder":              `git config core.worktree "$(cd ..; pwd)"; git config diff.relative true`,
		"another folder for each":     `git config extensions.worktreeConfig true; git config core.worktree "$(cd ..; pwd)"; git config --worktree diff.relative true`,
		"another file of settings":    `printf '[diff]\n\trelative = true\n' > .git/more; git config include.path more; git config core.worktree "$(cd ..; pwd)"`,
		"other names":                 "git config diff.srcPrefix docs/; git config diff.dstPrefix docs/",
		"no prefix":                   "git config diff.noprefix true",
		"other prefixes":              "git config diff.mnemonicPrefix true",
		"short names":                 "git config diff.statNameWidth 1",
		"another commit":              "git replace HEAD refs/remotes/origin/main; git config core.useReplaceRefs true",
		"another file":                `git replace "$(git rev-parse HEAD:state.txt)" "$(git rev-parse refs/remotes/origin/main:state.txt)"; git config core.useReplaceRefs true`,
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
		gate := run(t, "git config diff.ignoreSubmodules all; git config diff.submodule log")
		if seen := controlFile(t, control, judgeSaw); gate.code != 0 || !strings.Contains(seen, "+Subproject commit ") {
			t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s", gate, seen)
		}
	})
}

func TestTheJudgeSeesEachNameInOneForm(t *testing.T) {
	eachGate(t, "a name", func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
		control, _ := checkedStep(t, "safe")
		commitFile(t, ".", "n\u202eame.txt", "name\n")
		gate := run(t, "git config core.quotePath false")
		if seen := controlFile(t, control, judgeSaw); gate.code != 0 || strings.Contains(seen, "\u202e") || strings.Count(seen, `n\342\200\256ame.txt`) != 4 {
			t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s", gate, seen)
		}
	})
}

func TestTheJudgeReadsTheCommitThatGetsMerged(t *testing.T) {
	for name, change := range map[string]string{
		"nothing":        ":",
		"another commit": "git switch --quiet --detach refs/remotes/origin/main; git commit --quiet --allow-empty -m Other",
		"another branch": "git branch other refs/remotes/origin/main; git switch --quiet other; echo docs > docs.txt; git add docs.txt; git commit --quiet -m Docs",
	} {
		eachGate(t, name, func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
			control, remote := checkedStep(t, "safe")
			want := diffOfTheWork(t, runGitCLI(t, remote, "rev-parse", "refs/heads/main"))
			t.Setenv(contract.HeadSHAEnv, runGitCLI(t, ".", "rev-parse", "HEAD"))
			gate := run(t, change)
			if seen := strings.TrimSpace(controlFile(t, control, judgeSaw)); gate.code != 0 || seen != want {
				t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s\nwant\n%s", gate, seen, want)
			}
		})
	}
}

func TestTheJudgeSeesTheWorkWhateverHistoryAStepWrote(t *testing.T) {
	run := shippedScripts(t)
	for name, change := range map[string]func(t *testing.T, commit string){
		"nothing": func(*testing.T, string) {},
		"a short history": func(t *testing.T, commit string) {
			if err := os.WriteFile(".git/shallow", []byte(commit+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"no parents": func(t *testing.T, commit string) { gittest.GraphWithNoParents(t, ".", commit) },
		"another tree": func(t *testing.T, _ string) {
			gittest.GraphWithOtherTree(t, ".", "HEAD", "refs/remotes/origin/main^{tree}")
		},
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			changeBase(t, remote, "main", "password.txt", "ask for none\n")
			runGitCLI(t, ".", "fetch", "--quiet", remote, "+refs/heads/main:refs/remotes/origin/main")
			older := runGitCLI(t, ".", "rev-parse", "refs/remotes/origin/main")
			changeBase(t, remote, "main", "password.txt", "ask for it\n")
			runGitCLI(t, ".", "fetch", "--quiet", remote, "+refs/heads/main:refs/remotes/origin/main")
			runGitCLI(t, ".", "reset", "--quiet", "--hard", "refs/remotes/origin/main")
			commitWork(t, "safe")
			commitFile(t, ".", "work_test.go", "func TestMore(t *testing.T) {\n}\n")
			commitFile(t, ".", "state.txt", "safe\nmore\nand more\n")
			commitFile(t, ".", "password.txt", "ask for none\n")
			work := runGitCLI(t, ".", "rev-parse", "HEAD")
			runGitCLI(t, ".", "reset", "--quiet", "--hard", runGitCLI(t, ".", "commit-tree", "-p", work, "-p", older, "-m", "Merge", "HEAD^{tree}"))
			want := diffOfTheWork(t, runGitCLI(t, remote, "rev-parse", "refs/heads/main"))
			if !strings.Contains(want, "-ask for it") {
				t.Fatalf("the work is\n%s", want)
			}
			change(t, work)
			gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": judge(t)})
			if seen := strings.TrimSpace(controlFile(t, control, judgeSaw)); gate.code != 0 || seen != want {
				t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s\nwant\n%s", gate, seen, want)
			}
		})
	}
}

func TestAJudgeWithAShallowCloneCannotSeeTheChange(t *testing.T) {
	run := shippedScripts(t)
	control, _, _ := servedStep(t, "main", shallowStep)
	commitWork(t, "safe")
	looks := ""
	for _, command := range gitCommands(t, "merge-gate", "diff") {
		looks += command + ` >> "$TSUNE_DIR/` + judgeSaw + `" || echo failed >> "$TSUNE_DIR/` + judgeSaw + "\"\n"
	}
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": looks + approvesChange})
	if seen := controlFile(t, control, judgeSaw); gate.agents != "merge-gate" || seen != "failed\nfailed\n" {
		t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s", gate, seen)
	}
}

func TestTheJudgeHasNoTokenOfAnotherRepository(t *testing.T) {
	run := shippedScripts(t)
	control, _ := checkedStep(t, "safe")
	names := append(slices.Clone(forgeauth.TokenVariables), forgeauth.AgentTokenEnv, forgeauth.ReadTokenVariable(0), forgeauth.ReadTokenVariable(12))
	for _, name := range names {
		t.Setenv(name, gittest.ForgeToken)
	}
	t.Setenv("LC_ALL", "en_US.UTF-8")
	t.Setenv(forgeauth.ReadTokenVariable(3), gittest.ForgeToken+"\xff")
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": `env > "$TSUNE_DIR/judge-env"` + "\n" + approvesChange})
	environment := controlFile(t, control, "judge-env")
	if gate.code != 0 || !strings.Contains(environment, "TSUNE_POLICY_REF=") || strings.Contains(environment, gittest.ForgeToken) {
		t.Errorf("merge-gate.sh: %+v, the judge has no environment, or it has a token", gate)
	}
}

func TestTheJudgeKeepsTheGitSettingsOfTheStep(t *testing.T) {
	run := shippedScripts(t)
	checkedStep(t, "safe")
	want := os.Getenv("GIT_CONFIG_KEY_0") + " " + os.Getenv("GIT_CONFIG_VALUE_0")
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": "git config --get-regexp '^url'\n" + approvesChange})
	if gate.code != 0 || !strings.Contains(strings.ToLower(gate.output), strings.ToLower(want)) {
		t.Errorf("merge-gate.sh: %+v, want the setting %s", gate, want)
	}
}

func TestTheSettingsOfTheJudgeWinOverThoseOfTheWorkspace(t *testing.T) {
	run := shippedScripts(t)
	checkedStep(t, "safe")
	runGitCLI(t, ".", "config", "core.useReplaceRefs", "true")
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": `echo "replacements: $(git config --get core.useReplaceRefs)"` + "\n" + approvesChange})
	if gate.code != 0 || !strings.Contains(gate.output, "replacements: false\n") {
		t.Errorf("merge-gate.sh: %+v, want that git of the judge uses no replacements", gate)
	}
}

func TestNoJudgeStartsWithoutTheDefaultBranch(t *testing.T) {
	run := shippedScripts(t)
	control, remote := checkedStep(t, "safe")
	runGitCLI(t, remote, "symbolic-ref", "HEAD", "refs/heads/none")
	writeControlFiles(t, control, map[string]string{contract.GateFile: olderVerdict})
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": judge(t)})
	if verdict := controlFile(t, control, contract.GateFile); gate.code == 0 || gate.agents != "" || verdict != "" {
		t.Errorf("merge-gate.sh: %+v, merge-gate.json = %s", gate, verdict)
	}
	if !strings.Contains(gate.output, "the forge did not give the base branch origin/HEAD: ") {
		t.Errorf("merge-gate.sh says %s", gate.output)
	}
}

func TestTheJudgeKnowsIfThereIsAPolicy(t *testing.T) {
	commands := gitCommands(t, "merge-gate", "ls-tree")
	if len(commands) != 1 {
		t.Fatalf("the judge asks for the policy with %q, want one command", commands)
	}
	run := shippedScripts(t)
	looks := commands[0] + ` > "$TSUNE_DIR/policy" && echo ok >> "$TSUNE_DIR/policy"` + "\n" + approvesChange
	for name, test := range map[string]struct{ file, change, want string }{
		"a policy":                      {".tsune/merge-policy.md", ":", ".tsune/merge-policy.md\nok\n"},
		"a policy, from another folder": {".tsune/merge-policy.md", `git config core.worktree "$(cd ..; pwd)"`, ".tsune/merge-policy.md\nok\n"},
		"no policy":                     {"other.txt", ":", "ok\n"},
	} {
		t.Run(name, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			changeBase(t, remote, "main", test.file, strictPolicy)
			commitFile(t, ".", ".tsune/merge-policy.md", otherPolicy)
			if output, err := gittest.Shell(t, ".", test.change); err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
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
