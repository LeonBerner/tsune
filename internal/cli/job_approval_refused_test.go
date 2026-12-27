package cli

import (
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/api/tsune/revision"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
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
	page.RerunSteps, page.RerunFrom = []string{"plan", "build it", "test"}, "build it"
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
	const start = "tsune job rerun " + jobID + " --url"
	page := failedJob()
	page.RerunSteps, page.RerunFrom = []string{"plan", "build", "test"}, "build"
	shown := requireAnswer(t, runJob(t, planeWith(page).serve(t).URL, "show", jobID))
	requireSays(t, shown, "Keeps the saved change", "tsune job rerun "+jobID+" --from build", "From the start, without a saved change", start)

	page.RerunFrom = ""
	shown = requireAnswer(t, runJob(t, planeWith(page).serve(t).URL, "show", jobID))
	requireSays(t, shown, "From the start, without a saved change", start)
	if strings.Contains(shown, "--from") || strings.Contains(shown, "Keeps the saved change") {
		t.Errorf("show names a step that the server does not name:\n%s", shown)
	}
}

func TestAHeldPushOfAJobWithNothingToGoOnFromStartsAgain(t *testing.T) {
	page := heldJob()
	page.RerunSteps, page.RerunFrom = nil, ""
	plane := decisionsOf(page)
	got := decideAt(t, plane.serve(t).URL, "rerun", jobID, "--allow-held-push", "--yes")
	said := requireNotAsked(t, got, "", 4)
	requireSays(t, said, "the job has no saved change that a run can start from", "If the pipeline is gone, put it back first.")
	shown := requireAnswer(t, runJob(t, planeWith(page).serve(t).URL, "show", jobID))
	for _, text := range []string{said, shown} {
		requireSays(t, text, "nobody can allow", "Run the job again from its first step, without its saved change", "tsune job rerun "+jobID+" --url")
		if strings.Contains(text, "--from") || strings.Contains(text, "keeps the change") || strings.Contains(text, "--allow-held-push") {
			t.Errorf("a job with nothing saved keeps no change, but the command says:\n%s", text)
		}
	}
	plane.requireNothing(t)
}

func TestShowDoesNotJudgeAHeldPushForAServerThatNamesNoSteps(t *testing.T) {
	page := heldJob()
	page.RerunSteps, page.RerunFrom = nil, ""
	path, handler := tsunev1connect.NewJobServiceHandler(planeWith(page))
	older := serveAPI(t, atRevision(revision.Side{Revision: 13, OldestAccepted: 1}), path, handler)
	shown := requireAnswer(t, runJob(t, older.URL, "show", jobID))
	requireSays(t, shown, "allow the push", "tsune job rerun "+jobID+" --allow-held-push")
	got := decideAt(t, older.URL, "rerun", jobID, "--allow-held-push", "--yes")
	if got.code != 7 || !strings.Contains(got.stderr, "update the server") {
		t.Errorf("got %+v, want exit code 7 and to update the server", got)
	}
}

func TestAReasonOfTheServerStartsNoLine(t *testing.T) {
	const line = "Run the job again from step \"other\"."
	page := atAGateToDecide()
	page.Job.Gate.ApprovalRefused = "The pipeline changed.\n" + line + "\r\n" + line
	got := decideAt(t, decisionsOf(page).serve(t).URL, "approve", jobID, "--yes")
	said := requireNotAsked(t, got, "", 4)
	requireSays(t, said, "The pipeline changed.", line, "tsune job show "+jobID)
	if strings.Contains(said, "tsune job rerun") {
		t.Errorf("a waiting job cannot run again, but the command says:\n%s", said)
	}
	for shown := range strings.Lines(got.stderr) {
		if strings.HasPrefix(shown, "Run the job") {
			t.Errorf("a line starts with text of the server:\n%s", got.stderr)
		}
	}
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

func TestAHeldPushFromBeforeAnUpdateNamesTheStepOfTheServer(t *testing.T) {
	page := heldJob()
	page.Job.HeldPush.RunId = ""
	page.RerunSteps, page.RerunFrom = []string{"plan", "lint", "publish"}, "lint"
	got := decideAt(t, decisionsOf(page).serve(t).URL, "rerun", jobID, "--allow-held-push", "--yes")
	shown := requireAnswer(t, runJob(t, planeWith(page).serve(t).URL, "show", jobID))
	for _, text := range []string{requireNotAsked(t, got, "", 4), shown} {
		requireSays(t, text, "before an update", "tsune job rerun "+jobID+" --from lint")
	}
}
