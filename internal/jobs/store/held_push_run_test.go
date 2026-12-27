package jobstore

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/runs"
)

func holdPush(t *testing.T, store *Store, job record.Job, finding string, saved *runnerv1.Checkpoint) (record.Job, string) {
	t.Helper()
	run := claimRun(t, store, job).Run.ID
	ended := jobs.Ending{PushHeld: &jobs.PushHeld{Step: "publish", Findings: []string{finding}}}
	held, _, err := store.CompleteRun(t.Context(), record.Completion{RunID: run, Status: runs.Failed, FailedStep: "publish", Checkpoint: saved}, ended, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return held, run
}

func holdPushAgain(t *testing.T, store *Store, job record.Job, finding string, saved *runnerv1.Checkpoint) string {
	t.Helper()
	if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "implement"); err != nil {
		t.Fatal(err)
	}
	_, run := holdPush(t, store, job, finding, saved)
	return run
}

func allowPushOf(t *testing.T, store *Store, job, readRun string) (record.Job, error) {
	t.Helper()
	return store.RunAgain(t.Context(), job, "bob", "", record.Again{FromStep: "publish", AllowHeldPush: true, ReadRun: readRun})
}

func stillHolds(t *testing.T, store *Store, job, run, finding string) {
	t.Helper()
	want := &jobs.PushHeld{Run: run, Step: "publish", Findings: []string{finding}}
	if got := reload(t, store, job); got.State != jobs.Failed || !reflect.DeepEqual(got.PushHeld, want) || got.PushAllowedBy != "" {
		t.Errorf("job = %s with held push %+v, allowed by %q, want it failed with %+v, allowed by nobody", got.State, got.PushHeld, got.PushAllowedBy, want)
	}
}

func TestAJobKeepsTheRunOfItsHeldPushUntilSomebodyAllowsIt(t *testing.T) {
	store := openStore(t)
	ended, run := holdPush(t, store, createJob(t, store, "api:held-push"), "changes protected path go.mod", testCheckpoint("publish"))
	for from, job := range map[string]record.Job{"the end of the run": ended, "a new read": reload(t, store, ended.ID)} {
		if job.PushHeld == nil || job.PushHeld.Run != run {
			t.Errorf("%s gives held push %+v, want it to name run %s", from, job.PushHeld, run)
		}
	}
	if _, err := allowPushOf(t, store, ended.ID, run); err != nil {
		t.Fatalf("an allowance that names the run of the held push = %v", err)
	}
	got := reload(t, store, ended.ID)
	if got.State != jobs.Working || got.PushHeld != nil || got.PushAllowedBy != "bob" || got.ResumeCheckpointRun != run {
		t.Errorf("job = %s with held push %+v, allowed by %q from the change of %q, want the push of %s allowed by bob", got.State, got.PushHeld, got.PushAllowedBy, got.ResumeCheckpointRun, run)
	}
}

func TestTheStoreRefusesAnAllowanceFromThePageOfAnotherRun(t *testing.T) {
	for name, saved := range map[string]*runnerv1.Checkpoint{"the next run saved its change": testCheckpoint("publish"), "the next run saved nothing": nil} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			job, first := holdPush(t, store, createJob(t, store, "api:held-twice"), "changes protected path go.mod", testCheckpoint("publish"))
			second := holdPushAgain(t, store, job, "changes protected path go.sum", saved)
			_, other := holdPush(t, store, createJob(t, store, "api:other"), "changes protected path go.mod", testCheckpoint("publish"))
			before, err := store.Entries(t.Context(), job.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, read := range []string{first, other, "no-such-run", " ", "\x00", ""} {
				if _, err := allowPushOf(t, store, job.ID, read); !errors.Is(err, jobs.ErrStale) {
					t.Errorf("read run %q: err = %v, want %v", read, err, jobs.ErrStale)
				}
			}
			stillHolds(t, store, job.ID, second, "changes protected path go.sum")
			if after, err := store.Entries(t.Context(), job.ID); err != nil || len(after) != len(before) {
				t.Errorf("the log went from %d to %d entries, err = %v, want no new entry", len(before), len(after), err)
			}

			allowed, err := allowPushOf(t, store, job.ID, second)
			if saved == nil {
				if !errors.Is(err, jobs.ErrNoCheckpoint) {
					t.Errorf("read run %q, which saved nothing: err = %v, want %v", second, err, jobs.ErrNoCheckpoint)
				}
				return
			}
			if err != nil || allowed.ResumeCheckpointRun != second || !reflect.DeepEqual(allowed.PushAllowed, []string{"changes protected path go.sum"}) {
				t.Errorf("read run %q: the change of %q with %q, %v, want the push of that run allowed", second, allowed.ResumeCheckpointRun, allowed.PushAllowed, err)
			}
		})
	}
}

