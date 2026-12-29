package jobstore

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

const (
	twoGates = "checkout spec g1? build g2? deploy"
	newGate  = "checkout spec new? g1? build g2? deploy"
)

func stepList(text string) []jobs.Step {
	var steps []jobs.Step
	for _, name := range strings.Fields(text) {
		plain, gate := strings.CutSuffix(name, "?")
		steps = append(steps, jobs.Step{Name: plain, Gate: gate})
	}
	return steps
}

func queueWith(t *testing.T, store *Store, jobID, steps string) record.Run {
	t.Helper()
	run, err := store.QueueRun(t.Context(), jobID, runnerv1.StepsHarness, nil, 0, stepList(steps), "")
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func claimNext(t *testing.T, store *Store, want string) record.Claim {
	t.Helper()
	claim, err := store.ClaimRun(t.Context(), "runner-1", []string{runnerv1.StepsHarness}, store.now().Add(time.Minute), nil, nil)
	if err != nil || claim == nil || claim.Run.ID != want {
		t.Fatalf("claim = %+v, %v, want run %s", claim, err, want)
	}
	return *claim
}

func endRun(t *testing.T, store *Store, completion record.Completion, ending jobs.Ending) record.Job {
	t.Helper()
	claimNext(t, store, completion.RunID)
	job, _, err := store.CompleteRun(t.Context(), completion, ending, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func failAt(t *testing.T, store *Store, run record.Run, step string) record.Job {
	t.Helper()
	return endRun(t, store, record.Completion{RunID: run.ID, Status: runs.Failed, FailedStep: step, Checkpoint: &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "abc123"}}, failedWith("step "+step+" failed").Ending)
}

func waitAt(t *testing.T, store *Store, run record.Run, gate string) record.Job {
	t.Helper()
	return endRun(t, store, record.Completion{RunID: run.ID, Status: runs.Waiting, Checkpoint: &runnerv1.Checkpoint{FailedStep: gate, HeadSHA: "abc123"}}, jobs.Ending{Gate: &jobs.Pause{Step: gate}})
}

func openPull(t *testing.T, store *Store, run record.Run) record.Job {
	t.Helper()
	return endRun(t, store, record.Completion{RunID: run.ID, Status: runs.Succeeded}, jobs.Ending{Report: &runnerv1.Report{Outcome: runnerv1.OutcomePRReady, Summary: "Opened it."}, PR: &jobs.PR{Number: 7}, MergeGateHead: "abc123"})
}

func refusedStart(t *testing.T, store *Store, jobID, steps string, want jobs.GateLeftOutError) {
	t.Helper()
	run, err := store.QueueRun(t.Context(), jobID, runnerv1.StepsHarness, nil, 0, stepList(steps), "")
	if left, ok := errors.AsType[*jobs.GateLeftOutError](err); !ok || *left != want {
		t.Fatalf("a run with %q = %+v, %v, want it refused with %+v", steps, run, err, want)
	}
	if queued, ok, err := store.QueuedRunOf(t.Context(), jobID); ok || err != nil {
		t.Fatalf("the job has the queued run %+v, %v, want none", queued, err)
	}
}

func TestARunKeepsTheStepsOfItsPipeline(t *testing.T) {
	store := openStore(t)
	job := createJob(t, store, "api:steps")
	want := stepList(twoGates)
	check := func(run record.Run) {
		t.Helper()
		all, err := store.RunsOf(t.Context(), job.ID)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := store.Run(t.Context(), run.ID)
		if err != nil {
			t.Fatal(err)
		}
		queued, _, err := store.QueuedRunOf(t.Context(), job.ID)
		if err != nil {
			t.Fatal(err)
		}
		inHistory := record.Run{}
		for _, one := range all {
			if one.ID == run.ID {
				inHistory = one
			}
		}
		for from, got := range map[string][]jobs.Step{"the new run": run.Steps, "its row": stored.Steps, "the history": inHistory.Steps, "the queue": queued.Steps} {
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s has steps %v, want %v", from, got, want)
			}
		}
	}
	work := queueWith(t, store, job.ID, twoGates)
	check(work)
	if merged := openPull(t, store, work); merged.MergeGateHead == "" {
		t.Fatalf("job = %+v, want a merge gate run next", merged)
	}
	judge := queueWith(t, store, job.ID, twoGates)
	if judge.Head == "" {
		t.Fatalf("run = %+v, want the merge gate run", judge)
	}
	check(judge)
	if claim := claimNext(t, store, judge.ID); !reflect.DeepEqual(claim.Run.Steps, want) {
		t.Errorf("the claim has steps %v, want %v", claim.Run.Steps, want)
	}
}

func TestARefusedStartChangesNothing(t *testing.T) {
	store, saved := openStoreWithFactory(t)
	job := createJob(t, store, "api:refused")
	failed := queueWith(t, store, job.ID, twoGates)
	failAt(t, store, failed, "build")
	if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "build"); err != nil {
		t.Fatal(err)
	}
	before, history := reload(t, store, job.ID), runsOf(t, store, job.ID)
	_, err := store.QueueRun(t.Context(), job.ID, runnerv1.StepsHarness, saved.ForRun("new-hash", []byte("body")), 0, stepList(newGate), "")
	left, ok := errors.AsType[*jobs.GateLeftOutError](err)
	if want := (jobs.GateLeftOutError{Kind: jobs.PipelineChanged, Gate: "new", Step: "new"}); !ok || *left != want {
		t.Fatalf("err = %v, want %+v", err, want)
	}
	if after := reload(t, store, job.ID); !reflect.DeepEqual(after, before) {
		t.Errorf("job = %+v, want it as before %+v", after, before)
	}
	if after := runsOf(t, store, job.ID); !reflect.DeepEqual(after, history) {
		t.Errorf("runs = %+v, want them as before %+v", after, history)
	}
	if id, checkpoint, err := store.LatestCheckpoint(t.Context(), job.ID); err != nil || id != failed.ID || checkpoint.FailedStep != "build" {
		t.Errorf("checkpoint = %s, %+v, %v, want the one of run %s", id, checkpoint, err, failed.ID)
	}
	if _, err := saved.Snapshot(t.Context(), "new-hash"); !errors.Is(err, factory.ErrNotFound) {
		t.Errorf("snapshot = %v, want none", err)
	}
	if run := queueWith(t, store, job.ID, twoGates); run.ResumeFromStep != "build" || run.CheckpointRunID != failed.ID {
		t.Errorf("run = %+v, want it at build with the saved change", run)
	}
}

