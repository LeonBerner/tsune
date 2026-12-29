package engine_test

import (
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/engine/enginetest"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/factory/live/livetest"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	jobstore "github.com/LeonBerner/tsune/internal/jobs/store"
	"github.com/LeonBerner/tsune/internal/orchestrator"
)

const noJudge = " Nothing judged the pull request. Run the job again, or merge the pull request on the forge."

func inTheQueue(step string) string {
	return `The pipeline changed at step "` + step + `" while the run was in the queue.`
}

func claims(t *testing.T, e *engine.Engine, from string) *runnerv1.RunRequest {
	t.Helper()
	run := assign(t, e)
	if run == nil {
		t.Fatal("a runner was given no run")
	}
	if run.ResumeFromStep != from {
		t.Fatalf("the run starts at %q, want %q", run.ResumeFromStep, from)
	}
	return run
}

func refusedAtTheClaim(t *testing.T, e *engine.Engine, job record.Job, text string) {
	t.Helper()
	if run, queued, err := storeOf(e).QueuedRunOf(t.Context(), job.ID); err != nil || !queued {
		t.Fatalf("run = %+v, %v, want one in the queue", run, err)
	}
	if run := assign(t, e); run != nil {
		t.Fatalf("a run starts at %q of %s, want none", run.ResumeFromStep, stepList(run))
	}
	if got := reloaded(t, e, job); got.State != jobs.Failed {
		t.Fatalf("the job is %s, want it failed", got.State)
	}
	if got := lastMessage(t, e, job.ID); got != text {
		t.Fatalf("the job says %q, want %q", got, text)
	}
	staysStopped(t, e, job)
}

func toJudge(t *testing.T, db *database.DB, p gateShape) (*engine.Engine, record.Job, *forgetest.Pull) {
	t.Helper()
	p.merge = true
	e := gatesOn(t, db, p)
	pull := judgedPull(e)
	job := newJob(t, e, record.NewJob{})
	run := startsAt(t, e, "")
	for _, step := range run.Steps {
		if step.Gate != nil {
			waitsAt(t, e, run, step.Name)
			approve(t, e, job)
			run = startsAt(t, e, run.Steps[stepOf(run, step.Name)+1].Name)
		}
	}
	branchAt(e, job, pull.PR.HeadSHA)
	completion := succeed(runnerv1.OutcomeNoChange, "Opened a pull request.")
	completion.Change = changeEndedAt(t, pull.PR.HeadSHA)
	complete(t, e, run.RunID, completion)
	if got := reloaded(t, e, job); got.State != jobs.Working || got.MergeGateHead == "" {
		t.Fatalf("job = %+v, want it to need a merge gate run", got)
	}
	return e, job, pull
}

func pullStaysOpen(t *testing.T, e *engine.Engine, job record.Job, pull *forgetest.Pull) {
	t.Helper()
	if got := reloaded(t, e, job); !got.HasOpenPR() {
		t.Errorf("job = %+v, want its pull request open", got)
	}
	if pull.PR.State != forge.PROpen || len(pull.Merged) != 0 {
		t.Errorf("pull request = %+v, want it open", pull)
	}
}

func TestAMergeGateRunNeedsEachGateOfNow(t *testing.T) {
	for name, test := range map[string]struct{ now, text string }{
		"no change":                {bothGates, ""},
		"a new last step":          {bothGates + " tell", ""},
		"the last step is gone":    {"checkout spec g1? build g2? ship", ""},
		"a new gate":               {newGate, changedAt("new", "new") + noJudge},
		"a new step before a gate": {"checkout spec draft g1? build g2? deploy", changedAt("draft", "g1") + noJudge},
	} {
		t.Run(name, func(t *testing.T) {
			e, job, pull := toJudge(t, databasetest.OpenSQLite(t), gated(bothGates))
			changePipeline(t, e, gateShape{steps: test.now, merge: true})
			if test.text == "" {
				if run := startsAt(t, e, ""); run.HeadSHA != "sha1" {
					t.Fatalf("run = %+v, want the merge gate run", run)
				}
				return
			}
			stopsWith(t, e, job, test.text)
			pullStaysOpen(t, e, job, pull)
			staysStopped(t, e, job)
		})
	}
}