func TestTheStoreRefusesEveryAllowanceOfAHeldPushThatNamesNoRun(t *testing.T) {
	store := openStore(t)
	job, first := holdPush(t, store, createJob(t, store, "api:no-run"), "changes protected path go.mod", testCheckpoint("publish"))
	if _, err := store.q().ExecContext(t.Context(), `UPDATE jobs SET push_held=? WHERE id=?`, `{"step":"publish","findings":["changes protected path go.mod"]}`, job.ID); err != nil {
		t.Fatal(err)
	}
	for _, read := range []string{first, "", "no-such-run"} {
		if _, err := allowPushOf(t, store, job.ID, read); !errors.Is(err, jobs.ErrHeldPushNoRun) {
			t.Errorf("read run %q: err = %v, want %v", read, err, jobs.ErrHeldPushNoRun)
		}
	}
	stillHolds(t, store, job.ID, "", "changes protected path go.mod")

	if _, err := store.RerunFromStep(t.Context(), job.ID, "alice", "", "publish"); err != nil {
		t.Fatalf("a rerun from the step that held the push = %v", err)
	}
	_, second := holdPush(t, store, job, "changes protected path go.mod", testCheckpoint("publish"))
	if allowed, err := allowPushOf(t, store, job.ID, second); err != nil || allowed.PushAllowedBy != "bob" {
		t.Errorf("after the job ran again: allowed by %q, %v, want the push of run %s allowed by bob", allowed.PushAllowedBy, err, second)
	}
}

func TestAnAllowanceIsRefusedWhenThePushOfTheNextRunIsHeldJustBeforeIt(t *testing.T) {
	for name, saved := range map[string]*runnerv1.Checkpoint{"the next run saved its change": testCheckpoint("publish"), "the next run saved nothing": nil} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			job, first := holdPush(t, store, createJob(t, store, "api:in-between"), "changes protected path go.mod", testCheckpoint("publish"))
			var second string
			store.SetClock(func() time.Time {
				store.SetClock(time.Now)
				second = holdPushAgain(t, store, job, "changes protected path go.sum", saved)
				return time.Now()
			})
			if _, err := allowPushOf(t, store, job.ID, first); !errors.Is(err, jobs.ErrStale) {
				t.Errorf("err = %v, want %v", err, jobs.ErrStale)
			}
			stillHolds(t, store, job.ID, second, "changes protected path go.sum")
		})
	}
}

func TestOnlyOneOfTheAllowancesAtTheSameMomentCounts(t *testing.T) {
	store := openStore(t)
	const people = 8
	job, run := holdPush(t, store, createJob(t, store, "api:at-once"), "changes protected path go.mod", testCheckpoint("publish"))
	errs := make([]error, people)
	start := make(chan struct{})
	var asked sync.WaitGroup
	for i := range people {
		asked.Go(func() {
			<-start
			_, errs[i] = allowPushOf(t, store, job.ID, run)
		})
	}
	close(start)
	asked.Wait()
	counted := 0
	for _, err := range errs {
		switch {
		case err == nil:
			counted++
		case !errors.Is(err, jobs.ErrStillWorking):
			t.Errorf("err = %v, want %v", err, jobs.ErrStillWorking)
		}
	}
	if counted != 1 {
		t.Errorf("%d allowances counted, want 1", counted)
	}
}
