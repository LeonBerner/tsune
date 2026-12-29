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

const tenMinutes = int64(10 * time.Minute / time.Millisecond)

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
		return `{ env | sort | grep -v '^` + contract.ProcessOwnerEnv + `='; find "$TSUNE_DIR" -path "$TSUNE_DIR/repository/*" -prune -o -exec ls -ldn {} + | awk '{print $1, $3, $4, $9}'; find "$TSUNE_DIR" -path "$TSUNE_DIR/repository" -prune -o -type f -exec cksum {} +; command -v tone.sh || echo no tone.sh; cat; } > ` + strconv.Quote(filepath.Join(seen, name)) + ` 2>&1; `
	}
	tsune := filepath.Join(base, "tsune")
	if err := os.WriteFile(tsune, []byte("#!/bin/sh\n"+record("$1")+"true\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	request := stepsRequest(
		runnerv1.Step{Name: "Implement", Run: record("Implement") + "true", Budget: tokensBudget(50)},
		runnerv1.Step{Name: "implement", Run: spend(300, "0.5"), Budget: tokensBudget(400)},
		runnerv1.Step{Name: "implement2", Run: record("implement2") + "true", Skills: []string{"writing"}, AgentOptions: runnerv1.AgentOptions{Harness: "codex", Model: "gpt-5"}},
		runnerv1.Step{Name: "start", Trigger: &runnerv1.Trigger{Pipeline: "docs"}},
		runnerv1.Step{Name: "merge", Run: "tsune merge --require-gate", Budget: usd(3)},
		runnerv1.Step{Name: "approve", Gate: &runnerv1.Gate{Message: "Go on?"}},
	)
	request.Files = map[string]string{"scripts/after.sh": "#!/bin/sh\n", "agents/build.md": "Build.\n", "skills/writing/SKILL.md": "Write.\n", "prompts/rules.md": "Rules.\n"}
	request.Budget, request.TimeoutMillis = &runnerv1.Budget{Tokens: new(int64(1000)), USD: new(9.0)}, tenMinutes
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
		for _, name := range []string{"Implement", "implement2", "merge"} {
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
		Steps: []string{"implement"}, OwnSteps: true, Budget: tokensBudget(350), TimeoutMillis: tenMinutes - 1,
		Files: map[string][]byte{"agents/build.md": []byte("Ours.\n"), "skills/writing/SKILL.md": []byte("Ours.\n"), "skills/writing/tone.sh": []byte("#!/bin/sh\n")},
	}))
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("step %s got\n%s\nwithout the files of the repository it got\n%s", name, got[name], want[name])
		}
		if strings.Contains(got[name], filepath.Join("control", "repository")+"/") {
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
			if left, err := os.ReadDir(root); err != nil || len(left) > 0 {
				t.Errorf("the refused run left %v, err = %v", left, err)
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

func TestTwoRepositoryFilesWhosePathsDifferOnlyInCaseAreAnError(t *testing.T) {
	prepared := func(paths ...string) error {
		files := map[string][]byte{}
		for _, path := range paths {
			files[path] = []byte(path)
		}
		request := workOf(stepsRequest(runnerv1.Step{Name: "implement", Run: "true"}), runnerv1.RepositoryWork{Steps: []string{"implement"}, Files: files})
		root := t.TempDir()
		_, err := PrepareWorkspace(WorkspaceOptions{Request: request, Root: root, GitHubToken: "token", Home: filepath.Join(root, "home")})
		return err
	}
	for _, pair := range [][2]string{
		{"agents/build.md", "agents/Build.md"},
		{"skills/tone/SKILL.md", "skills/tone/skill.md"},
		{"skills/tone/SKILL.md", "skills/Tone/SKILL.md"},
		{"skills/tone/docs/words.md", "skills/tone/Docs/words.md"},
	} {
		if err := prepared("agents/good.md", pair[0], pair[1]); err == nil || !strings.Contains(err.Error(), pair[0]) || !strings.Contains(err.Error(), pair[1]) {
			t.Errorf("error = %v, want one that names %s and %s", err, pair[0], pair[1])
		}
	}
	if err := prepared("agents/words.md", "skills/tone/words.md", "skills/tone/docs/words.md", "skills/tone/docs/Words.txt"); err != nil {
		t.Errorf("files with the same name in other folders: %v", err)
	}
}

func TestAWorkStepThatTheRunDoesNotHaveOnceIsAnErrorBeforeTheFirstStep(t *testing.T) {
	for _, name := range []string{"Implement", "gone", "", "implement ", "../implement", "twice"} {
		root := t.TempDir()
		twice := runnerv1.Step{Name: "twice", Run: "true"}
		request := workOf(stepsRequest(runnerv1.Step{Name: "first", Run: "touch " + strconv.Quote(filepath.Join(root, "ran"))}, runnerv1.Step{Name: "implement", Run: "true"}, twice, twice), runnerv1.RepositoryWork{Steps: []string{"implement", name}})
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
		"the step's, then the shared, then the job's": {shared: usd(5), own: usd(2), run: usd(9), want: runnerv1.OverBudget{Scope: runnerv1.ScopeStep, Unit: runnerv1.UnitUSD, Limit: 2, Spent: 3}},
		"the step's in dollars, the shared in tokens": {shared: tokensBudget(500), own: usd(2), want: runnerv1.OverBudget{Scope: runnerv1.ScopeStep, Unit: runnerv1.UnitUSD, Limit: 2, Spent: 3}},
		"the shared, then the job's":                  {shared: usd(5), run: usd(9), want: runnerv1.OverBudget{Scope: runnerv1.ScopeWork, Unit: runnerv1.UnitUSD, Limit: 5, Spent: 5.5}},
		"the shared in dollars, the job's in tokens":  {shared: usd(5), run: tokensBudget(4500), want: runnerv1.OverBudget{Scope: runnerv1.ScopeWork, Unit: runnerv1.UnitUSD, Limit: 5, Spent: 5.5}},
		"the job's": {shared: usd(50), own: usd(40), run: usd(9), want: runnerv1.OverBudget{Scope: runnerv1.ScopeJob, Unit: runnerv1.UnitUSD, Limit: 9, Spent: 9.5}},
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

// The cases are in one test, so that they wait at the same time. A slow machine only makes a step run
// longer, and each case also holds then.
func TestTheWorkStepsShareTheirTime(t *testing.T) {
	const moment = 200
	timed := func(t *testing.T, run, shared int64, steps ...runnerv1.Step) (runnerv1.RunRequest, Workspace) {
		t.Parallel()
		request := stepsRequest(steps...)
		request.TimeoutMillis = run
		work := runnerv1.RepositoryWork{TimeoutMillis: shared}
		for _, step := range steps {
			if slices.Contains([]string{"plan", "implement", "review"}, step.Name) {
				work.Steps = append(work.Steps, step.Name)
			}
		}
		request = workOf(request, work)
		return request, prepare(t, request)
	}

	t.Run("a step gets only what all the steps before it left", func(t *testing.T) {
		request, workspace := timed(t, tenMinutes, 5000,
			runnerv1.Step{Name: "plan", Run: "sleep 2.25"},
			runnerv1.Step{Name: "implement", Run: "sleep 2.25"},
			runnerv1.Step{Name: "review", Run: "sleep 2.3"},
			runnerv1.Step{Name: "after", Run: "true"},
		)
		completion := RunSteps(t.Context(), request, workspace, t.TempDir())
		if completion.State != StateTimedOut || completion.Stages[3].State != runnerv1.StageSkipped {
			t.Errorf("completion = %+v, want the shared time to stop the work steps", completion)
		}
	})

	t.Run("a step outside them and the wait for a token do not use it", func(t *testing.T) {
		request, workspace := timed(t, tenMinutes, 2000,
			runnerv1.Step{Name: "plan", Run: "true"},
			runnerv1.Step{Name: "between", Run: "sleep 1.5"},
			runnerv1.Step{Name: "implement", Run: "sleep 30"},
		)
		started := 0
		workspace.RefreshToken = func(context.Context) error {
			if started++; started == 3 {
				time.Sleep(1500 * time.Millisecond)
			}
			return nil
		}
		completion := RunSteps(t.Context(), request, workspace, t.TempDir())
		if ran := completion.Stages[0].DurationMillis + completion.Stages[2].DurationMillis; completion.State != StateTimedOut || ran < 1200 {
			t.Errorf("the work steps ran for %d ms, want 2000: %+v", ran, completion)
		}
	})

	for name, limits := range map[string]struct{ own, shared, run int64 }{
		"the step's own time is the smallest": {moment, tenMinutes, tenMinutes},
		"the shared time is the smallest":     {tenMinutes, moment, tenMinutes},
		"the time of the run is the smallest": {tenMinutes, tenMinutes, moment},
	} {
		t.Run(name, func(t *testing.T) {
			request, workspace := timed(t, limits.run, limits.shared, runnerv1.Step{Name: "implement", Run: "sleep 30", TimeoutMillis: limits.own})
			if completion := RunSteps(t.Context(), request, workspace, t.TempDir()); completion.State != StateTimedOut {
				t.Errorf("completion = %+v", completion)
			}
		})
	}

	t.Run("the error says which time stopped the step", func(t *testing.T) {
		request, workspace := timed(t, tenMinutes, moment, runnerv1.Step{Name: "implement", Run: "sleep 30"})
		shared := RunSteps(t.Context(), request, workspace, t.TempDir())
		request.Steps[0].TimeoutMillis, request.RepositoryWork.TimeoutMillis = moment, tenMinutes
		own := RunSteps(t.Context(), request, workspace, t.TempDir())
		if own.State != StateTimedOut || shared.State != StateTimedOut || own.Error == shared.Error {
			t.Errorf("a step that its own time stopped: %+v\none that the shared time stopped: %+v", own, shared)
		}
	})

	t.Run("a step that ends cleanly when it stops is timed out", func(t *testing.T) {
		request, workspace := timed(t, tenMinutes, 1000,
			runnerv1.Step{Name: "plan", Run: `trap 'exit 0' TERM; sleep 30 & wait`},
			runnerv1.Step{Name: "implement", Run: `touch "$TSUNE_DIR/../ran"`},
		)
		completion := RunSteps(t.Context(), request, workspace, t.TempDir())
		if completion.State != StateTimedOut || completion.FailedStep != "plan" {
			t.Errorf("completion = %+v", completion)
		}
		if _, err := os.Stat(filepath.Join(workspace.Control, "..", "ran")); err == nil {
			t.Error("the next work step ran")
		}
	})
}

func TestTheOutputOfARunBeginsWithItsNotes(t *testing.T) {
	step := func(name string) runnerv1.Step { return runnerv1.Step{Name: name, Run: "echo the output of " + name} }
	const notes = "pipelines/a.yaml does not count\npipelines/b.yaml does not count\n"
	for name, warm := range map[string]string{"a cold start": "", "a warm start": "Warm workspace\n"} {
		t.Run(name, func(t *testing.T) {
			request := stepsRequest(step("checkout"), step("build"))
			request.Notes = strings.Split(strings.TrimSpace(notes), "\n")
			workspace, data := prepare(t, request), t.TempDir()
			workspace.Warm = warm
			if result := RunSteps(t.Context(), request, workspace, data); result.State != StateSucceeded {
				t.Fatalf("result = %+v", result)
			}
			events := EventsPath(data, request.RunID)
			first := stepOutput(t, events, "checkout")
			before, own, found := strings.Cut(first, "the output of checkout\n")
			if !found || own != "" {
				t.Errorf("the first step says %q, want the notes before its own output", first)
			}
			at := 0
			for _, note := range request.Notes {
				next := strings.Index(before[at:], note)
				if next < 0 || strings.Count(first, note) != 1 {
					t.Fatalf("the first step says %q, want each note once and in order", first)
				}
				at += next + len(note)
				if !strings.HasPrefix(before[at:], "\n") {
					t.Errorf("the first step says %q, want one line for each note", first)
				}
			}
			if got := stepOutput(t, events, "build"); got != "the output of build\n" {
				t.Errorf("the second step says %q, want only its own output", got)
			}
		})
	}
}
