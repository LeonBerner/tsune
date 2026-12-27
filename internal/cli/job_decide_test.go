package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
)

func TestOnlyAYesSendsADecisionAndItNamesWhatThePersonRead(t *testing.T) {
	const ctrlD = "\x04"
	for name, call := range decisionCases() {
		for typed, sends := range map[string]bool{
			"y\n": true, "yes\n": true, "Y\n": true, " YES \n": true, "n\n": false, "no\n": false, "\n": false, "yep\n": false, "approve\n": false, jobID + "\n": false, ctrlD: false, "y" + ctrlD + ctrlD: false,
		} {
			for _, named := range [][]string{nil, {call.flag, call.read}} {
				t.Run(fmt.Sprintf("%s %q/%q", name, named, typed), func(t *testing.T) {
					plane := decisionsOf(call.page())
					got, screen := askedPerson{typed: typed}.decides(t, plane.serve(t).URL, call.args(named...)...)
					requireSays(t, screen, asksHere)
					if sends {
						plane.requireOnly(t, call.request)
						if got.code != 0 {
							t.Errorf("exit code = %d, want 0; the terminal shows:\n%s", got.code, screen)
						}
						requireSays(t, got.stdout, jobID, `"Add a retry"`, call.done)
						return
					}
					plane.requireNothing(t)
					if got.code != 4 || got.stdout != "" {
						t.Errorf("got %+v, want exit code 4 and nothing on stdout; the terminal shows:\n%s", got, screen)
					}
					requireSays(t, screen, "tsune: ", "nothing changed")
				})
			}
		}
	}
}

func TestADecisionWithNobodyToAskNeedsYes(t *testing.T) {
	for name, call := range decisionCases() {
		for way, test := range map[string]struct {
			terminal answers
			args     []string
		}{
			"a script that pipes a yes": {answers{}, nil},
			"nobody sees the question":  {answers{stdin: true}, nil},
			"nobody can type":           {answers{stderr: true}, nil},
			"a program that reads JSON": {answers{typed: "y\n", stdin: true, stderr: true}, []string{"--json"}},
			"a script that names it":    {answers{}, []string{call.flag, call.read}},
		} {
			t.Run(name+"/"+way, func(t *testing.T) {
				plane := decisionsOf(call.page())
				got, seen := runWithTerminal(t, test.terminal, jobArgs(plane.serve(t).URL, call.args(test.args...)...)...)
				plane.requireNothing(t)
				if got.code != 2 || got.stdout != "" || strings.Contains(got.stderr+seen, "[y/N]") {
					t.Errorf("got %+v and the terminal shows %q, want exit code 2 and no question", got, seen)
				}
				requireSays(t, got.stderr+seen, "--yes")
			})
		}
	}
}

func TestYesSendsAndPrintsWhatTheCommandItselfRead(t *testing.T) {
	_, configPath := otherFolder(t)
	for name, call := range decisionCases() {
		for _, named := range [][]string{nil, {call.flag, call.read}} {
			for _, job := range []string{jobID, "5be2", "tsune/" + jobID} {
				t.Run(fmt.Sprintf("%s %q %s", name, named, job), func(t *testing.T) {
					plane := decisionsOf(call.page())
					url := plane.serve(t).URL
					args := slices.Concat([]string{call.command, job}, call.more, named, []string{"--yes", "--config", configPath})

					text := decideAt(t, url, args...)

					plane.requireOnly(t, call.request)
					requireNoControls(t, text.stderr)
					if text.code != 0 || strings.Contains(text.stderr, "[y/N]") || strings.Contains(text.stderr, "tsune: ") {
						t.Fatalf("got %+v, want exit code 0 and no question", text)
					}
					requireSays(t, text.stderr, "Add a retry", jobID, call.read)
					requireSays(t, text.stdout, jobID, `"Add a retry"`, call.done)
					requireNextCommands(t, text.stdout, configPath, "tsune job show "+jobID)

					asJSON := decideAt(t, url, append(args, "--json")...)

					if asJSON.code != 0 {
						t.Fatalf("got %+v, want exit code 0", asJSON)
					}
					requireMessage(t, asJSON.stdout, plane.answered)
					requireSays(t, asJSON.stderr, call.read)
				})
			}
		}
	}
}

