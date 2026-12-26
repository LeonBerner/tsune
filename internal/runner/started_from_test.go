package runner

import (
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

func TestARunThatEndsBeforeItsFirstStepReportsNoChangeOfItsOwn(t *testing.T) {
	bare := seedRemote(t, "", "")
	repo := gateRepository{}
	first, _ := run(t, stepsRequest(repo.steps(bare, "echo x > x\n"+commitAll)...))
	if first.State != StateWaiting || first.Checkpoint == nil {
		t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
	}
	unreadable := *first.Checkpoint
	unreadable.Tree = ""
	for name, test := range map[string]struct {
		checkout   string
		checkpoint *runnerv1.Checkpoint
		failedStep string
		checkedOut string
	}{
		"the restore fails":  {"", &unreadable, "next", StateSucceeded},
		"the checkout fails": {"echo 'no space left on device' >&2; exit 1", first.Checkpoint, "checkout", StateFailed},
	} {
		t.Run(name, func(t *testing.T) {
			request := resumeAt(gateRepository{checkout: test.checkout}.steps(bare, "exit 99"), test.checkpoint)
			result, _ := run(t, request)
			if result.State != StateFailed || result.FailedStep != test.failedStep {
				t.Fatalf("the run = %s at %q %q, want it to fail at %q", result.State, result.FailedStep, result.Error, test.failedStep)
			}
			if result.Checkpoint != nil {
				t.Errorf("checkpoint = %+v, want none", result.Checkpoint)
			}
			if got := result.Stages[0].State; got != test.checkedOut {
				t.Errorf("checkout = %s, want %s", got, test.checkedOut)
			}
			for _, stage := range result.Stages[1:] {
				if stage.State != runnerv1.StageSkipped {
					t.Errorf("step %s = %s, want it skipped", stage.Name, stage.State)
				}
			}
		})
	}
}

func TestARunThatFailsAtItsFirstStepAfterAGateReportsItsOwnChange(t *testing.T) {
	bare := seedRemote(t, "", "")
	repo := gateRepository{}
	first, _ := run(t, stepsRequest(repo.steps(bare, "echo x > x\n"+commitAll)...))
	if first.State != StateWaiting {
		t.Fatalf("the run to the gate = %s %q", first.State, first.Error)
	}
	steps := repo.steps(bare, "exit 99")
	steps[3].Run = "echo y > y\nexit 1"
	result, _ := run(t, resumeAt(steps, first.Checkpoint))
	if result.State != StateFailed || result.Checkpoint == nil || result.Checkpoint.FailedStep != "next" {
		t.Fatalf("the run = %s %q with checkpoint %+v, want its own at next", result.State, result.Error, result.Checkpoint)
	}
}
