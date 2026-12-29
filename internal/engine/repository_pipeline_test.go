package engine_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/fleet"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	repositoryPipeline = "pipelines/default.yaml"

	workPipeline = `description: Plan, build and publish.
work: [plan, implement]
merge_gate_run: judge
retry:
  run_failed: {retries: 1, backoff: 0s}
steps:
  - {name: checkout, run: checkout.sh}
  - {name: plan, agent: plan, timeout: 10m, budget: {tokens: 1000}}
  - {name: implement, agent: implement, skills: [testing], timeout: 30m, budget: {tokens: 2000}}
  - {name: approve, gate: {message: "Ship it?", send_back_to: implement}}
  - {name: publish, agent: publish, skills: [testing]}
  - {name: judge, agent: judge}
  - {name: merge, run: tsune merge}
`
	approveStep = `  - {name: approve, gate: {message: "Ship it?", send_back_to: implement}}` + "\n"
	publishStep = "  - {name: publish, agent: publish, skills: [testing]}\n"

	stepsOfThePerson     = "checkout plan implement approve publish"
	stepsOfTheRepository = "checkout draft build polish approve publish"
	defaultTip           = "0123456789abcdef0123456789abcdef01234567"
)

func agentText(harness, prompt string) string {
	return "---\nharness: " + harness + "\n---\n" + prompt + "\n"
}

func skillText(text string) string {
	return "---\nname: testing\ndescription: How to test.\n---\n" + text + "\n"
}

func personWith(pipeline string) map[string]string {
	return map[string]string{
		repositoryPipeline:        pipeline,
		"pipelines/other.yaml":    "description: Other.\nsteps:\n  - name: go\n    run: go.sh\n",
		"agents/plan.md":          agentText("claude", "The plan of the person."),
		"agents/implement.md":     agentText("pi", "The work of the person."),
		"agents/publish.md":       agentText("claude", "The pull request of the person."),
		"agents/judge.md":         agentText("claude", "The verdict of the person."),
		"prompts/rules.md":        "The rules of the person.\n",
		"skills/testing/SKILL.md": skillText("The tests of the person."),
	}
}

func repositorySteps(steps ...string) string {
	return "steps:\n  - " + strings.Join(steps, "\n  - ") + "\n"
}

func filesOfRepository() map[string]string {
	return map[string]string{
		repositoryPipeline:        repositorySteps("{name: draft, agent: plan}", "{name: build, agent: build, skills: [testing]}", "{name: polish, agent: implement, effort: high}"),
		"agents/build.md":         agentText("codex\nmodel: gpt-5", "The build of the repository."),
		"agents/implement.md":     agentText("codex", "The work of the repository."),
		"skills/testing/SKILL.md": skillText("The tests of the repository."),
		"agents/publish.md":       agentText("agy", "A pull request that no work step opens."),
	}
}

func takeFiles(t *testing.T, e *engine.Engine, job record.Job, files map[string]string) record.Job {
	t.Helper()
	snapshot, err := e.Snapshots.ForRepository(files)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := e.Store.KeepRepositoryFiles(t.Context(), reloaded(t, e, job), snapshot, defaultTip)
	if err != nil {
		t.Fatal(err)
	}
	if kept.RepositoryFiles != snapshot.Hash() {
		t.Fatalf("the job holds the files %q, want %q", kept.RepositoryFiles, snapshot.Hash())
	}
	return kept
}

func personEngine(t *testing.T, pipeline string) *engine.Engine {
	t.Helper()
	e := newSnapshotEngine(t, loadSources(t, personWith(pipeline)))
	e.NotifyWebhook = "https://hooks.example.test"
	return e
}

func changePerson(t *testing.T, e *engine.Engine, files map[string]string) {
	t.Helper()
	reload(e, loadSources(t, files), 30*time.Minute, "bot-one")
}

func repositoryJob(t *testing.T) (*engine.Engine, record.Job) {
	t.Helper()
	e := personEngine(t, workPipeline)
	return e, takeFiles(t, e, newJob(t, e, record.NewJob{}), filesOfRepository())
}

func probed(harnesses ...string) runnerv1.Hello {
	return runnerv1.Hello{Harnesses: append([]string{runnerv1.StepsHarness}, harnesses...), Probed: true, Kind: "local", Slots: 1}
}

