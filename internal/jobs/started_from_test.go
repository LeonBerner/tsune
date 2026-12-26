package jobs

import (
	"fmt"
	"slices"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/runs"
)

func startedFromACheckpoint() Job {
	return Job{State: Working, ResumeFromStep: "implement", ResumeCheckpointRun: "run_1", UpdatedAt: t0}
}

func dropsEveryCheckpoint(effects []Effect) bool {
	return slices.Contains(effects, Effect(DropCheckpoints{}))
}

func TestAJobThatFailsNeverDropsEveryCheckpointAfterARunThatStartedFromOne(t *testing.T) {
	for name, ended := range map[string]RunEnded{
		"it failed":                 {Status: runs.Failed, Ending: Ending{Reason: "restore checkpoint: no space left on device"}},
		"it timed out":              {Status: runs.TimedOut},
		"Tsune refused it":          {Status: runs.Failed, Ending: Ending{Refused: "Tsune could not make a token."}},
		"its runner was lost":       {Status: runs.Interrupted},
		"it failed over its budget": {Status: runs.Failed, Ending: Ending{OverBudget: &runnerv1.OverBudget{}}},
	} {
		t.Run(name, func(t *testing.T) {
			ended.Run = "run_2"
			next, effects := decide(t, startedFromACheckpoint(), ended, now)
			if next.State != Failed {
				t.Fatalf("job = %s, want failed", next.State)
			}
			if dropsEveryCheckpoint(effects) {
				t.Fatalf("effects = %v, want the change that the run started from kept", effects)
			}
		})
	}
}

func TestAJobThatEndsDropsEveryCheckpoint(t *testing.T) {
	noChange := Ending{Report: &runnerv1.Report{Outcome: runnerv1.OutcomeNoChange, Summary: "Nothing to do."}}
	for _, event := range []Event{
		RunEnded{Run: "run_2", Status: runs.Succeeded, Ending: noChange},
		Cancel{By: "alice"},
	} {
		t.Run(fmt.Sprint(event), func(t *testing.T) {
			next, effects := decide(t, startedFromACheckpoint(), event, now)
			if next.State != Done && next.State != Cancelled {
				t.Fatalf("job = %s, want it ended", next.State)
			}
			if !dropsEveryCheckpoint(effects) {
				t.Fatalf("effects = %v, want every checkpoint dropped", effects)
			}
		})
	}
}
