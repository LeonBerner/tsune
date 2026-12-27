package controlplane_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
)

const mergeCall = "/api/tsune.v1.JobService/MergePullRequest"

var (
	firstCommit  = strings.Repeat("1", 40)
	secondCommit = strings.Repeat("2", 40)
)

type heldJob struct {
	*planetest.Plane
	planetest.Team
	runner *planetest.Runner
	id     string
}

func newHeldJob(t *testing.T) heldJob {
	t.Helper()
	p := planetest.Start(t, judging(planetest.Options{}))
	at := heldJob{p, p.NewTeam(t), p.NewRunner(t, "runner-1"), p.StartJob(t, planetest.NewJob("held")).Id}
	at.GitHub.SetPermission(2, "write")
	at.GitHub.SetBranchPR("tsune/"+at.id, 7, "OPEN", false)
	return at
}

func (at heldJob) judge(t *testing.T, commit string) {
	t.Helper()
	at.GitHub.SetBranchPRs("tsune/"+at.id, []map[string]any{{"number": 7, "state": "OPEN", "isCrossRepository": false, "headRefOid": commit}})
	at.runner.Complete(t, at.runner.Next(t).RunID, planetest.Succeeded("Opened PR #7."))
	judged := at.runner.Next(t)
	if judged.HeadSHA != commit {
		t.Fatalf("run = %+v, want the merge gate run of %s", judged, commit)
	}
	held := planetest.Succeeded(heldReport)
	held.Ship = &runnerv1.Ship{Verdict: highRisk.Verdict, MergeGateDecision: highRisk.MergeGateDecision, MergeGateRisk: highRisk.MergeGateRisk, MergeGateReason: highRisk.MergeGateReason, Head: commit}
	at.runner.Complete(t, judged.RunID, held)
	at.WaitForState(t, at.id, tsunev1.JobState_JOB_STATE_PR_READY)
}

func judgedTwice(t *testing.T) heldJob {
	t.Helper()
	at := newHeldJob(t)
	at.judge(t, firstCommit)
	planetest.Must(t, at.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: at.id})
	at.judge(t, secondCommit)
	return at
}

func (at heldJob) merge(t *testing.T, by *planetest.Client, commit string) error {
	t.Helper()
	_, err := by.Jobs.MergePullRequest(t.Context(), connect.NewRequest(&tsunev1.MergePullRequestRequest{JobId: at.id, HeadSha: commit}))
	return err
}

func (at heldJob) mergedAt(t *testing.T, commit string) {
	t.Helper()
	var sent []string
	for _, call := range at.GitHub.Calls() {
		if strings.HasPrefix(call, "pr merge ") {
			sent = append(sent, call)
		}
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "--match-head-commit "+commit) || !slices.Equal(at.GitHub.Merged(), []string{"7"}) {
		t.Errorf("merges sent to GitHub = %q, merged = %v, want #7 one time at %s", sent, at.GitHub.Merged(), commit)
	}
}

func (at heldJob) stillHeld(t *testing.T) {
	t.Helper()
	if calls := at.GitHub.Calls(); slices.ContainsFunc(calls, func(call string) bool { return strings.HasPrefix(call, "pr merge ") }) {
		t.Errorf("calls = %q, want no merge sent to GitHub", calls)
	}
	page := at.Job(t, at.id)
	if page.Job.State != tsunev1.JobState_JOB_STATE_PR_READY || page.Hold != heldReport {
		t.Errorf("job = %s, hold %q, want it still held", page.Job.State, page.Hold)
	}
	if merged := at.Log.Audit("job.merged"); len(merged) != 0 {
		t.Errorf("the audit log has %+v, and nothing merged", merged)
	}
}

func judgedSinceRead(t *testing.T, name string, err error) {
	t.Helper()
	if planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "since you read") {
		t.Errorf("%s: err = %v, want FAILED_PRECONDITION that says that the merge gate judged another commit since you read it", name, err)
	}
}