func offered(t *testing.T, e *engine.Engine, hello runnerv1.Hello) *runnerv1.RunRequest {
	t.Helper()
	request, err := e.Assign(t.Context(), "runner-1", hello)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func listOf(steps []jobs.Step) string {
	names := make([]string, len(steps))
	for i, step := range steps {
		names[i] = step.Name
		if step.Gate {
			names[i] += "?"
		}
	}
	return strings.Join(names, " ")
}

func filesOfWork(work *runnerv1.RepositoryWork) map[string]string {
	files := map[string]string{}
	if work != nil {
		for name, body := range work.Files {
			files[name] = string(body)
		}
	}
	return files
}

func pausesAtApprove(t *testing.T, e *engine.Engine) {
	t.Helper()
	waitsAt(t, e, startsAt(t, e, ""), "approve")
}

func says(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, word := range words {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(word)) {
			t.Errorf("the text is %q, want it to say %q", text, word)
		}
	}
}

func stopsSaying(t *testing.T, e *engine.Engine, job record.Job, words ...string) {
	t.Helper()
	queueRuns(t, e)
	if run := assign(t, e); run != nil {
		t.Fatalf("a run starts at %q of %s, want none", run.ResumeFromStep, stepList(run))
	}
	if got := reloaded(t, e, job); got.State != jobs.Failed {
		t.Fatalf("the job is %s, want it failed", got.State)
	}
	says(t, lastMessage(t, e, job.ID), words...)
	staysStopped(t, e, job)
}

