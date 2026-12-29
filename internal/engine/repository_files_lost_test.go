package engine_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/engine/enginetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/factory/live/livetest"
	"github.com/LeonBerner/tsune/internal/fleet"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	jobstore "github.com/LeonBerner/tsune/internal/jobs/store"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

const triggerPipeline = `description: Build and start a deployment.
work: [implement]
retry:
  run_failed: {retries: 1, backoff: 0s}
steps:
  - {name: checkout, run: checkout.sh}
  - {name: implement, agent: implement}
  - {name: deploy, trigger: other}
  - {name: publish, agent: publish}
`

var triggerFiles = map[string]string{repositoryPipeline: repositorySteps("{name: build, agent: implement}", "{name: polish, agent: implement}")}

func freshEngine(t *testing.T, db *database.DB, sources map[string]string) *engine.Engine {
	t.Helper()
	store := jobstore.New(db)
	return enginetest.New(t, engine.Options{
		Store: store, Snapshots: factory.NewStore(db, store), Fleet: fleet.New(db, store), NotifyWebhook: "https://hooks.example.test",
		Live: livetest.New(live.Settings{Factory: loadSources(t, sources), RunTimeout: 30 * time.Minute, Handle: "bot-one"}),
	})
}

// silent gives a store whose reads fail, and whose writes go to the database of their transaction.
func silent(t *testing.T, e *engine.Engine) *factory.Store {
	t.Helper()
	db := databasetest.OpenSQLite(t)
	if _, err := db.Pool().ExecContext(t.Context(), `ALTER TABLE factory_snapshots RENAME TO factory_snapshots_away`); err != nil {
		t.Fatal(err)
	}
	return factory.NewStore(db, storeOf(e))
}

func isRefused(err error) bool { return errors.As(err, new(*engine.RefusedError)) }

type place struct {
	pipeline string
	files    map[string]string
	reach    func(*testing.T, *engine.Engine, record.Job)
}

var (
	atTheQueue = place{workPipeline, filesOfRepository(), func(*testing.T, *engine.Engine, record.Job) {}}
	atTheClaim = place{workPipeline, filesOfRepository(), func(t *testing.T, e *engine.Engine, _ record.Job) { queueRuns(t, e) }}
	atTheGate  = place{workPipeline, filesOfRepository(), func(t *testing.T, e *engine.Engine, _ record.Job) { pausesAtApprove(t, e) }}
)

func (p place) job(t *testing.T) (*database.DB, *engine.Engine, record.Job) {
	t.Helper()
	db := databasetest.OpenSQLite(t)
	e := freshEngine(t, db, personWith(p.pipeline))
	job := takeFiles(t, e, newJob(t, e, record.NewJob{}), p.files)
	p.reach(t, e, job)
	next := freshEngine(t, db, personWith(p.pipeline))
	at := e.Store.Now()
	storeOf(next).SetClock(func() time.Time { return at })
	return db, next, job
}

var losses = map[string]string{
	"gone":           `DELETE FROM factory_snapshots WHERE hash=?`,
	"other contents": `UPDATE factory_snapshots SET body='[]' WHERE hash=?`,
}

func lose(t *testing.T, db *database.DB, how, hash string) {
	t.Helper()
	changed, err := databasetest.SQL(db).ExecContext(t.Context(), losses[how], hash)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := changed.RowsAffected(); err != nil || rows != 1 {
		t.Fatalf("%d rows changed (%v), want the files of the job", rows, err)
	}
}

func TestAJobThatLostItsFilesFailsAndNeverRunsWithoutThem(t *testing.T) {
	for how := range losses {
		t.Run(how+", when its run is made", func(t *testing.T) {
			db, e, job := atTheQueue.job(t)
			lose(t, db, how, job.RepositoryFiles)
			stopsSaying(t, e, job, "files", "repository")
			hasNoRun(t, e, job)
		})
		t.Run(how+", when a runner asks", func(t *testing.T) {
			db, e, job := atTheClaim.job(t)
			lose(t, db, how, job.RepositoryFiles)
			if request := offered(t, e, probed()); request != nil {
				t.Fatalf("a run of %s starts", stepList(request))
			}
			if _, queued := queuedRunOf(t, e, job.ID); queued {
				t.Error("the run waits for a runner that has the harnesses of the person")
			}
			stopsSaying(t, e, job, "files", "repository")
		})
		t.Run(how+", at a gate", func(t *testing.T) {
			db, e, job := atTheGate.job(t)
			lose(t, db, how, job.RepositoryFiles)
			takesNoAnswerAtItsGate(t, e, job, "files", "repository")
			signal(t, e, job, orchestrator.DenyGate{By: "alice"})
			runsAgainWithNewFiles(t, e, job)
		})
	}
	t.Run("they are not JSON", func(t *testing.T) {
		e := personEngine(t, workPipeline)
		job := newJob(t, e, record.NewJob{})
		sum := sha256.Sum256([]byte("not JSON"))
		if _, err := e.Store.KeepRepositoryFiles(t.Context(), job.ID, e.Snapshots.ForRun(hex.EncodeToString(sum[:]), []byte("not JSON")), defaultTip); err != nil {
			t.Fatal(err)
		}
		stopsSaying(t, e, job, "files", "repository")
	})
}

