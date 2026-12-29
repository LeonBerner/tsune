package engine_test

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	jobstore "github.com/LeonBerner/tsune/internal/jobs/store"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

var (
	buildOfThePerson = strings.Replace(workPipeline, publishStep, "  - {name: build, run: build.sh}\n"+publishStep, 1)
	noGate           = func(pipeline string) string { return strings.Replace(pipeline, approveStep, "", 1) }
	doesNotFit       = []string{".tsune/" + repositoryPipeline, "build"}
)

func TestAChangeOfThePersonWhileARunWaits(t *testing.T) {
	rules := personWith(workPipeline)
	rules["prompts/rules.md"] = "Other rules.\n"
	firstRun := func(t *testing.T, e *engine.Engine, _ record.Job) { queueRuns(t, e) }
	mergeGateRun := func(t *testing.T, e *engine.Engine, job record.Job) {
		pull := judgedPull(e)
		run := startsAt(t, e, "")
		if stepOf(run, "approve") >= 0 {
			waitsAt(t, e, run, "approve")
			approve(t, e, job)
			run = startsAt(t, e, "publish")
		}
		opensJudged(t, e, job, run, pull)
		queueRuns(t, e)
	}
	for name, test := range map[string]struct {
		before string
		queue  func(*testing.T, *engine.Engine, record.Job)
		now    map[string]string
		starts string
		says   []string
	}{
		"a rule":                                 {workPipeline, firstRun, rules, stepsOfTheRepository, nil},
		"a new gate before the work":             {workPipeline, firstRun, personWith(strings.Replace(workPipeline, "  - {name: plan,", "  - {name: early, gate: {message: \"Start?\"}}\n  - {name: plan,", 1)), "", []string{`"early"`, "Run the job again"}},
		"a step with the name of the work":       {workPipeline, firstRun, personWith(buildOfThePerson), "", append(doesNotFit, "Run the job again.")},
		"such a step, and no gate now":           {workPipeline, firstRun, personWith(noGate(buildOfThePerson)), stepsOfTheRepository, nil},
		"such a step before a merge gate run":    {workPipeline, mergeGateRun, personWith(buildOfThePerson), "", append(doesNotFit, "Nothing judged the pull request.")},
		"such a merge gate run, and no gate now": {noGate(workPipeline), mergeGateRun, personWith(noGate(buildOfThePerson)), "checkout judge merge", nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := personEngine(t, test.before)
			job := takeFiles(t, e, newJob(t, e, record.NewJob{}), filesOfRepository())
			test.queue(t, e, job)
			queuedRun(t, e, job.ID)
			changePerson(t, e, test.now)
			run := assign(t, e)
			if test.starts != "" {
				if run == nil {
					t.Fatalf("no run starts: %s", lastMessage(t, e, job.ID))
				}
				if got := stepList(run); got != test.starts {
					t.Errorf("the run has %s, want %s", got, test.starts)
				}
				return
			}
			if run != nil {
				t.Fatalf("a run of %s starts", stepList(run))
			}
			says(t, lastMessage(t, e, job.ID), test.says...)
			if got := reloaded(t, e, job); got.State == jobs.Working {
				t.Errorf("the job is %s, want it to stop", got.State)
			}
		})
	}
}

func TestFilesThatNoLongerFitAtAGateNeedARunFromTheFirstStep(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *engine.Engine, record.Job){
		"denied": func(t *testing.T, e *engine.Engine, job record.Job) {
			signal(t, e, job, orchestrator.DenyGate{By: "alice"})
		},
		"cancelled": func(t *testing.T, e *engine.Engine, job record.Job) {
			if _, err := storeOf(e).Cancel(t.Context(), job.ID, "alice"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := repositoryJob(t)
			pausesAtApprove(t, e)
			changePerson(t, e, personWith(buildOfThePerson))
			takesNoAnswerAtItsGate(t, e, job, doesNotFit...)
			end(t, e, job)
			runsAgainWithNewFiles(t, e, job)
		})
	}
	t.Run("the person puts the pipeline back", func(t *testing.T) {
		e, job := repositoryJob(t)
		pausesAtApprove(t, e)
		changePerson(t, e, personWith(buildOfThePerson))
		takesNoAnswerAtItsGate(t, e, job, doesNotFit...)
		changePerson(t, e, personWith(workPipeline))
		approve(t, e, job)
		startsAt(t, e, "publish")
	})
}

func TestARetryWhoseFilesNoLongerFitFailsTheJob(t *testing.T) {
	e, job := repositoryJob(t)
	run := startsAt(t, e, "")
	changePerson(t, e, personWith(buildOfThePerson))
	loseRunner(t, e, run)
	later(e, e.Recheck)
	stopsSaying(t, e, job, doesNotFit...)
}

