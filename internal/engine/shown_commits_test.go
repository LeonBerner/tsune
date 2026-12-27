package engine_test

import (
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

func TestAnApprovalCountsAfterTheBranchIsGoneFromTheForge(t *testing.T) {
	e, job := jobWithGates(t, gated(bothGates))
	saved := &runnerv1.Checkpoint{FailedStep: "g1", HeadSHA: "head", BranchHead: "pushed"}
	complete(t, e, startsAt(t, e, "").RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "g1", Checkpoint: saved})
	approve(t, e, job)
	startsAt(t, e, "build")
}

func TestARefusedRunNamesTheSameStepAsItsPageWhenItsGateIsGone(t *testing.T) {
	e, job, run := atBuild(t, gated("checkout spec g1? build"))
	failsAt(t, e, run, "build")
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "build"})
	queueRuns(t, e)
	branchAt(e, job, foreign)
	changePipeline(t, e, gated("checkout spec build"))
	if run := assign(t, e); run != nil {
		t.Fatalf("a run starts at %q", run.ResumeFromStep)
	}
	if got := answersOf(t, e, job).RerunFrom; got != "build" {
		t.Errorf("the job runs again from %q, want build", got)
	}
	if said := lastMessage(t, e, job.ID); !strings.Contains(said, `from step "build"`) {
		t.Errorf("the job says %q, want it to name build", said)
	}
}
