package cli

import (
	"strings"
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func atAGateThatTakesNoApproval() *tsunev1.GetJobResponse {
	page := atAGateToDecide()
	page.Job.Gate.ApprovalRefused = "The pipeline changed at step \"new\".\x1b[2J Send back, with a message, keeps the change and goes on from step \"build\"."
	return page
}

func TestApproveSaysWhyTheServerRefusesItAndSendsNothing(t *testing.T) {
	plane := decisionsOf(atAGateThatTakesNoApproval())
	url := plane.serve(t).URL

	onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, "approve", jobID)
	requireNotAsked(t, onScreen, screen, 4)
	requireSays(t, screen, `pipeline changed at step "new"`, `goes on from step "build"`)

	for _, more := range [][]string{{"--yes"}, {"--yes", "--run", lastRun}, {"--yes", "--json"}} {
		got := decideAt(t, url, append([]string{"approve", jobID}, more...)...)
		if got.code != 4 || got.stdout != "" {
			t.Errorf("%q gives %+v, want exit code 4 and nothing on stdout", more, got)
		}
		requireNoControls(t, got.stderr)
		requireSays(t, got.stderr, "The pipeline changed at step", "keeps the change and goes on from step")
	}
	plane.requireNothing(t)
}

func TestARefusedApprovalLeavesDenyAndSendBack(t *testing.T) {
	for _, name := range []string{"deny", "send-back"} {
		t.Run(name, func(t *testing.T) {
			call := decisionCases()[name]
			plane := decisionsOf(atAGateThatTakesNoApproval())
			got := decideAt(t, plane.serve(t).URL, call.args("--yes")...)
			if got.code != 0 {
				t.Errorf("got %+v, want exit code 0", got)
			}
			if name == "send-back" && !strings.Contains(got.stderr, "build") {
				t.Errorf("the question is %q, want the step where the job goes back to", got.stderr)
			}
			plane.requireOnly(t, call.request)
		})
	}
}

func aHeldPushOfAStepThatIsGone() *tsunev1.GetJobResponse {
	page := heldJob()
	page.RerunSteps = []string{"plan", "build it"}
	return page
}

func TestAHeldPushOfAStepThatIsGoneNamesTheCommandThatKeepsTheChange(t *testing.T) {
	const keeps = "tsune job rerun " + jobID + " --from 'build it'"
	for name, runID := range map[string]string{"with a run": lastRun, "held before an update": ""} {
		t.Run(name, func(t *testing.T) {
			page := aHeldPushOfAStepThatIsGone()
			page.Job.HeldPush.RunId = runID
			plane := decisionsOf(page)
			got := decideAt(t, plane.serve(t).URL, "rerun", jobID, "--allow-held-push", "--yes")
			requireSays(t, requireNotAsked(t, got, "", 4), "nobody can allow", keeps)
			plane.requireNothing(t)

			shown := requireAnswer(t, runJob(t, planeWith(page).serve(t).URL, "show", jobID))
			requireSays(t, shown, "nobody can allow", keeps)
			if strings.Contains(shown, "--allow-held-push") {
				t.Errorf("show offers an allowance that Tsune refuses:\n%s", shown)
			}
		})
	}
}

func TestShowRunsAFailedJobAgainFromTheStepThatKeepsItsChange(t *testing.T) {
	page := failedJob()
	page.RerunSteps = []string{"plan", "build"}
	requireSays(t, requireAnswer(t, runJob(t, planeWith(page).serve(t).URL, "show", jobID)), "tsune job rerun "+jobID+" --from build")
}

func TestAMergeOfAFailedJobSaysThatTheJobFailed(t *testing.T) {
	page := failedJob()
	page.Job.PullRequest = &tsunev1.PullRequest{Number: 42, Url: "https://github.com/harbor/api/pull/42"}
	plane := decisionsOf(page)
	got := decideAt(t, plane.serve(t).URL, "merge", jobID, "--yes")
	said := requireNotAsked(t, got, "", 4)
	requireSays(t, said, "the job failed", "does not merge its pull request", "tsune job show "+jobID)
	plane.requireNothing(t)
}