func TestARunIsForTheStepsAndTheHarnessesOfTheRepository(t *testing.T) {
	e, job := repositoryJob(t)
	queueRuns(t, e)
	if got := listOf(queuedRun(t, e, job.ID).Steps); got != "checkout draft build polish approve? publish" {
		t.Errorf("the run keeps the steps %s", got)
	}

	lacksCodex := probed("claude", "pi")
	if err := e.Fleet.RecordRunner(t.Context(), "runner-1", lacksCodex); err != nil {
		t.Fatal(err)
	}
	wait, err := e.Wait(t.Context(), reloaded(t, e, job))
	if err != nil || wait.String() != "no online runner has harness codex" {
		t.Errorf("the job waits, because %s (%v), want it to need codex", wait, err)
	}
	runners, err := e.Fleet.Runners(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if blocked, err := e.Blocked(t.Context(), runners); err != nil || !reflect.DeepEqual(blocked, []fleet.Needs{{Harnesses: []string{"codex"}}}) {
		t.Errorf("blocked = %+v, %v, want one run that needs codex", blocked, err)
	}
	if request := offered(t, e, lacksCodex); request != nil {
		t.Fatalf("a runner without codex got a run of %s", stepList(request))
	}
	request := offered(t, e, probed("claude", "codex"))
	if request == nil {
		t.Fatal("a runner with claude and codex got no run, and no step needs another harness")
	}
	if got := stepList(request); got != stepsOfTheRepository {
		t.Errorf("the runner gets the steps %s, want %s", got, stepsOfTheRepository)
	}
}

func TestARequestHasTheWorkOfTheRepositoryApartFromTheFilesOfThePerson(t *testing.T) {
	e, _ := repositoryJob(t)
	request := assignRun(t, e)

	work, files := request.RepositoryWork, filesOfRepository()
	if work == nil {
		t.Fatalf("a run of %s has no work of the repository", stepList(request))
	}
	delete(files, repositoryPipeline)
	delete(files, "agents/publish.md")
	if !slices.Equal(work.Steps, []string{"draft", "build", "polish"}) || !work.OwnSteps || !maps.Equal(filesOfWork(work), files) {
		t.Errorf("work = %v, own steps %v, files %q", work.Steps, work.OwnSteps, filesOfWork(work))
	}
	if work.Budget == nil || work.Budget.Tokens == nil || *work.Budget.Tokens != 3000 || work.Budget.USD != nil || work.TimeoutMillis != (40*time.Minute).Milliseconds() {
		t.Errorf("the work steps share the budget %+v and %d ms, want 3000 tokens and 40m", work.Budget, work.TimeoutMillis)
	}
	if err := work.Validate(request.Steps); err != nil {
		t.Error(err)
	}
	for name, body := range personWith("") {
		if name != repositoryPipeline && !strings.HasPrefix(name, "pipelines/") && request.Files[name] != body {
			t.Errorf("the run has %q in %s, want the file of the person", request.Files[name], name)
		}
	}
	if file := request.Files["agents/build.md"]; file != "" {
		t.Errorf("the files of the person have an agent of the repository: %q", file)
	}
	for name, want := range map[string]runnerv1.Step{
		"draft":  {Run: "tsune agent plan"},
		"build":  {Run: "tsune agent build", Skills: []string{"testing"}, AgentOptions: contract.AgentOptions{Harness: "codex", Model: "gpt-5"}},
		"polish": {Run: "tsune agent implement", AgentOptions: contract.AgentOptions{Harness: "codex", Effort: "high"}},
	} {
		step := request.Steps[stepOf(request, name)]
		if step.Run != want.Run || !slices.Equal(step.Skills, want.Skills) || step.AgentOptions != want.AgentOptions || step.TimeoutMillis != (30*time.Minute).Milliseconds() {
			t.Errorf("step %s = %+v, want %+v for at most 30m", name, step, want)
		}
	}
	person := loadSources(t, personWith(workPipeline)).Pipelines["default"]
	for _, want := range person.Steps {
		if at := stepOf(request, want.Name); at >= 0 {
			if got := request.Steps[at]; !reflect.DeepEqual(got, person.EffectiveStep(want)) {
				t.Errorf("step %s = %+v, want the step of the person %+v", want.Name, got, want)
			}
		}
	}
}

func TestARepositoryWithOnlyAnAgentKeepsTheStepsOfThePerson(t *testing.T) {
	e := personEngine(t, workPipeline)
	files := map[string]string{"agents/implement.md": agentText("codex", "The work of the repository.")}
	takeFiles(t, e, newJob(t, e, record.NewJob{}), files)
	queueRuns(t, e)
	if request := offered(t, e, probed("claude", "pi")); request != nil {
		t.Fatal("a runner without codex got the run, and the agent of the repository needs codex")
	}
	request := offered(t, e, probed("claude", "codex"))
	if request == nil {
		t.Fatal("a runner with the harness of the agent of the repository got no run")
	}
	work := request.RepositoryWork
	if work == nil || work.OwnSteps || work.Budget != nil || work.TimeoutMillis != 0 || !slices.Equal(work.Steps, []string{"plan", "implement"}) || !maps.Equal(filesOfWork(work), files) {
		t.Errorf("work = %+v, want only the agent for the steps of the person", work)
	}
	if got := stepList(request); got != stepsOfThePerson {
		t.Errorf("the run has %s, want %s", got, stepsOfThePerson)
	}
}

func TestEachWayToGoOnKeepsTheStepsOfTheRepository(t *testing.T) {
	for name, test := range map[string]struct {
		goOn func(*testing.T, *engine.Engine, record.Job)
		from string
	}{
		"an approval": {func(t *testing.T, e *engine.Engine, job record.Job) {
			pausesAtApprove(t, e)
			answersAre(t, e, job, engine.Answers{SendBackTo: "draft"})
			approve(t, e, job)
		}, "publish"},
		"a send back": {func(t *testing.T, e *engine.Engine, job record.Job) {
			pausesAtApprove(t, e)
			if err := sendBack(t, e, job); err != nil {
				t.Fatal(err)
			}
		}, "draft"},
		"a run again from a step of the repository": {func(t *testing.T, e *engine.Engine, job record.Job) {
			failsAt(t, e, startsAt(t, e, ""), "polish")
			failsAt(t, e, assignRun(t, e), "polish")
			answersAre(t, e, job, engine.Answers{RerunSteps: []string{"draft", "build", "polish"}})
			rerunRefusals(t, e, job, "implement", "publish")
			signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "polish"})
		}, "polish"},
		"a retry of a failed run": {func(t *testing.T, e *engine.Engine, _ record.Job) {
			failsAt(t, e, startsAt(t, e, ""), "build")
		}, ""},
		"a retry of a lost runner": {func(t *testing.T, e *engine.Engine, _ record.Job) {
			loseRunner(t, e, startsAt(t, e, ""))
		}, ""},
		"the end of a usage limit": {func(t *testing.T, e *engine.Engine, _ record.Job) {
			failsAt(t, e, startsAt(t, e, ""), "polish", usageLimit(e, time.Minute))
			later(e, time.Hour)
		}, "polish"},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := repositoryJob(t)
			test.goOn(t, e, job)
			later(e, time.Hour)
			queueRuns(t, e)
			if got := reloaded(t, e, job); got.State != jobs.Working || got.RepositoryFiles != job.RepositoryFiles {
				t.Fatalf("the job is %s with the files %q, want it to go on with %q: %s", got.State, got.RepositoryFiles, job.RepositoryFiles, lastMessage(t, e, job.ID))
			}
			request := assign(t, e)
			if request == nil {
				t.Fatalf("no run: %s", lastMessage(t, e, job.ID))
			}
			if got := stepList(request); got != stepsOfTheRepository {
				t.Errorf("the run has %s, want %s", got, stepsOfTheRepository)
			}
			if request.ResumeFromStep != test.from {
				t.Errorf("the run starts at %q, want %q", request.ResumeFromStep, test.from)
			}
			if work := request.RepositoryWork; work == nil || !slices.Equal(work.Steps, []string{"draft", "build", "polish"}) || len(work.Files) != 3 {
				t.Errorf("work = %+v, want the work of the repository", work)
			}
		})
	}
}

