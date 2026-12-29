package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
)

type judgedJob struct {
	job  record.Job
	work keptWork
	// pipeline is empty when it is not in the factory.
	pipeline factory.Pipeline
	// unread says why nobody can tell the steps of the job.
	unread error
}

func (e *Engine) judge(ctx context.Context, jobID string) (judgedJob, error) {
	// Read this before the job: if the job moves on between the two, the store
	// finds another run and refuses.
	work, err := e.latestWork(ctx, jobID)
	if err != nil {
		return judgedJob{}, err
	}
	job, err := e.Store.Job(ctx, jobID)
	if err != nil {
		return judgedJob{}, err
	}
	judged := judgedJob{job: job, work: work}
	next := e.nextPipeline(ctx, job)
	none, stays := errors.AsType[*noPipelineError](next.err)
	switch {
	case next.err == nil:
		judged.pipeline = next.Pipeline
	case !stays:
		return judgedJob{}, next.err
	case none.because == candidateRefused:
		judged.unread = refused(StateForbids, "%s", small(none.reason))
	case none.because != pipelineMissing:
		way := "Run the job again from its first step."
		if job.State == jobs.Waiting {
			way = "Deny the gate, or cancel the job. Then run it again from its first step."
		}
		judged.unread = refused(StateForbids, "%s %s", small(none.reason), way)
	}
	return judged, nil
}

func (j judgedJob) part() factory.Pipeline { return j.pipeline.BeforeMergeGate() }

func (j judgedJob) gate() string {
	if j.job.Gate == nil {
		return ""
	}
	return j.job.Gate.Step
}

// approval gives the step after the gate, or the reason why no approval counts.
func (j judgedJob) approval() (next, refusal string) {
	gate, steps := j.gate(), stepList(j.part())
	at := jobs.StepIndex(steps, gate)
	switch {
	case len(steps) == 0:
		return "", fmt.Sprintf("pipeline %q is not in the factory.", j.job.Agent)
	case at < 0:
		return "", fmt.Sprintf("gate step %q is no longer in the pipeline.", gate)
	case !steps[at].Gate:
		return "", fmt.Sprintf("step %q is no longer a gate.", gate)
	case at+1 == len(steps):
		return "", fmt.Sprintf("gate step %q has no step after it in the pipeline.", gate)
	case j.work.Stopped != gate:
		return "", jobs.Sentence((&jobs.GateLeftOutError{Kind: jobs.GateNotApproved, Gate: gate}).Error())
	}
	work := j.work.Work
	work.Approved = true
	next = steps[at+1].Name
	if err := work.MayStart(steps, next); err != nil {
		return "", jobs.Sentence(err.Error())
	}
	return next, ""
}

func (j judgedJob) stepAfterGate() (string, error) {
	switch {
	case j.job.State != jobs.Waiting:
		return "", jobs.ErrNotWaiting
	case j.unread != nil:
		return "", j.unread
	case j.work.run == "":
		return "", errNoGateChange
	}
	next, refusal := j.approval()
	if refusal == "" {
		return next, nil
	}
	way := putPipelineBack
	if to := j.sendBackTo(); to != "" {
		way = withTriggers(fmt.Sprintf("Send back, with a message, keeps the change and goes on from step %q.", to), startAgain(j.part(), j.work, to))
	}
	return "", refused(StateForbids, "%s %s", refusal, way)
}

// sendBackTo is empty when the gate cannot send the job back. Only a refused approval gives another step than
// send_back_to, because a person then has no other way that keeps the change.
func (j judgedJob) sendBackTo() string {
	part := j.part()
	runsTriggerAgain := func(to string) bool {
		return len(j.work.Steps) > 0 && len(startAgain(part, j.work, to)) > 0
	}
	to := part.SendBackTo[j.gate()]
	if j.work.run != "" && to != "" && j.work.MayStart(stepList(part), to) == nil && !runsTriggerAgain(to) {
		return to
	}
	if _, refusal := j.approval(); refusal == "" {
		return ""
	}
	if to = goOnFrom(part, j.work); to == "" || runsTriggerAgain(to) {
		return ""
	}
	return to
}

func (j judgedJob) stepToSendBack() (string, error) {
	if j.job.State != jobs.Waiting {
		return "", jobs.ErrNotWaiting
	}
	if to := j.sendBackTo(); to != "" {
		return to, nil
	}
	if _, err := j.stepAfterGate(); err != nil {
		return "", err
	}
	return "", errNoSendBack(j.job)
}

func errNoSendBack(job record.Job) error {
	return refused(StateForbids, "pipeline %q has no step to send the job back to; set send_back_to on its gate, or deny the gate", job.Agent)
}

// rerunFrom is empty when only a run from the first step is right.
func (j judgedJob) rerunFrom() string {
	from := goOnFrom(j.part(), j.work)
	if from == "" || j.job.Gate == nil || !j.job.Gate.Outdated {
		return from
	}
	return cmp.Or(firstGateBefore(stepList(j.part()), from), from)
}

func (j judgedJob) wayToRerun() string { return wayFrom(j.rerunFrom(), j.part(), j.work) }

func (j judgedJob) mayResume(from string) error {
	if j.job.State == jobs.Working || j.job.State == jobs.Waiting {
		return jobs.ErrStillWorking
	}
	if j.unread != nil {
		return j.unread
	}
	if len(j.pipeline.Steps) == 0 {
		return refused(AskInvalid, "pipeline %q is no longer in the factory. Put it back, and then run the job again from step %q, or use a full rerun instead, without its saved change.", j.job.Agent, from)
	}
	resume := pipelineStepIndex(j.pipeline.Steps, from)
	part := j.part()
	steps := stepList(part)
	if resume < 0 {
		way := ""
		if j.work.run != "" {
			way = ". " + j.wayToRerun()
		}
		return refused(AskInvalid, "step %q is not in pipeline %q%s", from, j.job.Agent, way)
	}
	if resume < firstAfterCheckout(steps) {
		return refused(AskInvalid, "cannot resume from step %q; use a full rerun instead", from)
	}
	if j.work.run == "" {
		return jobs.ErrNoCheckpoint
	}
	stopped := jobs.StepIndex(steps, j.work.Stopped)
	switch {
	case stopped < 0 && resume > jobs.StepIndex(steps, goOnFrom(part, j.work)):
		return refused(AskInvalid, "the work stopped at step %q, which is no longer in the pipeline. %s", j.work.Stopped, j.wayToRerun())
	case stopped >= 0 && resume > stopped:
		return refused(AskInvalid, "cannot resume from step %q after failed step %q", from, j.work.Stopped)
	}
	if err := j.work.MayStart(steps, from); err != nil {
		return refused(StateForbids, "%s %s", jobs.Sentence(err.Error()), j.wayToRerun())
	}
	return nil
}

func (j judgedJob) answers() Answers {
	switch j.job.State {
	case jobs.Waiting:
		answers := Answers{SendBackTo: j.sendBackTo()}
		if _, err := j.stepAfterGate(); err != nil {
			answers.ApprovalRefused = capital(err.Error())
		}
		return answers
	case jobs.Failed:
		answers := Answers{RerunFrom: j.rerunFrom()}
		for _, step := range j.part().Steps {
			if j.mayResume(step.Name) == nil {
				answers.RerunSteps = append(answers.RerunSteps, step.Name)
			}
		}
		return answers
	}
	return Answers{}
}