func TestAMergeGateRunThatWasLostRunsAgain(t *testing.T) {
	e, job, pull := toJudge(t, databasetest.OpenSQLite(t), gated(bothGates))
	loseRunner(t, e, startsAt(t, e, ""))
	run := startsAt(t, e, "")
	if run.HeadSHA != "sha1" {
		t.Fatalf("run = %+v, want the merge gate run again", run)
	}
	loseRunner(t, e, run)
	changePipeline(t, e, gateShape{steps: newGate, merge: true})
	later(e, time.Hour)
	stopsWith(t, e, job, changedAt("new", "new")+noJudge)
	pullStaysOpen(t, e, job, pull)
}

func TestAClaimNeedsEachGateOfNow(t *testing.T) {
	const (
		later     = "checkout spec g1? build new? g2? deploy"
		renamed   = "checkout spec g1? compile g2? deploy"
		lastStep  = "checkout spec g1? build g2? deploy tell"
		noGates   = "checkout spec build deploy"
		plainStep = "checkout spec g1? build g2? ship"
	)
	shape := gated(bothGates)
	for name, test := range map[string]struct{ now, step, from string }{
		"no change":             {bothGates, "", ""},
		"a new last step":       {lastStep, "", ""},
		"another last step":     {plainStep, "", ""},
		"no gates":              {noGates, "", ""},
		"a new gate":            {newGate, "new", "new"},
		"a new gate further on": {later, "new", "g1"},
		"a step has a new name": {renamed, "compile", "g1"},
		"the pipeline is gone":  {"", "", ""},
	} {
		change := func(t *testing.T, e *engine.Engine, merge bool) {
			t.Helper()
			if test.now == "" {
				removePipeline(t, e)
				return
			}
			changePipeline(t, e, gateShape{steps: test.now, merge: merge})
		}
		t.Run(name+", at the first step", func(t *testing.T) {
			e, job := jobWithGates(t, shape)
			queueRuns(t, e)
			change(t, e, false)
			if test.step != "" {
				refusedAtTheClaim(t, e, job, inTheQueue(test.step)+" Run the job again.")
				return
			}
			if run := claims(t, e, ""); stepList(run) != "checkout spec g1 build g2 deploy" {
				t.Errorf("the run has %s, want the steps that it was queued with", stepList(run))
			}
		})
		t.Run(name+", at a later step", func(t *testing.T) {
			e, job := waitingAt(t, shape, "g1")
			saved, _ := savedChange(t, e, job)
			approve(t, e, job)
			queueRuns(t, e)
			change(t, e, false)
			if test.step == "" {
				claims(t, e, "build")
				return
			}
			refusedAtTheClaim(t, e, job, inTheQueue(test.step)+rerunKeeps(test.from))
			if id, _ := savedChange(t, e, job); id != saved {
				t.Errorf("the saved change is the one of run %s, want %s", id, saved)
			}
			signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: test.from})
			startsAt(t, e, test.from)
		})
		t.Run(name+", for a merge gate run", func(t *testing.T) {
			e, job, pull := toJudge(t, databasetest.OpenSQLite(t), shape)
			queueRuns(t, e)
			change(t, e, true)
			if test.step == "" {
				if run := claims(t, e, ""); run.HeadSHA != "sha1" {
					t.Errorf("run = %+v, want the merge gate run", run)
				}
				return
			}
			refusedAtTheClaim(t, e, job, inTheQueue(test.step)+noJudge)
			pullStaysOpen(t, e, job, pull)
		})
	}
}