func opensJudged(t *testing.T, e *engine.Engine, job record.Job, run *runnerv1.RunRequest, pull *forgetest.Pull) {
	t.Helper()
	branchAt(e, job, pull.PR.HeadSHA)
	completion := succeed(runnerv1.OutcomeNoChange, "Opened a pull request.")
	completion.Change = changeEndedAt(t, pull.PR.HeadSHA)
	complete(t, e, run.RunID, completion)
}

func TestAMergeGateRunTakesNothingFromTheRepository(t *testing.T) {
	e, job := repositoryJob(t)
	pull := judgedPull(e)
	pausesAtApprove(t, e)
	approve(t, e, job)
	run := startsAt(t, e, "publish")
	opensJudged(t, e, job, run, pull)

	queueRuns(t, e)
	if got := listOf(queuedRun(t, e, job.ID).Steps); got != "checkout draft build polish approve? publish" {
		t.Errorf("the merge gate run keeps the steps %s, want those that the pull request went through", got)
	}
	judged := offered(t, e, probed("claude"))
	if judged == nil {
		t.Fatalf("a runner with claude alone got no merge gate run: %s", lastMessage(t, e, job.ID))
	}
	if got := stepList(judged); got != "checkout judge merge" || judged.HeadSHA != "sha1" || judged.RepositoryWork != nil {
		t.Errorf("the merge gate run has %s at %q with the work %+v, want no work of the repository", got, judged.HeadSHA, judged.RepositoryWork)
	}
	if text := judged.Files["skills/testing/SKILL.md"]; !strings.Contains(text, "of the person") {
		t.Errorf("the merge gate run has the skill %q", text)
	}
}

func TestARefusalOfNewCommitsNamesAStepOfTheRepositorysPipeline(t *testing.T) {
	e, job := repositoryJob(t)
	pausesAtApprove(t, e)
	approve(t, e, job)
	queueRuns(t, e)
	branchAt(e, job, foreign)
	if run := assign(t, e); run != nil {
		t.Fatalf("a run starts at %q after new commits", run.ResumeFromStep)
	}
	if got, want := lastMessage(t, e, job.ID), "The branch has commits that this gate did not show."+rerunKeeps("approve"); got != want {
		t.Errorf("the job says %q, want %q", got, want)
	}
	if answers := answersOf(t, e, job); answers.RerunFrom != "approve" || !slices.Equal(answers.RerunSteps, []string{"draft", "build", "polish", "approve"}) {
		t.Errorf("answers = %+v, want the steps of the repository", answers)
	}
}

