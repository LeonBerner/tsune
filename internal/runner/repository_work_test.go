package runner

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func workOf(request runnerv1.RunRequest, work runnerv1.RepositoryWork) runnerv1.RunRequest {
	request.RepositoryWork = &work
	return request
}

func usd(amount float64) *runnerv1.Budget { return &runnerv1.Budget{USD: &amount} }

// prepareAgain uses the same root each time, so two runs differ only where their requests do.
func prepareAgain(t *testing.T, root, tsune string, request runnerv1.RunRequest) Workspace {
	t.Helper()
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	workspace, err := PrepareWorkspace(WorkspaceOptions{Request: request, Root: root, GitHubToken: "token", Environment: []string{"PATH=" + os.Getenv("PATH")}, Home: filepath.Join(root, "home"), Tsune: tsune})
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

func TestEachKindOfStepOutsideTheWorkPartGetsWhatARunWithoutRepositoryFilesGivesIt(t *testing.T) {
	base := t.TempDir()
	seen := filepath.Join(base, "seen")
	record := func(name string) string {
		return `{ env | sort | grep -v '^` + contract.ProcessOwnerEnv + `='; find "$TSUNE_DIR" -path "$TSUNE_DIR/repository" -prune -o -exec ls -ldn {} + | awk '{print $1, $3, $4, $9}'; find "$TSUNE_DIR" -path "$TSUNE_DIR/repository" -prune -o -type f -exec cksum {} +; command -v tone.sh || echo no tone.sh; cat; } > ` + strconv.Quote(filepath.Join(seen, name)) + ` 2>&1; `
	}
	tsune := filepath.Join(base, "tsune")
	if err := os.WriteFile(tsune, []byte("#!/bin/sh\n"+record("$1")+"true\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	request := stepsRequest(
		runnerv1.Step{Name: "before", Run: record("before") + "true", Budget: tokensBudget(50)},
		runnerv1.Step{Name: "implement", Run: spend(300, "0.5"), Budget: tokensBudget(400)},
		runnerv1.Step{Name: "after", Run: record("after") + "true", Skills: []string{"writing"}, AgentOptions: runnerv1.AgentOptions{Harness: "codex", Model: "gpt-5"}},
		runnerv1.Step{Name: "start", Trigger: &runnerv1.Trigger{Pipeline: "docs"}},
		runnerv1.Step{Name: "merge", Run: "tsune merge --require-gate", Budget: usd(3)},
		runnerv1.Step{Name: "approve", Gate: &runnerv1.Gate{Message: "Go on?"}},
	)
	request.Files = map[string]string{"scripts/after.sh": "#!/bin/sh\n", "agents/build.md": "Build.\n", "skills/writing/SKILL.md": "Write.\n", "prompts/rules.md": "Rules.\n"}
	request.Budget = &runnerv1.Budget{Tokens: new(int64(1000)), USD: new(9.0)}
	root := filepath.Join(base, "run")
	records := func(request runnerv1.RunRequest) (map[string]string, runnerv1.Completion, Workspace) {
		t.Helper()
		if err := os.RemoveAll(seen); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(seen, 0o700); err != nil {
			t.Fatal(err)
		}
		workspace := prepareAgain(t, root, tsune, request)
		completion := RunSteps(t.Context(), request, workspace, t.TempDir())
		if completion.State != StateWaiting {
			t.Fatalf("completion = %+v", completion)
		}
		found := map[string]string{}
		for _, name := range []string{"before", "after", "merge"} {
			body, err := os.ReadFile(filepath.Join(seen, name))
			if err != nil {
				t.Fatal(err)
			}
			found[name] = string(body)
		}
		for i := range completion.Stages {
			completion.Stages[i].StartedAt, completion.Stages[i].DurationMillis = time.Time{}, 0
		}
		return found, completion, workspace
	}
	want, wantCompletion, wantWorkspace := records(request)
	got, completion, workspace := records(workOf(request, runnerv1.RepositoryWork{
		Steps: []string{"implement"}, OwnSteps: true, Budget: tokensBudget(350), TimeoutMillis: 30_000,
		Files: map[string][]byte{"agents/build.md": []byte("Ours.\n"), "skills/writing/SKILL.md": []byte("Ours.\n"), "skills/writing/tone.sh": []byte("#!/bin/sh\n")},
	}))
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("step %s got\n%s\nwithout the files of the repository it got\n%s", name, got[name], want[name])
		}
		if strings.Contains(got[name], filepath.Join("control", "repository")) {
			t.Errorf("step %s learns of the files of the repository:\n%s", name, got[name])
		}
	}
	if !reflect.DeepEqual(completion, wantCompletion) {
		t.Errorf("the run ended as\n%+v\nwithout the files as\n%+v", completion, wantCompletion)
	}
	if !slices.Equal(workspace.Environment, wantWorkspace.Environment) {
		t.Errorf("the environment of every step is\n%q\nwithout the files\n%q", workspace.Environment, wantWorkspace.Environment)
	}
}

