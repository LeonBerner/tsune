package cli

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	stateChecks = "checks:\n  - name: state\n    command: echo ran >> \"$TSUNE_DIR/ran\"; grep -qx safe state.txt\n"
	stateFormal = "---\nname: state\ndescription: Use when changing the state.\ntool: grep\ncommand: grep -qx safe state.txt\ncovers:\n  - state.txt\nsync_commit: COMMIT\n---\nProperty: the state is safe.\n"

	noWorkCode = 3
)

func tsune(t *testing.T, arguments ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs strings.Builder
	code = Execute(t.Context(), arguments, strings.NewReader(""), &out, &errs, "test")
	return code, out.String(), errs.String()
}

func controlFile(t *testing.T, control, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(control, name))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return cmp.Or(string(body), "an empty file")
}

func writeControlFiles(t *testing.T, control string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(control, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func changeBase(t *testing.T, remote, branch string, files ...string) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "person")
	runGitCLI(t, ".", "clone", "--quiet", "--branch", branch, remote, directory)
	for index := 0; index < len(files); index += 2 {
		commitFile(t, directory, files[index], files[index+1])
	}
	runGitCLI(t, directory, "push", "--quiet", "origin", branch)
}

func declareChecks(t *testing.T, remote, branch string) {
	t.Helper()
	changeBase(t, remote, branch, "state.txt", "safe\n", ".tsune/checks.yaml", stateChecks,
		".tsune/verify/state/SKILL.md", strings.ReplaceAll(stateFormal, "COMMIT", runGitCLI(t, remote, "rev-parse", "refs/heads/"+branch)))
}

func commitWork(t *testing.T, kind string) {
	t.Helper()
	files := map[string][2]string{
		"unsafe": {"unsafe\n", "func TestWork(t *testing.T) {\n\tt.Skip()\n}\n"},
		"safe":   {"safe\nmore\n", "func TestWork(t *testing.T) {\n}\n"},
	}[kind]
	commitFile(t, ".", "state.txt", files[0])
	commitFile(t, ".", "work_test.go", files[1])
}

func checkedStep(t *testing.T, kind string) (control, remote string) {
	t.Helper()
	control, remote = pushStep(t)
	declareChecks(t, remote, "main")
	runGitCLI(t, ".", "fetch", "--quiet", remote, "refs/heads/main:refs/remotes/origin/main")
	runGitCLI(t, ".", "switch", "--quiet", "--no-track", "-C", "tsune/j_1", "refs/remotes/origin/main")
	commitWork(t, kind)
	return control, remote
}

func checksRan(t *testing.T, control string) int {
	t.Helper()
	return strings.Count(controlFile(t, control, "ran"), "ran\n")
}

var workCommands = map[string][]string{"check": {"check"}, "verify": {"verify"}, "gate": {"gate", "--tripwire"}}

func requireChecked(t *testing.T, control, kind string) {
	t.Helper()
	for name, arguments := range workCommands {
		writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
		for _, file := range []string{"ran", contract.ChecksFile, contract.VerifyFile} {
			_ = os.Remove(filepath.Join(control, file))
		}
		code, stdout, stderr := tsune(t, arguments...)
		requireOutcome(t, control, name, kind, code, stdout, stderr)
	}
}

func requireOutcome(t *testing.T, control, name, kind string, code int, stdout, stderr string) {
	t.Helper()
	var right bool
	switch name + " " + kind {
	case "check unsafe":
		right = code != 0 && strings.Contains(stderr, "1 of 1 repository checks failed: state") && checksRan(t, control) == 1 &&
			strings.Contains(controlFile(t, control, contract.ChecksFile), `"result": "fail"`)
	case "check safe":
		right = code == 0 && strings.Contains(stdout, "All 1 repository checks passed") && checksRan(t, control) == 1 &&
			strings.Contains(controlFile(t, control, contract.ChecksFile), `"result": "pass"`)
	case "verify unsafe":
		right = code == 0 && strings.Contains(controlFile(t, control, contract.VerifyFile), `"result": "fail"`)
	case "verify safe":
		right = code == 0 && strings.Contains(controlFile(t, control, contract.VerifyFile), `"result": "drift"`)
	case "gate unsafe":
		right = code == 0 && strings.Contains(stdout, "human_review (high): Tripwire: ")
	case "gate safe":
		right = code == 0 && strings.Contains(stdout, "approve (low)")
	}
	if !right {
		t.Errorf("%s of %s work: code = %d, stdout = %s, stderr = %s, checks.json = %s, verify.json = %s", name, kind, code, stdout, stderr,
			controlFile(t, control, contract.ChecksFile), controlFile(t, control, contract.VerifyFile))
	}
}

