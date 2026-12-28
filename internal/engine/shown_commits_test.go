package engine_test

import (
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

func TestAnApprovalWithNoBaseBranchCountsOnlyIfTheGateShowsEachCommit(t *testing.T) {
	for name, test := range map[string]struct {
		baseRef, baseSHA, branch string
		counts                   bool
	}{
		"a base branch":                               {"origin/main", outside, "", true},
		"no base branch, and no other commits":        {"", "", "", true},
		"no base branch":                              {"", outside, "", false},
		"no other commits, and a branch on the forge": {"", "", foreign, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, job := jobWithGates(t, gated(bothGates))
			saved := &runnerv1.Checkpoint{FailedStep: "g1", HeadSHA: "head", BranchHead: "pushed", BaseRef: test.baseRef, BaseSHA: test.baseSHA}
			complete(t, e, startsAt(t, e, "").RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "g1", Checkpoint: saved})
			if test.branch != "" {
				branchAt(e, job, test.branch)
			}
			if !test.counts {
				if err := approvalOf(t, e, job); err == nil || !strings.Contains(err.Error(), "base branch") {
					t.Fatalf("err = %v, want it to ask for the base branch", err)
				}
				return
			}
			approve(t, e, job)
			startsAt(t, e, "build")
		})
	}
}

func TestARunBehindAGateDoesNotStartAfterItsBranchLeftTheForge(t *testing.T) {
	e, job, run := atBuild(t, gated(bothGates))
	failsAt(t, e, run, "build", withoutBase)
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "build"})
	queueRuns(t, e)
	if run := assign(t, e); run != nil {
		t.Fatalf("a run starts at %q", run.ResumeFromStep)
	}
	if said := lastMessage(t, e, job.ID); !strings.Contains(said, "base branch") {
		t.Fatalf("the job says %q, want it to ask for the base branch", said)
	}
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

const outside = "0a1b2c3d4e5f0a1b2c3d4e5f0a1b2c3d4e5f0a1b"

func withoutBase(c *runnerv1.Completion) { c.Checkpoint.BaseRef, c.Checkpoint.BaseSHA = "", outside }

func waitsWithoutBase(t *testing.T, e *engine.Engine, job record.Job, run *runnerv1.RunRequest, gate string) {
	t.Helper()
	head := "sha-" + run.RunID
	complete(t, e, run.RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: gate, Checkpoint: &runnerv1.Checkpoint{FailedStep: gate, HeadSHA: head, BaseSHA: outside}})
	branchAt(e, job, head)
}

func TestEachWayOutOfAnUnknownBaseBranchWorks(t *testing.T) {
	refused := func(t *testing.T, e *engine.Engine, job record.Job, way string) {
		t.Helper()
		if err := approvalOf(t, e, job); err == nil || !strings.Contains(err.Error(), "base branch") || !strings.Contains(err.Error(), way) {
			t.Fatalf("err = %v, want it to ask for the base branch and to name %q", err, way)
		}
	}
	goesOn := func(t *testing.T, e *engine.Engine, job record.Job, step string) {
		t.Helper()
		run := startsAt(t, e, step)
		waitsAt(t, e, run, "g1")
		branchAt(e, job, savedHead(t, e, job))
		approve(t, e, job)
		startsAt(t, e, "build")
	}
	t.Run("Send back", func(t *testing.T) {
		e, job := jobWithGates(t, gateShape{steps: bothGates, sendBack: map[string]string{"g1": "spec"}})
		waitsWithoutBase(t, e, job, startsAt(t, e, ""), "g1")
		refused(t, e, job, "send the job back")
		if err := sendBack(t, e, job); err != nil {
			t.Fatal(err)
		}
		goesOn(t, e, job, "spec")
	})
	t.Run("a new send_back_to", func(t *testing.T) {
		e, job := jobWithGates(t, gated(bothGates))
		waitsWithoutBase(t, e, job, startsAt(t, e, ""), "g1")
		refused(t, e, job, "set send_back_to")
		changePipeline(t, e, gateShape{steps: bothGates, sendBack: map[string]string{"g1": "spec"}})
		if err := sendBack(t, e, job); err != nil {
			t.Fatal(err)
		}
		goesOn(t, e, job, "spec")
	})
	t.Run("a job that names its base branch", func(t *testing.T) {
		e, _ := jobWithGates(t, gated(bothGates))
		job := newJob(t, e, record.NewJob{Title: "Release", BaseBranch: "release/1.2"})
		first, second := startsAt(t, e, ""), startsAt(t, e, "")
		for _, run := range []*runnerv1.RunRequest{first, second} {
			if run.JobID == job.ID {
				waitsWithoutBase(t, e, job, run, "g1")
			}
		}
		refused(t, e, job, "release/1.2")
	})
	t.Run("a denied gate", func(t *testing.T) {
		e, job := jobWithGates(t, gated(bothGates))
		waitsWithoutBase(t, e, job, startsAt(t, e, ""), "g1")
		refused(t, e, job, "deny the gate")
		signal(t, e, job, orchestrator.DenyGate{By: "alice"})
		signal(t, e, job, orchestrator.Rerun{By: "alice"})
		goesOn(t, e, job, "")
	})
	t.Run("Send back to a step behind a gate", func(t *testing.T) {
		e, job, run := atBuild(t, gateShape{steps: bothGates, sendBack: map[string]string{"g2": "build"}})
		waitsWithoutBase(t, e, job, run, "g2")
		refused(t, e, job, `"g1"`)
		if err := sendBack(t, e, job); err != nil {
			t.Fatal(err)
		}
		queueRuns(t, e)
		if run := assign(t, e); run != nil {
			t.Fatalf("a run starts at %q", run.ResumeFromStep)
		}
		if said := lastMessage(t, e, job.ID); !strings.Contains(said, "base branch") || !strings.Contains(said, `from step "g1"`) {
			t.Fatalf("the job says %q, want it to ask for the base branch and to name g1", said)
		}
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: answersOf(t, e, job).RerunFrom})
		goesOn(t, e, job, "g1")
	})
	t.Run("a rerun", func(t *testing.T) {
		e, job, run := atBuild(t, gated(bothGates))
		failsAt(t, e, run, "build", withoutBase)
		branchAt(e, job, "sha-"+run.RunID)
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "build"})
		queueRuns(t, e)
		if run := assign(t, e); run != nil {
			t.Fatalf("a run starts at %q", run.ResumeFromStep)
		}
		if said := lastMessage(t, e, job.ID); !strings.Contains(said, "base branch") {
			t.Fatalf("the job says %q, want it to ask for the base branch", said)
		}
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "g1"})
		goesOn(t, e, job, "g1")
	})
}