func TestARunOrACommitThatTheJobLeftSendsNothing(t *testing.T) {
	for name, call := range decisionCases() {
		wrong := []string{firstRun, nextRun, call.read[:len(call.read)-1], call.read + "0", otherJob}
		if call.command == "merge" {
			wrong = []string{nextCommit, nextCommit[:7], judgedCommit[:9] + "0", judgedCommit + "0", judgedCommit[1:20]}
		}
		for _, read := range wrong {
			t.Run(name+"/"+read, func(t *testing.T) {
				plane := decisionsOf(call.page())
				url := plane.serve(t).URL
				args := call.args(call.flag, read)

				onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, args...)

				requireNotAsked(t, onScreen, screen, 4)
				text := decideAt(t, url, append(args, "--yes")...)
				said := requireNotAsked(t, text, "", 4)
				requireSays(t, said, jobID, read, call.read, "tsune job show "+jobID)
				got := decideAt(t, url, append(args, "--yes", "--json")...)
				if got.code != 4 || got.stdout != "" {
					t.Errorf("got %+v, want exit code 4 and nothing on stdout", got)
				}
				requireErrorObject(t, got, 4, "refused")
				plane.requireNothing(t)
			})
		}
	}
}

func TestAStartOfTheCommitMergesTheWholeCommit(t *testing.T) {
	call := decisionCases()["merge"]
	for _, start := range []string{judgedCommit[:7], judgedCommit[:12], judgedCommit} {
		plane := decisionsOf(call.page())
		if got := decideAt(t, plane.serve(t).URL, call.args("--commit", start, "--yes")...); got.code != 0 {
			t.Errorf("--commit %s gives %+v, want exit code 0", start, got)
		}
		plane.requireOnly(t, call.request)
	}
}

func TestAWrongFlagOfADecisionSendsNothing(t *testing.T) {
	const gate, merge, push = "gate", "merge", "push"
	pages := map[string]func() *tsunev1.GetJobResponse{gate: atAGateToDecide, merge: judgedJob, push: heldJob}
	for name, test := range map[string]struct {
		page string
		args []string
		says string
	}{
		"approve, an empty run":              {gate, []string{"approve", jobID, "--run", ""}, "--run"},
		"deny, an empty run":                 {gate, []string{"deny", jobID, "--run", ""}, "--run"},
		"send back, an empty run":            {gate, []string{"send-back", jobID, "--message", "No", "--run", ""}, "--run"},
		"held push, an empty run":            {push, []string{"rerun", jobID, "--allow-held-push", "--run", ""}, "--run"},
		"merge, an empty commit":             {merge, []string{"merge", jobID, "--commit", ""}, "--commit"},
		"merge, a commit that is too short":  {merge, []string{"merge", jobID, "--commit", judgedCommit[:6]}, "7"},
		"merge, a branch":                    {merge, []string{"merge", jobID, "--commit", "tsune/work"}, "--commit"},
		"merge, a run":                       {merge, []string{"merge", jobID, "--run", lastRun}, "run"},
		"approve, a commit":                  {gate, []string{"approve", jobID, "--commit", judgedCommit}, "commit"},
		"approve, a reason that is cut":      {gate, []string{"approve", jobID, "--reason", strings.Repeat("a", 1025)}, "1024"},
		"deny, a reason that is cut":         {gate, []string{"deny", jobID, "--reason", strings.Repeat("ü", 513)}, "1024"},
		"deny, a reason that is not UTF-8":   {gate, []string{"deny", jobID, "--reason", "caf\xe9"}, "UTF-8"},
		"send back, no message":              {gate, []string{"send-back", jobID}, "--message"},
		"send back, an empty message":        {gate, []string{"send-back", jobID, "--message", " \n"}, "empty"},
		"send back, a message not in UTF-8":  {gate, []string{"send-back", jobID, "--message", "caf\xe9"}, "UTF-8"},
		"send back, a message too long":      {gate, []string{"send-back", jobID, "--message", strings.Repeat("a", 4097)}, "4096"},
		"send back, a message in no quotes":  {gate, []string{"send-back", jobID, "--message", "Use", "the", "other", "API"}, ""},
		"held push, a step":                  {push, []string{"rerun", jobID, "--allow-held-push", "--from", "implement"}, "--from"},
		"held push, a wrong budget":          {push, []string{"rerun", jobID, "--allow-held-push", "--budget-usd", "-1"}, "budget"},
		"a rerun that allows nothing, a run": {push, []string{"rerun", jobID, "--run", lastRun}, "--allow-held-push"},
		"no job":                             {gate, []string{"approve"}, "tsune job approve"},
		"two jobs":                           {gate, []string{"merge", jobID, otherJob}, "tsune job merge"},
	} {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(pages[test.page]())
			got := decideAt(t, plane.serve(t).URL, append(test.args, "--yes", "--json")...)
			requireSays(t, requireError(t, got, 2, "usage"), test.says)
			plane.requireNothing(t)
			if len(got.stderr) > 2000 {
				t.Errorf("stderr has %d bytes, want no copy of the text", len(got.stderr))
			}
		})
	}
}

