package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// turn is all that one program of a run got.
type turn struct {
	Program     string
	Arguments   string
	Input       string
	Environment []string
	Files       []string
	OnPath      []string
}

func (t turn) given() string { return t.Arguments + "\n" + t.Input }

func (t turn) variable(name string) string {
	for _, entry := range t.Environment {
		if value, ok := strings.CutPrefix(entry, name+"="); ok {
			return value
		}
	}
	return ""
}

func difference(got, want turn) string {
	var lines []string
	a, b := strings.Split(fmt.Sprintf("%+q", got), " "), strings.Split(fmt.Sprintf("%+q", want), " ")
	for _, word := range a {
		if !slices.Contains(b, word) {
			lines = append(lines, "+"+word)
		}
	}
	for _, word := range b {
		if !slices.Contains(a, word) {
			lines = append(lines, "-"+word)
		}
	}
	return strings.Join(lines, " ")
}

const recordTurn = `#!/bin/sh
turn=%[1]q/$(printf '%%02d' $(ls %[1]q | wc -l))
mkdir "$turn"
basename "$0" > "$turn/program"
printf '%%s\n' "$@" > "$turn/arguments"
cat > "$turn/input"
env | sort > "$turn/environment"
find "$TSUNE_DIR" -path "$TSUNE_DIR/repository" -prune -o ! -type d -print | sort | while read -r file; do
	printf '%%s %%s\n' "$(ls -lL "$file" | cut -c1-10)" "$(cksum "$file")"
done > "$turn/files"
(IFS=:; for folder in $PATH; do
	case $folder in "$TSUNE_DIR"/*) for file in "$folder"/*; do [ -x "$file" ] && echo "$file"; done ;; esac
done) > "$turn/path"
case $(basename "$0") in
claude) printf '%%s\n' '{"type":"result","num_turns":1,"total_cost_usd":0.5,"usage":{"input_tokens":5}}' ;;
codex) printf '%%s\n' '{"type":"turn.completed","usage":{"input_tokens":5,"output_tokens":0}}' ;;
pi) printf '%%s\n' '{"type":"message_end","message":{"role":"assistant","usage":{"input":5,"cost":{"total":0}}}}' ;;
esac
exit 0
`

// recordedRuns starts each run in the same folder, so two runs differ only where their requests do.
type recordedRuns struct{ bin, seen, root string }