func hasNoRun(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	if count := runCount(t, e, job); count != 0 {
		t.Errorf("the job has %d runs, want none", count)
	}
}

func takesNoAnswerAtItsGate(t *testing.T, e *engine.Engine, job record.Job, words ...string) {
	t.Helper()
	before := reloaded(t, e, job)
	answers := answersOf(t, e, job)
	if answers.ApprovalRefused == "" || answers.SendBackTo != "" {
		t.Errorf("answers = %+v, want no approval and no send back", answers)
	}
	words = append(words, "deny", "cancel", "first step")
	says(t, answers.ApprovalRefused, words...)
	_, approved := e.Signal(t.Context(), job.ID, orchestrator.ApproveGate{By: "alice"})
	_, sent := e.Signal(t.Context(), job.ID, orchestrator.SendBackGate{By: "alice", Message: "Again."})
	for name, err := range map[string]error{"an approval": approved, "a send back": sent} {
		if !isRefused(err) {
			t.Errorf("%s = %v, want it refused", name, err)
			continue
		}
		says(t, err.Error(), words...)
	}
	if after := reloaded(t, e, job); !reflect.DeepEqual(after, before) {
		t.Errorf("job = %+v, want it as before %+v", after, before)
	}
}

func runsAgainWithNewFiles(t *testing.T, e *engine.Engine, job record.Job) {
	t.Helper()
	signal(t, e, job, orchestrator.Rerun{By: "alice"})
	takeFiles(t, e, job, map[string]string{repositoryPipeline: repositorySteps("{name: compile, agent: implement}")})
	if got := stepList(startsAt(t, e, "")); !strings.Contains(got, "checkout compile ") {
		t.Errorf("the run has %s, want the step of the new files", got)
	}
}