func TestTheWordsOfThePersonArriveAsTheyAre(t *testing.T) {
	reason := strings.Repeat("a", 1000) + "\n--yes $(x) ü"
	for name, test := range map[string]struct {
		page  func() *tsunev1.GetJobResponse
		stdin string
		args  []string
		want  proto.Message
	}{
		"approve": {atAGateToDecide, "", []string{"approve", jobID, "--reason", reason}, &tsunev1.ApproveGateRequest{JobId: jobID, RunId: lastRun, Reason: reason}},
		"deny":    {atAGateToDecide, "", []string{"deny", jobID, "--reason", reason}, &tsunev1.DenyGateRequest{JobId: jobID, RunId: lastRun, Reason: reason}},
		"stdin":   {atAGateToDecide, textLikeACommand, []string{"send-back", jobID, "--message", "-"}, &tsunev1.SendBackGateRequest{JobId: jobID, RunId: lastRun, Message: textLikeACommand}},
		"a flag":  {atAGateToDecide, "", []string{"send-back", jobID, "--message", textLikeACommand}, &tsunev1.SendBackGateRequest{JobId: jobID, RunId: lastRun, Message: textLikeACommand}},
		"budget": {heldJob, "", []string{"rerun", jobID, "--allow-held-push", "--budget-usd", "2.5"}, &tsunev1.RerunJobRequest{
			JobId: jobID, FromStep: "publish", AllowHeldPush: true, RunId: lastRun, Budget: &tsunev1.Budget{Usd: new(2.5)},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(test.page())
			stdin := map[bool]string{true: test.stdin, false: ""}[name == "stdin"]
			if got := runChange(t, plane.serve(t).URL, strings.NewReader(stdin), append(test.args, "--yes")...); got.code != 0 {
				t.Errorf("got %+v, want exit code 0", got)
			}
			plane.requireOnly(t, test.want)
		})
	}
}

func TestAMessageFromAPipeNeedsYesBeforeTheCommandReadsIt(t *testing.T) {
	plane := decisionsOf(atAGateToDecide())
	requireSays(t, requireError(t, decideAt(t, plane.serve(t).URL, "send-back", jobID, "--message", "-", "--json"), 2, "usage"), "--yes")
	plane.requireNothing(t)
}

func TestARerunThatAllowsNothingAsksNothing(t *testing.T) {
	plane := decisionsOf(heldJob())
	requireAnswer(t, decideAt(t, plane.serve(t).URL, "rerun", jobID))
	plane.requireOnly(t, &tsunev1.RerunJobRequest{JobId: jobID})
}