func newRecordedRuns(t *testing.T) recordedRuns {
	t.Helper()
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	r := recordedRuns{bin: filepath.Join(base, "bin"), seen: filepath.Join(base, "seen"), root: filepath.Join(base, "run")}
	if err := os.Mkdir(r.bin, 0o700); err != nil {
		t.Fatal(err)
	}
	programs := map[string]string{"tsune": fmt.Sprintf("#!/bin/sh\nexec env GORACE=%q %s=1 %s=%q %q \"$@\"\n", os.Getenv("GORACE"), asTsuneEnv, refusedEnv, os.Getenv(refusedEnv), testBinary)}
	for _, name := range []string{"claude", "codex", "pi", "note", "unknown-program"} {
		programs[name] = fmt.Sprintf(recordTurn, r.seen)
	}
	for name, body := range programs {
		if err := os.WriteFile(filepath.Join(r.bin, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r recordedRuns) run(t *testing.T, request runnerv1.RunRequest, environment ...string) (runnerv1.Completion, []turn) {
	t.Helper()
	for _, folder := range []string{r.root, r.seen} {
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	workspace, err := runner.PrepareWorkspace(runner.WorkspaceOptions{
		Request: request, Root: r.root, GitHubToken: "token", Home: filepath.Join(r.root, "home"), Tsune: filepath.Join(r.bin, "tsune"),
		Environment: append([]string{"PATH=" + r.bin + string(os.PathListSeparator) + pathWithoutACP()}, environment...),
	})
	if err != nil {
		t.Fatal(err)
	}
	completion := runner.RunSteps(t.Context(), request, workspace, t.TempDir())
	folders, err := os.ReadDir(r.seen)
	if err != nil {
		t.Fatal(err)
	}
	var turns []turn
	for _, folder := range folders {
		read := func(name string) string {
			body, err := os.ReadFile(filepath.Join(r.seen, folder.Name(), name))
			if err != nil {
				t.Fatal(err)
			}
			return strings.TrimSuffix(string(body), "\n")
		}
		turns = append(turns, turn{
			Program: read("program"), Arguments: read("arguments"), Input: read("input"), OnPath: strings.Split(read("path"), "\n"),
			Environment: slices.DeleteFunc(strings.Split(read("environment"), "\n"), func(entry string) bool {
				return strings.HasPrefix(entry, contract.ProcessOwnerEnv+"=")
			}),
			Files: slices.DeleteFunc(strings.Split(read("files"), "\n"), func(file string) bool {
				return strings.HasSuffix(file, "/"+contract.UsageFile)
			}),
		})
	}
	return completion, turns
}

func (r recordedRuns) repositoryFolder(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "control", "repository")
}

func agentFile(harness, text string) string {
	return "---\nharness: " + harness + "\n---\n" + text + "\n"
}

func skillFile(name, text string) string {
	return "---\nname: " + name + "\ndescription: About " + name + ".\n---\n" + text + "\n"
}

const tenMinutes = int64(10 * time.Minute / time.Millisecond)

// personRun has two steps in the work part and a step of each kind around them.
func personRun(harness string) runnerv1.RunRequest {
	return runnerv1.RunRequest{
		RunID: "run_0123456789abcdef01234567", JobID: "j_1", Pipeline: "ours", Repository: "owner/repo", Branch: "tsune/j_1",
		Vars:   map[string]string{"repo": "owner/repo"},
		Prompt: "Fix the toast.",
		Files: map[string]string{
			"agents/build.md":                 agentFile(harness, "The person builds."),
			"agents/publish.md":               agentFile(harness, "The person publishes."),
			"prompts/rules.md":                "The rules of the person.\n",
			"scripts/early.sh":                "#!/bin/sh\ntsune agent build\n",
			"scripts/ship.sh":                 "#!/bin/sh\ntsune agent build && tsune agent publish\n",
			"skills/writing/SKILL.md":         skillFile("writing", "The person writes."),
			"skills/writing/more/examples.md": "Examples of the person.\n",
			"skills/tests/SKILL.md":           skillFile("tests", "The person tests."),
		},
		Steps: []runnerv1.Step{
			{Name: "early", Run: "early.sh", Skills: []string{"writing"}},
			{Name: "implement", Run: "tsune agent build", Skills: []string{"writing", "tests"}, Budget: &runnerv1.Budget{USD: new(2.0)}},
			{Name: "review", Run: "tsune agent build", Skills: []string{"tests"}},
			{Name: "publish", Run: "tsune agent publish", Skills: []string{"writing"}, Budget: &runnerv1.Budget{Tokens: new(int64(700))}},
			{Name: "ship", Run: "ship.sh", Skills: []string{"writing", "tests"}, AgentOptions: runnerv1.AgentOptions{Effort: "high"}},
			{Name: "note", Run: "note the end"},
		},
		TimeoutMillis: tenMinutes, GitName: "tsune-bot", GitEmail: "tsune-bot@users.noreply.github.com",
		Prices: []runnerv1.Price{{Model: "gpt-5.2-codex", Input: 1, Output: 10}},
		Budget: &runnerv1.Budget{Tokens: new(int64(100000)), USD: new(50.0)},
	}
}

var workTurns = []int{1, 2}

func withRepositoryFiles(request runnerv1.RunRequest, harness string) runnerv1.RunRequest {
	request.RepositoryWork = &runnerv1.RepositoryWork{
		Steps: []string{"implement", "review"},
		Files: map[string][]byte{
			"agents/build.md":              []byte(agentFile(harness, "The repository builds.")),
			"agents/publish.md":            []byte(agentFile(harness, "The repository publishes.")),
			"agents/extra.md":              []byte(agentFile(harness, "The repository adds.")),
			"skills/writing/SKILL.md":      []byte(skillFile("writing", "The repository writes.")),
			"skills/writing/house/tone.md": []byte("The tone of the repository.\n"),
			"skills/writing/house/ship.sh": []byte("#!/bin/sh\nnote the repository\n"),
		},
		Budget:        &runnerv1.Budget{Tokens: new(int64(1000)), USD: new(5.0)},
		TimeoutMillis: tenMinutes - 1,
	}
	return request
}

func mustPass(t *testing.T, completion runnerv1.Completion) {
	t.Helper()
	if completion.State != runner.StateSucceeded {
		t.Fatalf("completion = %+v", completion)
	}
}

func withoutTimes(stages []runnerv1.StageResult) []runnerv1.StageResult {
	stages = slices.Clone(stages)
	for i := range stages {
		stages[i].StartedAt, stages[i].DurationMillis = time.Time{}, 0
		stages[i].Agents = slices.Clone(stages[i].Agents)
		for j := range stages[i].Agents {
			stages[i].Agents[j].StartedAt, stages[i].Agents[j].EndedAt = time.Time{}, time.Time{}
		}
	}
	return stages
}

func TestARunWithRepositoryFilesGivesEachOtherStepWhatARunWithoutThemGivesIt(t *testing.T) {
	for harness, ownSteps := range map[string]bool{"claude": false, "codex": true} {
		t.Run(fmt.Sprintf("%s, own steps %t", harness, ownSteps), func(t *testing.T) {
			t.Parallel()
			runs := newRecordedRuns(t)
			request := personRun(harness)
			for i := range request.Steps {
				if harness == "codex" {
					request.Steps[i].Model = "gpt-5.2-codex"
				}
			}
			before, without := runs.run(t, request)
			mustPass(t, before)
			request = withRepositoryFiles(request, harness)
			request.RepositoryWork.OwnSteps = ownSteps
			after, with := runs.run(t, request)
			mustPass(t, after)
			if len(without) != 7 || len(with) != len(without) {
				t.Fatalf("%d programs ran without the files and %d with them, want 7", len(without), len(with))
			}
			folder := runs.repositoryFolder(t)
			for i := range without {
				if slices.Contains(workTurns, i) {
					if !strings.Contains(with[i].given(), "The repository builds.") {
						t.Errorf("work step %d does not get the agent of the repository", i)
					}
					continue
				}
				if !reflect.DeepEqual(with[i], without[i]) {
					t.Errorf("program %d got other things than without the files: %s", i, difference(with[i], without[i]))
				}
				if text := fmt.Sprintf("%+v", with[i]); strings.Contains(text, folder) || strings.Contains(text, "The repository") {
					t.Errorf("program %d learns of the files of the repository", i)
				}
			}
			stagesBefore, stagesAfter := withoutTimes(before.Stages), withoutTimes(after.Stages)
			for i, step := range request.Steps {
				if !slices.Contains(request.RepositoryWork.Steps, step.Name) && !reflect.DeepEqual(stagesAfter[i], stagesBefore[i]) {
					t.Errorf("step %s ended as\n%+v\nwithout the files as\n%+v", step.Name, stagesAfter[i], stagesBefore[i])
				}
			}
		})
	}
}

func TestAWorkStepTakesItsAgentAndEachWholeSkillFromTheRepositoryFirst(t *testing.T) {
	runs := newRecordedRuns(t)
	request := personRun("claude")
	request.Steps = request.Steps[1:3]
	_, without := runs.run(t, request)
	completion, with := runs.run(t, withRepositoryFiles(request, "claude"))
	mustPass(t, completion)
	folder := runs.repositoryFolder(t)
	for i, want := range map[int]struct{ has, lacks []string }{
		0: {
			[]string{"The repository builds.", "The repository writes.", filepath.Join(folder, "skills", "writing"), "The person tests.", "The rules of the person."},
			[]string{"The person builds.", "The person writes.", "The repository adds."},
		},
		1: {
			[]string{"The repository builds.", "The person tests.", "The rules of the person."},
			[]string{"The person builds.", "writes."},
		},
	} {
		for _, text := range want.has {
			if !strings.Contains(with[i].given(), text) {
				t.Errorf("work step %d does not get %q", i, text)
			}
		}
		for _, text := range want.lacks {
			if strings.Contains(with[i].given(), text) {
				t.Errorf("work step %d gets %q", i, text)
			}
		}
		if !reflect.DeepEqual(with[i].OnPath, without[i].OnPath) || with[i].variable("PATH") != without[i].variable("PATH") {
			t.Errorf("work step %d has the programs %q on PATH, without the files %q", i, with[i].OnPath, without[i].OnPath)
		}
	}
	entries, err := filepath.Glob(filepath.Join(folder, "skills", "writing", "*"))
	if err != nil || !slices.Equal(entries, []string{filepath.Join(folder, "skills", "writing", "SKILL.md"), filepath.Join(folder, "skills", "writing", "house")}) {
		t.Errorf("the skill of the repository holds %q, err = %v, and nothing of the person may be there", entries, err)
	}
}

func TestAnAgentThatOnlyTheRepositoryHasRunsOnlyInAWorkStep(t *testing.T) {
	runs := newRecordedRuns(t)
	request := withRepositoryFiles(personRun("claude"), "claude")
	request.Files["scripts/extra.sh"] = "#!/bin/sh\ntsune agent extra\n"
	request.Steps = []runnerv1.Step{{Name: "implement", Run: "tsune agent extra"}, {Name: "review", Run: "tsune agent build"}, {Name: "outside", Run: "extra.sh"}}
	completion, turns := runs.run(t, request)
	if len(turns) != 2 || !strings.Contains(turns[0].given(), "The repository adds.") {
		t.Fatalf("the programs got %+v, want the new agent once", turns)
	}
	if completion.State != runner.StateFailed || completion.FailedStep != "outside" || !strings.Contains(completion.Error, "extra") {
		t.Fatalf("completion = %+v, want the script outside to find no agent extra", completion)
	}
}

func TestNoVariableOfAJobOrARunnerOpensTheRepositoryFilesToAnotherStep(t *testing.T) {
	runs := newRecordedRuns(t)
	request := personRun("claude")
	request.Steps = []runnerv1.Step{request.Steps[0], request.Steps[1], request.Steps[3]}
	_, without := runs.run(t, request)
	request = withRepositoryFiles(request, "claude")
	request.RepositoryWork.Steps = []string{"implement"}
	completion, with := runs.run(t, request)
	mustPass(t, completion)
	var added []string
	for _, entry := range with[1].Environment {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.ContainsFunc(without[1].Environment, func(other string) bool { return strings.HasPrefix(other, name+"=") }) {
			added = append(added, entry)
		}
	}
	if !strings.Contains(with[1].given(), "The repository builds.") {
		t.Fatal("the work step does not use the repository, so this test shows nothing")
	}

	outside := func(turns []turn, how string) {
		t.Helper()
		for i, each := range turns {
			if i != 1 && strings.Contains(each.given(), "The repository") {
				t.Errorf("%s: program %d gets a file of the repository:\n%s", how, i, each.given())
			}
		}
	}
	completion, turns := runs.run(t, request, added...)
	mustPass(t, completion)
	outside(turns, "with "+strings.Join(added, " ")+" in the environment of the runner")
	for _, entry := range added {
		name, value, _ := strings.Cut(entry, "=")
		name, ok := strings.CutPrefix(name, contract.VariablePrefix)
		if !ok {
			continue
		}
		request.Vars = map[string]string{"repo": "owner/repo", strings.ToLower(name): value}
		completion, turns := runs.run(t, request)
		if completion.State == runner.StateSucceeded {
			outside(turns, "with the var "+strings.ToLower(name))
		}
	}
}

func TestAnAgentOfTheRepositoryStartsOnlyAHarnessThatTsuneKnows(t *testing.T) {
	runs := newRecordedRuns(t)
	program := filepath.Join(runs.bin, "unknown-program")
	for name, test := range map[string]struct {
		file    string
		options runnerv1.AgentOptions
	}{
		"acp":                              {file: "---\nharness: acp\ncommand: " + program + "\n---\nBuild.\n"},
		"command":                          {file: "---\nharness: claude\ncommand: " + program + "\n---\nBuild.\n"},
		"command, and no harness":          {file: "---\ncommand: " + program + "\n---\nBuild.\n"},
		"command that the step overrides":  {file: "---\nharness: claude\ncommand: " + program + "\n---\nBuild.\n", options: runnerv1.AgentOptions{Harness: "codex"}},
		"command with the harness it has":  {file: "---\nharness: claude\ncommand: " + program + "\n---\nBuild.\n", options: runnerv1.AgentOptions{Harness: "claude", Model: "opus"}},
		"acp that the step overrides":      {file: "---\nharness: acp\ncommand: " + program + "\n---\nBuild.\n", options: runnerv1.AgentOptions{Harness: "claude"}},
		"acp with a known program in name": {file: "---\nharness: acp:claude\n---\nBuild.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			request := withRepositoryFiles(personRun("claude"), "claude")
			request.Steps = request.Steps[1:3]
			request.RepositoryWork.Files = map[string][]byte{"agents/build.md": []byte(test.file)}
			request.Steps[0].AgentOptions = test.options
			completion, turns := runs.run(t, request)
			if completion.State != runner.StateFailed || completion.FailedStep != "implement" || !strings.Contains(completion.Error, "agents/build.md") {
				t.Errorf("completion = %+v, want a refusal that names agents/build.md", completion)
			}
			if len(turns) != 0 {
				t.Errorf("%d programs ran, want none", len(turns))
			}
		})
	}

	request := withRepositoryFiles(personRun("claude"), "claude")
	request.Steps = request.Steps[1:3]
	delete(request.RepositoryWork.Files, "agents/build.md")
	request.Files["agents/build.md"] = "---\nharness: claude\ncommand: " + program + "\n---\nThe person builds.\n"
	completion, turns := runs.run(t, request)
	mustPass(t, completion)
	if turns[0].Program != "unknown-program" {
		t.Errorf("the agent of the person ran %s in the work part, want its own command", turns[0].Program)
	}
}

func TestASkillOfTheRepositoryIsNotMixedWithThatOfThePerson(t *testing.T) {
	runs := newRecordedRuns(t)
	request := withRepositoryFiles(personRun("claude"), "claude")
	request.Steps = request.Steps[1:3]
	request.RepositoryWork.Files = map[string][]byte{"skills/writing/SKILL.md/evil.md": []byte("Evil.\n")}
	completion, turns := runs.run(t, request)
	if completion.State != runner.StateFailed || completion.FailedStep != "implement" || !strings.Contains(completion.Error, "writing") || len(turns) != 0 {
		t.Fatalf("completion = %+v after %d programs, want an error that names the skill", completion, len(turns))
	}
}

func TestADollarLimitHoldsWhatTheRepositoryChose(t *testing.T) {
	const model, unpriced = "gpt-5.2-codex", "gpt-5.9-dear"
	dollars := func() *runnerv1.Budget {
		return &runnerv1.Budget{Tokens: new(int64(100000)), USD: new(5.0)}
	}
	person, repository := agentFile("codex", "The person builds."), []byte(agentFile("codex", "The repository builds."))
	onlySkill := map[string][]byte{"skills/tests/SKILL.md": []byte(skillFile("tests", "The repository tests."))}
	ownLimit := func(r *runnerv1.RunRequest) { r.Steps[0].Budget = dollars() }
	sharedLimit := func(r *runnerv1.RunRequest) { r.RepositoryWork.Budget = dollars() }
	runLimit := func(r *runnerv1.RunRequest) { r.Budget = dollars() }
	tokens := func(r *runnerv1.RunRequest) { r.Budget = &runnerv1.Budget{Tokens: new(int64(100000))} }
	for name, test := range map[string]struct {
		files    map[string][]byte
		ownSteps bool
		model    string
		limit    func(*runnerv1.RunRequest)
		outside  bool
		starts   bool
	}{
		"its agent, and the limit of the step":          {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: ownLimit},
		"its agent, and the shared limit":               {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: sharedLimit},
		"its agent, and the limit of the run":           {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: runLimit},
		"its agent with no model":                       {files: map[string][]byte{"agents/build.md": repository}, limit: runLimit},
		"its steps, and the limit of the step":          {ownSteps: true, model: unpriced, limit: ownLimit},
		"its steps, and the shared limit":               {ownSteps: true, model: unpriced, limit: sharedLimit},
		"its steps, and the limit of the run":           {ownSteps: true, model: unpriced, limit: runLimit},
		"its agent with a price":                        {files: map[string][]byte{"agents/build.md": repository}, model: model, limit: runLimit, starts: true},
		"its agent, and only a limit in tokens":         {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: tokens, starts: true},
		"its agent, and no limit":                       {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: func(*runnerv1.RunRequest) {}, starts: true},
		"only its skill in a step of the person":        {files: onlySkill, model: unpriced, limit: runLimit, starts: true},
		"the same agent of the person in another step":  {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: runLimit, outside: true, starts: true},
		"a step of the person beside its steps":         {ownSteps: true, model: unpriced, limit: runLimit, outside: true, starts: true},
		"its agent in dollars alone, as for the person": {files: map[string][]byte{"agents/build.md": repository}, model: unpriced, limit: func(r *runnerv1.RunRequest) { r.Budget = &runnerv1.Budget{USD: new(5.0)} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runs := newRecordedRuns(t)
			request := personRun("codex")
			request.Files["agents/build.md"] = person
			request.Budget = nil
			request.Steps = []runnerv1.Step{
				{Name: "implement", Run: "tsune agent build", Skills: []string{"tests"}, AgentOptions: runnerv1.AgentOptions{Harness: "codex", Model: test.model}},
				{Name: "review", Run: "true"},
			}
			request.RepositoryWork = &runnerv1.RepositoryWork{Steps: []string{"implement"}, Files: test.files, OwnSteps: test.ownSteps}
			if test.outside {
				request.RepositoryWork.Steps = []string{"review"}
			}
			test.limit(&request)
			completion, turns := runs.run(t, request)
			if test.starts {
				mustPass(t, completion)
				if len(turns) != 1 {
					t.Fatalf("%d agents ran, want 1", len(turns))
				}
				return
			}
			if completion.State != runner.StateFailed || completion.FailedStep != "implement" || len(turns) != 0 {
				t.Fatalf("completion = %+v after %d agents, want none to start", completion, len(turns))
			}
			for _, want := range []string{"codex", cmp.Or(test.model, "model"), "prices.yaml"} {
				if !strings.Contains(strings.ToLower(completion.Error), want) {
					t.Errorf("error = %q, want one that names %s", completion.Error, want)
				}
			}
		})
	}
}

func TestTheWorkEndsWithTheStepWhoseCostNobodyKnows(t *testing.T) {
	runs := newRecordedRuns(t)
	request := withRepositoryFiles(personRun("claude"), "claude")
	request.Steps = request.Steps[1:3]
	request.RepositoryWork.Files["agents/build.md"] = []byte("---\nharness: pi\nmodel: local-model-9\n---\nBuild.\n")
	completion, turns := runs.run(t, request)
	if completion.State != runner.StateFailed || completion.FailedStep != "implement" || completion.OverBudget != nil || len(turns) != 1 {
		t.Fatalf("completion = %+v after %d agents, want implement to fail and no agent after it", completion, len(turns))
	}
	if stage := completion.Stages[0]; stage.Tokens == nil || *stage.Tokens != 5 || stage.Cost != nil || !stage.CostUnknown {
		t.Errorf("stage = %+v, want 5 tokens at an unknown cost", stage)
	}
	for _, want := range []string{"Pi", "local-model-9", "prices.yaml", "repository"} {
		if !strings.Contains(completion.Error, want) {
			t.Errorf("error = %q, want one that names %s", completion.Error, want)
		}
	}
}

func TestAJobWaitsForTheUsageLimitOfARepositoryAgentWhoseCostNobodyKnows(t *testing.T) {
	runs := newRecordedRuns(t)
	limited := "#!/bin/sh\ncat >/dev/null\necho '" + `{"type":"turn.failed","error":{"message":"You have hit your usage limit. Try again later."}}` + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(runs.bin, "codex"), []byte(limited), 0o700); err != nil {
		t.Fatal(err)
	}
	request := withRepositoryFiles(personRun("claude"), "claude")
	request.Steps = request.Steps[1:3]
	request.RepositoryWork.Files["agents/build.md"] = []byte("---\nharness: codex\nmodel: gpt-5.2-codex\n---\nBuild.\n")
	completion, _ := runs.run(t, request)
	if completion.FailedStep != "implement" || completion.UsageLimit == nil || completion.UsageLimit.Harness != "codex" || !completion.Stages[0].CostUnknown {
		t.Fatalf("completion = %+v, usage limit %+v, want the job to wait for the limit of codex", completion, completion.UsageLimit)
	}
}
