package jobs

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/LeonBerner/tsune/internal/runs"
)

func heldRun(run, step, finding string) RunEnded {
	return RunEnded{Run: run, Status: runs.Failed, Ending: Ending{PushHeld: &PushHeld{Step: step, Findings: []string{finding}}}}
}

func allowing(step, checkpointRun, readRun string) RunAgain {
	return RunAgain{By: "ana", Touch: TouchRerun, FromStep: step, CheckpointRun: checkpointRun, AllowHeldPush: true, ReadRun: readRun}
}

func heldTwice(t *testing.T, secondStep string) Job {
	t.Helper()
	job, _ := decide(t, Job{State: Working, UpdatedAt: t0}, heldRun("run_1", "publish", "changes protected path go.mod"), t0)
	job, _ = decide(t, job, RunAgain{By: "ben", Touch: TouchRerun, FromStep: "implement", CheckpointRun: "run_1"}, t0)
	job, _ = decide(t, job, heldRun("run_2", secondStep, "changes protected path .github/workflows/ci.yml"), t0)
	return job
}

func refusedUnchanged(t *testing.T, what string, job Job, event Event, want error) {
	t.Helper()
	next, effects, err := Decide(job, event, now)
	var illegal *IllegalError
	if !errors.As(err, &illegal) || !errors.Is(err, want) {
		t.Errorf("%s: err = %v, want %v", what, err, want)
	}
	if !reflect.DeepEqual(next, job) || effects != nil {
		t.Errorf("%s left the job %s with effects %v, want no change", what, next.State, effects)
	}
}

func TestAHeldPushNamesTheRunThatPushed(t *testing.T) {
	ended := heldRun("run_1", "publish", "changes protected path go.mod")
	job, _ := decide(t, Job{State: Working, UpdatedAt: t0}, ended, now)
	if want := (&PushHeld{Run: "run_1", Step: "publish", Findings: []string{"changes protected path go.mod"}}); !reflect.DeepEqual(job.PushHeld, want) {
		t.Errorf("held push = %+v, want %+v", job.PushHeld, want)
	}
	if !reflect.DeepEqual(ended, heldRun("run_1", "publish", "changes protected path go.mod")) {
		t.Errorf("the decision changed its event: held push = %+v", ended.PushHeld)
	}
	if got := heldTwice(t, "publish").PushHeld; got == nil || got.Run != "run_2" {
		t.Errorf("held push after the second run = %+v, want it to name run_2", got)
	}
}

func TestAPersonAllowsOnlyTheHeldPushOfTheRunWhoseFindingsTheyRead(t *testing.T) {
	for name, second := range map[string]string{"the same step": "publish", "a later step": "release"} {
		job := heldTwice(t, second)
		for _, read := range []string{"run_1", "run_of_another_job", "not an ID", " ", "run_2 ", "RUN_2"} {
			for _, step := range slices.Compact([]string{"publish", second}) {
				refusedUnchanged(t, "held again at "+name+", allowed from "+step+" by someone who read "+read, job, allowing(step, "run_2", read), ErrStale)
			}
		}
		allowed, _, err := Decide(job, allowing(second, "run_2", "run_2"), now)
		if err != nil || allowed.State != Working || allowed.PushAllowedBy != "ana" || !slices.Equal(allowed.PushAllowed, []string{"changes protected path .github/workflows/ci.yml"}) {
			t.Errorf("held again at %s, allowed by someone who read run_2 = %+v, %v, want the push of run_2 allowed", name, allowed, err)
		}
	}
}

func TestAnAllowanceFromAnOldPageSaysSoAlsoWhenTheChangeWasNotSaved(t *testing.T) {
	job := heldTwice(t, "publish")
	refusedUnchanged(t, "the page of run_1", job, allowing("publish", "", "run_1"), ErrStale)
	refusedUnchanged(t, "the page of run_2", job, allowing("publish", "", "run_2"), ErrNoCheckpoint)
	refusedUnchanged(t, "the page of run_2, from another step", job, allowing("test", "run_2", "run_2"), ErrNoHeldPush)
}

func TestAnAllowanceNeedsTheChangeOfTheRunWhosePushWasHeld(t *testing.T) {
	job := heldTwice(t, "publish")
	for _, step := range []string{"publish", "test"} {
		refusedUnchanged(t, "the change of run_1, from "+step, job, allowing(step, "run_1", "run_2"), ErrNoCheckpoint)
	}
	refusedUnchanged(t, "the change of run_1 and the page of run_1", job, allowing("publish", "run_1", "run_1"), ErrStale)
	again, _ := decide(t, job, RunAgain{By: "ana", Touch: TouchRerun, FromStep: "publish", CheckpointRun: "run_1"}, now)
	if again.ResumeCheckpointRun != "run_1" || again.PushAllowedBy != "" {
		t.Errorf("a plain rerun starts from the change of %q with the push allowed by %q, want run_1 and nobody", again.ResumeCheckpointRun, again.PushAllowedBy)
	}
}