func TestAJobThatMovesOnWhileTheQuestionIsOpenKeepsItsNewQuestion(t *testing.T) {
	_, configPath := otherFolder(t)
	for name, call := range decisionCases() {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(call.page())
			server := plane.serve(t)
			reads := 0
			got, screen := askedPerson{typed: "y\n", whenAsked: func() {
				reads = callsOf(server, tsunev1connect.JobServiceGetGateChangeProcedure)
				plane.becomes(call.moved())
			}}.decides(t, server.URL, call.args("--config", configPath)...)
			plane.requireOnly(t, call.request)
			if got.code != 4 || got.stdout != "" || strings.Count(screen, asksHere) != 1 {
				t.Errorf("got %+v, want exit code 4, one question and nothing on stdout; the terminal shows:\n%s", got, screen)
			}
			said := lastError(t, screen)
			requireSays(t, said, jobID, "since you read")
			requireNextCommands(t, said, configPath, "tsune job show "+jobID)
			if strings.Contains(said, "may have") {
				t.Errorf("the command says %q, and the server did refuse", said)
			}
			if after := callsOf(server, tsunev1connect.JobServiceGetGateChangeProcedure); after != reads {
				t.Errorf("the command reads the change %d times after the question, want none", after-reads)
			}
		})
	}
}

func TestADecisionOfSomebodyElseInBetweenIsNamed(t *testing.T) {
	for _, name := range atGate {
		for decision, word := range map[tsunev1.GateDecision]string{
			tsunev1.GateDecision_GATE_DECISION_APPROVED: "approved", tsunev1.GateDecision_GATE_DECISION_DENIED: "denied",
		} {
			t.Run(name+"/"+word, func(t *testing.T) {
				call := decisionCases()[name]
				plane := decisionsOf(call.page())
				decided := call.page()
				decided.Job.State, decided.Job.Group = stateRunning, inWorking
				decided.Job.Gate = &tsunev1.Gate{Decision: decision, DecidedBy: "bea" + hostile, DecidedAt: timestamppb.New(startedAt)}
				got, screen := askedPerson{typed: "y\n", whenAsked: func() { plane.becomes(decided) }}.decides(t, plane.serve(t).URL, call.args()...)
				plane.requireOnly(t, call.request)
				if got.code != 4 || got.stdout != "" {
					t.Errorf("got %+v, want exit code 4 and nothing on stdout", got)
				}
				requireLine(t, lastError(t, screen), "bea", word, "approve-spec", "2026-12-01T09:00:00Z")
			})
		}
	}
}

func TestAGateThatTimedOutInBetweenIsNotCalledADenial(t *testing.T) {
	for _, name := range atGate {
		call := decisionCases()[name]
		plane := decisionsOf(call.page())
		ended := call.page()
		ended.Job.State, ended.Job.Group = stateCancelled, inEnded
		ended.Job.Gate = &tsunev1.Gate{Decision: tsunev1.GateDecision_GATE_DECISION_TIMED_OUT, DecidedAt: timestamppb.New(startedAt)}
		got, screen := askedPerson{typed: "y\n", whenAsked: func() { plane.becomes(ended) }}.decides(t, plane.serve(t).URL, call.args()...)
		said := lastError(t, screen)
		requireSays(t, said, "Since then, the gate timed out at 2026-12-01T09:00:00Z")
		if got.code != 4 || strings.Contains(said, "denied") || strings.Contains(said, "somebody") {
			t.Errorf("%s: exit code = %d and the command says %q, want 4 and no person who decided", name, got.code, said)
		}
	}
}

func TestAnEarlierGateIsNoReasonForARefusal(t *testing.T) {
	for _, name := range []string{"merge", "held push"} {
		t.Run(name, func(t *testing.T) {
			call := decisionCases()[name]
			before, after := call.page(), call.moved()
			for _, page := range []*tsunev1.GetJobResponse{before, after} {
				page.Job.Gate = &tsunev1.Gate{Decision: tsunev1.GateDecision_GATE_DECISION_APPROVED, DecidedBy: "bea", DecidedAt: timestamppb.New(startedAt)}
			}
			plane := decisionsOf(before)
			got, screen := askedPerson{typed: "y\n", whenAsked: func() { plane.becomes(after) }}.decides(t, plane.serve(t).URL, call.args()...)
			plane.requireOnly(t, call.request)
			said := lastError(t, screen)
			requireSays(t, said, "The state of the job is now "+stateWord(after.Job.State))
			for _, wrong := range []string{"bea", "approved", "You read the gate", "Since then"} {
				if strings.Contains(said, wrong) {
					t.Errorf("the command says %q, and the gate was decided long before the question", said)
				}
			}
			if got.code != 4 {
				t.Errorf("exit code = %d, want 4", got.code)
			}
		})
	}
}