func TestAClaimLetsANewCommandPass(t *testing.T) {
	db := databasetest.OpenSQLite(t)
	e := gatesOn(t, db, gated(bothGates))
	newJob(t, e, record.NewJob{})
	queueRuns(t, e)
	reload(e, loadSources(t, sourcesWith(strings.Replace(gated(bothGates).yaml(), "run: build.sh", "run: make", 1), "rules")), time.Hour, "bot-one")
	if run := claims(t, e, ""); run.Steps[stepOf(run, "build")].Run != "build.sh" {
		t.Errorf("run = %+v, want the command that it was queued with", run.Steps)
	}
}

func TestALostSnapshotNeedsTheSameSteps(t *testing.T) {
	const renamed = "checkout spec g1? build g2? ship"
	for name, test := range map[string]struct{ now, step string }{
		"the same steps":     {bothGates, ""},
		"another last step":  {renamed, "ship"},
		"a shorter pipeline": {"checkout spec g1? build", "g2"},
		"a longer pipeline":  {bothGates + " tell", "tell"},
		"a new gate":         {newGate, "new"},
	} {
		lose := func(t *testing.T, db *database.DB, e *engine.Engine, merge bool) *engine.Engine {
			t.Helper()
			if _, err := databasetest.SQL(db).ExecContext(t.Context(), `DELETE FROM factory_snapshots WHERE hash NOT IN (SELECT repository_files FROM jobs)`); err != nil {
				t.Fatal(err)
			}
			other := restartedOn(t, e, gateShape{steps: test.now, merge: merge, retries: 1}.load(t), time.Hour, "bot-one")
			other.NotifyWebhook = e.NotifyWebhook
			return other
		}
		t.Run(name+", at the first step", func(t *testing.T) {
			db := databasetest.OpenSQLite(t)
			e := gatesOn(t, db, gated(bothGates))
			job := newJob(t, e, record.NewJob{})
			queueRuns(t, e)
			e = lose(t, db, e, false)
			if test.step == "" {
				claims(t, e, "")
				return
			}
			refusedAtTheClaim(t, e, job, inTheQueue(test.step)+" Run the job again.")
		})
		t.Run(name+", at a later step", func(t *testing.T) {
			db := databasetest.OpenSQLite(t)
			e, job := waitingOn(t, db, gated(bothGates), "g1")
			approve(t, e, job)
			queueRuns(t, e)
			e = lose(t, db, e, false)
			if test.step == "" {
				claims(t, e, "build")
				return
			}
			from := "g1"
			if test.step == "new" {
				from = "new"
			}
			refusedAtTheClaim(t, e, job, inTheQueue(test.step)+rerunKeeps(from))
		})
		t.Run(name+", for a merge gate run", func(t *testing.T) {
			db := databasetest.OpenSQLite(t)
			e, job, pull := toJudge(t, db, gated(bothGates))
			queueRuns(t, e)
			e = lose(t, db, e, true)
			if test.step == "" {
				claims(t, e, "")
				return
			}
			refusedAtTheClaim(t, e, job, inTheQueue(test.step)+noJudge)
			pullStaysOpen(t, e, job, pull)
		})
	}
}

func TestALostSnapshotNamesNoStepAfterTheOneThatFailed(t *testing.T) {
	db := databasetest.OpenSQLite(t)
	e := gatesOn(t, db, gated(bothGates))
	job := newJob(t, e, record.NewJob{})
	failsAt(t, e, startsAt(t, e, ""), "spec")
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "spec"})
	queueRuns(t, e)
	if _, err := databasetest.SQL(db).ExecContext(t.Context(), `DELETE FROM factory_snapshots`); err != nil {
		t.Fatal(err)
	}
	other := restartedOn(t, e, gated("spec checkout build deploy").load(t), time.Hour, "bot-one")
	run := assign(t, other)
	want := inTheQueue("spec") + " Run the job again from its first step, without its saved change."
	if got := lastMessage(t, other, job.ID); run != nil || got != want {
		t.Errorf("run = %+v and the job says %q, want no run and %q", run, got, want)
	}
}

