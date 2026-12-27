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