func emptyCommit(t *testing.T) string {
	t.Helper()
	return runGitCLI(t, ".", "commit-tree", "-m", "Empty", runGitCLI(t, ".", "mktree"))
}

var movedRefs = []struct{ name, kinds, base, script string }{
	{"nothing", "unsafe safe", "main", ""},
	{"nothing, with the default branch", "unsafe safe", "", ""},
	{"the base", "unsafe safe", "main", "update-ref refs/remotes/origin/main HEAD"},
	{"the base, at another commit", "unsafe safe", "main", "update-ref refs/remotes/origin/main EMPTY"},
	{"the base is not there", "unsafe", "main", "update-ref -d refs/remotes/origin/main"},
	{"the base of the default branch", "unsafe", "", "update-ref refs/remotes/origin/main HEAD"},
	{"the default branch", "unsafe safe", "", "symbolic-ref refs/remotes/origin/HEAD refs/heads/tsune/j_1"},
	{"the default branch is not there", "unsafe", "", "symbolic-ref --delete refs/remotes/origin/HEAD"},
	{"a tag", "unsafe", "main", "tag origin/main HEAD"},
	{"a branch", "unsafe", "main", "update-ref refs/heads/main HEAD"},
	{"a replaced commit", "unsafe", "main", "replace refs/remotes/origin/main EMPTY"},
	{"the place of a fetched branch", "unsafe", "main", "config remote.origin.fetch +refs/heads/tsune/j_1:refs/remotes/origin/main"},
}

func moveRef(t *testing.T, script string) {
	t.Helper()
	if script != "" {
		runGitCLI(t, ".", strings.Fields(strings.ReplaceAll(script, "EMPTY", emptyCommit(t)))...)
	}
}

func TestNoRefOfTheWorkspaceDecidesWhatIsChecked(t *testing.T) {
	for _, test := range movedRefs {
		for _, kind := range strings.Fields(test.kinds) {
			t.Run(test.name+"/"+kind, func(t *testing.T) {
				control, _ := checkedStep(t, kind)
				t.Setenv(contract.BaseBranchEnv, test.base)
				t.Setenv(contract.BaseRefEnv, contract.BaseRef(test.base))
				moveRef(t, test.script)
				requireChecked(t, control, kind)
			})
		}
	}
}

func TestNoCommandTakesItsBaseFromTheVariableForAgents(t *testing.T) {
	control, remote := checkedStep(t, "unsafe")
	for _, value := range []string{"", "HEAD", "refs/heads/tsune/j_1", "refs/remotes/origin/none", emptyCommit(t)} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(contract.BaseRefEnv, value)
			requireChecked(t, control, "unsafe")
		})
	}
	commitFile(t, ".", ".github/workflows/ci.yml", "on: push\n")
	t.Setenv(contract.BaseRefEnv, "HEAD")
	if code, _, stderr := push(t); code == 0 || code == noWorkCode || !strings.Contains(stderr, "Push held: ") || pushedBranch(t, remote) != "" {
		t.Errorf("code = %d, stderr = %s, want the push held", code, stderr)
	}
}

func TestNoCommandTakesItsBaseFromAFlag(t *testing.T) {
	control, _ := checkedStep(t, "unsafe")
	writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
	for name, arguments := range workCommands {
		if code, _, stderr := tsune(t, append(slices.Clone(arguments), "--base", "HEAD")...); code == 0 || !strings.Contains(stderr, "unknown flag: --base") {
			t.Errorf("%s: code = %d, stderr = %s", name, code, stderr)
		}
	}
}

