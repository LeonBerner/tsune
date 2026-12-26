package engine_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
)

func changeAt(step string) *runnerv1.Checkpoint {
	return &runnerv1.Checkpoint{
		FailedStep: step, HeadSHA: "abc123", BaseRef: "origin/main", BaseSHA: "000base", Tree: "def456",
		Patch: []byte("the work"), ControlFiles: map[string]string{"spec.md": "# Spec\n"},
	}
}

func signal(t *testing.T, e *engine.Engine, job record.Job, signal orchestrator.Signal) {
	t.Helper()
	if _, err := e.Signal(t.Context(), job.ID, signal); err != nil {
		t.Fatalf("%T: %v", signal, err)
	}
}

var goesOnFrom = map[string]func(*testing.T, *engine.Engine, record.Job) *runnerv1.Checkpoint{
	"an approval": func(t *testing.T, e *engine.Engine, job record.Job) *runnerv1.Checkpoint {
		saved := changeAt("approve-spec")
		complete(t, e, assignRun(t, e).RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "approve-spec", Checkpoint: saved})
		signal(t, e, job, orchestrator.ApproveGate{By: "alice"})
		return saved
	},
	"a send back": func(t *testing.T, e *engine.Engine, job record.Job) *runnerv1.Checkpoint {
		saved := changeAt("approve-spec")
		complete(t, e, assignRun(t, e).RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "approve-spec", Checkpoint: saved})
		signal(t, e, job, orchestrator.SendBackGate{By: "alice", Message: "Shorter."})
		return saved
	},
	"a retry": func(t *testing.T, e *engine.Engine, job record.Job) *runnerv1.Checkpoint {
		saved := changeAt("spec")
		complete(t, e, assignRun(t, e).RunID, runnerv1.Completion{State: string(runs.Failed), Checkpoint: saved})
		signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: "spec"})
		return saved
	},
}

func goesOnWith(t *testing.T, e *engine.Engine, job record.Job, saved *runnerv1.Checkpoint) *runnerv1.RunRequest {
	t.Helper()
	if got := state(t, e, job.ID); got != jobs.Failed {
		t.Fatalf("job = %s, want failed", got)
	}
	signal(t, e, job, orchestrator.Rerun{By: "alice", FromStep: saved.FailedStep})
	request := assignRun(t, e)
	if request.ResumeFromStep != saved.FailedStep || !reflect.DeepEqual(request.Checkpoint, saved) {
		t.Fatalf("the run goes on at %q with %+v, want %q with %+v", request.ResumeFromStep, request.Checkpoint, saved.FailedStep, saved)
	}
	return request
}

func restoreFailed(request *runnerv1.RunRequest) runnerv1.Completion {
	completion := runnerv1.Completion{State: string(runs.Failed), FailedStep: request.ResumeFromStep, Error: "restore checkpoint: no space left on device"}
	before := true
	for _, step := range request.Steps {
		before = before && step.Name != request.ResumeFromStep
		stage := runnerv1.StageResult{Name: step.Name, Kind: "step", State: runnerv1.StageSkipped}
		switch {
		case step.Name == "checkout":
			stage.State = string(runs.Succeeded)
		case before:
			stage.Outcome = runnerv1.StageOutcomeResumed
		}
		completion.Stages = append(completion.Stages, stage)
	}
	return completion
}

func TestAPersonGoesOnFromTheSameChangeAfterEveryFailedRestore(t *testing.T) {
	for from, setup := range goesOnFrom {
		t.Run(from, func(t *testing.T) {
			e, job := twoGates(t)
			saved := setup(t, e, job)
			request := assignRun(t, e)
			for range 3 {
				complete(t, e, request.RunID, restoreFailed(request))
				request = goesOnWith(t, e, job, saved)
			}
		})
	}
}

func TestAPersonGoesOnFromTheSameChangeAfterARefusedRun(t *testing.T) {
	for from, setup := range goesOnFrom {
		for name, breaks := range map[string]func(*engine.Engine) (repair func()){
			"its pipeline is gone": func(e *engine.Engine) func() {
				pipeline := factoryOf(e).Pipelines["default"]
				delete(factoryOf(e).Pipelines, "default")
				return func() { factoryOf(e).Pipelines["default"] = pipeline }
			},
			"no token can be made": func(e *engine.Engine) func() {
				fake := fakeForge(e)
				before := fake.StepTokenFunc
				fake.StepTokenFunc = func(context.Context, forge.RepoRef, forge.TokenScope) (string, error) {
					return "", errors.New("the forge does not answer")
				}
				return func() { fake.StepTokenFunc = before }
			},
		} {
			t.Run(from+"/"+name, func(t *testing.T) {
				e, job := twoGates(t)
				saved := setup(t, e, job)
				queueRuns(t, e)
				repair := breaks(e)
				if request := assign(t, e); request != nil {
					t.Fatalf("request = %+v, want the run refused", request)
				}
				repair()
				goesOnWith(t, e, job, saved)
			})
		}
	}
}

func TestAPersonGoesOnFromTheApprovedChangeWhenNoTimeoutWasLeft(t *testing.T) {
	e, job := twoGates(t)
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	clockAt(e, &now)
	run := assignRun(t, e)
	now = now.Add(2 * time.Hour)
	saved := changeAt("approve-spec")
	complete(t, e, run.RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "approve-spec", Checkpoint: saved})
	signal(t, e, job, orchestrator.ApproveGate{By: "alice"})
	queueRuns(t, e)
	if request := assign(t, e); request != nil {
		t.Fatalf("request = %+v, want the run refused", request)
	}
	goesOnWith(t, e, job, saved)
}