func TestAJobWaitsWhileNobodyCanReadItsFiles(t *testing.T) {
	t.Run("when its run is made", func(t *testing.T) {
		_, e, job := atTheQueue.job(t)
		answers := e.Snapshots
		e.Snapshots = silent(t, e)
		if _, err := e.Advance(t.Context(), job.ID); err == nil {
			t.Error("the look at the job gives no error")
		}
		if got := reloaded(t, e, job); got.State != jobs.Working {
			t.Fatalf("the job is %s, want it to wait: %s", got.State, lastMessage(t, e, job.ID))
		}
		hasNoRun(t, e, job)
		e.Snapshots = answers
		if got := stepList(startsAt(t, e, "")); got != stepsOfTheRepository {
			t.Errorf("the run has %s, want %s", got, stepsOfTheRepository)
		}
	})
	t.Run("when a runner asks", func(t *testing.T) {
		_, e, job := atTheClaim.job(t)
		answers := e.Snapshots
		e.Snapshots = silent(t, e)
		if request := offered(t, e, probed("claude", "codex", "pi")); request != nil {
			t.Fatalf("a run of %s starts", stepList(request))
		}
		if _, queued := queuedRunOf(t, e, job.ID); !queued {
			t.Fatalf("the run is not in the queue: %s", lastMessage(t, e, job.ID))
		}
		if err := e.Fleet.RecordRunner(t.Context(), "runner-1", probed()); err != nil {
			t.Fatal(err)
		}
		wait, err := e.Wait(t.Context(), reloaded(t, e, job))
		if err != nil || len(wait.Reasons) == 0 {
			t.Fatalf("wait = %+v, %v, want a reason", wait, err)
		}
		if _, candidate := wait.Reasons[0].(engine.CandidateUnread); candidate {
			t.Error("the job waits for a candidate factory, and it is no eval job")
		}
		says(t, wait.String(), "files", "repository")
		runners, err := e.Fleet.Runners(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if blocked, err := e.Blocked(t.Context(), runners); err != nil || len(blocked) != 0 {
			t.Errorf("blocked = %+v, %v, want nothing that a runner lacks", blocked, err)
		}
		e.Snapshots = answers
		if request := offered(t, e, probed("claude", "codex")); request == nil || stepList(request) != stepsOfTheRepository {
			t.Errorf("request = %+v, want the run with %s", request, stepsOfTheRepository)
		}
	})
	t.Run("when a runner asks after the person changed the pipeline", func(t *testing.T) {
		_, e, job := atTheClaim.job(t)
		if request := offered(t, e, probed()); request != nil {
			t.Fatalf("a run of %s starts", stepList(request))
		}
		changed := personWith(workPipeline)
		changed["prompts/rules.md"] = "Other rules.\n"
		changePerson(t, e, changed)
		answers := e.Snapshots
		e.Snapshots = silent(t, e)
		if request := offered(t, e, probed("claude", "codex")); request != nil {
			t.Fatalf("a run of %s starts, and nobody compared it with the pipeline of now", stepList(request))
		}
		if _, queued := queuedRunOf(t, e, job.ID); !queued {
			t.Fatalf("the run is not in the queue: %s", lastMessage(t, e, job.ID))
		}
		e.Snapshots = answers
		if request := offered(t, e, probed("claude", "codex")); request == nil || stepList(request) != stepsOfTheRepository {
			t.Errorf("request = %+v, want the run with %s", request, stepsOfTheRepository)
		}
	})
	t.Run("until its queue timeout", func(t *testing.T) {
		_, e, job := atTheQueue.job(t)
		setQueueTimeout(e, time.Hour)
		queueRuns(t, e)
		next := restartedOn(t, e, factoryOf(e), 30*time.Minute, "bot-one")
		next.Fleet, next.Snapshots = e.Fleet, silent(t, e)
		later(e, 2*time.Hour)
		if err := e.Fleet.RecordRunner(t.Context(), "runner-1", probed()); err != nil {
			t.Fatal(err)
		}
		e.Fleet.SetClock(e.Store.Now)
		if err := e.Fleet.RecordRunner(t.Context(), "runner-1", probed()); err != nil {
			t.Fatal(err)
		}
		advance(t, next, job.ID)
		if got := reloaded(t, e, job); got.State != jobs.Failed {
			t.Fatalf("the job is %s after its queue timeout", got.State)
		}
		says(t, lastMessage(t, e, job.ID), "No runner took the run", "files", "repository")
	})
	t.Run("at a gate", func(t *testing.T) {
		_, e, job := atTheGate.job(t)
		answers := e.Snapshots
		e.Snapshots = silent(t, e)
		before := reloaded(t, e, job)
		_, asked := e.Answers(t.Context(), before)
		_, approved := e.Signal(t.Context(), job.ID, orchestrator.ApproveGate{By: "alice"})
		_, sent := e.Signal(t.Context(), job.ID, orchestrator.SendBackGate{By: "alice", Message: "Again."})
		for name, err := range map[string]error{"the answers": asked, "an approval": approved, "a send back": sent} {
			if err == nil || isRefused(err) {
				t.Errorf("%s = %v, want the error of the database and no refusal", name, err)
			}
		}
		if after := reloaded(t, e, job); !reflect.DeepEqual(after, before) {
			t.Errorf("job = %+v, want it as before %+v", after, before)
		}
		e.Snapshots = answers
		approve(t, e, job)
		startsAt(t, e, "publish")
	})
}

type claimHook struct {
	engine.Store
	claimed func()
}

func (h claimHook) ClaimRuns(ctx context.Context, runner string, harnesses []string, leaseUntil time.Time, accept func(record.Run, record.Job) bool, caps record.ProjectCaps, most int) ([]record.Claim, error) {
	claims, err := h.Store.ClaimRuns(ctx, runner, harnesses, leaseUntil, accept, caps, most)
	h.claimed()
	return claims, err
}

func TestARunThatARunnerClaimedNeedsNoSecondReadOfItsFiles(t *testing.T) {
	_, e, _ := atTheClaim.job(t)
	changed := personWith(workPipeline)
	changed["prompts/rules.md"] = "Other rules.\n"
	changePerson(t, e, changed)
	store := e.Store
	e.Store = claimHook{store, func() { e.Snapshots = silentOn(t, store) }}
	request := offered(t, e, probed("claude", "codex"))
	if request == nil || stepList(request) != stepsOfTheRepository || request.Files["prompts/rules.md"] != "The rules of the person.\n" {
		t.Fatalf("request = %+v, want the run that the runner claimed", request)
	}
}

func silentOn(t *testing.T, store engine.Store) *factory.Store {
	t.Helper()
	return silent(t, &engine.Engine{Options: engine.Options{Store: store}})
}

func TestEachPollDoesNotReadTheFilesAgain(t *testing.T) {
	_, e, _ := atTheClaim.job(t)
	if request := offered(t, e, probed("claude")); request != nil {
		t.Fatalf("a runner without codex got a run of %s", stepList(request))
	}
	e.Snapshots = silent(t, e)
	if request := offered(t, e, probed("claude", "codex")); request == nil || stepList(request) != stepsOfTheRepository {
		t.Errorf("request = %+v, want the run, because the engine read its files before", request)
	}
}

func recordTriggers(t *testing.T, e *engine.Engine) *[]record.Trigger {
	t.Helper()
	started := &[]record.Trigger{}
	e.Trigger = func(_ context.Context, trigger record.Trigger) (record.Job, bool, error) {
		*started = append(*started, trigger)
		return record.Job{}, true, nil
	}
	return started
}

func resumedAtPolish(t *testing.T) (*database.DB, *engine.Engine, record.Job, runnerv1.Completion, string) {
	t.Helper()
	db, e, job := place{triggerPipeline, triggerFiles, func(t *testing.T, e *engine.Engine, job record.Job) {
		for range 2 {
			failsAt(t, e, startsAt(t, e, ""), "polish")
		}
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "polish"})
		startsAt(t, e, "polish")
	}}.job(t)
	running, err := e.Store.RunningRuns(t.Context())
	if err != nil || len(running) != 1 {
		t.Fatalf("running = %+v, %v, want one", running, err)
	}
	done := succeed(runnerv1.OutcomeNoChange, "Done.")
	done.Triggers = []runnerv1.TriggerRequest{{Step: "deploy", Pipeline: "other"}}
	return db, e, job, done, running[0].RunID
}