func TestAReasonOfTheServerEndsWithOneFullStop(t *testing.T) {
	for name, call := range decisionCases() {
		for _, reason := range []string{"no saved checkpoint is available. Cancel the job and run it again.", "the job is still running"} {
			plane := decisionsOf(call.page())
			plane.refusal = connect.NewError(connect.CodeFailedPrecondition, errors.New(reason))
			said := requireErrorObject(t, decideAt(t, plane.serve(t).URL, call.args("--yes", "--json")...), 4, "refused")
			requireSays(t, said, strings.TrimSuffix(reason, ".")+". The state of the job is now ")
			if strings.Contains(said, "..") {
				t.Errorf("%s: the error has two full stops: %q", name, said)
			}
		}
	}
}

func TestADecisionThatTheJobDoesNotWaitForIsNotAsked(t *testing.T) {
	_, configPath := otherFolder(t)
	noWayBack, decided := atAGateToDecide(), atAGateToDecide()
	noWayBack.Job.Gate.SendBackTo = ""
	decided.Job.State, decided.Job.Group = stateRunning, inWorking
	decided.Job.Gate = &tsunev1.Gate{Decision: tsunev1.GateDecision_GATE_DECISION_APPROVED, DecidedBy: "bea"}
	pages := map[string]*tsunev1.GetJobResponse{
		"a gate": atAGateToDecide(), "a pull request": judgedJob(), "a held push": heldJob(), "a decided gate": decided,
		"a running job": jobIn(jobID, stateRunning, inWorking), "a job that is done": jobIn(jobID, stateDone, inEnded), "a failed job": failedJob(),
	}
	fits := map[string]string{"approve": "a gate", "deny": "a gate", "send-back": "a gate", "merge": "a pull request", "held push": "a held push"}
	try := func(t *testing.T, call decisionCase, page *tsunev1.GetJobResponse) {
		plane := decisionsOf(page)
		url := plane.serve(t).URL
		onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, call.args("--config", configPath)...)
		for _, said := range []string{
			requireNotAsked(t, onScreen, screen, 4),
			requireNotAsked(t, decideAt(t, url, call.args("--yes", "--config", configPath)...), "", 4),
			requireErrorObject(t, decideAt(t, url, call.args("--yes", "--json", "--config", configPath)...), 4, "refused"),
		} {
			requireSays(t, said, jobID, stateWord(page.Job.State))
			requireNextCommands(t, said, configPath, "tsune job show "+jobID)
		}
		plane.requireNothing(t)
	}
	for name, call := range decisionCases() {
		for kind, page := range pages {
			if kind != fits[name] {
				t.Run(name+"/"+kind, func(t *testing.T) { try(t, call, page) })
			}
		}
	}
	t.Run("send-back/a gate with no step to send back to", func(t *testing.T) { try(t, decisionCases()["send-back"], noWayBack) })
}

func TestADecisionThatCannotNameWhatThePersonReadSaysWhatToDo(t *testing.T) {
	_, configPath := otherFolder(t)
	for name, says := range map[string][]string{
		"approve": {"names no run"}, "deny": {"names no run"}, "send-back": {"names no run"},
		"merge": {"merge gate", "on the forge", pullURL}, "held push": {"before an update", "tsune job rerun " + jobID, "--from publish"},
	} {
		t.Run(name, func(t *testing.T) {
			call := decisionCases()[name]
			page := call.page()
			page.Job.MergeGate = nil
			if page.Job.Gate != nil {
				page.Job.Gate.RunId = ""
			}
			if page.Job.HeldPush != nil {
				page.Job.HeldPush.RunId = ""
			}
			plane := decisionsOf(page)
			url := plane.serve(t).URL
			onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, call.args("--config", configPath)...)
			for _, said := range []string{
				requireNotAsked(t, onScreen, screen, 4),
				requireNotAsked(t, decideAt(t, url, call.args("--yes", "--config", configPath)...), "", 4),
				requireNotAsked(t, decideAt(t, url, call.args("--yes", "--config", configPath, call.flag, call.read)...), "", 4),
			} {
				requireSays(t, said, says...)
				requireCommandsExist(t, said)
			}
			plane.requireNothing(t)
		})
	}
}