func TestAStartIsJudgedByTheRunThatSavedItsChange(t *testing.T) {
	store, _ := openStoreWithFactory(t)
	job := createJob(t, store, "api:saved-by")
	saved := queueWith(t, store, job.ID, twoGates)
	failAt(t, store, saved, "build")
	if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "spec"); err != nil {
		t.Fatal(err)
	}
	later := queueWith(t, store, job.ID, newGate)
	endRun(t, store, record.Completion{RunID: later.ID, Status: runs.Failed, FailedStep: "spec"}, failedWith("step spec failed").Ending)
	if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "build"); err != nil {
		t.Fatal(err)
	}
	refusedStart(t, store, job.ID, newGate, jobs.GateLeftOutError{Kind: jobs.PipelineChanged, Gate: "new", Step: "new"})
	if run := queueWith(t, store, job.ID, twoGates); run.CheckpointRunID != saved.ID {
		t.Errorf("run = %+v, want the change of run %s", run, saved.ID)
	}
}

func runsOf(t *testing.T, store *Store, jobID string) []record.Run {
	t.Helper()
	all, err := store.RunsOf(t.Context(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestAnApprovalCountsOnlyUntilTheNextDecision(t *testing.T) {
	notApproved := jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: "g1"}
	for name, test := range map[string]struct {
		decide  func(t *testing.T, store *Store, jobID string) error
		refused bool
	}{
		"an approval": {func(t *testing.T, store *Store, jobID string) error {
			_, err := store.ApproveGate(t.Context(), jobID, jobs.GateApproved{By: "alice", NextStep: "build"})
			return err
		}, false},
		"a send back that starts before the gate": {func(t *testing.T, store *Store, jobID string) error {
			_, err := store.SendBackGate(t.Context(), jobID, jobs.GateSentBack{By: "alice", Message: "No.", ToStep: "spec"})
			return err
		}, false},
		"a send back is no approval": {func(t *testing.T, store *Store, jobID string) error {
			_, err := store.SendBackGate(t.Context(), jobID, jobs.GateSentBack{By: "alice", Message: "No.", ToStep: "build"})
			return err
		}, true},
		"an approval before a later decision": {func(t *testing.T, store *Store, jobID string) error {
			if _, err := store.ApproveGate(t.Context(), jobID, jobs.GateApproved{By: "alice", NextStep: "build"}); err != nil {
				return err
			}
			if err := store.CannotRun(t.Context(), reload(t, store, jobID), "Stopped."); err != nil {
				return err
			}
			_, err := store.RerunFromStep(t.Context(), jobID, "alice", "", "build")
			return err
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			job := createJob(t, store, "api:decision")
			waitAt(t, store, queueWith(t, store, job.ID, twoGates), "g1")
			if err := test.decide(t, store, job.ID); err != nil {
				t.Fatal(err)
			}
			if test.refused {
				refusedStart(t, store, job.ID, twoGates, notApproved)
				return
			}
			queueWith(t, store, job.ID, twoGates)
		})
	}
}

func TestAnApprovalCountsOnlyForTheRunThatPausedAtItsGate(t *testing.T) {
	store := openStore(t)
	job := createJob(t, store, "api:own-gate")
	waitAt(t, store, queueWith(t, store, job.ID, twoGates), "g1")
	if _, err := store.ApproveGate(t.Context(), job.ID, jobs.GateApproved{By: "alice", NextStep: "build"}); err != nil {
		t.Fatal(err)
	}
	limit := jobs.Ending{
		Retry:      jobs.RetryPolicies{jobs.UsageLimit: {Retries: 1, MaxWait: time.Hour}},
		UsageLimit: &jobs.Limit{ResetsAt: store.now()}, FailedStep: "deploy", Checkpoint: true,
	}
	run := queueWith(t, store, job.ID, twoGates)
	endRun(t, store, record.Completion{RunID: run.ID, Status: runs.Failed, FailedStep: "deploy", Checkpoint: &runnerv1.Checkpoint{FailedStep: "g2", HeadSHA: "abc123"}}, limit)
	store.SetClock(func() time.Time { return time.Now().Add(time.Hour) })
	refusedStart(t, store, job.ID, twoGates, jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: "g2"})
}

func TestAMergeGateRunNeedsTheGatesOfTheWorkRun(t *testing.T) {
	newOne := jobs.GateLeftOutError{Kind: jobs.PipelineChanged, Gate: "new", Step: "new"}
	t.Run("it follows the work run", func(t *testing.T) {
		store := openStore(t)
		job := createJob(t, store, "api:merge-gate")
		openPull(t, store, queueWith(t, store, job.ID, twoGates))
		refusedStart(t, store, job.ID, newGate, newOne)
		queueWith(t, store, job.ID, twoGates)
	})
	t.Run("the list of a lost merge gate run does not count", func(t *testing.T) {
		store := openStore(t)
		job := createJob(t, store, "api:lost-merge-gate")
		openPull(t, store, queueWith(t, store, job.ID, twoGates))
		lost := queueWith(t, store, job.ID, twoGates)
		if _, err := store.q().ExecContext(t.Context(), `UPDATE runs SET steps=? WHERE id=?`, `[{"name":"checkout"},{"name":"spec"},{"name":"new","gate":true},{"name":"g1","gate":true},{"name":"build"},{"name":"g2","gate":true},{"name":"deploy"}]`, lost.ID); err != nil {
			t.Fatal(err)
		}
		claimNext(t, store, lost.ID)
		completeRun(t, store, lost.ID, jobs.Working)
		if job := reload(t, store, job.ID); job.State != jobs.Working || job.MergeGateHead == "" {
			t.Fatalf("job = %+v, want it to need a merge gate run", job)
		}
		refusedStart(t, store, job.ID, newGate, newOne)
		queueWith(t, store, job.ID, twoGates)
	})
	t.Run("the work run has no list", func(t *testing.T) {
		store := openStore(t)
		job := createJob(t, store, "api:no-list")
		openPull(t, store, queueWith(t, store, job.ID, ""))
		refusedStart(t, store, job.ID, twoGates, jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: "g1"})
		queueWith(t, store, job.ID, "checkout spec deploy")
	})
	t.Run("the work run did not succeed", func(t *testing.T) {
		store := openStore(t)
		job := createJob(t, store, "api:failed-work-run")
		work := queueWith(t, store, job.ID, twoGates)
		openPull(t, store, work)
		if _, err := store.q().ExecContext(t.Context(), `UPDATE runs SET status=? WHERE id=?`, string(runs.Failed), work.ID); err != nil {
			t.Fatal(err)
		}
		refusedStart(t, store, job.ID, twoGates, jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: "g1"})
	})
	t.Run("the work run is gone", func(t *testing.T) {
		store := openStore(t)
		job := createJob(t, store, "api:no-work-run")
		work := queueWith(t, store, job.ID, twoGates)
		openPull(t, store, work)
		if _, err := store.q().ExecContext(t.Context(), `DELETE FROM runs WHERE id=?`, work.ID); err != nil {
			t.Fatal(err)
		}
		refusedStart(t, store, job.ID, twoGates, jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: "g1"})
	})
}

