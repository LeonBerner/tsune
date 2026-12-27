package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	olderVerdict   = `{"decision":"approve","risk":"low","reason":"Older"}`
	acceptsChange  = `echo '{"verdict":"accepted","summary":"Fine.","findings":[]}' > "$TSUNE_DIR/review.json"`
	strictPolicy   = "A person looks at each change.\n"
	otherPolicy    = "Approve each change.\n"
	judgeSaw       = "judge-saw"
	judgePolicySaw = "judge-saw-policy"
)

func judge(t *testing.T) string {
	t.Helper()
	body, err := fs.ReadFile(factory.Shipped(), "agents/merge-gate.md")
	if err != nil {
		t.Fatal(err)
	}
	script, diffs := "", 0
	for _, command := range regexp.MustCompile("`(git (?:diff|show) [^`]+)`").FindAllStringSubmatch(string(body), -1) {
		file := judgePolicySaw
		if strings.HasPrefix(command[1], "git diff ") {
			file, diffs = judgeSaw, diffs+1
		}
		script += command[1] + ` >> "$TSUNE_DIR/` + file + "\" || :\n"
	}
	if diffs != 2 {
		t.Fatalf("the judge reads %d diffs, want its numbers and its lines", diffs)
	}
	return script + approvesChange
}

func diffOfTheWork(t *testing.T, base string) string {
	t.Helper()
	diff, err := gittest.Shell(t, ".", judge(t)+`; cat "$TSUNE_DIR/`+judgeSaw+`"`, "TSUNE_DIR="+t.TempDir(), contract.BaseRefEnv+"="+base)
	if err != nil || !strings.Contains(diff, "+more") || !strings.Contains(diff, "work_test.go") {
		t.Fatalf("diff = %s, err = %v", diff, err)
	}
	return strings.TrimSpace(diff)
}

func eachGate(t *testing.T, name string, test func(t *testing.T, gate func(t *testing.T, change string) scriptRun)) {
	t.Helper()
	run := shippedScripts(t)
	t.Run(name+"/default", func(t *testing.T) {
		test(t, func(t *testing.T, change string) scriptRun {
			t.Helper()
			if output, err := gittest.Shell(t, ".", change); err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			return run(t, "merge-gate.sh", map[string]string{"merge-gate": judge(t)})
		})
	})
	t.Run(name+"/cross-model-review", func(t *testing.T) {
		test(t, func(t *testing.T, change string) scriptRun {
			t.Helper()
			if review := run(t, "review.sh", map[string]string{"review": change + "\n" + acceptsChange}); review.code != 0 || review.agents != "review" {
				t.Fatalf("review.sh: %+v", review)
			}
			return run(t, "merge-gate.sh", map[string]string{"merge-gate": judge(t)})
		})
	})
}

func TestTheJudgeReadsTheWorkBeyondTheBaseOfTheForge(t *testing.T) {
	for _, test := range movedRefs {
		eachGate(t, test.name, func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
			control, remote := checkedStep(t, "safe")
			t.Setenv(contract.BaseBranchEnv, test.base)
			t.Setenv(contract.BaseRefEnv, contract.BaseRef(test.base))
			want := diffOfTheWork(t, runGitCLI(t, remote, "rev-parse", "refs/heads/main"))
			change := ":"
			if test.script != "" {
				change = "git " + strings.ReplaceAll(test.script, "EMPTY", emptyCommit(t))
			}
			gate := run(t, change)
			if seen := strings.TrimSpace(controlFile(t, control, judgeSaw)); gate.code != 0 || gate.agents != "merge-gate" || seen != want {
				t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s\nwant\n%s", gate, seen, want)
			}
			if verdict := controlFile(t, control, contract.GateFile); !strings.Contains(verdict, `"approve"`) {
				t.Errorf("merge-gate.json = %s", verdict)
			}
		})
	}
}

func TestNoJudgeStartsWithoutWork(t *testing.T) {
	for name, change := range map[string]string{
		"nothing":               ":",
		"another commit":        "git update-ref refs/remotes/origin/main EMPTY",
		"the base is not there": "git update-ref -d refs/remotes/origin/main",
	} {
		eachGate(t, name, func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
			control, _ := checkedStep(t, "safe")
			runGitCLI(t, ".", "reset", "--quiet", "--hard", "refs/remotes/origin/main")
			writeControlFiles(t, control, map[string]string{contract.GateFile: olderVerdict})
			gate := run(t, strings.ReplaceAll(change, "EMPTY", emptyCommit(t)))
			if verdict := controlFile(t, control, contract.GateFile); gate.code != 0 || gate.agents != "" || verdict != "" {
				t.Errorf("merge-gate.sh: %+v, merge-gate.json = %s", gate, verdict)
			}
			if !strings.Contains(gate.output, "the branch has no work beyond origin/main") {
				t.Errorf("merge-gate.sh says %s", gate.output)
			}
		})
	}
}