func TestAServerThatIsTooOldForTheDecisionGetsNothing(t *testing.T) {
	for name, call := range decisionCases() {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(call.page())
			old := plane.serveAt(t, call.needs-1)
			for _, more := range [][]string{{"--yes"}, {"--yes", call.flag, call.read}} {
				said := requireNotAsked(t, decideAt(t, old.URL, call.args(more...)...), "", 7)
				requireSays(t, said, "update the server", fmt.Sprintf("revision %d or later", call.needs))
			}
			for _, sent := range old.seen() {
				if sent.path != getServerPath {
					t.Errorf("the command calls %s on a server that is too old", sent.path)
				}
			}
			if got := decideAt(t, plane.serveAt(t, call.needs).URL, call.args("--yes")...); got.code != 0 {
				t.Errorf("a server of revision %d gives %+v, want exit code 0", call.needs, got)
			}
		})
	}
}

func TestAChangeThatNobodyCanReadIsNotAskedAbout(t *testing.T) {
	for reason, test := range map[string]struct {
		spoil func(plane *decisionsPlane)
		exit  int
		kind  string
		says  string
	}{
		"the forge is silent": {func(plane *decisionsPlane) {
			plane.unread = connect.NewError(connect.CodeUnavailable, errors.New("github.com does not answer"))
		}, 5, "unavailable", "github.com does not answer"},
		"no checkpoint": {func(plane *decisionsPlane) {
			plane.unread = connect.NewError(connect.CodeFailedPrecondition, errors.New("no saved checkpoint is available to resume from. Cancel the job and run it again."))
		}, 4, "refused", "Cancel the job and run it again"},
		"somebody decided between the two reads": {func(plane *decisionsPlane) {
			plane.unread = connect.NewError(connect.CodeFailedPrecondition, errors.New("the job is not waiting at a gate"))
		}, 4, "refused", "not waiting at a gate"},
		"the server fails": {func(plane *decisionsPlane) {
			plane.unread = connect.NewError(connect.CodeInternal, errors.New("internal error"))
		}, 1, "failed", "internal error"},
		"no repository": {func(plane *decisionsPlane) {
			plane.shown = &tsunev1.GetGateChangeResponse{RunId: lastRun, NoRepository: true}
		}, 4, "refused", "no Git repository"},
	} {
		for _, name := range atGate {
			t.Run(name+"/"+reason, func(t *testing.T) {
				call := decisionCases()[name]
				plane := decisionsOf(call.page())
				test.spoil(plane)
				url := plane.serve(t).URL
				onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, call.args()...)
				for _, said := range []string{
					requireNotAsked(t, onScreen, screen, test.exit),
					requireNotAsked(t, decideAt(t, url, call.args("--yes")...), "", test.exit),
					requireNotAsked(t, decideAt(t, url, call.args("--yes", "--run", lastRun)...), "", test.exit),
					requireErrorObject(t, decideAt(t, url, call.args("--yes", "--json")...), test.exit, test.kind),
				} {
					requireSays(t, said, "cannot show", "change", test.says, "tsune job show "+jobID, "web app", url+"/#/jobs/"+jobID)
					if strings.Contains(said, "..") {
						t.Errorf("the error has two full stops: %q", said)
					}
				}
				plane.requireNothing(t)
			})
		}
	}
}

func TestAHeldPushWithNoFindingIsNotAskedAbout(t *testing.T) {
	page := heldJob()
	page.Job.HeldPush.Findings = nil
	plane := decisionsOf(page)
	url := plane.serve(t).URL
	onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, "rerun", jobID, "--allow-held-push")
	for _, said := range []string{requireNotAsked(t, onScreen, screen, 4), requireNotAsked(t, decideAt(t, url, "rerun", jobID, "--allow-held-push", "--yes"), "", 4)} {
		requireSays(t, said, "cannot show", "push guard", url+"/#/jobs/"+jobID)
	}
	plane.requireNothing(t)
}

