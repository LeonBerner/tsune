package controlplane_test

import (
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/runs"
)

func TestAPersonRunsAnApprovedJobAgainAfterItsRestoreFailed(t *testing.T) {
	p := planetest.Start(t, planetest.Options{Factory: planetest.Pipelines(gated())})
	runner := p.NewRunner(t, "runner-1")
	id := waitsAtTheSpec(t, p, runner, planetest.NewJob("restore-failed"), "# Spec\n")
	if _, err := planetest.Call(t, p.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: id}); err != nil {
		t.Fatal(err)
	}
	run := runner.Next(t)
	runner.Complete(t, run.RunID, runnerv1.Completion{
		State: string(runs.Failed), FailedStep: run.ResumeFromStep, Error: "restore checkpoint: no space left on device",
	})

	page := p.WaitForState(t, id, tsunev1.JobState_JOB_STATE_FAILED)
	if len(page.Runs) != 2 || !page.Runs[0].HasCheckpoint || page.Runs[1].HasCheckpoint {
		t.Fatalf("runs = %v, want only the first to have a checkpoint", page.Runs)
	}
	if _, err := planetest.Call(t, p.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: id, FromStep: "approve-spec"}); err != nil {
		t.Fatalf("a rerun from the gate = %v", err)
	}
	again := runner.Next(t)
	if again.ResumeFromStep != "approve-spec" || again.Checkpoint == nil || string(again.Checkpoint.Patch) != "spec-patch" {
		t.Fatalf("the run goes on at %q with %+v, want the approved change", again.ResumeFromStep, again.Checkpoint)
	}
}
