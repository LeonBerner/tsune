package engine

import (
	"context"
	"fmt"
	"slices"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	notShown = "The branch has commits that this gate did not show."
	baseDocs = " The commands are in https://github.com/LeonBerner/tsune/blob/main/docs/gates.md#new-commits-on-the-branch"
)

func noBase(job record.Job) string {
	fetch := "the default branch, and run git remote set-head origin --auto"
	if job.BaseBranch != "" {
		fetch = "the branch " + job.BaseBranch
	}
	return "This gate cannot show all commits, because checkout got no base branch. Let checkout also fetch " + fetch + "."
}

// baseUnknown says that the checkout left no base branch, so the saved work lists only the commits after the checkout.
func baseUnknown(saved *runnerv1.Checkpoint) bool { return saved.HeadSHA != "" && saved.BaseRef == "" }

// gateShowed says whether an approval of the saved work counts for head, the commit of the branch on the forge.
func gateShowed(saved *runnerv1.Checkpoint, head string) bool {
	switch {
	case baseUnknown(saved):
		return head == "" && saved.BaseSHA == ""
	case head == "":
		return true
	case head == saved.HeadSHA || head == saved.BranchHead:
		return true
	}
	return slices.ContainsFunc(contract.ReadCheckpoint(saved).Commits, func(commit contract.CommitChange) bool { return commit.SHA == head })
}

// firstGateBefore looks at all steps when it does not know the step before.
func firstGateBefore(steps []jobs.Step, before string) string {
	if at := jobs.StepIndex(steps, before); at >= 0 {
		steps = steps[:at]
	}
	if at := slices.IndexFunc(steps, func(step jobs.Step) bool { return step.Gate }); at >= 0 {
		return steps[at].Name
	}
	return ""
}

// approvalRefusal has no Refused when the run may start.
func (e *Engine) approvalRefusal(ctx context.Context, claim record.Claim, part factory.Pipeline, saved *runnerv1.Checkpoint) jobs.Ending {
	if firstGateBefore(stepList(part), claim.Run.ResumeFromStep) == "" {
		return jobs.Ending{}
	}
	unchecked := func(err error) jobs.Ending {
		return jobs.Ending{Refused: jobs.Sentence("Tsune could not check the approval of the gate: " + err.Error())}
	}
	head, err := e.headOnForge(ctx, claim.Job)
	if err != nil {
		return unchecked(err)
	}
	if gateShowed(saved, head) {
		return jobs.Ending{}
	}
	work, err := e.workThatStarted(ctx, claim.Run)
	if err != nil {
		return unchecked(err)
	}
	judged := judgedJob{job: claim.Job, work: work, pipeline: part}
	judged.job.Gate = &jobs.Gate{Outdated: true}
	// The page of the job reads the pipeline of now, so this text must too.
	if now, err := e.JobFactory(ctx, claim.Job); err == nil {
		judged.pipeline, _ = now.Pipeline(claim.Job.Agent)
	}
	if baseUnknown(saved) {
		return jobs.Ending{ApprovalOutdated: true, Refused: noBase(claim.Job) + " " + judged.wayToRerun() + baseDocs}
	}
	return jobs.Ending{ApprovalOutdated: true, Refused: notShown + " " + judged.wayToRerun()}
}

func hasGate(steps []jobs.Step) bool {
	return slices.ContainsFunc(steps, func(step jobs.Step) bool { return step.Gate })
}

// branchIsAt is false when the runner did not report the commit that the run ended at.
func (e *Engine) branchIsAt(ctx context.Context, job record.Job, change *runnerv1.Change) (bool, error) {
	if change == nil || change.HeadSHA == "" {
		return false, nil
	}
	head, err := e.headOnForge(ctx, job)
	return head == change.HeadSHA, err
}

// unshownCommits names Send back only when it leads to a new approval.
func (j judgedJob) unshownCommits() error {
	branch, to := j.job.Branch(), j.sendBackTo()
	if baseUnknown(j.work.saved) {
		return j.unknownBase(to)
	}
	if to == "" {
		return refused(StateForbids, "%s Take them off %s, and then approve the gate.", small(notShown), branch)
	}
	if gate := firstGateBefore(stepList(j.part()), to); gate != "" {
		return refused(StateForbids, "%s Take them off %s, and then approve the gate. Or send the job back. Tsune then stops it, and you can run it again from step %q.", small(notShown), branch, gate)
	}
	return refused(StateForbids, "%s Send the job back, and ask the agent to merge origin/%s. Or take them off %s, and then approve the gate.", small(notShown), branch, branch)
}

// unknownBase names only ways that start with the checkout, because this saved work never shows more.
func (j judgedJob) unknownBase(to string) error {
	way := "Then send the job back."
	if to == "" {
		way = "Then set send_back_to on the gate and send the job back. Or deny the gate, and run the job again from its first step."
	} else if gate := firstGateBefore(stepList(j.part()), to); gate != "" {
		way += fmt.Sprintf(" Tsune stops it, and you can run it again from step %q.", gate)
	}
	return refused(StateForbids, "%s %s%s", small(noBase(j.job)), way, baseDocs)
}
