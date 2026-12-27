package cli

import (
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/identity"
	"github.com/LeonBerner/tsune/internal/runs"
)

const patchOfTheGate = "From " + judgedCommit + ` Mon Sep 17 00:00:00 2001
From: Job <job@example.com>
Date: Tue, 1 Dec 2026 10:00:00 +0000
Subject: [PATCH] Load the config once

---
 config.go | 3 ++-
 1 file changed, 2 insertions(+), 1 deletion(-)

diff --git a/config.go b/config.go
index 111..222 100644
--- a/config.go
+++ b/config.go
@@ -1,2 +1,3 @@
 package config
-var a = 1
+var a = 2
+var b = 3
`

type decidedPlane struct {
	*planetest.Plane
	member *planetest.Client
	runner *planetest.Runner
}

func planeToDecideAt(t *testing.T, pipeline factory.Pipeline) decidedPlane {
	t.Helper()
	pipeline.Name = "default"
	plane := planetest.Start(t, planetest.Options{Factory: planetest.Pipelines(pipeline), Config: func(settings *config.Config) {
		settings.GitHub.Repositories = []string{planetest.Repository}
	}})
	at := decidedPlane{plane, plane.TokenOf(t, plane.NewTeam(t).Member, identity.ScopeRun), plane.NewRunner(t, "runner-1")}
	at.GitHub.SetPermission(2, "write")
	return at
}

func twoGates(t *testing.T) decidedPlane {
	t.Helper()
	return planeToDecideAt(t, factory.Pipeline{SendBackTo: map[string]string{"approve-spec": "spec", "approve-prod": "implement"}, Steps: []runnerv1.Step{
		{Name: "spec", Run: "true"}, {Name: "approve-spec", Gate: &runnerv1.Gate{Message: "Build this spec?"}},
		{Name: "implement", Run: "true"}, {Name: "approve-prod", Gate: &runnerv1.Gate{Message: "Deploy to production?"}}, {Name: "deploy", Run: "true"},
	}})
}

func (at decidedPlane) pause(t *testing.T, job, gate string) (run string) {
	t.Helper()
	taken := at.runner.Next(t)
	at.runner.Complete(t, taken.RunID, runnerv1.Completion{
		State: string(runs.Waiting), GateStep: gate, Checkpoint: &runnerv1.Checkpoint{FailedStep: gate, HeadSHA: judgedCommit, Patch: []byte(patchOfTheGate)},
	})
	at.WaitForState(t, job, stateWaiting)
	return taken.RunID
}

func (at decidedPlane) says(t *testing.T, args ...string) commandRun {
	t.Helper()
	return runWithInput(t, unreadInput{t}, append(append([]string{"job"}, args...), "--url", at.URL, "--token", at.member.Token)...)
}

func (at decidedPlane) whileAsked(t *testing.T, meanwhile func(), args ...string) (commandRun, string) {
	t.Helper()
	return askedPerson{typed: "y\n", whenAsked: meanwhile}.runs(t, append(append([]string{"job"}, args...), "--url", at.URL, "--token", at.member.Token)...)
}

func TestADecisionCountsOnlyForTheGateThatThePersonReadOnARealControlPlane(t *testing.T) {
	for name, more := range map[string][]string{"approve": nil, "deny": nil, "send-back": {"--message", "Not yet"}} {
		t.Run(name, func(t *testing.T) {
			at := twoGates(t)
			job := at.StartJob(t, planetest.NewJob("two-gates")).Id
			first := at.pause(t, job, "approve-spec")
			decide := append([]string{name, job}, more...)

			got, screen := at.whileAsked(t, func() {
				planetest.Must(t, at.Operator.Jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: job, RunId: first})
				at.pause(t, job, "approve-prod")
			}, decide...)

			requireSays(t, screen, "Build this spec?", first, "Load the config once", "config.go")
			requireCounts(t, screen, "config.go", 2, 1)
			if got.code != 4 {
				t.Errorf("got %+v, want exit code 4; the terminal shows:\n%s", got, screen)
			}
			if old := at.says(t, append(decide, "--run", first, "--yes")...); old.code != 4 {
				t.Errorf("the run of the first gate gives %+v, want exit code 4", old)
			}
			if page := at.Job(t, job); page.Job.State != stateWaiting || page.Job.Gate.GetStep() != "approve-prod" || len(page.Runs) != 2 {
				t.Errorf("job = %s at %q, want it still at approve-prod, which nobody read", page.Job.State, page.Job.Gate.GetStep())
			}

			second := at.Job(t, job).Job.Gate.GetRunId()
			last := at.says(t, append(decide, "--run", second, "--yes")...)
			if last.code != 0 {
				t.Fatalf("the run of the second gate gives %+v, want exit code 0", last)
			}
			requireSays(t, last.stderr, "Deploy to production?", second)
			want := map[string]tsunev1.JobState{"approve": stateQueued, "deny": stateCancelled, "send-back": stateQueued}[name]
			if page := at.WaitForState(t, job, want); name == "send-back" && !slices.ContainsFunc(page.History, func(entry *tsunev1.HistoryEntry) bool { return strings.Contains(entry.Body, "Not yet") }) {
				t.Errorf("history = %v, want the message of the person", page.History)
			}
			if again := at.says(t, append(decide, "--yes")...); again.code != 4 {
				t.Errorf("a second %s gives %+v, want exit code 4", name, again)
			}
		})
	}
}