func TestARunFromTheFirstStepTakesTheFilesOfNow(t *testing.T) {
	e, job := repositoryJob(t)
	pausesAtApprove(t, e)
	signal(t, e, job, orchestrator.DenyGate{By: "alice"})
	signal(t, e, job, orchestrator.Rerun{By: "alice"})
	if got := reloaded(t, e, job); got.RepositoryFiles != "" {
		t.Fatalf("the job holds the files %q, want it to read them again", got.RepositoryFiles)
	}
	takeFiles(t, e, job, map[string]string{repositoryPipeline: repositorySteps("{name: compile, agent: implement}")})
	if got := stepList(startsAt(t, e, "")); got != "checkout compile approve publish" {
		t.Errorf("the run has %s, want the steps of the new files", got)
	}
}

func TestOneCallGivesEachJobThePipelineOfItsOwnRepository(t *testing.T) {
	sources := personWith(workPipeline)
	sources["pipelines/second.yaml"] = "extends: default\ndescription: The same steps.\n"
	e := newSnapshotEngine(t, loadSources(t, sources))
	named := func(step, harness string) map[string]string {
		return map[string]string{
			repositoryPipeline:    repositorySteps("{name: " + step + ", agent: implement}"),
			"agents/implement.md": agentText(harness, "The work of "+step+"."),
		}
	}
	want := map[string]string{}
	for _, each := range []struct {
		repo, pipeline string
		files          map[string]string
		steps          string
	}{
		{"owner/one", "default", named("one", "codex"), "checkout one approve publish"},
		{"owner/none", "default", nil, stepsOfThePerson},
		{"owner/two", "default", named("two", "codex"), "checkout two approve publish"},
		{"owner/agy", "default", named("agy", "agy"), ""},
		{"owner/one", "second", named("one", "codex"), stepsOfThePerson},
		{"owner/one-again", "default", named("one", "codex"), "checkout one approve publish"},
	} {
		job := newJob(t, e, record.NewJob{Repo: each.repo, Agent: each.pipeline, SourceKey: each.repo + each.pipeline})
		if each.files != nil {
			takeFiles(t, e, job, each.files)
		}
		if each.steps != "" {
			want[job.ID] = each.steps + ": " + each.files["agents/implement.md"]
		}
	}
	queueRuns(t, e)

	got := map[string]string{}
	if _, err := e.AssignMany(t.Context(), "runner-1", probed("claude", "pi", "codex"), 10, func(request *runnerv1.RunRequest) {
		got[request.JobID] = stepList(request) + ": " + filesOfWork(request.RepositoryWork)["agents/implement.md"]
	}); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("the runner got\n%q\nwant\n%q", got, want)
	}
}

func TestOneCallGivesNoRunTheFactoryOfAnother(t *testing.T) {
	ruled := func(rules string) map[string]string {
		files := personWith(workPipeline)
		files["prompts/rules.md"] = rules
		return files
	}
	e := newSnapshotEngine(t, loadSources(t, ruled("before")))
	newJob(t, e, record.NewJob{})
	queueRuns(t, e)
	changePerson(t, e, ruled("now"))
	newJob(t, e, record.NewJob{Source: "later"})
	candidate, err := e.Candidate(ruled("tried"))
	if err != nil {
		t.Fatal(err)
	}
	tried := newEvalJob(t, e, candidate.Snapshot)
	queueRuns(t, e)
	lost := newJob(t, e, record.NewJob{Source: record.OriginEval, SourceKey: "lost", Snapshot: lostSnapshot{}, BaseSHA: evalBase, ReplayOf: tried.ReplayOf, Trial: 2})
	if _, err := e.Store.QueueRun(t.Context(), lost.ID, runnerv1.StepsHarness, candidate.Snapshot, 0, queuedRun(t, e, tried.ID).Steps, ""); err != nil {
		t.Fatal(err)
	}

	var got []string
	if _, err := e.AssignMany(t.Context(), "runner-1", probed("claude", "pi"), 10, func(request *runnerv1.RunRequest) {
		got = append(got, request.Files["prompts/rules.md"])
	}); err != nil {
		t.Fatal(err)
	}
	if slices.Sort(got); !slices.Equal(got, []string{"before", "now", "tried"}) {
		t.Errorf("the runs have the rules %q, want each its own, and no run for the job that lost its candidate", got)
	}
}

