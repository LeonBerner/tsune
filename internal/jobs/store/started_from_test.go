package jobstore

import (
	"errors"
	"reflect"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

type startedFrom struct {
	store  *Store
	job    record.Job
	run    string
	saved  *runnerv1.Checkpoint
	resume string
}

func approvedChange(t *testing.T, store *Store) startedFrom {
	t.Helper()
	job := createJob(t, store, "api:started-from")
	_, run := pauseAtGate(t, store, job, jobs.Gate{Step: "approve", Message: "Build this?"}, nil, true)
	if _, err := store.ApproveGate(t.Context(), job.ID, jobs.GateApproved{By: "alice", NextStep: "implement"}); err != nil {
		t.Fatal(err)
	}
	return savedBy(t, store, job, run.ID, "implement")
}

func sentBackChange(t *testing.T, store *Store) startedFrom {
	t.Helper()
	job := createJob(t, store, "api:started-from")
	_, run := pauseAtGate(t, store, job, jobs.Gate{Step: "approve", Message: "Build this?"}, nil, true)
	if _, err := store.SendBackGate(t.Context(), job.ID, jobs.GateSentBack{By: "alice", Message: "Shorter.", ToStep: "spec"}); err != nil {
		t.Fatal(err)
	}
	return savedBy(t, store, job, run.ID, "spec")
}

func retriedChange(t *testing.T, store *Store) startedFrom {
	t.Helper()
	job := createJob(t, store, "api:started-from")
	run := claimRun(t, store, job).Run.ID
	fail(t, store, run, testCheckpoint("review"))
	if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "review"); err != nil {
		t.Fatal(err)
	}
	return savedBy(t, store, job, run, "review")
}

func savedBy(t *testing.T, store *Store, job record.Job, run, resume string) startedFrom {
	t.Helper()
	saved, err := store.RunCheckpoint(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}
	return startedFrom{store: store, job: job, run: run, saved: saved, resume: resume}
}