func TestAMergeFromAnOldPageDoesNotMergeTheCommitJudgedSince(t *testing.T) {
	at := judgedTwice(t)
	for name, read := range map[string]string{
		"the commit judged before": firstCommit, "a commit that nobody judged": strings.Repeat("a", 40), "the start of the judged commit": secondCommit[:12],
		"text that is no commit": "'; DROP TABLE runs; --", "a space": " ", "a NUL": "\x00", "a long text": strings.Repeat("2", 100_000), "the job's ID": at.id,
	} {
		judgedSinceRead(t, name, at.merge(t, at.Member.Client, read))
	}
	at.stillHeld(t)

	runs := at.Job(t, at.id).Runs
	if shown := runs[len(runs)-1].HeadSha; shown != secondCommit {
		t.Fatalf("GetJob shows that the merge gate judged %q last, want %s", shown, secondCommit)
	}
	if err := at.merge(t, at.Member.Client, secondCommit); err != nil {
		t.Fatalf("the merge of someone who read the commit: %v", err)
	}
	at.mergedAt(t, secondCommit)
	if !audited(at.Plane, "job.merged", at.id, "dev") {
		t.Error("no audit record job.merged by dev")
	}
}

func TestAMergeThatNamesNoCommitMergesAsBefore(t *testing.T) {
	for name, body := range map[string]func(string) map[string]string{
		"from an old client": func(id string) map[string]string { return map[string]string{"jobId": id} },
		"with an empty one":  func(id string) map[string]string { return map[string]string{"jobId": id, "headSha": ""} },
	} {
		t.Run(name, func(t *testing.T) {
			at := judgedTwice(t)
			if answer := at.Member.Post(t, mergeCall, body(at.id)); answer.Status != http.StatusOK {
				t.Fatalf("answer = %d: %s, want 200", answer.Status, answer.Body)
			}
			at.mergedAt(t, secondCommit)
		})
	}
}

func TestOfTwoPeopleWhoMergeAtTheSameMomentOnlyTheOneWhoReadTheCommitCounts(t *testing.T) {
	at := judgedTwice(t)
	var old, current error
	start := make(chan struct{})
	var asked sync.WaitGroup
	asked.Go(func() {
		<-start
		old = at.merge(t, at.Admin.Client, firstCommit)
	})
	asked.Go(func() {
		<-start
		current = at.merge(t, at.Member.Client, secondCommit)
	})
	close(start)
	asked.Wait()
	if planetest.CodeOf(old) != connect.CodeFailedPrecondition {
		t.Errorf("the merge from the old page = %v, want FAILED_PRECONDITION", old)
	}
	if current != nil {
		t.Errorf("the merge of someone who read the commit = %v, want it to count", current)
	}
	at.mergedAt(t, secondCommit)
	if by := at.WaitForState(t, at.id, tsunev1.JobState_JOB_STATE_DONE).Job.PullRequest.GetMergedBy(); by != "dev" {
		t.Errorf("merged by = %q, want dev", by)
	}
}

func TestSomeoneWhoMayNotMergeLearnsNothingAboutTheCommit(t *testing.T) {
	at := judgedTwice(t)
	for _, permission := range []string{"read", "none"} {
		t.Run("with permission "+permission, func(t *testing.T) {
			at.GitHub.SetPermission(2, permission)
			answers := map[string]bool{}
			for _, read := range []string{secondCommit, firstCommit, "no-such-commit", ""} {
				err := at.merge(t, at.Member.Client, read)
				if code := planetest.CodeOf(err); code != connect.CodePermissionDenied && code != connect.CodeNotFound {
					t.Fatalf("commit %q: err = %v, want no access", read, err)
				}
				answers[err.Error()] = true
			}
			if len(answers) != 1 {
				t.Errorf("answers = %v, want one answer for every commit", answers)
			}
		})
	}
	at.stillHeld(t)
}