func TestTheChangeOfAnotherRunIsNotShownForThisGate(t *testing.T) {
	for _, name := range atGate {
		call := decisionCases()[name]
		plane := decisionsOf(call.page())
		plane.shown.RunId = nextRun
		url := plane.serve(t).URL
		onScreen, screen := askedPerson{typed: "y\n"}.decides(t, url, call.args()...)
		requireSays(t, requireNotAsked(t, onScreen, screen, 4), "tsune job show "+jobID)
		requireNotAsked(t, decideAt(t, url, call.args("--yes")...), "", 4)
		plane.requireNothing(t)
	}
}

func TestADecisionWhoseAnswerGotLostIsNotSentAgain(t *testing.T) {
	wait := operatorCallTimeout
	operatorCallTimeout = 300 * time.Millisecond
	t.Cleanup(func() { operatorCallTimeout = wait })
	_, configPath := otherFolder(t)
	for reason, test := range map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request) bool
		exit   int
		kind   string
	}{
		"the connection breaks": {func(http.ResponseWriter, *http.Request) bool { return false }, 5, "unreachable"},
		"the server hangs":      {func(_ http.ResponseWriter, r *http.Request) bool { <-r.Context().Done(); return false }, 5, "unreachable"},
		"the server fails": {func(w http.ResponseWriter, r *http.Request) bool {
			refuseWith(connect.CodeInternal, "internal error")(w, r)
			return true
		}, 1, "failed"},
	} {
		for name, call := range decisionCases() {
			t.Run(name+"/"+reason, func(t *testing.T) {
				plane := decisionsOf(call.page())
				plane.afterwork = test.answer
				got := decideAt(t, plane.serve(t).URL, call.args("--yes", "--json", "--config", configPath)...)
				if got.code != test.exit || got.stdout != "" {
					t.Errorf("got %+v, want exit code %d and nothing on stdout", got, test.exit)
				}
				said := requireErrorObject(t, got, test.exit, test.kind)
				requireSays(t, said, "may have", jobID)
				requireNextCommands(t, said, configPath, "tsune job show "+jobID)
				if strings.Contains(said, "Use the other API") {
					t.Errorf("the error repeats the text of the person: %q", said)
				}
				plane.requireOnly(t, call.request)
			})
		}
	}
}

func TestCtrlCDuringADecisionSaysThatItMayHaveCounted(t *testing.T) {
	for name, call := range decisionCases() {
		t.Run(name, func(t *testing.T) {
			ctx, interrupt := context.WithCancel(t.Context())
			defer interrupt()
			plane := decisionsOf(call.page())
			plane.afterwork = func(_ http.ResponseWriter, r *http.Request) bool {
				interrupt()
				<-r.Context().Done()
				return false
			}
			var stdout, stderr bytes.Buffer
			code := Execute(ctx, jobArgs(plane.serve(t).URL, call.args("--yes", "--json")...), unreadInput{t}, &stdout, &stderr, "test")
			said := requireErrorObject(t, commandRun{code, stdout.String(), stderr.String()}, 130, "interrupted")
			requireSays(t, said, "may have", "tsune job show "+jobID)
			if code != 130 || stdout.Len() != 0 {
				t.Errorf("exit code = %d and stdout = %q, want 130 and nothing", code, stdout.String())
			}
		})
	}
}

func TestCtrlCWhileTheCommandReadsTheChangeIsNoFailureOfTheServer(t *testing.T) {
	for _, name := range atGate {
		call := decisionCases()[name]
		ctx, interrupt := context.WithCancel(t.Context())
		defer interrupt()
		plane := decisionsOf(call.page())
		server := plane.serve(t)
		usual := server.Config.Handler
		server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, tsunev1connect.JobServiceGetGateChangeProcedure) {
				_, _ = io.Copy(io.Discard, r.Body)
				interrupt()
				<-r.Context().Done()
				return
			}
			usual.ServeHTTP(w, r)
		})
		var stdout, stderr bytes.Buffer
		code := Execute(ctx, jobArgs(server.URL, call.args("--yes", "--json")...), unreadInput{t}, &stdout, &stderr, "test")
		requireErrorObject(t, commandRun{code, stdout.String(), stderr.String()}, 130, "interrupted")
		if code != 130 {
			t.Errorf("%s: exit code = %d, want 130", name, code)
		}
		plane.requireNothing(t)
	}
}