func (at decidedPlane) judge(t *testing.T, job, commit string) {
	t.Helper()
	at.GitHub.SetBranchPRs("tsune/"+job, []map[string]any{{"number": 7, "state": "OPEN", "isCrossRepository": false, "headRefOid": commit, "url": pullURL}})
	at.runner.Complete(t, at.runner.Next(t).RunID, planetest.Succeeded("Opened PR #7."))
	judged := planetest.Succeeded("Left open: merge gate requires human review (high risk): Drops a column. " + pullURL)
	judged.Ship = &runnerv1.Ship{Verdict: runnerv1.ReviewAccepted, MergeGateDecision: "human_review", MergeGateRisk: "high", MergeGateReason: "Drops a column.", Head: commit}
	at.runner.Complete(t, at.runner.Next(t).RunID, judged)
	at.WaitForState(t, job, statePRReady)
}

func (at decidedPlane) merges() (sent []string) {
	for _, call := range at.GitHub.Calls() {
		if strings.HasPrefix(call, "pr merge ") {
			sent = append(sent, call)
		}
	}
	return sent
}

func TestAMergeCountsOnlyForTheCommitThatThePersonReadOnARealControlPlane(t *testing.T) {
	at := planeToDecideAt(t, factory.Pipeline{MergeGateRun: "merge", Steps: []runnerv1.Step{{Name: "checkout", Run: "true"}, {Name: "build", Run: "true"}, {Name: "merge", Run: "tsune merge"}}})
	job := at.StartJob(t, planetest.NewJob("merged")).Id
	at.judge(t, job, judgedCommit)

	got, screen := at.whileAsked(t, func() {
		planetest.Must(t, at.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job})
		at.judge(t, job, nextCommit)
	}, "merge", job)

	requireSays(t, screen, judgedCommit, "High risk", "Drops a column.", "#7", "since you read")
	old := at.says(t, "merge", job, "--commit", judgedCommit[:12], "--yes")
	if got.code != 4 || old.code != 4 || len(at.merges()) != 0 {
		t.Errorf("got %+v and %+v and the merges %q, want exit code 4 and no merge", got, old, at.merges())
	}

	if last := at.says(t, "merge", job, "--commit", nextCommit[:7], "--yes"); last.code != 0 {
		t.Errorf("the commit that the gate judged last gives %+v, want exit code 0", last)
	}
	if sent := at.merges(); len(sent) != 1 || !strings.Contains(sent[0], "--match-head-commit "+nextCommit) {
		t.Errorf("merges = %q, want one at %s", sent, nextCommit)
	}
}

func (at decidedPlane) hold(t *testing.T, job, finding string) {
	t.Helper()
	at.runner.Complete(t, at.runner.Next(t).RunID, runnerv1.Completion{
		State: string(runs.Failed), Error: "step publish: exit 1", FailedStep: "publish", PushHeld: &runnerv1.PushHeld{Findings: []string{finding}},
		Checkpoint: &runnerv1.Checkpoint{FailedStep: "publish", HeadSHA: "1111111", Patch: []byte(finding)},
	})
	at.WaitForState(t, job, stateFailed)
}

func TestOnlyTheHeldPushThatThePersonReadIsAllowedOnARealControlPlane(t *testing.T) {
	at := planeToDecideAt(t, factory.Pipeline{Steps: []runnerv1.Step{{Name: "implement", Run: "true"}, {Name: "publish", Run: "true"}}})
	job := at.StartJob(t, planetest.NewJob("held")).Id
	at.hold(t, job, "changes protected path go.mod")

	got, screen := at.whileAsked(t, func() {
		planetest.Must(t, at.Operator.Jobs.RerunJob, &tsunev1.RerunJobRequest{JobId: job})
		at.hold(t, job, "changes protected path go.sum")
	}, "rerun", job, "--allow-held-push")

	requireSays(t, screen, "changes protected path go.mod", "since you read")
	if page := at.Job(t, job); got.code != 4 || page.Job.State != stateFailed || len(page.Runs) != 2 {
		t.Errorf("got %+v and a %s job with %d runs, want exit code 4 and a job that did not run again", got, page.Job.State, len(page.Runs))
	}

	second := at.Job(t, job).Job.HeldPush.GetRunId()
	last := at.says(t, "rerun", job, "--allow-held-push", "--run", second, "--yes")
	if last.code != 0 {
		t.Fatalf("the push that the person read gives %+v, want exit code 0", last)
	}
	requireSays(t, last.stderr, "changes protected path go.sum")
	if run := at.runner.Next(t); run.PushAllowedBy == "" || !slices.Equal(run.PushAllowed, []string{"changes protected path go.sum"}) {
		t.Errorf("the run may push %q for %q, want only what the person read", run.PushAllowed, run.PushAllowedBy)
	}
}