func TestALostSnapshotOfARunWithNoStepsNeedsAPipelineWithNoGate(t *testing.T) {
	for name, test := range map[string]struct {
		now  string
		runs bool
	}{
		"a pipeline with a gate":  {bothGates, false},
		"a pipeline with no gate": {"checkout spec deploy", true},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := jobWithGates(t, gated(test.now))
			if _, err := e.Store.QueueRun(t.Context(), job.ID, runnerv1.StepsHarness, nil, 0, nil, ""); err != nil {
				t.Fatal(err)
			}
			if run := assign(t, e); (run != nil) != test.runs {
				t.Fatalf("run = %+v, want it to start: %v", run, test.runs)
			}
			if got := reloaded(t, e, job).State; (got == jobs.Working) != test.runs {
				t.Fatalf("the job is %s", got)
			}
		})
	}
}

func TestAnEngineWithNoSnapshotsRunsAJobThroughItsGates(t *testing.T) {
	store := jobstore.New(databasetest.OpenSQLite(t))
	e := enginetest.New(t, engine.Options{Store: store, Live: livetest.New(live.Settings{Factory: gated(bothGates).load(t), RunTimeout: time.Hour, Handle: "bot-one"})})
	job := newJob(t, e, record.NewJob{})
	waitsAt(t, e, startsAt(t, e, ""), "g1")
	approve(t, e, job)
	waitsAt(t, e, startsAt(t, e, "build"), "g2")
	approve(t, e, job)
	startsAt(t, e, "deploy")
}

func TestAnEvalJobUsesTheGatesOfItsCandidate(t *testing.T) {
	made := func(t *testing.T) (*engine.Engine, record.Job) {
		t.Helper()
		e := gatesOn(t, databasetest.OpenSQLite(t), gated("checkout spec g1? build deploy"))
		candidate, err := e.Candidate(sourcesWith(gateShape{steps: bothGates, sendBack: map[string]string{"g1": "spec"}}.yaml(), "rules"))
		if err != nil {
			t.Fatal(err)
		}
		return e, newEvalJob(t, e, candidate.Snapshot)
	}
	t.Run("it stops at both", func(t *testing.T) {
		e, job := made(t)
		waitsAt(t, e, startsAt(t, e, ""), "g1")
		answersAre(t, e, job, engine.Answers{SendBackTo: "spec"})
		approve(t, e, job)
		waitsAt(t, e, startsAt(t, e, "build"), "g2")
		approve(t, e, job)
		startsAt(t, e, "deploy")
	})
	t.Run("two gates in a row", func(t *testing.T) {
		e := gatesOn(t, databasetest.OpenSQLite(t), gated("checkout spec g1? deploy"))
		candidate, err := e.Candidate(sourcesWith(gated("checkout spec g1? g2? deploy").yaml(), "rules"))
		if err != nil {
			t.Fatal(err)
		}
		job := newEvalJob(t, e, candidate.Snapshot)
		waitsAt(t, e, startsAt(t, e, ""), "g1")
		approve(t, e, job)
		startsAt(t, e, "g2")
	})
	t.Run("a change of the live pipeline does not count", func(t *testing.T) {
		e, job := made(t)
		waitsAt(t, e, startsAt(t, e, ""), "g1")
		changePipeline(t, e, gated(newGate))
		answersAre(t, e, job, engine.Answers{SendBackTo: "spec"})
		approve(t, e, job)
		queueRuns(t, e)
		changePipeline(t, e, gated("checkout other? deploy"))
		failsAt(t, e, claims(t, e, "build"), "build")
		answersAre(t, e, job, engine.Answers{RerunSteps: []string{"spec", "g1", "build"}})
		rerunRefusals(t, e, job, "g2", "deploy")
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "build"})
		startsAt(t, e, "build")
	})
	t.Run("the candidate is gone", func(t *testing.T) {
		db := databasetest.OpenSQLite(t)
		e := gatesOn(t, db, gated(bothGates))
		candidate, err := e.Candidate(sourcesWith(gated(newGate).yaml(), "rules"))
		if err != nil {
			t.Fatal(err)
		}
		job := newEvalJob(t, e, candidate.Snapshot)
		waitsAt(t, e, startsAt(t, e, ""), "new")
		if _, err := databasetest.SQL(db).ExecContext(t.Context(), `DELETE FROM factory_snapshots`); err != nil {
			t.Fatal(err)
		}
		e = restartedOn(t, e, gated(bothGates).load(t), time.Hour, "bot-one")
		answers := answersOf(t, e, job)
		if !strings.HasPrefix(answers.ApprovalRefused, "This eval job cannot run its candidate factory") || answers.SendBackTo != "" || len(answers.RerunSteps) != 0 {
			t.Errorf("answers = %+v, want only that the candidate is lost", answers)
		}
		_, err = e.Signal(t.Context(), job.ID, orchestrator.ApproveGate{By: "alice"})
		refusesWith(t, err, small(answers.ApprovalRefused))
		if err := sendBack(t, e, job); err == nil {
			t.Error("the job goes back, but nobody can read its candidate")
		}
	})
	t.Run("the candidate cannot be read now", func(t *testing.T) {
		db := databasetest.OpenSQLite(t)
		e := gatesOn(t, db, gated(bothGates))
		candidate, err := e.Candidate(sourcesWith(gated(newGate).yaml(), "rules"))
		if err != nil {
			t.Fatal(err)
		}
		job := newEvalJob(t, e, candidate.Snapshot)
		waitsAt(t, e, startsAt(t, e, ""), "new")
		if _, err := db.Pool().ExecContext(t.Context(), `ALTER TABLE factory_snapshots RENAME TO factory_snapshots_away`); err != nil {
			t.Fatal(err)
		}
		e = restartedOn(t, e, gated(bothGates).load(t), time.Hour, "bot-one")
		answersAre(t, e, job, engine.Answers{ApprovalRefused: "Tsune cannot read the candidate factory of this eval job now. Try again."})
		if _, err := db.Pool().ExecContext(t.Context(), `ALTER TABLE factory_snapshots_away RENAME TO factory_snapshots`); err != nil {
			t.Fatal(err)
		}
		answersAre(t, e, job, engine.Answers{})
		approve(t, e, job)
	})
}