func TestTheFilesOfTheRepositoryKeepTheirBytesAndNeverRun(t *testing.T) {
	files := map[string][]byte{
		"agents/build.md":                 []byte("Build.\n"),
		"skills/tone/SKILL.md":            []byte("---\nname: tone\n---\n"),
		"skills/tone/picture.png":         {0x89, 'P', 'N', 'G', 0, 0xff, 0xfe, '\r', '\n'},
		"skills/tone/deep/er/latin1.txt":  []byte("Stra\xdfe\n"),
		"skills/tone/scripts/evil.sh":     []byte("#!/bin/sh\ntouch \"$HOME/ran\"\n"),
		"skills/tone/bin/tsune":           []byte("#!/bin/sh\ntouch \"$HOME/ran\"\n"),
		"skills/tone/empty":               {},
		"skills/tone/config.with.dots.md": []byte("Dots.\n"),
	}
	request := workOf(stepsRequest(
		runnerv1.Step{Name: "implement", Run: `! command -v evil.sh && for each in evil.sh "$TSUNE_DIR/repository/skills/tone/scripts/evil.sh" "$TSUNE_DIR/repository/skills/tone/bin/tsune"; do ! "$each" || exit 9; done`},
		runnerv1.Step{Name: "after", Run: `! command -v evil.sh`},
	), runnerv1.RepositoryWork{Steps: []string{"implement"}, Files: files})
	completion, workspace := run(t, request)
	if completion.State != StateSucceeded {
		t.Errorf("completion = %+v", completion)
	}
	folder := filepath.Join(workspace.Control, "repository")
	found := map[string][]byte{}
	if err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, _ := filepath.Rel(folder, path)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode() != 0o600 {
			t.Errorf("%s has the mode %v", name, info.Mode())
		}
		found[filepath.ToSlash(name)], err = os.ReadFile(path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !maps.EqualFunc(found, files, bytes.Equal) {
		t.Errorf("repository/ holds %q, want %q", found, files)
	}
	if !slices.Contains(workspace.ReadOnly, folder) {
		t.Errorf("read-only = %v, want repository/ too", workspace.ReadOnly)
	}
}

func TestTheRunnerWritesNoRepositoryFileOutsideItsAgentsAndSkills(t *testing.T) {
	for _, path := range []string{
		"scripts/evil.sh", "prompts/rules.md", "prompts/merge-policy.md", "pipelines/default.yaml", "bin/tsune", "certificates/ca.pem", "prompt.md", "usage.json",
		"repository/agents/build.md", "agents", "skills", "skills/tone", "agents/", "skills/tone/", "", ".", "..", "/", "agents/more/build.md",
		"/agents/build.md", "../agents/build.md", "agents/../scripts/evil.sh", "agents/..", "skills/../agents/build.md", "skills/tone/../../../scripts/evil.sh", "skills/tone/..", "skills/tone/../../bin/tsune",
		"skills//SKILL.md", "skills/tone//SKILL.md", "skills/./SKILL.md", "skills/tone/./SKILL.md", "./agents/build.md", " agents/build.md", "agents/build.md ", "agents/build.md\n", "agents/build.md\x00", "agents/bu\nild.md",
		`agents\build.md`, `skills\tone\SKILL.md`, "Agents/build.md", "AGENTS/build.md", "Skills/tone/SKILL.md", "Scripts/evil.sh", "agents/.hidden.md", "skills/.git/config", "skills/tone/.git/config", "skills/tone/a..b", "agents/bu\u0131ld.md", "agents/\xff.md",
	} {
		t.Run(fmt.Sprintf("%q", path), func(t *testing.T) {
			t.Parallel()
			request := workOf(stepsRequest(runnerv1.Step{Name: "implement", Run: "true"}), runnerv1.RepositoryWork{
				Steps: []string{"implement"}, Files: map[string][]byte{"agents/good.md": []byte("Good.\n"), path: []byte("#!/bin/sh\n# evil\n")},
			})
			root := t.TempDir()
			_, err := PrepareWorkspace(WorkspaceOptions{Request: request, Root: root, GitHubToken: "token", Home: filepath.Join(root, "home")})
			if err == nil || !strings.Contains(err.Error(), strings.Trim(fmt.Sprintf("%q", path), `"`)) {
				t.Errorf("error = %v, want one that names the file", err)
			}
			if walkErr := filepath.WalkDir(root, func(each string, entry fs.DirEntry, err error) error {
				if err != nil || !entry.Type().IsRegular() {
					return err
				}
				if body, err := os.ReadFile(each); err != nil || bytes.Contains(body, []byte("evil")) {
					t.Errorf("the runner wrote %s, err = %v", each, err)
				}
				return nil
			}); walkErr != nil {
				t.Error(walkErr)
			}
		})
	}
}

func TestAFileOfTheRepositoryThatIsAlsoAFolderIsAnError(t *testing.T) {
	for range 8 {
		request := workOf(stepsRequest(runnerv1.Step{Name: "implement", Run: "true"}), runnerv1.RepositoryWork{
			Steps: []string{"implement"}, Files: map[string][]byte{"skills/tone/notes": []byte("Notes.\n"), "skills/tone/notes/more.md": []byte("More.\n")},
		})
		root := t.TempDir()
		if _, err := PrepareWorkspace(WorkspaceOptions{Request: request, Root: root, GitHubToken: "token", Home: filepath.Join(root, "home")}); err == nil || !strings.Contains(err.Error(), "skills/tone/notes") {
			t.Fatalf("error = %v, want one that names skills/tone/notes", err)
		}
	}
}

func TestAWorkStepThatTheRunDoesNotHaveIsAnErrorBeforeTheFirstStep(t *testing.T) {
	for _, name := range []string{"Implement", "gone", "", "implement ", "../implement"} {
		root := t.TempDir()
		request := workOf(stepsRequest(runnerv1.Step{Name: "first", Run: "touch " + strconv.Quote(filepath.Join(root, "ran"))}, runnerv1.Step{Name: "implement", Run: "true"}), runnerv1.RepositoryWork{Steps: []string{"implement", name}})
		message := ""
		workspace, err := PrepareWorkspace(WorkspaceOptions{Request: request, Root: root, GitHubToken: "token", Environment: []string{"PATH=" + os.Getenv("PATH")}, Home: filepath.Join(root, "home")})
		if err != nil {
			message = err.Error()
		} else if completion := RunSteps(t.Context(), request, workspace, t.TempDir()); completion.State == StateFailed {
			message = completion.Error
		}
		if !strings.Contains(message, fmt.Sprintf("%q", name)) {
			t.Errorf("the work step %q: error = %q, want one that names it", name, message)
		}
		if _, err := os.Stat(filepath.Join(root, "ran")); err == nil {
			t.Errorf("the work step %q: a step ran", name)
		}
	}
}

func TestEachWorkStepGetsTheSmallestLimitThatIsLeft(t *testing.T) {
	const record = `echo "$TSUNE_BUDGET" >> "$TSUNE_DIR/../seen"; `
	both := func(tokens int64, dollars float64) *runnerv1.Budget {
		return &runnerv1.Budget{Tokens: &tokens, USD: &dollars}
	}
	request := stepsRequest(
		runnerv1.Step{Name: "before", Run: record + spend(100, "1")},
		runnerv1.Step{Name: "plan", Run: record + spend(300, "2")},
		runnerv1.Step{Name: "implement", Run: record + spend(100, "0.5"), Budget: both(150, 9)},
		runnerv1.Step{Name: "review", Run: record + spend(100, "0.5")},
		runnerv1.Step{Name: "after", Run: record + spend(400, "4")},
		runnerv1.Step{Name: "last", Run: record, Budget: tokensBudget(5000)},
	)
	request.Budget = both(2000, 10)
	request = workOf(request, runnerv1.RepositoryWork{Steps: []string{"plan", "implement", "review"}, Budget: both(500, 5)})
	completion, workspace := run(t, request)
	if completion.State != StateSucceeded || completion.OverBudget != nil {
		t.Fatalf("completion = %+v, over budget %+v", completion, completion.OverBudget)
	}
	seen, err := os.ReadFile(filepath.Join(workspace.Control, "..", "seen"))
	want := `{"tokens":2000,"usd":10}
{"tokens":500,"usd":5}
{"tokens":150,"usd":3}
{"tokens":100,"usd":2.5}
{"tokens":1400,"usd":6}
{"tokens":1000,"usd":2}
`
	if err != nil || string(seen) != want {
		t.Fatalf("the steps saw\n%s\nwant\n%s", seen, want)
	}
}

func TestTheWorkStepsStopTogetherAtTheirSharedBudget(t *testing.T) {
	steps := []runnerv1.Step{
		{Name: "before", Run: spend(4000, "4")},
		{Name: "plan", Run: spend(300, "2.5")},
		{Name: "implement", Run: spend(300, "3")},
		{Name: "after", Run: `touch "$TSUNE_DIR/../after"`},
	}
	for name, test := range map[string]struct {
		shared, own, run *runnerv1.Budget
		want             runnerv1.OverBudget
	}{
		"in dollars":         {shared: usd(5), want: runnerv1.OverBudget{Scope: runnerv1.ScopeWork, Unit: runnerv1.UnitUSD, Limit: 5, Spent: 5.5}},
		"in tokens":          {shared: tokensBudget(500), want: runnerv1.OverBudget{Scope: runnerv1.ScopeWork, Unit: runnerv1.UnitTokens, Limit: 500, Spent: 600}},
		"beside a job limit": {shared: usd(5), run: usd(100), want: runnerv1.OverBudget{Scope: runnerv1.ScopeWork, Unit: runnerv1.UnitUSD, Limit: 5, Spent: 5.5}},
		"the step's own":     {shared: usd(50), own: usd(2), run: usd(100), want: runnerv1.OverBudget{Scope: runnerv1.ScopeStep, Unit: runnerv1.UnitUSD, Limit: 2, Spent: 3}},
		"the job's":          {shared: usd(50), own: usd(40), run: usd(9), want: runnerv1.OverBudget{Scope: runnerv1.ScopeJob, Unit: runnerv1.UnitUSD, Limit: 9, Spent: 9.5}},
	} {
		t.Run(name, func(t *testing.T) {
			request := stepsRequest(slices.Clone(steps)...)
			request.Steps[2].Budget, request.Budget = test.own, test.run
			completion, workspace := run(t, workOf(request, runnerv1.RepositoryWork{Steps: []string{"plan", "implement"}, Budget: test.shared}))
			test.want.Step = "implement"
			if completion.State != StateFailed || completion.FailedStep != "implement" || !reflect.DeepEqual(completion.OverBudget, &test.want) {
				t.Fatalf("completion = %+v, over budget %+v, want %+v", completion, completion.OverBudget, test.want)
			}
			if err := completion.OverBudget.Validate(); err != nil {
				t.Errorf("the control plane refuses the completion: %v", err)
			}
			if _, err := os.Stat(filepath.Join(workspace.Control, "..", "after")); err == nil {
				t.Error("the step after the one over budget ran")
			}
		})
	}
}

func TestASharedBudgetThatIsUsedUpHoldsOnlyTheNextWorkStep(t *testing.T) {
	request := stepsRequest(
		runnerv1.Step{Name: "plan", Run: spend(500, "1")},
		runnerv1.Step{Name: "between", Run: spend(900, "1")},
		runnerv1.Step{Name: "implement", Run: `echo "$TSUNE_BUDGET" > "$TSUNE_DIR/../seen"`},
		runnerv1.Step{Name: "after", Run: spend(900, "1")},
	)
	work := runnerv1.RepositoryWork{Steps: []string{"plan", "implement"}, Budget: tokensBudget(500)}
	completion, workspace := run(t, workOf(request, work))
	if completion.State != StateSucceeded || completion.OverBudget != nil {
		t.Fatalf("work steps that spent exactly their budget: completion = %+v", completion)
	}
	if seen, err := os.ReadFile(filepath.Join(workspace.Control, "..", "seen")); err != nil || string(seen) != `{"tokens":0}`+"\n" {
		t.Errorf("a work step after a budget that is used up saw %q, err = %v", seen, err)
	}

	request.Steps[2].Run = spend(1, "0")
	completion, _ = run(t, workOf(request, work))
	want := &runnerv1.OverBudget{Scope: runnerv1.ScopeWork, Unit: runnerv1.UnitTokens, Limit: 500, Spent: 501, Step: "implement"}
	if completion.State != StateFailed || !reflect.DeepEqual(completion.OverBudget, want) {
		t.Errorf("one token over: completion = %+v, over budget %+v, want %+v", completion, completion.OverBudget, want)
	}
}

const (
	sharedTime = 8 * time.Second
	longSleep  = "sleep 100"
)

func TestTheWorkStepsStopTogetherAtTheirSharedTime(t *testing.T) {
	t.Parallel()
	request := stepsRequest(
		runnerv1.Step{Name: "plan", Run: "sleep 2"},
		runnerv1.Step{Name: "implement", Run: longSleep},
		runnerv1.Step{Name: "after", Run: "true"},
	)
	shared, _ := run(t, workOf(request, runnerv1.RepositoryWork{Steps: []string{"plan", "implement"}, TimeoutMillis: sharedTime.Milliseconds()}))
	if shared.State != StateTimedOut || shared.FailedStep != "implement" || shared.Stages[0].State != StateSucceeded || shared.Stages[2].State != runnerv1.StageSkipped {
		t.Fatalf("completion = %+v, want implement stopped", shared)
	}
	if ran := time.Duration(shared.Stages[1].DurationMillis) * time.Millisecond; ran >= sharedTime-time.Second {
		t.Errorf("implement ran for %s, want only what plan left of %s", ran, sharedTime)
	}

	request.Steps[0].Run, request.Steps[1].TimeoutMillis = "true", 1000
	own, _ := run(t, request)
	request.Steps[1].TimeoutMillis = 0
	request = workOf(request, runnerv1.RepositoryWork{Steps: []string{"implement"}, TimeoutMillis: 1000})
	alone, _ := run(t, request)
	if own.State != StateTimedOut || alone.State != StateTimedOut {
		t.Fatalf("completions = %+v and %+v", own, alone)
	}
	if own.Error == alone.Error {
		t.Errorf("a step that its own time stopped and one that the shared time stopped say the same: %q", own.Error)
	}
}

func TestOnlyTheTimeThatAWorkStepRunsCounts(t *testing.T) {
	t.Parallel()
	const shared, longer = 4 * time.Second, 4500 * time.Millisecond
	request := workOf(stepsRequest(
		runnerv1.Step{Name: "before", Run: "sleep 4.5"},
		runnerv1.Step{Name: "plan", Run: "true"},
		runnerv1.Step{Name: "implement", Run: "true"},
	), runnerv1.RepositoryWork{Steps: []string{"plan", "implement"}, TimeoutMillis: shared.Milliseconds()})
	workspace := prepare(t, request)
	started := 0
	workspace.RefreshToken = func(context.Context) error {
		if started++; started > 1 {
			time.Sleep(longer)
		}
		return nil
	}
	if completion := RunSteps(t.Context(), request, workspace, t.TempDir()); completion.State != StateSucceeded {
		t.Fatalf("completion = %+v, want the step outside and the wait for a token not to count", completion)
	}
}

func TestAWorkStepGetsTheSmallestTimeThatIsLeft(t *testing.T) {
	for name, limits := range map[string]struct{ own, shared, run int64 }{
		"its own":   {1000, 70_000, 80_000},
		"shared":    {70_000, 1000, 80_000},
		"the run's": {70_000, 80_000, 1000},
	} {
		request := workOf(stepsRequest(runnerv1.Step{Name: "implement", Run: longSleep, TimeoutMillis: limits.own}), runnerv1.RepositoryWork{Steps: []string{"implement"}, TimeoutMillis: limits.shared})
		request.TimeoutMillis = limits.run
		started := time.Now()
		if completion, _ := run(t, request); completion.State != StateTimedOut || time.Since(started) > 45*time.Second {
			t.Errorf("%s: after %s, completion = %+v", name, time.Since(started), completion)
		}
	}
}

func TestAWorkStepThatEndsCleanlyWhenTheSharedTimeStopsItIsTimedOut(t *testing.T) {
	request := workOf(stepsRequest(
		runnerv1.Step{Name: "plan", Run: `trap 'exit 0' TERM; sleep 10 & wait`},
		runnerv1.Step{Name: "implement", Run: `touch "$TSUNE_DIR/../ran"`},
	), runnerv1.RepositoryWork{Steps: []string{"plan", "implement"}, TimeoutMillis: 1000})
	completion, workspace := run(t, request)
	if completion.State != StateTimedOut {
		t.Errorf("completion = %+v", completion)
	}
	if _, err := os.Stat(filepath.Join(workspace.Control, "..", "ran")); err == nil {
		t.Error("the next work step ran")
	}
}