func fail(t *testing.T, store *Store, run string, own *runnerv1.Checkpoint) {
	t.Helper()
	if _, _, err := store.CompleteRun(t.Context(), record.Completion{RunID: run, Status: runs.Failed, Checkpoint: own}, jobs.Ending{Reason: "exit 1"}, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func (s startedFrom) start(t *testing.T) string {
	t.Helper()
	run := claimRun(t, s.store, s.job).Run
	if run.ResumeFromStep != s.resume || run.CheckpointRunID != s.run {
		t.Fatalf("the run starts at %q from %q, want %q from %q", run.ResumeFromStep, run.CheckpointRunID, s.resume, s.run)
	}
	return run.ID
}

func (s startedFrom) offered(t *testing.T) {
	t.Helper()
	job, err := s.store.Job(t.Context(), s.job.ID)
	if err != nil || job.State != jobs.Failed {
		t.Fatalf("job = (%s, %v), want failed", job.State, err)
	}
	if run, checkpoint, err := s.store.LatestCheckpoint(t.Context(), s.job.ID); err != nil || run != s.run || !reflect.DeepEqual(checkpoint, s.saved) {
		t.Fatalf("a person can go on from (%q, %+v, %v), want the change of %s", run, checkpoint, err, s.run)
	}
}

func (s *startedFrom) again(t *testing.T) {
	t.Helper()
	s.resume = s.saved.FailedStep
	if _, err := s.store.RerunFromStep(t.Context(), s.job.ID, "alice", "", s.resume); err != nil {
		t.Fatalf("a rerun from %s = %v", s.resume, err)
	}
}

func (s startedFrom) rows(t *testing.T) int {
	t.Helper()
	return checkpoints(t, s.store, `SELECT COUNT(*) FROM run_checkpoints WHERE run IN (SELECT id FROM runs WHERE job_id=?)`, s.job.ID)
}

func checkpoints(t *testing.T, store *Store, query, id string) int {
	t.Helper()
	var rows int
	if err := store.q().QueryRowContext(t.Context(), query, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func completing(status runs.State, step string, ending jobs.Ending, stages ...runnerv1.StageResult) func(*testing.T, *Store, string) {
	return func(t *testing.T, store *Store, run string) {
		t.Helper()
		if _, _, err := store.CompleteRun(t.Context(), record.Completion{RunID: run, Status: status, FailedStep: step, Stages: stages}, ending, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func losing(t *testing.T, store *Store, run string) {
	t.Helper()
	store.SetClock(func() time.Time { return time.Now().Add(time.Hour) })
	defer store.SetClock(time.Now)
	if _, _, err := store.ExpireLease(t.Context(), run, jobs.Ending{}); err != nil {
		t.Fatal(err)
	}
}

func TestARunThatEndsBeforeItsFirstStepLeavesTheChangeThatItStartedFrom(t *testing.T) {
	checkout := func(state string) runnerv1.StageResult {
		return runnerv1.StageResult{Name: "checkout", Kind: "step", State: state}
	}
	implement := runnerv1.StageResult{Name: "implement", Kind: "step", State: runnerv1.StageSkipped}
	for from, setup := range map[string]func(*testing.T, *Store) startedFrom{
		"an approval": approvedChange, "a send back": sentBackChange, "a retry": retriedChange,
	} {
		for name, end := range map[string]func(*testing.T, *Store, string){
			"the restore failed":       completing(runs.Failed, "implement", jobs.Ending{Reason: "restore checkpoint: no space left on device"}, checkout("succeeded"), implement),
			"no run folder":            completing(runs.Failed, "", jobs.Ending{Reason: "create run directory: no space left on device"}),
			"the checkout failed":      completing(runs.Failed, "checkout", jobs.Ending{Reason: "step checkout: exit 128"}, checkout("failed"), implement),
			"the checkout timed out":   completing(runs.TimedOut, "checkout", jobs.Ending{Reason: "step checkout: timed out"}, checkout("timed_out"), implement),
			"Tsune refused the run":    completing(runs.Failed, "", jobs.Ending{Refused: "Tsune could not make a token."}),
			"its runner was lost":      losing,
			"no runner took it at all": nil,
		} {
			t.Run(from+"/"+name, func(t *testing.T) {
				store := openStore(t)
				change := setup(t, store)
				if end != nil {
					end(t, store, change.start(t))
				} else {
					queued, err := store.QueueRun(t.Context(), change.job.ID, "claude", nil, time.Minute, resumeSteps(t, store, change.job.ID), "")
					if err != nil {
						t.Fatal(err)
					}
					if _, err := store.TimeOutQueue(t.Context(), queued.ID, time.Minute, "no runner was online", store.now().Add(time.Hour)); err != nil {
						t.Fatal(err)
					}
				}
				change.offered(t)
				change.again(t)
				change.start(t)
			})
		}
	}
}

func TestTheChangeOutlivesEveryRunThatEndsBeforeItsFirstStep(t *testing.T) {
	store := openStore(t)
	change := approvedChange(t, store)
	for range 3 {
		fail(t, store, change.start(t), nil)
		change.offered(t)
		if rows := change.rows(t); rows != 1 {
			t.Fatalf("the job keeps %d checkpoints, want 1", rows)
		}
		change.again(t)
	}
	change.start(t)
}

func TestARunThatDidAStepReplacesTheChangeThatItStartedFrom(t *testing.T) {
	store := openStore(t)
	change := approvedChange(t, store)
	own := testCheckpoint("implement")
	run := change.start(t)
	fail(t, store, run, own)
	if latest, checkpoint, err := store.LatestCheckpoint(t.Context(), change.job.ID); err != nil || latest != run || !reflect.DeepEqual(checkpoint, own) {
		t.Fatalf("latest = (%q, %+v, %v), want the change of %s", latest, checkpoint, err, run)
	}
	if rows := change.rows(t); rows != 1 {
		t.Fatalf("the job keeps %d checkpoints, want 1", rows)
	}
}

func TestTheNextRunStartsFromTheNewestChangeAndLeavesIt(t *testing.T) {
	store := openStore(t)
	change := approvedChange(t, store)
	run := change.start(t)
	fail(t, store, run, testCheckpoint("implement"))
	newer := savedBy(t, store, change.job, run, "implement")
	newer.again(t)
	fail(t, store, newer.start(t), nil)
	newer.offered(t)
	if rows := newer.rows(t); rows != 1 {
		t.Fatalf("the job keeps %d checkpoints, want 1", rows)
	}
}

func TestTheEndOfAJobDropsTheChangeThatAFailedRunLeft(t *testing.T) {
	done := jobs.Ending{Report: &runnerv1.Report{Outcome: runnerv1.OutcomeNoChange, Summary: "Nothing to do."}}
	for name, end := range map[string]func(*testing.T, *Store, startedFrom){
		"done": func(t *testing.T, store *Store, change startedFrom) {
			change.again(t)
			completing(runs.Succeeded, "", done)(t, store, change.start(t))
		},
		"cancelled": func(t *testing.T, store *Store, change startedFrom) {
			change.again(t)
			if _, err := store.Cancel(t.Context(), change.job.ID, "alice"); err != nil {
				t.Fatal(err)
			}
		},
		"deleted": func(t *testing.T, store *Store, change startedFrom) {
			if err := store.DeleteJob(t.Context(), change.job.ID); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			change := approvedChange(t, store)
			fail(t, store, change.start(t), nil)
			if rows := change.rows(t); rows != 1 {
				t.Fatalf("the failed job keeps %d checkpoints, want 1", rows)
			}
			end(t, store, change)
			if rows := checkpoints(t, store, `SELECT COUNT(*) FROM run_checkpoints WHERE run=?`, change.run); rows != 0 {
				t.Fatalf("the change of a job that is %s stays on disk", name)
			}
		})
	}
}

func TestRetentionCountsFromTheRunThatLeftTheChange(t *testing.T) {
	store := openStore(t)
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })
	change := approvedChange(t, store)
	now = now.Add(DefaultCheckpointRetention + time.Hour)
	run, err := store.QueueRun(t.Context(), change.job.ID, "claude", nil, 0, resumeSteps(t, store, change.job.ID), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimRun(t.Context(), "runner-1", []string{"claude"}, now.Add(time.Minute), nil, nil); err != nil {
		t.Fatal(err)
	}
	fail(t, store, run.ID, nil)

	now = now.Add(DefaultCheckpointRetention - time.Hour)
	if _, err := store.ApplyRetention(t.Context(), Retention{}); err != nil {
		t.Fatal(err)
	}
	change.offered(t)

	now = now.Add(2 * time.Hour)
	if _, err := store.ApplyRetention(t.Context(), Retention{}); err != nil {
		t.Fatal(err)
	}
	if rows := change.rows(t); rows != 0 {
		t.Fatalf("after its retention the job keeps %d checkpoints, want none", rows)
	}
}

func TestAGateThatSavedNoChangeNeverOffersAnEarlierOne(t *testing.T) {
	store := openStore(t)
	change := approvedChange(t, store)
	pauseAtGate(t, store, change.job, jobs.Gate{Step: "approve-prod", Message: "Deploy?"}, nil, false)
	if run, _, err := store.LatestCheckpoint(t.Context(), change.job.ID); !errors.Is(err, jobs.ErrNoCheckpoint) {
		t.Fatalf("the gate shows the change of %q (%v), want none", run, err)
	}
}

func TestAHeldPushNeverAllowsAnEarlierChange(t *testing.T) {
	store := openStore(t)
	change := retriedChange(t, store)
	held := jobs.Ending{Reason: "held", PushHeld: &jobs.PushHeld{Step: "review", Findings: []string{"changes protected path go.sum"}}}
	run := change.start(t)
	completing(runs.Failed, "review", held)(t, store, run)
	if got, err := store.RunAgain(t.Context(), change.job.ID, "alice", "", record.Again{FromStep: "review", AllowHeldPush: true, ReadRun: run}); !errors.Is(err, jobs.ErrNoCheckpoint) {
		t.Fatalf("the push is allowed from the change of %q (%v), want none", got.ResumeCheckpointRun, err)
	}
}
