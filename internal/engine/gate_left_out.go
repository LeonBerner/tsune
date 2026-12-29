package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

const (
	putPipelineBack  = "Put the pipeline back to keep the change, or cancel the job and run it again without it."
	withoutChange    = "Run the job again from its first step, without its saved change."
	nothingJudgedIt  = "Nothing judged the pull request. Run the job again, or merge the pull request on the forge."
	candidateNotRead = "Tsune cannot read the candidate factory of this eval job now. Try again."
)

func capital(text string) string {
	first := min(1, len(text))
	return strings.ToUpper(text[:first]) + text[first:]
}

// small turns a text of a page into one of an error, and keeps the name of Tsune.
func small(text string) string {
	if strings.HasPrefix(text, "Tsune ") {
		return text
	}
	first := min(1, len(text))
	return strings.ToLower(text[:first]) + text[first:]
}

func stepList(part factory.Pipeline) []jobs.Step {
	list := make([]jobs.Step, len(part.Steps))
	for i, step := range part.Steps {
		list[i] = jobs.Step{Name: step.Name, Gate: step.Gate != nil}
	}
	return list
}

// keptWork has no run when a job saved no change.
type keptWork struct {
	run   string
	saved *runnerv1.Checkpoint
	jobs.Work
}

func (e *Engine) latestWork(ctx context.Context, jobID string) (keptWork, error) {
	run, checkpoint, err := e.Store.LatestCheckpoint(ctx, jobID)
	if errors.Is(err, jobs.ErrNoCheckpoint) {
		return keptWork{}, nil
	}
	if err != nil {
		return keptWork{}, err
	}
	return e.workOf(ctx, run, checkpoint)
}

func (e *Engine) workThatStarted(ctx context.Context, run record.Run) (keptWork, error) {
	checkpoint, err := e.Store.RunCheckpoint(ctx, run.CheckpointRunID)
	if errors.Is(err, record.ErrNotFound) {
		return keptWork{}, nil
	}
	if err != nil {
		return keptWork{}, err
	}
	return e.workOf(ctx, run.CheckpointRunID, checkpoint)
}

func (e *Engine) workOf(ctx context.Context, runID string, saved *runnerv1.Checkpoint) (keptWork, error) {
	run, err := e.Store.Run(ctx, runID)
	return keptWork{run: runID, saved: saved, Work: jobs.Work{Steps: run.Steps, Stopped: saved.FailedStep}}, err
}

func firstAfterCheckout(steps []jobs.Step) int {
	return max(0, jobs.StepIndex(steps, "checkout")) + 1
}

// goOnFrom is the latest step of part from which a job without a new approval keeps its change, or empty.
func goOnFrom(part factory.Pipeline, work keptWork) string {
	steps := stepList(part)
	first := firstAfterCheckout(steps)
	stopped := jobs.StepIndex(steps, work.Stopped)
	if work.run == "" || first >= len(steps) || stopped >= 0 && stopped < first {
		return ""
	}
	at := max(first, jobs.SameSteps(work.WentThrough(), steps))
	return steps[min(at, len(steps)-1)].Name
}

// startAgain has the trigger steps that ran and that a run from the step from would run again. With no list,
// Tsune does not know what ran, so each one before the step where the work stopped counts.
func startAgain(part factory.Pipeline, work keptWork, from string) []string {
	steps, ran := stepList(part), work.WentThrough()
	stopped := jobs.StepIndex(steps, work.Stopped)
	var again []string
	for at := max(0, jobs.StepIndex(steps, from)); at < len(steps); at++ {
		unknown := len(work.Steps) == 0 && (stopped < 0 || at < stopped)
		if name := steps[at].Name; part.Steps[at].Trigger != nil && (unknown || jobs.StepIndex(ran, name) >= 0) {
			again = append(again, name)
		}
	}
	return again
}

func withTriggers(way string, triggers []string) string {
	for _, step := range triggers {
		way += fmt.Sprintf(" Trigger step %q then starts its jobs again.", step)
	}
	return way
}

func wayToRerun(part factory.Pipeline, work keptWork) string {
	return wayFrom(goOnFrom(part, work), part, work)
}

func wayFrom(from string, part factory.Pipeline, work keptWork) string {
	if from == "" {
		return withoutChange
	}
	return withTriggers(fmt.Sprintf("Run the job again from step %q to keep its change.", from), startAgain(part, work, from))
}

func (e *Engine) startRefused(ctx context.Context, job record.Job, part factory.Pipeline, left *jobs.GateLeftOutError) error {
	way := nothingJudgedIt
	if job.MergeGateHead == "" {
		work, err := e.latestWork(ctx, job.ID)
		if err != nil {
			return err
		}
		way = wayToRerun(part, work)
	}
	return &cannotRunError{capital(jobs.Sentence(left.Error())) + " " + way}
}

// changedInQueue says why a runner must not start a queued run, or it is empty. When Tsune lost the snapshot
// of the run, the runner would get the steps of claimed, so these must be equal to the list.
func (e *Engine) changedInQueue(ctx context.Context, claim record.Claim, claimed resolved) (string, error) {
	if claimed.now.err != nil {
		return noPipelineInQueue(claim, claimed.now), nil
	}
	part := claimed.now.Pipeline.BeforeMergeGate()
	reason := queuedReason(claim.Run.Steps, stepList(part), claimed.fallback != nil)
	switch {
	case reason == "":
		return "", nil
	case claim.Run.Head != "":
		return reason + " " + nothingJudgedIt, nil
	case claim.Run.ResumeFromStep == "":
		return reason + " Run the job again.", nil
	}
	work, err := e.workThatStarted(ctx, claim.Run)
	return reason + " " + wayToRerun(part, work), err
}

// noPipelineInQueue lets a run go on without the pipeline of now only if that has no gate that the run could leave out.
func noPipelineInQueue(claim record.Claim, now foundPipeline) string {
	none, stays := errors.AsType[*noPipelineError](now.err)
	switch {
	case stays && none.because == pipelineMissing:
		return ""
	case stays && none.because == candidateRefused:
		return none.reason
	case stays && none.because == filesDoNotFit && !hasGate(stepList(now.ofPerson(claim.Job).BeforeMergeGate())):
		return ""
	case claim.Run.Head != "":
		return noPipelineReason(now.err) + " " + nothingJudgedIt
	}
	return noPipelineReason(now.err) + " Run the job again."
}

func queuedReason(list, now []jobs.Step, snapshotLost bool) string {
	step := ""
	left, refused := errors.AsType[*jobs.GateLeftOutError](jobs.Work{Steps: list, Finished: true}.MayStart(now, ""))
	switch same := jobs.SameSteps(list, now); {
	case refused && left.Kind != jobs.PipelineChanged:
		return capital(jobs.Sentence(left.Error()))
	case refused:
		step = left.Step
	case !snapshotLost || len(list) == 0 || slices.Equal(list, now):
		return ""
	case same < len(now):
		step = now[same].Name
	default:
		step = list[same].Name
	}
	return fmt.Sprintf("The pipeline changed at step %q while the run was in the queue.", step)
}