func TestCtrlCAtTheQuestionSendsNoDecision(t *testing.T) {
	for name, call := range decisionCases() {
		t.Run(name, func(t *testing.T) {
			plane := decisionsOf(call.page())
			got, screen := askedPerson{interrupts: true}.decides(t, plane.serve(t).URL, call.args()...)
			if got.code != 130 || got.stdout != "" {
				t.Errorf("got %+v, want exit code 130 and nothing on stdout; the terminal shows:\n%s", got, screen)
			}
			plane.requireNothing(t)
		})
	}
}

func TestARefusedDecisionHasTheCodeOfItsReason(t *testing.T) {
	for code, want := range map[connect.Code]struct {
		exit int
		kind string
	}{
		connect.CodeFailedPrecondition: {4, "refused"}, connect.CodePermissionDenied: {6, "not_allowed"}, connect.CodeNotFound: {3, "not_found"}, connect.CodeInvalidArgument: {2, "usage"},
	} {
		for name, call := range decisionCases() {
			t.Run(name+"/"+code.String(), func(t *testing.T) {
				plane := decisionsOf(call.page())
				plane.refusal = connect.NewError(code, errors.New("a reason of the server"))
				got := decideAt(t, plane.serve(t).URL, call.args("--yes", "--json")...)
				said := requireErrorObject(t, got, want.exit, want.kind)
				requireSays(t, said, jobID, "a reason of the server")
				if got.code != want.exit || got.stdout != "" || strings.Contains(said, "may have") {
					t.Errorf("got %+v, want exit code %d, nothing on stdout and no doubt", got, want.exit)
				}
				plane.requireOnly(t, call.request)
			})
		}
	}
}

func TestADecisionTouchesNoJobThatTheNameDoesNotSettle(t *testing.T) {
	for name, call := range decisionCases() {
		second := call.page()
		second.Job.Id = "j_5be2ffffffffffff"
		plane := decisionsOf(call.page())
		plane.jobs = append(plane.jobs, second)
		url := plane.serve(t).URL
		for job, exit := range map[string]int{"5be2": 2, otherJob: 3, "": 2, "c0f": 2} {
			got := decideAt(t, url, slices.Concat([]string{call.command, job}, call.more, []string{"--yes", "--json"})...)
			requireError(t, got, exit, map[int]string{2: "usage", 3: "not_found"}[exit])
		}
		plane.requireNothing(t)
		if t.Failed() {
			t.Fatalf("job %s", name)
		}
	}
}

func TestADecisionWhoseAnswerNobodyGetsSaysThatItCounted(t *testing.T) {
	for name, call := range decisionCases() {
		for _, form := range textAndJSON {
			plane := decisionsOf(call.page())
			var stderr bytes.Buffer
			code := Execute(t.Context(), jobArgs(plane.serve(t).URL, call.args(append(form, "--yes")...)...), unreadInput{t}, brokenPipe{}, &stderr, "test")
			requireSays(t, stderr.String(), "the reader is gone", "the job "+jobID, call.done)
			if code != 1 || strings.Contains(stderr.String(), "may have") {
				t.Errorf("%s: exit code = %d and stderr %q, want 1 and no doubt", name, code, stderr.String())
			}
			plane.requireOnly(t, call.request)
		}
	}
}

func TestTheHelpOfADecisionSaysWhatAScriptMustGive(t *testing.T) {
	for name, call := range decisionCases() {
		help := strings.Join(strings.Fields(requireAnswer(t, runCommand(t, "job", call.command, "--help"))), " ")
		requireSays(t, help, "asks first", "In a script, give --yes, and "+call.flag, call.flag+" string")
		if strings.Contains(strings.ReplaceAll(help, "--yes", ""), " -y") {
			t.Errorf("%s: --yes has a short form, which a person types without a thought", name)
		}
		if name == "held push" {
			requireSays(t, help, "With --allow-held-push, a script must give --yes")
		}
		if strings.Contains(help, "Allow it in the web app") {
			t.Errorf("%s: the help says that only the web app can allow a push:\n%s", name, help)
		}
	}
}