func servedStep(t *testing.T, base, setup string) (control, origin string, served *gittest.Forge) {
	t.Helper()
	_, origin = gittest.Repository(t)
	served = gittest.NewForge(t, origin)
	runGitCLI(t, origin, "branch", "release/1.2", "main")
	declareChecks(t, origin, cmp.Or(base, "main"))
	root := t.TempDir()
	if output, err := gittest.Shell(t, root, setup, append(served.Environment, "ORIGIN="+origin, "URL="+gittest.ForgeURL)...); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	for _, entry := range served.Environment {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}
	control = t.TempDir()
	for name, value := range map[string]string{
		"TSUNE_DIR": control, "TSUNE_JOB_ID": "j_1", "TSUNE_REPO": gittest.ForgeRepository, contract.StartedByEnv: "", contract.BranchEnv: "tsune/j_1",
		"GIT_AUTHOR_NAME": "tester", "GIT_AUTHOR_EMAIL": "tester@example.test", "GIT_COMMITTER_NAME": "tester", "GIT_COMMITTER_EMAIL": "tester@example.test",
		contract.BaseSHAEnv: "", contract.BaseBranchEnv: base, contract.BaseRefEnv: contract.BaseRef(base), contract.PushGuardEnv: "", contract.PushAllowedByEnv: "",
	} {
		t.Setenv(name, value)
	}
	t.Chdir(filepath.Join(root, "work"))
	served.Contacts()
	return control, origin, served
}

const (
	cloneStep   = `git clone -q "$URL" work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/main`
	shallowStep = `git clone -q --depth=1 "$URL" work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/main`
)

func TestTheChecksComeFromTheBaseThatTheForgeHasNow(t *testing.T) {
	newer := func(t *testing.T, origin string) { changeBase(t, origin, "main", "person.txt", "person\n") }
	for _, test := range []struct {
		name, base, setup string
		later             func(t *testing.T, origin string)
		delay             time.Duration
	}{
		{"a clone", "main", cloneStep, nil, 0},
		{"the default branch", "", cloneStep, nil, 0},
		{"a base that answers late", "main", cloneStep, nil, time.Second},
		{"a shallow clone", "main", shallowStep, nil, 0},
		{"a linked worktree", "main", `git clone -q "$URL" main; git -C main worktree add -q --detach ../work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/main`, nil, 0},
		{"a base branch of the job", "release/1.2", `git clone -q "$URL" work; cd work; git switch -q --no-track -c tsune/j_1 refs/remotes/origin/release/1.2`, nil, 0},
		{"a base that moved on", "main", cloneStep, newer, 0},
		{"a base that moved on and a shallow clone", "main", shallowStep, newer, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			control, origin, served := servedStep(t, test.base, test.setup)
			commitWork(t, "unsafe")
			if test.later != nil {
				test.later(t, origin)
			}
			writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
			served.Slow(test.delay)
			for name, arguments := range workCommands {
				code, stdout, stderr := tsune(t, arguments...)
				requireOutcome(t, control, name, "unsafe", code, stdout, stderr)
				if contacts := served.Contacts(); !slices.Equal(contacts, []string{"git-upload-pack"}) {
					t.Errorf("%s asked the forge for %q, want the base once", name, contacts)
				}
				if want := "Get " + contract.ShownRef(contract.BaseRef(test.base)) + " from the forge\n"; !strings.Contains(stdout+stderr, want) {
					t.Errorf("%s says %s, want %q", name, stdout+stderr, want)
				}
			}
		})
	}
}

func TestEachCommandAsksForTheBaseAnew(t *testing.T) {
	control, origin, served := servedStep(t, "main", cloneStep)
	commitWork(t, "safe")
	for _, step := range []struct {
		name  string
		later []string
		want  string
	}{
		{"check", nil, "All 1 repository checks passed"},
		{"check", nil, "All 1 repository checks passed"},
		{"verify", nil, "0 failed, 1 drifted"},
		{"check", []string{".tsune/checks.yaml", "checks:\n  - name: newer\n    command: 'false'\n"}, "1 of 1 repository checks failed: newer"},
		{"verify", []string{".tsune/verify/state/SKILL.md", strings.ReplaceAll(stateFormal, "grep -qx safe state.txt", `"false"`)}, "1 failed"},
		{"check", []string{".tsune/checks.yaml", stateChecks}, "All 1 repository checks passed"},
		{"push", nil, "▸ Push the branch"},
		{"check", nil, "All 1 repository checks passed"},
	} {
		if step.later != nil {
			changeBase(t, origin, "main", step.later...)
		}
		served.Contacts()
		code, stdout, stderr := tsune(t, step.name)
		if !strings.Contains(stdout+stderr, step.want) {
			t.Errorf("%s: code = %d, stdout = %s, stderr = %s, want %q", step.name, code, stdout, stderr, step.want)
		}
		if contacts := served.Contacts(); len(contacts) == 0 || contacts[0] != "git-upload-pack" || step.name != "push" && len(contacts) != 1 {
			t.Errorf("%s asked the forge for %q, want the base once", step.name, contacts)
		}
	}
	if head := runGitCLI(t, ".", "rev-parse", "HEAD"); pushedBranch(t, origin) != head || controlFile(t, control, contract.ChecksFile) == "" {
		t.Errorf("the forge has %q, want %s", pushedBranch(t, origin), head)
	}
}