func TestAnAllowanceThatNamesNoRunIsRefused(t *testing.T) {
	job := heldTwice(t, "publish")
	for _, checkpointRun := range []string{"run_2", ""} {
		for _, step := range []string{"publish", "test"} {
			refusedUnchanged(t, "no run, from "+step+" with the change of "+checkpointRun, job, allowing(step, checkpointRun, ""), ErrStale)
		}
	}
}

func TestNobodyAllowsAHeldPushThatNamesNoRun(t *testing.T) {
	job := Job{State: Failed, PushHeld: &PushHeld{Step: "publish", Findings: []string{"changes protected path go.mod"}}, UpdatedAt: t0}
	for _, read := range []string{"run_1", "", " "} {
		for _, checkpointRun := range []string{"run_1", ""} {
			for _, step := range []string{"publish", "test"} {
				refusedUnchanged(t, "read "+read+", from "+step+" with the change of "+checkpointRun, job, allowing(step, checkpointRun, read), ErrHeldPushNoRun)
			}
		}
	}

	again, _ := decide(t, job, RunAgain{By: "ana", Touch: TouchRerun, FromStep: "publish", CheckpointRun: "run_1"}, t0)
	held, _ := decide(t, again, heldRun("run_2", "publish", "changes protected path go.mod"), t0)
	allowed, _, err := Decide(held, allowing("publish", "run_2", "run_2"), now)
	if err != nil || allowed.PushAllowedBy != "ana" {
		t.Errorf("after the job ran again and the guard held its push: job = %+v, %v, want the push of run_2 allowed", allowed, err)
	}
}

func TestAnAllowanceSaysFirstThatTheJobWorksOrHoldsNoPushWhateverRunItNames(t *testing.T) {
	for _, read := range []string{"", "run_1", "run_2"} {
		for _, state := range []State{Working, Waiting} {
			refusedUnchanged(t, "a "+string(state)+" job by someone who read "+read, Job{State: state, UpdatedAt: t0}, allowing("publish", "run_1", read), ErrStillWorking)
		}
		for _, state := range []State{PRReady, Done, Failed, Cancelled} {
			refusedUnchanged(t, "a "+string(state)+" job by someone who read "+read, Job{State: state, UpdatedAt: t0}, allowing("publish", "run_1", read), ErrNoHeldPush)
		}
		busy := allowing("publish", "run_2", read)
		busy.Busy = true
		refusedUnchanged(t, "a job with a run that did not stop yet, by someone who read "+read, heldTwice(t, "publish"), busy, ErrStillWorking)
	}
}

func TestAPushThatNobodyHoldsIsNotReadOnceTheJobEnded(t *testing.T) {
	want := map[State]error{Working: nil, Waiting: nil, PRReady: ErrNoHeldPush, Done: ErrNoHeldPush, Failed: ErrNoHeldPush, Cancelled: ErrNoHeldPush}
	for _, state := range States {
		for _, read := range []string{"", "run_1"} {
			if err := (Job{State: state}).CheckPushRead(read); !errors.Is(err, want[state]) {
				t.Errorf("a %s job with no held push, read %q: err = %v, want %v", state, read, err, want[state])
			}
		}
		if err := (Job{State: state, PushHeld: &PushHeld{Run: "run_1", Step: "publish"}}).CheckPushRead("run_1"); err != nil {
			t.Errorf("a %s job whose held push the person read: err = %v, want none", state, err)
		}
	}
}

func TestTheAllowanceOfOneHeldPushDoesNotAllowTheNext(t *testing.T) {
	held, _ := decide(t, Job{State: Working, UpdatedAt: t0}, heldRun("run_1", "publish", "changes protected path go.mod"), t0)
	allow := allowing("publish", "run_1", "run_1")
	allowed, _ := decide(t, held, allow, t0)
	refusedUnchanged(t, "a second allowance while the allowed run works", allowed, allow, ErrStillWorking)

	failed, _ := decide(t, allowed, RunEnded{Run: "run_2", Status: runs.Failed, Ending: Ending{Reason: "exit 1"}}, t0)
	refusedUnchanged(t, "a second allowance after the allowed run failed", failed, allow, ErrNoHeldPush)

	again, _ := decide(t, allowed, heldRun("run_2", "publish", "changes protected path go.sum"), t0)
	if again.PushAllowedBy != "" || again.PushAllowed != nil {
		t.Errorf("after the guard held the next push, %q still allows %q", again.PushAllowedBy, again.PushAllowed)
	}
	refusedUnchanged(t, "a second allowance after the guard held the push of the allowed run", again, allow, ErrStale)
}