func startsOne(t *testing.T, e *engine.Engine, started *[]record.Trigger) {
	t.Helper()
	deliverOutbox(t, e)
	if len(*started) != 1 || (*started)[0].Pipeline != "other" {
		t.Errorf("the run started %+v, want one job of the pipeline other", *started)
	}
}

func startsNoJob(t *testing.T, e *engine.Engine, job record.Job, started *[]record.Trigger, words ...string) {
	t.Helper()
	deliverOutbox(t, e)
	if len(*started) != 0 {
		t.Errorf("the run started %+v, want none", *started)
	}
	queueRuns(t, e)
	if run := assign(t, e); run != nil {
		t.Fatalf("the job tries again from %q", run.ResumeFromStep)
	}
	if got := reloaded(t, e, job); got.State != jobs.Failed {
		t.Fatalf("the job is %s, want it failed", got.State)
	}
	says(t, lastMessage(t, e, job.ID), words...)
}

func TestARunThatResumedAtAStepOfTheRepositoryStartsItsLinkedJobs(t *testing.T) {
	t.Run("the files are there", func(t *testing.T) {
		_, e, job, done, run := resumedAtPolish(t)
		started := recordTriggers(t, e)
		complete(t, e, run, done)
		startsOne(t, e, started)
		if got := state(t, e, job.ID); got != jobs.Done {
			t.Errorf("the job is %s, want it done", got)
		}
	})
	t.Run("the person changed the pipeline", func(t *testing.T) {
		_, e, _, done, run := resumedAtPolish(t)
		started := recordTriggers(t, e)
		changePerson(t, e, personWith(strings.Replace(triggerPipeline, "{name: publish", "{name: polish", 1)))
		complete(t, e, run, done)
		startsOne(t, e, started)
	})
	t.Run("the database does not answer", func(t *testing.T) {
		_, e, job, done, run := resumedAtPolish(t)
		started := recordTriggers(t, e)
		answers := e.Snapshots
		e.Snapshots = silent(t, e)
		if err := e.Complete(t.Context(), run, done); err == nil {
			t.Error("the report counts, and nobody could read the files of the job")
		}
		if got, err := e.Store.Run(t.Context(), run); err != nil || got.Status != runs.Running {
			t.Fatalf("the run is %s (%v), want it to go on until the runner reports again", got.Status, err)
		}
		e.Snapshots = answers
		complete(t, e, run, done)
		startsOne(t, e, started)
		if got := state(t, e, job.ID); got != jobs.Done {
			t.Errorf("the job is %s, want it done", got)
		}
	})
	for how := range losses {
		t.Run("the files are lost: "+how, func(t *testing.T) {
			db, e, job, done, run := resumedAtPolish(t)
			started := recordTriggers(t, e)
			lose(t, db, how, job.RepositoryFiles)
			complete(t, e, run, done)
			startsNoJob(t, e, job, started, "files", "repository")
		})
	}
	t.Run("the snapshot is gone and the files do not fit now", func(t *testing.T) {
		db, e, job, done, run := resumedAtPolish(t)
		started := recordTriggers(t, e)
		if _, err := databasetest.SQL(db).ExecContext(t.Context(), `DELETE FROM factory_snapshots WHERE hash<>?`, job.RepositoryFiles); err != nil {
			t.Fatal(err)
		}
		changePerson(t, e, personWith(strings.Replace(triggerPipeline, "{name: publish", "{name: polish", 1)))
		complete(t, e, run, done)
		startsNoJob(t, e, job, started, ".tsune/"+repositoryPipeline, "polish")
	})
}