func TestAPushThatIsNoLongerHeldIsRefusedWithTheStateOfTheJobOnARealControlPlane(t *testing.T) {
	for name, test := range map[string]struct {
		again func(job string, held *tsunev1.HeldPush) *tsunev1.RerunJobRequest
		fails string
	}{
		"somebody else allowed it": {func(job string, held *tsunev1.HeldPush) *tsunev1.RerunJobRequest {
			return &tsunev1.RerunJobRequest{JobId: job, FromStep: held.GetStep(), AllowHeldPush: true, RunId: held.GetRunId()}
		}, "publish"},
		"a plain rerun failed at an earlier step": {func(job string, _ *tsunev1.HeldPush) *tsunev1.RerunJobRequest {
			return &tsunev1.RerunJobRequest{JobId: job}
		}, "implement"},
	} {
		t.Run(name, func(t *testing.T) {
			at := planeToDecideAt(t, factory.Pipeline{Steps: []runnerv1.Step{{Name: "implement", Run: "true"}, {Name: "publish", Run: "true"}}})
			job := at.StartJob(t, planetest.NewJob("no-longer-held")).Id
			at.hold(t, job, "changes protected path go.mod")
			held := at.Job(t, job).Job.HeldPush

			got, screen := at.whileAsked(t, func() {
				planetest.Must(t, at.Operator.Jobs.RerunJob, test.again(job, held))
				at.runner.Complete(t, at.runner.Next(t).RunID, runnerv1.Completion{
					State: string(runs.Failed), Error: "exit 1", FailedStep: test.fails, Checkpoint: &runnerv1.Checkpoint{FailedStep: test.fails, HeadSHA: "2222222", Patch: []byte("p")},
				})
				at.WaitForState(t, job, stateFailed)
			}, "rerun", job, "--allow-held-push")

			requireSays(t, lastError(t, screen), "no push was held", "The state of the job is now failed", "tsune job show "+job)
			if page := at.Job(t, job); got.code != 4 || page.Job.State != stateFailed || len(page.Runs) != 2 {
				t.Errorf("got %+v and a %s job with %d runs, want exit code 4 and a job that did not run again", got, page.Job.State, len(page.Runs))
			}
		})
	}
}

func TestAPersonWithoutTheRightDecidesNothingOnARealControlPlane(t *testing.T) {
	plane, github := realPlane(t)
	github.SetPermission(planetest.Repository, "2", forge.PermissionRead)
	runner := plane.NewRunner(t, "runner-1")
	open := startIn(t, plane, planetest.Repository)
	pausesWith(t, runner, runnerv1.Checkpoint{HeadSHA: judgedCommit, Patch: []byte(patchOfTheGate)})
	plane.WaitForState(t, open.Id, stateWaiting)
	hidden := startIn(t, plane, hiddenRepository)
	pausesWith(t, runner, runnerv1.Checkpoint{HeadSHA: judgedCommit, Patch: []byte(patchOfTheGate)})
	plane.WaitForState(t, hidden.Id, stateWaiting)
	member := plane.TokenOf(t, plane.NewTeam(t).Member, identity.ScopeRun)

	for name, call := range decisionCases() {
		if slices.Contains([]string{"approve", "deny"}, name) {
			got := runAs(t, plane, member, call.command, open.Id, "--yes", "--json")
			requireErrorObject(t, got, 6, "not_allowed")
			if got.code != 6 || got.stdout != "" {
				t.Errorf("%s gives %+v, want exit code 6", name, got)
			}
		}
		got := runAs(t, plane, member, slices.Concat([]string{call.command, hidden.Id, "--yes", "--json"}, call.more)...)
		if said := requireError(t, got, 3, "not_found"); strings.Contains(said, hiddenRepository) {
			t.Errorf("%s names a hidden repository: %s", name, said)
		}
	}
	for _, id := range []string{open.Id, hidden.Id} {
		if page := plane.Job(t, id); page.Job.State != stateWaiting || page.Job.Gate.GetRunId() == "" {
			t.Errorf("job %s is %s, want it still at its gate", id, page.Job.State)
		}
	}
}