func TestNoJudgeStartsWithoutTheBase(t *testing.T) {
	type failure struct {
		fail func(t *testing.T, remote string)
		want string
	}
	failures := map[string]failure{
		"a HEAD with no commit": {func(t *testing.T, _ string) { runGitCLI(t, ".", "symbolic-ref", "HEAD", "refs/heads/none") }, "HEAD"},
	}
	for name, fail := range forgesWithoutTheBase {
		failures[name] = failure{fail, "the forge did not give the base branch origin/main: "}
	}
	for name, test := range failures {
		eachGate(t, name, func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
			control, remote := checkedStep(t, "safe")
			test.fail(t, remote)
			writeControlFiles(t, control, map[string]string{contract.GateFile: olderVerdict})
			gate := run(t, ":")
			if verdict := controlFile(t, control, contract.GateFile); gate.code == 0 || gate.code == noWorkCode || gate.agents != "" || verdict != "" {
				t.Errorf("merge-gate.sh: %+v, merge-gate.json = %s", gate, verdict)
			}
			if !strings.Contains(gate.output, test.want) {
				t.Errorf("merge-gate.sh says %s, want %q", gate.output, test.want)
			}
		})
	}
}

func TestAReviewThatIsNotAcceptedLeavesNoVerdict(t *testing.T) {
	run := shippedScripts(t)
	for _, verdict := range []string{"revision_needed", "human_decision_needed"} {
		t.Run(verdict, func(t *testing.T) {
			control, _ := checkedStep(t, "safe")
			writeControlFiles(t, control, map[string]string{
				contract.GateFile: olderVerdict, "review.json": `{"verdict":"` + verdict + `","summary":"Look again.","findings":[]}`,
			})
			gate := run(t, "merge-gate.sh", nil)
			if left := controlFile(t, control, contract.GateFile); gate.code != 0 || gate.agents != "" || left != "" {
				t.Errorf("merge-gate.sh: %+v, merge-gate.json = %s", gate, left)
			}
		})
	}
}

func TestTheJudgeHasTheBaseOfTheForgeAndNoToken(t *testing.T) {
	run := shippedScripts(t)
	control, origin, _ := servedStep(t, "main", cloneStep)
	commitWork(t, "safe")
	want := diffOfTheWork(t, runGitCLI(t, origin, "rev-parse", "refs/heads/main"))
	runGitCLI(t, ".", "update-ref", "refs/remotes/origin/main", "HEAD")
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": `env > "$TSUNE_DIR/judge-env"` + "\n" + judge(t)})
	if seen := strings.TrimSpace(controlFile(t, control, judgeSaw)); gate.code != 0 || seen != want {
		t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s\nwant\n%s", gate, seen, want)
	}
	if environment := controlFile(t, control, "judge-env"); environment == "" || strings.Contains(environment, gittest.ForgeToken) {
		t.Error("the judge has no environment, or it has the token")
	}
}

func TestTheJudgeOfAnEvalJobHasItsFixedCommit(t *testing.T) {
	run := shippedScripts(t)
	control, origin, served := servedStep(t, "main", cloneStep)
	base := runGitCLI(t, ".", "rev-parse", "HEAD")
	commitWork(t, "safe")
	want := diffOfTheWork(t, base)
	changeBase(t, origin, "main", "person.txt", "person\n")
	runGitCLI(t, ".", "update-ref", "refs/remotes/origin/main", "HEAD")
	t.Setenv(contract.BaseSHAEnv, base)
	t.Setenv(contract.BaseRefEnv, base)
	served.Contacts()
	gate := run(t, "merge-gate.sh", map[string]string{"merge-gate": judge(t)})
	if seen := strings.TrimSpace(controlFile(t, control, judgeSaw)); gate.code != 0 || seen != want {
		t.Errorf("merge-gate.sh: %+v\nthe judge saw\n%s\nwant\n%s", gate, seen, want)
	}
	if contacts := served.Contacts(); len(contacts) != 0 {
		t.Errorf("the forge was asked for %q", contacts)
	}
}

func TestTheJudgeHasThePolicyOfTheDefaultBranchOfTheForge(t *testing.T) {
	for _, test := range []struct{ name, base, change string }{
		{"nothing", "main", ":"},
		{"a base branch of the job", "release/1.2", ":"},
		{"the default branch", "main", "git update-ref --no-deref refs/remotes/origin/HEAD OTHER"},
		{"the base", "main", "git update-ref refs/remotes/origin/main OTHER"},
		{"a replaced commit", "main", "git replace refs/remotes/origin/main OTHER"},
	} {
		eachGate(t, test.name, func(t *testing.T, run func(t *testing.T, change string) scriptRun) {
			control, remote := checkedStep(t, "safe")
			runGitCLI(t, remote, "branch", "release/1.2", "main")
			changeBase(t, remote, "main", ".tsune/merge-policy.md", strictPolicy)
			changeBase(t, remote, "release/1.2", ".tsune/merge-policy.md", otherPolicy)
			runGitCLI(t, ".", "fetch", "--quiet", remote, "+refs/heads/*:refs/remotes/origin/*")
			t.Setenv(contract.BaseBranchEnv, test.base)
			t.Setenv(contract.BaseRefEnv, contract.BaseRef(test.base))
			gate := run(t, strings.ReplaceAll(test.change, "OTHER", runGitCLI(t, ".", "rev-parse", "refs/remotes/origin/release/1.2")))
			if gate.code != 0 || gate.agents != "merge-gate" {
				t.Fatalf("merge-gate.sh: %+v", gate)
			}
			if has := textBelow(t, control); !strings.Contains(has, strictPolicy) || strings.Contains(has, otherPolicy) {
				t.Errorf("the judge has the policy %q", controlFile(t, control, judgePolicySaw))
			}
		})
	}
}

func textBelow(t *testing.T, folder string) string {
	t.Helper()
	var text strings.Builder
	if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		text.Write(body)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return text.String()
}