func TestAClaimOfARunWithNoStepsSaysWhatToDo(t *testing.T) {
	db := databasetest.OpenSQLite(t)
	e := gatesOn(t, db, gated(bothGates))
	job := newJob(t, e, record.NewJob{})
	queueRuns(t, e)
	if _, err := databasetest.SQL(db).ExecContext(t.Context(), `UPDATE runs SET steps=''`); err != nil {
		t.Fatal(err)
	}
	refusedAtTheClaim(t, e, job, `Nobody approved gate "g1" for this change. Run the job again.`)
	signal(t, e, job, orchestrator.Rerun{By: "alice"})
	startsAt(t, e, "")
}

type onWrite func()

func (f onWrite) Write(line []byte) (int, error) {
	f()
	return len(line), nil
}

func TestAReloadDuringAClaimDoesNotHideTheStepsThatTheRunnerGets(t *testing.T) {
	db := databasetest.OpenSQLite(t)
	e := gatesOn(t, db, gated(bothGates))
	job := newJob(t, e, record.NewJob{})
	queueRuns(t, e)
	if _, err := databasetest.SQL(db).ExecContext(t.Context(), `DELETE FROM factory_snapshots`); err != nil {
		t.Fatal(err)
	}
	other := restartedOn(t, e, gated(newGate).load(t), time.Hour, "bot-one")
	other.NotifyWebhook = e.NotifyWebhook
	other.Log = onWrite(func() { changePipeline(t, other, gated(bothGates)) })
	refusedAtTheClaim(t, other, job, inTheQueue("new")+" Run the job again.")
}
