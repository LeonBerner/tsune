package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

func holdPushAt(t *testing.T, e *engine.Engine, step, finding string, saved bool) string {
	t.Helper()
	run := assignRun(t, e).RunID
	held := runnerv1.Completion{State: string(runs.Failed), FailedStep: step, PushHeld: &runnerv1.PushHeld{Findings: []string{finding}}}
	if saved {
		held.Checkpoint = &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "abc123"}
	}
	complete(t, e, run, held)
	return run
}

func TestAnAllowanceNamesTheFindingsAgainWhenThePushOfTheNextRunIsHeldMeanwhile(t *testing.T) {
	for name, saved := range map[string]bool{"the next run saved its change": true, "the next run saved nothing": false} {
		t.Run(name, func(t *testing.T) {
			e, job := twoGates(t)
			first := holdPushAt(t, e, "implement", "changes protected path go.mod", true)
			storeOf(e).SetClock(func() time.Time {
				storeOf(e).SetClock(time.Now)
				if _, err := e.Signal(t.Context(), job.ID, orchestrator.Rerun{By: "alice", FromStep: "implement"}); err != nil {
					t.Error(err)
				}
				holdPushAt(t, e, "implement", "changes protected path go.sum", saved)
				return time.Now()
			})
			_, err := personActions(e).Rerun(t.Context(), job.ID, "bob", "", record.Again{FromStep: "implement", AllowHeldPush: true, ReadRun: first})
			var refused *engine.RefusedError
			if !errors.As(err, &refused) || refused.Because != engine.StateForbids || !strings.Contains(err.Error(), "ran again since you read") {
				t.Errorf("err = %v, want it refused because the job ran again since the person read the findings", err)
			}
			if got := reloaded(t, e, job); got.State != jobs.Failed || got.PushHeld == nil || got.PushHeld.Findings[0] != "changes protected path go.sum" {
				t.Errorf("job = %s with held push %+v, want it failed with the push of the next run still held", got.State, got.PushHeld)
			}
		})
	}
}

func TestAnAllowanceThatTheStateForbidsSaysWhyAndIsNoWrongRequest(t *testing.T) {
	allow := func(e *engine.Engine, job record.Job, run string) error {
		_, err := personActions(e).Rerun(t.Context(), job.ID, "bob", "", record.Again{FromStep: "implement", AllowHeldPush: true, ReadRun: run})
		return err
	}
	for name, test := range map[string]struct {
		read func(t *testing.T, e *engine.Engine, job record.Job) (run string)
		want error
	}{
		"somebody else allowed the push": {func(t *testing.T, e *engine.Engine, job record.Job) string {
			run := holdPushAt(t, e, "implement", "changes protected path go.mod", true)
			if err := allow(e, job, run); err != nil {
				t.Fatal(err)
			}
			complete(t, e, assignRun(t, e).RunID, runnerv1.Completion{State: string(runs.Failed), FailedStep: "implement", Checkpoint: &runnerv1.Checkpoint{FailedStep: "implement", HeadSHA: "abc123"}})
			return run
		}, jobs.ErrNoHeldPush},
		"a plain rerun failed at an earlier step": {func(t *testing.T, e *engine.Engine, job record.Job) string {
			run := holdPushAt(t, e, "implement", "changes protected path go.mod", true)
			if _, err := personActions(e).Rerun(t.Context(), job.ID, "alice", "", record.Again{}); err != nil {
				t.Fatal(err)
			}
			complete(t, e, assignRun(t, e).RunID, runnerv1.Completion{State: string(runs.Failed), FailedStep: "spec", Checkpoint: &runnerv1.Checkpoint{FailedStep: "spec", HeadSHA: "abc123"}})
			return run
		}, jobs.ErrNoHeldPush},
		"the run saved nothing": {func(t *testing.T, e *engine.Engine, _ record.Job) string {
			return holdPushAt(t, e, "implement", "changes protected path go.mod", false)
		}, jobs.ErrNoCheckpoint},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := twoGates(t)
			run := test.read(t, e, job)
			before := reloaded(t, e, job)

			err := allow(e, job, run)

			var refused *engine.RefusedError
			if !errors.As(err, &refused) || refused.Because != engine.StateForbids || !errors.Is(err, test.want) {
				t.Errorf("err = %v, want the state of the job to forbid it because of %q", err, test.want)
			}
			if after := reloaded(t, e, job); after.State != jobs.Failed || !after.UpdatedAt.Equal(before.UpdatedAt) {
				t.Errorf("job = %s, changed at %s, want it as it was", after.State, after.UpdatedAt)
			}
		})
	}
}

func TestAPlainRerunWithNothingSavedIsStillAWrongRequest(t *testing.T) {
	e, job := twoGates(t)
	complete(t, e, assignRun(t, e).RunID, runnerv1.Completion{State: string(runs.Failed), FailedStep: "implement"})
	_, err := personActions(e).Rerun(t.Context(), job.ID, "bob", "", record.Again{FromStep: "implement"})
	if refused := (*engine.RefusedError)(nil); errors.As(err, &refused) || !errors.Is(err, jobs.ErrNoCheckpoint) {
		t.Errorf("err = %v, want %v as it is", err, jobs.ErrNoCheckpoint)
	}
}

func TestAnAllowanceAfterThePipelineChangedSaysWhatKeepsTheChange(t *testing.T) {
	for name, test := range map[string]struct{ now, says string }{
		"the step has a new name":    {"checkout spec build ship", `step "deploy" is not in pipeline "default".` + rerunKeeps("ship")},
		"a new gate before the step": {"checkout spec new? build deploy", changedAt("new", "new") + rerunKeeps("new")},
		"the pipeline is gone":       {"", `Put it back, and then run the job again from step "deploy"`},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := jobWithGates(t, gated("checkout spec build deploy"))
			run := holdPushAt(t, e, "deploy", "changes protected path go.mod", true)
			if test.now == "" {
				removePipeline(t, e)
			} else {
				changePipeline(t, e, gated(test.now))
			}

			_, err := personActions(e).Rerun(t.Context(), job.ID, "bob", "", record.Again{FromStep: "deploy", AllowHeldPush: true, ReadRun: run})

			var refused *engine.RefusedError
			if !errors.As(err, &refused) || refused.Because != engine.StateForbids || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(test.says)) {
				t.Errorf("err = %v, want the state of the job to forbid it, with %q", err, test.says)
			}
			if got := reloaded(t, e, job); got.State != jobs.Failed || got.PushHeld == nil {
				t.Errorf("the job is %s with held push %+v, want it as it was", got.State, got.PushHeld)
			}
		})
	}
}
