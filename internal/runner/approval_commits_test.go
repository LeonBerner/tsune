package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func reportedField(t *testing.T, message any, name string) string {
	t.Helper()
	body, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	var value string
	if raw, ok := fields[name]; ok {
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
	}
	return value
}

func TestAGateKeepsTheHeadOfTheBranchThatItsWorkContains(t *testing.T) {
	const (
		work    = "echo work > work.txt; git add .; git commit -qm Work\n"
		another = "git fetch -q origin another:refs/remotes/origin/tsune/j_1\n"
	)
	for name, test := range map[string]struct {
		branch, work, want string
	}{
		"no branch on the forge":        {"", work, ""},
		"the branch that it started on": {"started", work, "started"},
		"a branch that it merged":       {"started", work + another + "git merge -q --no-edit origin/tsune/j_1", "another"},
		"a branch that it only fetched": {"started", work + another, ""},
	} {
		t.Run(name, func(t *testing.T) {
			bare, seed := initBareRemote(t), t.TempDir()
			heads := map[string]string{}
			runTestShell(t, seed, "git clone -q '"+bare+"' . && git switch -q -c started && echo a > a.txt && git add . && git commit -qm Started && git switch -q -c another && echo b > b.txt && git add . && git commit -qm Another && git push -q origin another")
			for _, branch := range []string{"started", "another"} {
				heads[branch] = runTestGit(t, seed, "rev-parse", branch)
			}
			if test.branch != "" {
				runTestGit(t, seed, "push", "-q", "origin", test.branch+":tsune/j_1")
			}
			result, _ := run(t, stepsRequest(
				runnerv1.Step{Name: "checkout", Run: checkoutScript(bare)},
				runnerv1.Step{Name: "implement", Run: test.work},
				runnerv1.Step{Name: "approve", Gate: &runnerv1.Gate{Message: "Fine?"}},
			))
			if result.Checkpoint == nil {
				t.Fatalf("result = %+v, want a checkpoint", result)
			}
			if got := reportedField(t, result.Checkpoint, "branch_head"); got != heads[test.want] {
				t.Errorf("the head of the branch = %q, want %q", got, heads[test.want])
			}
		})
	}
}

func TestARunReportsTheCommitThatItEndedAt(t *testing.T) {
	result, workspace := run(t, stepsRequest(
		runnerv1.Step{Name: "checkout", Run: checkoutScript(initBareRemote(t))},
		runnerv1.Step{Name: "implement", Run: "echo work > work.txt; git add .; git commit -qm Work; echo later > later.txt\necho done > \"$TSUNE_DIR/result.md\""},
	))
	head := runTestGit(t, workspace.Directory, "rev-parse", "HEAD")
	if result.Change == nil || reportedField(t, result.Change, "head_sha") != head {
		t.Errorf("change = %+v, want it at %s", result.Change, head)
	}
}

func TestOnlyAStepBehindAGateKnowsTheFirstGate(t *testing.T) {
	const note = `echo "$(env | grep -c '=look-first$' || true) $(env | grep -c '=look-again$' || true)" >> "$TSUNE_DIR/../seen"`
	look := func(name string) runnerv1.Step {
		return runnerv1.Step{Name: name, Gate: &runnerv1.Gate{Message: "Fine?"}}
	}
	request := stepsRequest(
		runnerv1.Step{Name: "checkout", Run: checkoutScript(initBareRemote(t)) + "\n" + note},
		look("look-first"),
		runnerv1.Step{Name: "build", Run: note},
		look("look-again"),
		runnerv1.Step{Name: "publish", Run: note},
		runnerv1.Step{Name: "tell", Run: note + "\necho done > \"$TSUNE_DIR/result.md\""},
	)
	var seen []string
	for _, from := range []string{"", "build", "publish"} {
		request.ResumeFromStep = from
		result, workspace := run(t, request)
		body, err := os.ReadFile(filepath.Join(workspace.Control, "..", "seen"))
		if err != nil {
			t.Fatalf("%v, result = %+v", err, result)
		}
		seen = append(seen, strings.ReplaceAll(strings.TrimSpace(string(body)), "\n", ", "))
		request.Checkpoint = result.Checkpoint
	}
	if got, want := strings.Join(seen, "; "), "0 0; 0 0, 1 0; 0 0, 1 0, 1 0"; got != want {
		t.Errorf("the steps saw %q, want %q", got, want)
	}
}