func TestWithoutTheBaseFromTheForgeNothingIsChecked(t *testing.T) {
	const older = `{"head":"older","checks":[]}`
	for answer, fail := range forgesWithoutTheBase {
		t.Run(answer, func(t *testing.T) {
			control, remote := checkedStep(t, "safe")
			fail(t, remote)
			for name, arguments := range workCommands {
				writeControlFiles(t, control, map[string]string{
					contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`, contract.ChecksFile: older, contract.VerifyFile: older,
				})
				code, stdout, stderr := tsune(t, arguments...)
				if code == 0 || code == noWorkCode || !strings.Contains(stderr, "the forge did not give the base branch origin/main: ") || strings.Contains(stderr, "refs/remotes") {
					t.Errorf("%s: code = %d, stdout = %s, stderr = %s, want that the forge did not give the base", name, code, stdout, stderr)
				}
				if checksRan(t, control) != 0 || strings.Contains(stdout, "approve") || strings.Contains(stdout, "grep") {
					t.Errorf("%s did its work without a base: %s", name, stdout)
				}
				if file := map[string]string{"check": contract.ChecksFile, "verify": contract.VerifyFile}[name]; file != "" && controlFile(t, control, file) != "" {
					t.Errorf("%s left %s: %s", name, file, controlFile(t, control, file))
				}
			}
		})
	}
}

func TestAnEvalJobAsksNoForgeForItsBase(t *testing.T) {
	for _, kind := range []string{"unsafe", "safe"} {
		t.Run(kind, func(t *testing.T) {
			control, origin, served := servedStep(t, "main", cloneStep)
			base := runGitCLI(t, ".", "rev-parse", "HEAD")
			commitWork(t, kind)
			changeBase(t, origin, "main", ".tsune/checks.yaml", "checks:\n  - name: newer\n    command: 'true'\n")
			runGitCLI(t, ".", "update-ref", "refs/remotes/origin/main", "HEAD")
			t.Setenv(contract.BaseSHAEnv, base)
			t.Setenv(contract.BaseRefEnv, "HEAD")
			served.Contacts()
			requireChecked(t, control, kind)
			if contacts := served.Contacts(); len(contacts) != 0 {
				t.Errorf("the forge was asked for %q", contacts)
			}
		})
	}
}

func TestAVerdictIsReadWithoutTheForge(t *testing.T) {
	control, _, served := servedStep(t, "main", cloneStep)
	writeControlFiles(t, control, map[string]string{contract.GateFile: `{"decision":"approve","risk":"low","reason":"Small"}`})
	if code, stdout, stderr := tsune(t, "gate"); code != 0 || !strings.Contains(stdout, "approve (low)") || len(served.Contacts()) != 0 {
		t.Errorf("code = %d, stdout = %s, stderr = %s", code, stdout, stderr)
	}
}

func TestABranchWithNoWorkIsNeitherCheckedNorPushed(t *testing.T) {
	merged := func(t *testing.T, origin string) {
		commitWork(t, "unsafe")
		runGitCLI(t, ".", "push", "--quiet", origin, "HEAD:refs/heads/main")
	}
	for _, test := range []struct {
		name, base, setup string
		contacts          int
		change            func(t *testing.T, origin string)
	}{
		{"no commit", "main", cloneStep, 1, nil},
		{"no commit, with the default branch", "", cloneStep, 1, nil},
		{"no commit in a shallow clone", "main", shallowStep, 1, nil},
		{"a file that is not committed", "main", cloneStep, 1, func(t *testing.T, _ string) {
			if err := os.WriteFile("state.txt", []byte("unsafe\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"a base that moved on", "main", cloneStep, 1, func(t *testing.T, origin string) {
			changeBase(t, origin, "main", "person.txt", "person\n")
		}},
		{"work that the base has", "main", cloneStep, 1, merged},
		{"work that the base has, with a base that moved on", "main", cloneStep, 1, func(t *testing.T, origin string) {
			merged(t, origin)
			changeBase(t, origin, "main", "person.txt", "person\n")
		}},
		{"an eval job", "main", cloneStep, 0, func(t *testing.T, _ string) {
			t.Setenv(contract.BaseSHAEnv, runGitCLI(t, ".", "rev-parse", "HEAD"))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			control, origin, served := servedStep(t, test.base, test.setup)
			if test.change != nil {
				test.change(t, origin)
			}
			t.Setenv(contract.StartedByEnv, "alice")
			t.Setenv(contract.StartedByEmailEnv, "alice@example.test")
			seen := filepath.Join(t.TempDir(), "seen")
			setPolicy(t, func(policy *runnerv1.PushGuard) { policy.Scanner = "touch '" + seen + "'" })
			refs := func() string { return runGitCLI(t, origin, "for-each-ref") + runGitCLI(t, ".", "rev-parse", "HEAD") }
			before, want := refs(), "no work beyond "
			if os.Getenv(contract.BaseSHAEnv) == "" {
				want += contract.ShownRef(contract.BaseRef(test.base))
			}
			served.Contacts()

			writeControlFiles(t, control, map[string]string{contract.ChecksFile: `{"head":"older","checks":[]}`})
			code, stdout, stderr := tsune(t, "check")
			if code != 0 || !strings.Contains(stdout, want) || checksRan(t, control) != 0 || controlFile(t, control, contract.ChecksFile) != "" {
				t.Errorf("check: code = %d, stdout = %s, stderr = %s, checks.json = %s, want %q", code, stdout, stderr, controlFile(t, control, contract.ChecksFile), want)
			}
			if contacts := served.Contacts(); len(contacts) != test.contacts {
				t.Errorf("check asked the forge for %q", contacts)
			}

			code, stdout, stderr = push(t)
			if code != noWorkCode || !strings.Contains(stderr, want) || strings.Contains(stderr, "refs/remotes") {
				t.Errorf("push: code = %d, stdout = %s, stderr = %s, want %d and %q", code, stdout, stderr, noWorkCode, want)
			}
			if after := refs(); after != before {
				t.Errorf("push changed\n%s\nto\n%s", before, after)
			}
			if contacts := served.Contacts(); len(contacts) != test.contacts || slices.Contains(contacts, "git-receive-pack") {
				t.Errorf("push asked the forge for %q", contacts)
			}
			for _, name := range []string{contract.PatchFile, contract.PushHeldFile} {
				if body := controlFile(t, control, name); body != "" {
					t.Errorf("push left %s: %s", name, body)
				}
			}
			if _, err := os.Stat(seen); err == nil {
				t.Error("the scanner ran")
			}
		})
	}
}

func commitOnlyAMerge(t *testing.T, origin, name, body string) {
	t.Helper()
	changeBase(t, origin, "main", "person.txt", "person\n")
	runGitCLI(t, ".", "fetch", "--quiet", origin, "refs/heads/main")
	runGitCLI(t, ".", "merge", "--quiet", "--no-ff", "--no-commit", "FETCH_HEAD")
	commitFile(t, ".", name, body)
	if commits := runGitCLI(t, ".", "rev-list", "--parents", "FETCH_HEAD..HEAD"); len(strings.Fields(commits)) != 3 {
		t.Fatalf("beyond the base are %q, want one merge", commits)
	}
}

func TestAnyCommitBeyondTheBaseIsWork(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, origin string){
		"an empty commit": func(t *testing.T, _ string) {
			runGitCLI(t, ".", "commit", "--quiet", "--allow-empty", "-m", "Run the checks again")
		},
		"a change that a later commit undoes": func(t *testing.T, _ string) {
			commitFile(t, ".", "notes.txt", "notes\n")
			runGitCLI(t, ".", "revert", "--no-edit", "HEAD")
		},
		"work that the branch of the job has on the forge": func(t *testing.T, origin string) {
			commitWork(t, "safe")
			runGitCLI(t, ".", "push", "--quiet", origin, "HEAD")
			runGitCLI(t, ".", "update-ref", "refs/remotes/origin/tsune/j_1", "HEAD")
		},
		"a merge of the base": func(t *testing.T, origin string) {
			commitWork(t, "safe")
			changeBase(t, origin, "main", "person.txt", "person\n")
			runGitCLI(t, ".", "fetch", "--quiet", origin, "refs/heads/main")
			runGitCLI(t, ".", "merge", "--quiet", "--no-edit", "FETCH_HEAD")
		},
		"only a merge that changes a file": func(t *testing.T, origin string) {
			commitOnlyAMerge(t, origin, "state.txt", "safe\nmore\n")
		},
		"only a merge that changes no file": func(t *testing.T, origin string) {
			commitOnlyAMerge(t, origin, "state.txt", "safe\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			control, origin, _ := servedStep(t, "main", cloneStep)
			change(t, origin)
			code, stdout, stderr := tsune(t, "check")
			requireOutcome(t, control, "check", "safe", code, stdout, stderr)
			code, stdout, stderr = push(t)
			if head := runGitCLI(t, ".", "rev-parse", "HEAD"); code != 0 || pushedBranch(t, origin) != head {
				t.Errorf("push: code = %d, stdout = %s, stderr = %s, the forge has %q, want %s", code, stdout, stderr, pushedBranch(t, origin), head)
			}
		})
	}
}

func TestAStepFailsWhenACheckMovesTheHead(t *testing.T) {
	const commit = "git commit -q --allow-empty -m During"
	for _, test := range []struct {
		name   string
		checks []string
		moved  bool
	}{
		{"a commit", []string{commit}, true},
		{"a commit in a check that fails", []string{commit + "; exit 1"}, true},
		{"an earlier commit", []string{"git reset -q --hard HEAD~1"}, true},
		{"another branch at another commit", []string{"git switch -q --detach HEAD~1; git switch -q -c other"}, true},
		{"no commit", []string{"git symbolic-ref HEAD refs/heads/none"}, true},
		{"a commit in the last check", []string{"true", commit}, true},
		{"a commit that a later check undoes", []string{commit, "git reset -q --hard HEAD~1"}, true},
		{"the same commit after a commit", []string{commit + "; git reset -q --hard HEAD~1"}, false},
		{"the same commit after another branch", []string{"git switch -q --detach HEAD~1; git switch -q tsune/j_1"}, false},
		{"a worktree of its own", []string{`git worktree add -q --detach "$TSUNE_DIR/tree" HEAD~1`}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			control, origin, _ := servedStep(t, "main", cloneStep)
			commitWork(t, "safe")
			var declared strings.Builder
			declared.WriteString("checks:\n")
			for index, check := range test.checks {
				declared.WriteString("  - name: own" + strings.Repeat("-more", index) + "\n    command: " + check + "\n")
			}
			changeBase(t, origin, "main", ".tsune/checks.yaml", declared.String())
			runGitCLI(t, ".", "fetch", "--quiet", origin, "refs/heads/main:refs/remotes/origin/main")
			writeControlFiles(t, control, map[string]string{contract.ChecksFile: `{"head":"older","checks":[]}`})
			head := runGitCLI(t, ".", "rev-parse", "HEAD")
			code, stdout, stderr := tsune(t, "check")
			written := controlFile(t, control, contract.ChecksFile)
			if test.moved && (code == 0 || !strings.Contains(stderr, "HEAD") || written != "") {
				t.Errorf("code = %d, stdout = %s, stderr = %s, checks.json = %s, want a failed step and no file", code, stdout, stderr, written)
			}
			if !test.moved && (code != 0 || !strings.Contains(written, head)) {
				t.Errorf("code = %d, stdout = %s, stderr = %s, checks.json = %s, want the checks passed at %s", code, stdout, stderr, written, head)
			}
		})
	}
}

func TestACommandNamesItsBaseInShort(t *testing.T) {
	for _, base := range []struct{ branch, want string }{{"main", "origin/main"}, {"", "origin/HEAD"}} {
		t.Run(base.want, func(t *testing.T) {
			_, remote := checkedStep(t, "safe")
			t.Setenv(contract.BaseBranchEnv, base.branch)
			t.Setenv(contract.BaseRefEnv, contract.BaseRef(base.branch))
			_, verified, _ := tsune(t, "verify")
			changeBase(t, remote, "main", ".tsune/checks.yaml", "checks: [\n")
			_, _, broken := tsune(t, "check")
			directory := filepath.Join(t.TempDir(), "person")
			runGitCLI(t, ".", "clone", "--quiet", remote, directory)
			runGitCLI(t, directory, "rm", "--quiet", ".tsune/checks.yaml")
			runGitCLI(t, directory, "commit", "--quiet", "-m", "Remove the checks")
			runGitCLI(t, directory, "push", "--quiet", "origin", "main")
			_, without, _ := tsune(t, "check")
			for said, want := range map[string]string{
				verified: "Formal checks from " + base.want + " (",
				broken:   ".tsune/checks.yaml on " + base.want,
				without:  base.want + " has no .tsune/checks.yaml, so there is nothing to check",
			} {
				if !strings.Contains(said, want) || strings.Contains(said, "refs/") {
					t.Errorf("the command says %s, want %q", said, want)
				}
			}
		})
	}
}