func TestTheSameFilesFillTheWorkPartOfTheFactoryOfNow(t *testing.T) {
	for name, load := range map[string]func(*testing.T, map[string]string) *factory.Factory{
		"a factory with a snapshot": loadSources,
		"a factory with no snapshot": func(t *testing.T, sources map[string]string) *factory.Factory {
			loaded := loadSources(t, sources)
			loaded.Sources = nil
			return loaded
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSnapshotEngine(t, load(t, personWith(workPipeline)))
			takeFiles(t, e, newJob(t, e, record.NewJob{}), filesOfRepository())
			startsAt(t, e, "")
			setFactory(e, load(t, personWith(strings.Replace(workPipeline, publishStep, "  - {name: check, run: check.sh}\n"+publishStep, 1))))
			takeFiles(t, e, newJob(t, e, record.NewJob{Source: "later"}), filesOfRepository())
			if got := stepList(startsAt(t, e, "")); got != "checkout draft build polish approve check publish" {
				t.Errorf("the run has %s, want the new step of the person", got)
			}
		})
	}
}

func TestAnEvalJobTriesItsCandidateWithTheFilesOfTheReplayedJob(t *testing.T) {
	e := personEngine(t, workPipeline)
	original := takeFiles(t, e, newJob(t, e, record.NewJob{SourceKey: "replayed"}), filesOfRepository())
	if _, err := e.Store.Cancel(t.Context(), original.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	candidate, err := e.Candidate(personWith(strings.Replace(workPipeline, publishStep, "  - {name: tried, run: tried.sh}\n"+publishStep, 1)))
	if err != nil {
		t.Fatal(err)
	}
	job := newJob(t, e, record.NewJob{Source: record.OriginEval, SourceKey: "eval", Snapshot: candidate.Snapshot, BaseSHA: evalBase, ReplayOf: original.ID, Trial: 1})
	run := startsAt(t, e, "")
	if got := stepList(run); got != "checkout draft build polish approve tried publish" || run.RepositoryWork == nil {
		t.Fatalf("the eval run has %s, want the steps of the repository in the candidate", got)
	}
	waitsAt(t, e, run, "approve")
	answersAre(t, e, job, engine.Answers{SendBackTo: "draft"})
	approve(t, e, job)
	startsAt(t, e, "tried")
}

func TestOptionsOfThePersonThatDoNotFitAnAgentOfTheRepositoryFailTheJob(t *testing.T) {
	advised := record.NewJob{AgentOptions: contract.AgentOptions{Advisor: "opus"}}
	advisedPerson := func(harness string) map[string]string {
		files := personWith(workPipeline)
		files["agents/implement.md"] = agentText(harness, "The work of the person.")
		return files
	}
	start := func(t *testing.T, files map[string]string) (*engine.Engine, record.Job) {
		e := newSnapshotEngine(t, loadSources(t, advisedPerson("claude")))
		e.NotifyWebhook = "https://hooks.example.test"
		job := newJob(t, e, advised)
		if files != nil {
			job = takeFiles(t, e, job, files)
		}
		return e, job
	}
	t.Run("a run from the first step", func(t *testing.T) {
		e, job := start(t, map[string]string{"agents/implement.md": agentText("codex", "The work of the repository.")})
		stopsSaying(t, e, job, "step implement", "harness codex has no advisor setting")
	})
	t.Run("a run from a later step", func(t *testing.T) {
		e, job := start(t, map[string]string{repositoryPipeline: repositorySteps("{name: build, agent: implement}")})
		pausesAtApprove(t, e)
		changePerson(t, e, advisedPerson("codex"))
		approve(t, e, job)
		startsAt(t, e, "publish")
	})
	t.Run("a merge gate run", func(t *testing.T) {
		e, job := start(t, map[string]string{repositoryPipeline: repositorySteps("{name: build, agent: implement}")})
		pull := judgedPull(e)
		pausesAtApprove(t, e)
		approve(t, e, job)
		opensJudged(t, e, job, startsAt(t, e, "publish"), pull)
		changePerson(t, e, advisedPerson("codex"))
		if got := stepList(startsAt(t, e, "")); got != "checkout judge merge" {
			t.Errorf("the run has %s, want the merge gate run", got)
		}
	})
	for name, files := range map[string]map[string]string{
		"a job with no files":                          nil,
		"a job that takes nothing from the repository": {"agents/publish.md": agentText("codex", "No work step names it.")},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := start(t, files)
			changePerson(t, e, advisedPerson("codex"))
			startsAt(t, e, "")
		})
	}
}
