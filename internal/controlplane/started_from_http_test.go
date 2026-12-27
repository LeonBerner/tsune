package controlplane_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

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

func TestNobodyAllowsAHeldPushWhoseChangeWasNotSaved(t *testing.T) {
	p := planetest.Start(t, planetest.Options{Factory: planetest.Steps(
		runnerv1.Step{Name: "checkout", Run: "true"}, runnerv1.Step{Name: "implement", Run: "true"}, runnerv1.Step{Name: "publish", Run: "true"},
	)})
	runner := p.NewRunner(t, "runner-1")
	rerun := func(request *tsunev1.RerunJobRequest) error {
		_, err := planetest.Call(t, p.Operator.Jobs.RerunJob, request)
		return err
	}
	held := func(finding string, saved *runnerv1.Checkpoint) (run string) {
		t.Helper()
		run = runner.Next(t).RunID
		runner.Complete(t, run, runnerv1.Completion{
			State: string(runs.Failed), Error: "step publish: exit 1", FailedStep: "publish", Checkpoint: saved,
			PushHeld: &runnerv1.PushHeld{Findings: []string{finding}},
		})
		return run
	}

	job := p.StartJob(t, planetest.NewJob("held-twice"))
	held("changes protected path go.mod", &runnerv1.Checkpoint{FailedStep: "publish", HeadSHA: "1111111", Patch: []byte("first")})
	if err := rerun(&tsunev1.RerunJobRequest{JobId: job.Id, FromStep: "implement"}); err != nil {
		t.Fatal(err)
	}
	second := held("changes protected path go.sum", nil)

	if err := rerun(&tsunev1.RerunJobRequest{JobId: job.Id, FromStep: "publish", AllowHeldPush: true, RunId: second}); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "no saved checkpoint") {
		t.Fatalf("allow the push of a change that was not saved: err = %v, want FAILED_PRECONDITION that names the checkpoint", err)
	}
	if page := p.Job(t, job.Id).Job; page.State != tsunev1.JobState_JOB_STATE_FAILED || page.HeldPush == nil {
		t.Fatalf("job = %v, want it failed with its held push", page)
	}
}
