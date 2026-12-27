package controlplane_test

import (
	"slices"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const heldReport = "Left open: merge gate requires human review (high risk): Drops a column. https://github.com/owner/repo/pull/7"

var highRisk = runnerv1.Ship{Verdict: runnerv1.ReviewAccepted, MergeGateDecision: "human_review", MergeGateRisk: "high", MergeGateReason: "Drops a column."}

func judging(options planetest.Options) planetest.Options {
	options.Factory = planetest.Pipelines(factory.Pipeline{Name: "default", MergeGateRun: "merge", Steps: []runnerv1.Step{{Name: "checkout", Run: "true"}, {Name: "build", Run: "true"}, {Name: "merge", Run: "tsune merge"}}})
	return options
}

func handOver(t *testing.T, p *planetest.Plane, by *planetest.Client, handed runnerv1.Ship) *tsunev1.Job {
	t.Helper()
	request := planetest.NewJob("merge")
	request.Work = &tsunev1.CreateJobRequest_Prompt{Prompt: "Drop the legacy column"}
	job := planetest.Must(t, by.Jobs.CreateJob, request).Job
	p.GitHub.SetBranchPR("tsune/"+job.Id, 7, "OPEN", false)
	runner := p.NewRunner(t, "runner-1")
	runner.Complete(t, runner.Next(t).RunID, planetest.Succeeded("Opened PR #7."))
	judged := runner.Next(t)
	if judged.HeadSHA == "" {
		t.Fatalf("run = %+v, want the merge gate's", judged)
	}
	handed.Head = judged.HeadSHA
	completion := planetest.Succeeded("Merges once its checks pass: https://github.com/owner/repo/pull/7")
	if handed.MergeGateDecision != contract.GateApprove {
		completion = planetest.Succeeded(heldReport)
	}
	completion.Ship = &handed
	runner.Complete(t, judged.RunID, completion)
	return p.WaitForState(t, job.Id, tsunev1.JobState_JOB_STATE_PR_READY).Job
}

func TestAJobSaysWhetherTsuneMergedItsPullRequest(t *testing.T) {
	for _, test := range []struct {
		name           string
		handed         runnerv1.Ship
		merge          func(p *planetest.Plane, branch string)
		hold, mergedBy string
		merged         []string
	}{
		{"a person merges one that the merge gate held, on the forge", highRisk, func(p *planetest.Plane, branch string) {
			p.GitHub.SetBranchPR(branch, 7, "MERGED", false)
		}, heldReport, "", nil},
		{"Tsune merges one that the merge gate approved", runnerv1.Ship{Verdict: runnerv1.ReviewAccepted, MergeGateDecision: contract.GateApprove, MergeGateRisk: contract.RiskLow, MergeGateReason: "A typo."}, func(p *planetest.Plane, _ string) {
			p.GitHub.SetChecks([]map[string]string{{"name": "test", "bucket": "pass"}})
		}, "", "tsune", []string{"7"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := planetest.Start(t, judging(planetest.Options{Intervals: controlplane.Intervals{PullRequests: 10 * time.Millisecond}}))
			p.GitHub.SetChecks([]map[string]string{{"name": "test", "bucket": "pending"}})
			job := handOver(t, p, p.Operator, test.handed)
			if page := p.Job(t, job.Id); page.Hold != test.hold {
				t.Fatalf("hold = %q, want %q", page.Hold, test.hold)
			}
			test.merge(p, "tsune/"+job.Id)
			page := p.WaitForState(t, job.Id, tsunev1.JobState_JOB_STATE_DONE)
			pull := page.Job.PullRequest
			if pull.GetState() != tsunev1.PullRequestState_PULL_REQUEST_STATE_MERGED || pull.GetMergedBy() != test.mergedBy || page.Hold != "" {
				t.Errorf("pull request = %v, hold = %q; want it merged by %q and not held", pull, page.Hold, test.mergedBy)
			}
			if merged := p.GitHub.Merged(); !slices.Equal(merged, test.merged) {
				t.Errorf("Tsune merged %v, want %v", merged, test.merged)
			}
		})
	}
}
