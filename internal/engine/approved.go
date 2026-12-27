package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// The gate shows each GateTrigger's jobs, so a person approves the jobs that
// will start, not a summary an agent wrote beside them.
type GateTrigger struct {
	// From is empty for a step with a fixed pipeline.
	Step, From string
	Jobs       []runnerv1.LinkedJob
	Missing    bool
	Invalid    string
}

func lastGateBefore(pipeline factory.Pipeline, step string) (gate string) {
	for _, each := range pipeline.Steps {
		if each.Name == step {
			break
		}
		if each.Gate != nil {
			gate = each.Name
		}
	}
	return gate
}

func (e *Engine) gatePlan(ctx context.Context, fac *factory.Factory, job record.Job, gate string, checkpoint *runnerv1.Checkpoint) (*record.GatePlan, error) {
	pipeline, _ := fac.Pipeline(job.Agent)
	ownWorkspace := len(pipeline.BeforeMergeGate().Steps)
	planned := &record.GatePlan{Gate: gate}
	for at := pipelineStepIndex(pipeline.Steps, gate) + 1; at < len(pipeline.Steps) && pipeline.Steps[at].Gate == nil; at++ {
		step := pipeline.Steps[at]
		if step.Trigger == nil {
			continue
		}
		next := record.PlannedStep{Step: step.Name, From: step.Trigger.From}
		body, written := checkpoint.ControlFiles[next.From]
		switch {
		case next.From == "":
			next.Jobs = []record.Trigger{e.plannedFixed(ctx, fac, job, step.Trigger)}
		case !written || at >= ownWorkspace:
			// A merge gate run writes the file again in a workspace of its own.
			next.Missing = true
		default:
			listed, err := contract.ParseLinkedJobs([]byte(body), step.Trigger.Max)
			if err != nil {
				next.Refused = fmt.Sprintf("%s: %v", next.From, err)
				break
			}
			plan, err := e.linkedPlan(ctx, fac, job, step.Name, step.Trigger)
			if err != nil {
				return nil, err
			}
			next.Listed = listed
			next.Jobs, next.Refused = plan.check(listed, next.From+" entry")
		}
		var err error
		if next.Jobs, err = withDefaults(fac, next.Jobs); err != nil {
			next.Refused = err.Error()
		}
		planned.Steps = append(planned.Steps, next)
	}
	return planned, nil
}

// shownBy gives what the gate showed for a step, or the reason why the step starts no job.
func (e *Engine) shownBy(ctx context.Context, jobID, gate, step, from string) (record.PlannedStep, string, error) {
	plans, err := e.Store.GatePlans(ctx, jobID)
	if err != nil {
		return record.PlannedStep{}, "", err
	}
	newest := slices.IndexFunc(plans, func(plan record.GatePlan) bool { return plan.Gate == gate })
	if newest < 0 {
		return record.PlannedStep{}, noGatePlan(gate), nil
	}
	steps := plans[newest].Steps
	at := slices.IndexFunc(steps, func(shown record.PlannedStep) bool { return shown.Step == step && shown.From == from })
	switch {
	case at < 0:
		return record.PlannedStep{}, fmt.Sprintf("gate %s did not show the jobs of this step, so none of them starts", gate), nil
	case steps[at].Refused != "":
		return record.PlannedStep{}, fmt.Sprintf("gate %s showed that this step starts no job: %s", gate, steps[at].Refused), nil
	}
	return steps[at], "", nil
}

func noGatePlan(gate string) string {
	return fmt.Sprintf("Tsune has no plan of the jobs after gate %s, so none of them starts.", gate)
}

func sameList(shown, now []runnerv1.LinkedJob) (bool, error) {
	if len(shown) == 0 && len(now) == 0 {
		return true, nil
	}
	approved, err := json.Marshal(shown)
	if err != nil {
		return false, err
	}
	asked, err := json.Marshal(now)
	return bytes.Equal(approved, asked), err
}

func shownAtGate(plan record.GatePlan) []GateTrigger {
	shown := make([]GateTrigger, len(plan.Steps))
	for i, step := range plan.Steps {
		shown[i] = GateTrigger{Step: step.Step, From: step.From, Jobs: shownJobs(step.Jobs), Missing: step.Missing, Invalid: step.Refused}
	}
	return shown
}

func shownJobs(planned []record.Trigger) []runnerv1.LinkedJob {
	if len(planned) == 0 {
		return nil
	}
	shown := make([]runnerv1.LinkedJob, len(planned))
	for i, job := range planned {
		shown[i] = runnerv1.LinkedJob{
			Repo: job.Repo, Title: job.Title, Prompt: job.Prompt, Pipeline: job.Pipeline, Vars: job.Vars,
			OnPR: shownJobs(job.Later.OnPR), OnMerge: shownJobs(job.Later.OnMerge),
		}
	}
	return shown
}