func TestALookThatIsLateQueuesNoRunWithTheOldSteps(t *testing.T) {
	for name, clear := range map[string]func(*testing.T, *jobstore.Store, record.Job) error{
		"cancelled and run again": func(t *testing.T, store *jobstore.Store, job record.Job) error {
			_, err := store.Rerun(t.Context(), job.ID, "alice", "")
			return err
		},
		"cancelled and replied to": func(t *testing.T, store *jobstore.Store, job record.Job) error {
			_, err := store.Reply(t.Context(), job.ID, "alice", "", []jobs.Comment{{Body: "Use the new steps."}})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := repositoryJob(t)
			store, looked := storeOf(e), 0
			watch(e).queues = func(string) error {
				if looked++; looked > 1 {
					return nil
				}
				if _, err := store.Cancel(t.Context(), job.ID, "alice"); err != nil {
					return err
				}
				return clear(t, store, job)
			}
			if _, err := e.Advance(t.Context(), job.ID); err != nil {
				t.Fatal(err)
			}
			e.Store = store
			if looked == 0 {
				t.Fatal("the other call did not come between")
			}
			if got := reloaded(t, e, job); got.State != jobs.Working || got.RepositoryFiles != "" {
				t.Fatalf("the job is %s with the files %q, want it to read them again", got.State, got.RepositoryFiles)
			}
			if run, queued := queuedRunOf(t, e, job.ID); queued && strings.Contains(listOf(run.Steps), "draft") {
				t.Fatalf("a run waits with the old steps %s", listOf(run.Steps))
			}
			hasNoRun(t, e, job)
			takeFiles(t, e, job, map[string]string{repositoryPipeline: repositorySteps("{name: compile, agent: implement}")})
			if got := stepList(startsAt(t, e, "")); got != "checkout compile approve publish" {
				t.Errorf("the run has %s, want the steps of the new files", got)
			}
		})
	}
}

func TestALookThatIsLateFailsNoNewTurnOfTheJob(t *testing.T) {
	compile := map[string]string{repositoryPipeline: repositorySteps("{name: compile, agent: implement}")}
	for name, test := range map[string]struct {
		files map[string]string
		spoil func(*testing.T, *engine.Engine)
		says  []string
	}{
		"the files do not fit": {map[string]string{repositoryPipeline: repositorySteps("{name: publish, agent: implement}")}, nil, []string{".tsune/" + repositoryPipeline, "publish"}},
		"the files are gone": {compile, func(t *testing.T, e *engine.Engine) {
			e.Snapshots = factory.NewStore(databasetest.OpenSQLite(t), storeOf(e))
		}, []string{"files", "gone"}},
		"the options do not fit": {map[string]string{"agents/plan.md": agentText("codex", "The plan of the repository.")}, nil, []string{"step plan", "advisor"}},
	} {
		start := func(t *testing.T) (*engine.Engine, record.Job) {
			person := personWith(workPipeline)
			person["agents/implement.md"] = agentText("claude", "The work of the person.")
			e := newSnapshotEngine(t, loadSources(t, person))
			e.NotifyWebhook = "https://hooks.example.test"
			job := takeFiles(t, e, newJob(t, e, record.NewJob{AgentOptions: contract.AgentOptions{Advisor: "opus"}}), test.files)
			return e, job
		}
		t.Run(name, func(t *testing.T) {
			e, job := start(t)
			answers := e.Snapshots
			if test.spoil != nil {
				test.spoil(t, e)
			}
			store, late := storeOf(e), 0
			watch(e).fails = func(seen record.Job) {
				late++
				if seen.RepositoryFiles != job.RepositoryFiles {
					t.Errorf("the look saw the files %q, want %q", seen.RepositoryFiles, job.RepositoryFiles)
				}
				if _, err := store.Cancel(t.Context(), job.ID, "alice"); err != nil {
					t.Fatal(err)
				}
				if _, err := store.Rerun(t.Context(), job.ID, "alice", ""); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := e.Advance(t.Context(), job.ID); err != nil {
				t.Fatal(err)
			}
			e.Store, e.Snapshots = store, answers
			if late != 1 {
				t.Fatalf("%d looks wanted to fail the job, want one", late)
			}
			if got := reloaded(t, e, job); got.State != jobs.Working || got.RepositoryFiles != "" {
				t.Fatalf("the new turn is %s with the files %q: %s", got.State, got.RepositoryFiles, lastMessage(t, e, job.ID))
			}
			entries, err := store.Entries(t.Context(), job.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.Contains(entry.Body, test.says[1]) {
					t.Errorf("the job tells of its old files: %s", entry.Body)
				}
			}
			takeFiles(t, e, job, compile)
			if got := stepList(startsAt(t, e, "")); got != "checkout compile approve publish" {
				t.Errorf("the run has %s, want the steps of the new files", got)
			}
		})
		t.Run(name+", and nothing came between", func(t *testing.T) {
			e, job := start(t)
			if test.spoil != nil {
				test.spoil(t, e)
			}
			stopsSaying(t, e, job, test.says...)
		})
	}
}