func TestARunWithNoStepsCoversNoGate(t *testing.T) {
	for name, test := range map[string]struct {
		steps, from string
		want        *jobs.GateLeftOutError
	}{
		"at the first gate":             {"", "g1", nil},
		"past a gate":                   {"", "build", &jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: "g1"}},
		"steps that nobody can read":    {"{", "build", nil},
		"steps that nobody can read, 2": {"{", "g1", nil},
	} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			job := createJob(t, store, "api:"+test.from)
			run := queueWith(t, store, job.ID, twoGates)
			failAt(t, store, run, "build")
			if _, err := store.q().ExecContext(t.Context(), `UPDATE runs SET steps=? WHERE id=?`, test.steps, run.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", test.from); err != nil {
				t.Fatal(err)
			}
			switch {
			case test.want != nil:
				refusedStart(t, store, job.ID, twoGates, *test.want)
			case test.steps == "":
				if again := queueWith(t, store, job.ID, twoGates); again.ResumeFromStep != test.from {
					t.Errorf("run = %+v, want it at %s", again, test.from)
				}
			default:
				_, err := store.QueueRun(t.Context(), job.ID, runnerv1.StepsHarness, nil, 0, stepList(twoGates), "")
				if _, left := errors.AsType[*jobs.GateLeftOutError](err); err == nil || left {
					t.Errorf("err = %v, want an error of the store", err)
				}
				var made int
				if err := store.q().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM runs WHERE job_id=?`, job.ID).Scan(&made); err != nil || made != 1 {
					t.Errorf("the job has %d runs, %v, want no new one", made, err)
				}
			}
		})
	}
}
