package tui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

func TestAYesSendsTheDecisionOfTheConfirmation(t *testing.T) {
	for key, decision := range map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial} {
		t.Run(key, inBubble(func(t *testing.T) {
			d := atTheConfirmation(t, key)
			if len(d.asks) != 1 || d.asks[0].job != "j_load" || d.asks[0].decision != decision {
				t.Errorf("the server is asked for %v, want j_load and %v once", d.asks, decision)
			}
			d.passes(t, longEnough)
			d.wantSent(t)
			d.saysYes(t)
			d.wantSent(t, theAnswer(decision))
			d.passes(t, time.Minute)
			d.types(t, "y", "y")
			d.passes(t, time.Minute)
			d.wantSent(t, theAnswer(decision))
		}))
	}
}

func TestTheQuestionNamesTheKeysOfAnAnswer(t *testing.T) {
	inBubble(func(t *testing.T) {
		for _, columns := range []int{49, 80, 120} {
			d := atTheQuestion(t, columns, 24, gateWith(nil))
			if !d.keyWorks("a") || !d.keyWorks("d") || !strings.Contains(d.lastLine(), "approve") || !strings.Contains(d.lastLine(), "deny") {
				t.Errorf("%d columns: the last line is %q, want a and d", columns, d.lastLine())
			}
			d.types(t, "?")
			for _, entry := range []string{`^  a .*approve`, `^  d .*deny`, `^  y .*(yes|send)`} {
				if entryOf(d.person().lines(), regexp.MustCompile(entry)) == "" {
					t.Errorf("%d columns: the help has no line %s:\n%s", columns, entry, d.sees())
				}
			}
		}
	})(t)
}

func TestOnlyAQuestionThatIsKnownInFullTakesAnAnswer(t *testing.T) {
	gate := gateWith(nil)
	ready := func(change func(*Inbox)) Inbox {
		inbox := readyFor(gate)
		change(&inbox)
		return inbox
	}
	unnamed := gateWith(func(gate *tsunev1.Gate) { gate.RunId = "" })
	unknown := readyFor(gate)
	unknown.Change.Read = &tsunev1.GetGateChangeResponse{RunId: "r_j_load", NoRepository: true}
	for name, test := range map[string]struct {
		inbox Inbox
		why   string
	}{
		"the job is not read": {ready(func(inbox *Inbox) { inbox.Page = Page{} }), `reads the job`},
		"only the page of another job": {ready(func(inbox *Inbox) {
			inbox.Page = Page{Job: "j_other", Read: pageOf(gateJob("j_other", "", "", 0, ""), "")}
		}), `reads the job`},
		"the job cannot be read":         {ready(func(inbox *Inbox) { inbox.Page.Read, inbox.Page.Reason = nil, "no answer" }), `(?i)no answer`},
		"the change is not read":         {ready(func(inbox *Inbox) { inbox.Change = Change{} }), `reads the change`},
		"only the change of another run": {ready(func(inbox *Inbox) { inbox.Change.Run, inbox.Change.Read.RunId = "r_old", "r_old" }), `reads the change`},
		"the change cannot be read now":  {ready(func(inbox *Inbox) { inbox.Change.Read, inbox.Change.Reason = nil, "no answer" }), `(?i)no answer`},
		"the change can never be read": {ready(func(inbox *Inbox) {
			inbox.Change.Read, inbox.Change.Reason, inbox.Change.Ended = nil, "too large", true
		}), `web app`},
		"nobody knows the change":             {unknown, `web app`},
		"the server names no run":             {readyFor(unnamed), `web app`},
		"there is no connection":              {ready(func(inbox *Inbox) { inbox.LostSince, inbox.Reason = noon, "no answer" }), `no connection`},
		"there is no connection for all time": {ready(func(inbox *Inbox) { inbox.LostSince, inbox.Reason, inbox.Ended = noon, "no access", true }), `no connection`},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := newDesk(t, 80, 60, test.inbox)
			d.types(t, "enter")
			before := d.sees()
			if !regexp.MustCompile(test.why).MatchString(strings.Join(strings.Fields(before), " ")) {
				t.Errorf("the screen does not say %q:\n%s", test.why, before)
			}
			if d.keyWorks("a") || d.keyWorks("d") {
				t.Errorf("the last line is %q", d.lastLine())
			}
			for _, key := range []string{"a", "d", "y", "enter"} {
				if d.types(t, key); d.sees() != before {
					t.Errorf("%s changes the screen from\n%s\nto\n%s", key, before, d.sees())
				}
				d.passes(t, longEnough)
			}
			if len(d.asks) != 0 {
				t.Errorf("the server is asked %v", d.asks)
			}
			d.wantSent(t)
			if strings.Contains(test.why, "web app") {
				d.wantSays(t, webApp)
			} else {
				d.wantNotSays(t, webApp)
			}
			if name != "the server names no run" && name != "nobody knows the change" {
				d.page = pageOf(gate, "")
				d.gets(t, readyFor(gate))
				if d.types(t, "a"); !d.confirms() {
					t.Errorf("all is known now, and a shows no confirmation:\n%s", d.sees())
				}
			}
		}))
	}
}

func TestAQuestionWhoseJobsAreNotKnownTakesNoAnswer(t *testing.T) {
	t.Parallel()
	starts := gateWith(startsTwoJobs)
	unread, failed := readyFor(starts), readyFor(starts)
	unread.Page, failed.Page.Read, failed.Page.Reason = Page{}, nil, "the server gave no answer"
	for name, test := range map[string]struct {
		news []Inbox
		says string
	}{
		"slow": {[]Inbox{unread}, "Tsune reads the job"}, "failed": {[]Inbox{failed}, ""}, "slow and then failed": {[]Inbox{unread, failed}, ""},
		"lost": {[]Inbox{lostInbox(unread)}, "no connection"}, "known before, and for another question": {[]Inbox{readyFor(gateWith(func(gate *tsunev1.Gate) { gate.RunId = "r_old" })), unread}, "Tsune reads the job"},
	} {
		for _, size := range [][2]int{{80, 60}, {80, 16}, {49, 24}, {120, 80}} {
			t.Run(name+" "+strconv.Itoa(size[0]), inBubble(func(t *testing.T) {
				d := newDesk(t, size[0], size[1], test.news[0])
				d.page = pageOf(starts, "")
				d.types(t, "enter")
				for _, news := range test.news {
					d.gets(t, news)
				}
				d.passes(t, longEnough)
				if d.says(asksNew) {
					d.types(t, "x", "enter")
				}
				if !d.says("The change") {
					t.Fatalf("the change is not on the screen:\n%s", d.sees())
				}
				if size[1] >= 60 {
					d.wantSays(t, test.says)
				}
				for _, key := range []string{"a", "d", "pgdown", "a", "d"} {
					d.types(t, key)
					d.passes(t, longEnough)
					d.saysYes(t)
					if d.keyWorks("a") || d.keyWorks("d") || d.keyWorks("y") {
						t.Errorf("the last line is %q", d.lastLine())
					}
				}
				if len(d.asks) != 0 || len(d.sent) != 0 {
					t.Errorf("nobody knows the jobs, and the server is asked %v and gets %v", d.asks, d.sent)
				}
				d.gets(t, readyFor(starts))
				d.types(t, "a")
				d.wantSays(t, approveAsks)
				d.passes(t, longEnough)
				d.saysYes(t)
				d.wantSent(t, theAnswer(jobwords.Approval))
			}))
		}
	}
}

func TestAKeyOfAnAnswerWorksOnNoOtherScreen(t *testing.T) {
	jobs := fiveJobs()
	others := map[string]*tsunev1.Job{"a pull request": jobs[1], "a held push": jobs[2], "a failure": jobs[3], "a budget": jobs[4]}
	for name, job := range others {
		t.Run(name, inBubble(func(t *testing.T) {
			d := newDesk(t, 80, 40, withPage(inboxOf(job), pageOf(job, "")))
			for _, open := range []string{"", "enter"} {
				if open != "" {
					d.types(t, open)
				}
				before := d.sees()
				if d.types(t, "a", "d", "y"); d.sees() != before || len(d.asks) != 0 || d.keyWorks("a") || d.keyWorks("d") {
					t.Errorf("the keys of an answer ask %v and show\n%s", d.asks, d.sees())
				}
			}
		}))
	}
	for name, keys := range map[string][]string{"the first screen": nil, "the help": {"enter", "?"}, "back from the question": {"enter", "esc"}, "a number": {"1"}} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := newDesk(t, 80, 40, readyFor(gateWith(nil), letters("ABCDEFGHIJKL")...))
			d.types(t, keys...)
			if d.keyWorks("a") || d.keyWorks("d") {
				t.Errorf("the last line is %q", d.lastLine())
			}
			d.types(t, "a", "d", "y")
			d.passes(t, longEnough)
			d.saysYes(t)
			if len(d.asks) != 0 || len(d.sent) != 0 {
				t.Errorf("the server is asked %v and gets %v", d.asks, d.sent)
			}
		}))
	}
}

func TestAGateThatNobodyCanApproveCanBeDenied(t *testing.T) {
	inBubble(func(t *testing.T) {
		const why = "The pipeline has no step approve-spec now. Deny the gate, or put the step back"
		d := atTheQuestion(t, 80, 60, gateWith(func(gate *tsunev1.Gate) { gate.ApprovalRefused = why }))
		d.wantSays(t, why)
		if d.keyWorks("a") || !d.keyWorks("d") {
			t.Errorf("the last line is %q, want d and no a", d.lastLine())
		}
		before := d.sees()
		if d.types(t, "a"); d.sees() != before || len(d.asks) != 0 {
			t.Errorf("a asks %v and shows\n%s", d.asks, d.sees())
		}
		d.types(t, "d")
		d.passes(t, longEnough)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Denial))
	})(t)
}

func TestAQuestionThatIsNotTheSameShowsAndIsNotConfirmed(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*tsunev1.Gate)
		says   string
	}{
		"the run":           {func(gate *tsunev1.Gate) { gate.RunId = "r_new" }, "Read the change."},
		"the message":       {func(gate *tsunev1.Gate) { gate.Message = "Read it again." }, "Read it again."},
		"the details":       {func(gate *tsunev1.Gate) { gate.Details = "It drops a table." }, "It drops a table."},
		"the jobs":          {func(gate *tsunev1.Gate) { gate.Triggers[0].Jobs[1].Prompt = "Drop each table." }, "Drop each table."},
		"the inputs":        {func(gate *tsunev1.Gate) { gate.Triggers[0].Jobs[0].Vars["dry_run"] = "never" }, "dry_run=never"},
		"the way back":      {func(gate *tsunev1.Gate) { gate.SendBackTo = "plan" }, "Read the change."},
		"a refused approve": {func(gate *tsunev1.Gate) { gate.ApprovalRefused = "The pipeline changed." }, "The pipeline changed."},
	} {
		for _, key := range []string{"a", "d"} {
			t.Run(name+" "+key, inBubble(func(t *testing.T) {
				d := atTheQuestion(t, 80, 80, gateWith(startsTwoJobs))
				job := gateWith(startsTwoJobs)
				test.change(job.Gate)
				next := readyFor(job)
				d.page = next.Page.Read
				d.types(t, key)
				d.wantSays(t, asksNew)
				d.wantNotSays(t, approveAsks, denyAsks)
				d.wantSays(t, test.says)
				d.passes(t, longEnough)
				d.saysYes(t)
				d.passes(t, longEnough)
				d.saysYes(t)
				d.wantSent(t)
				d.gets(t, next)
				d.passes(t, longEnough)
				d.types(t, "x", "d")
				if !d.confirms() {
					d.types(t, "enter", "d")
				}
				d.passes(t, longEnough)
				d.saysYes(t)
				d.wantSent(t, sentAnswer{"j_load", job.Gate.RunId, jobwords.Denial})
			}))
		}
	}
}

func TestAQuestionOfANewRunNeedsTheChangeOfThatRun(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 60, gateWith(nil))
		job := gateWith(func(gate *tsunev1.Gate) { gate.RunId, gate.Message = "r_new", "Read it again." })
		d.types(t, "a")
		news := readyFor(job)
		news.Change = d.inbox.Change
		d.becomes(t, news)
		d.wantSays(t, "Read it again.", asksNew)
		d.passes(t, longEnough)
		asks := len(d.asks)
		d.types(t, "x", "a", "d")
		d.passes(t, longEnough)
		d.saysYes(t)
		if d.wantSent(t); len(d.asks) != asks {
			t.Errorf("the change of the new run is not there, and the server is asked again: %v", d.asks)
		}
		if last := d.changes[max(0, len(d.changes)-1):]; !slices.Equal(last, []string{"j_load/r_new"}) {
			t.Errorf("the screen wants the change of %s, want that of the new run", last)
		}
	})(t)
}

func TestAskThatFindsNoQuestion(t *testing.T) {
	over := pageOf(gateWith(nil), "")
	over.Job.State, over.Job.Group = tsunev1.JobState_JOB_STATE_RUNNING, tsunev1.JobGroup_JOB_GROUP_WORKING
	over.Job.Gate.Decision, over.Job.Gate.DecidedBy = tsunev1.GateDecision_GATE_DECISION_APPROVED, "bea"
	t.Run("the job moved on", inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 40, gateWith(nil), letters("B")...)
		d.none = &NoQuestion{Page: over, Reason: "It does not wait at a gate"}
		d.types(t, "a")
		d.wantSays(t, answered, "It does not wait at a gate")
		d.wantNotSays(t, approveAsks)
		d.gets(t, d.inbox)
		d.passes(t, longEnough)
		if d.types(t, "x"); d.person().open() != "Job B" {
			t.Errorf("a key goes on to %q, want Job B:\n%s", d.person().open(), d.sees())
		}
		d.gets(t, d.inbox)
		if d.says("Load the config") {
			t.Errorf("an old list brings the question back:\n%s", d.sees())
		}
		d.wantSent(t)
	}))
	for name, page := range map[string]*tsunev1.GetJobResponse{"nobody knows the job": nil, "the question is the same": pageOf(gateWith(nil), "")} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := atTheQuestion(t, 80, 40, gateWith(nil))
			d.none = &NoQuestion{Page: page, Reason: "The server gave no answer in 30 seconds"}
			d.types(t, "a")
			d.wantSays(t, "The server gave no answer in 30 seconds")
			d.wantNotSays(t, approveAsks)
			d.passes(t, longEnough)
			d.saysYes(t)
			d.none = nil
			d.passes(t, longEnough)
			if d.types(t, "x"); d.person().open() != "Load the config" || !d.says("The change") {
				t.Errorf("the person is not back at the question:\n%s", d.sees())
			}
			if d.types(t, "a"); !d.confirms() {
				t.Errorf("a second try shows no confirmation:\n%s", d.sees())
			}
			d.wantSent(t)
		}))
	}
}

func TestWhileTheQuestionIsReadAgain(t *testing.T) {
	starts := func(t *testing.T) *desk {
		d := atTheQuestion(t, 80, 40, gateWith(nil), letters("B")...)
		d.askTakes = time.Second
		d.types(t, "a")
		return d
	}
	t.Run("no key waits for the confirmation", inBubble(func(t *testing.T) {
		d := starts(t)
		d.wantNotSays(t, approveAsks)
		d.types(t, "y", "a", "d", "enter", "s", "2", "x")
		d.gets(t, tea.PasteMsg{Content: "y\n"})
		if d.keyWorks("a") || d.keyWorks("y") || !d.keyWorks("esc") {
			t.Errorf("the last line is %q", d.lastLine())
		}
		d.passes(t, 2*time.Second)
		if len(d.asks) != 1 || !d.confirms() || !d.says(approveAsks) {
			t.Errorf("the server is asked %v, and the screen is\n%s", d.asks, d.sees())
		}
		d.wantSent(t)
	}))
	t.Run("Esc ends it", inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 40, gateWith(nil))
		before := d.sees()
		d.askTakes = time.Second
		d.types(t, "a", "esc")
		if d.sees() != before {
			t.Errorf("after Esc the screen is\n%s\nwant\n%s", d.sees(), before)
		}
		if len(d.asks) != 1 || d.asks[0].ctx.Err() == nil {
			t.Error("Esc does not end the call")
		}
		if d.passes(t, 2*time.Second); d.sees() != before {
			t.Errorf("a late question changes the screen to\n%s", d.sees())
		}
	}))
	t.Run("a late question of an old try", inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 40, gateWith(nil))
		d.askTakes, d.isDeaf = time.Second, true
		d.types(t, "a", "esc")
		d.page = pageOf(gateWith(nil), "")
		d.askTakes = 5 * time.Second
		d.types(t, "d")
		if d.passes(t, 2*time.Second); d.confirms() {
			t.Errorf("the first try answers for the second one:\n%s", d.sees())
		}
		if d.passes(t, 4*time.Second); !d.confirms() || !d.says(denyAsks) {
			t.Errorf("the second try shows no confirmation:\n%s", d.sees())
		}
	}))
	t.Run("news ends it", inBubble(func(t *testing.T) {
		d := starts(t)
		d.gets(t, inboxOf(letters("B")...))
		d.wantSays(t, answered)
		if d.passes(t, 2*time.Second); d.confirms() || !d.says(answered) {
			t.Errorf("the question that left is confirmed:\n%s", d.sees())
		}
	}))
	t.Run("news with another text ends it", inBubble(func(t *testing.T) {
		d := starts(t)
		news := readyFor(gateWith(func(gate *tsunev1.Gate) { gate.Message = "Read it again." }), letters("B")...)
		d.page = news.Page.Read
		d.gets(t, news)
		d.passes(t, 2*time.Second)
		d.wantSays(t, "Read it again.", asksNew)
		d.wantNotSays(t, approveAsks)
	}))
	t.Run("q ends the program", inBubble(func(t *testing.T) {
		d := starts(t)
		if d.types(t, "q"); d.ends != 1 {
			t.Error("q does not end the program")
		}
	}))
}

func TestAYesCountsOnlyAfterAQuietMoment(t *testing.T) {
	t.Parallel()
	type step struct {
		before time.Duration
		what   tea.Msg
	}
	yes := keyOf("y")
	for name, steps := range map[string][]step{
		"the opening":              nil,
		"a key that scrolls":       {{longEnough, keyOf("down")}},
		"a key that does nothing":  {{longEnough, keyOf("x")}},
		"Enter":                    {{longEnough, keyOf("enter")}},
		"a digit":                  {{longEnough, keyOf("2")}},
		"a key with Alt":           {{longEnough, pressed('y', tea.ModAlt)}},
		"a paste":                  {{longEnough, tea.PasteMsg{Content: "yes"}}},
		"a paste of a yes":         {{longEnough, tea.PasteMsg{Content: "y"}}},
		"a yes that was too early": {{100 * time.Millisecond, yes}},
		"two keys":                 {{longEnough, keyOf("x")}, {tooEarly, keyOf("x")}},
		"a key just before":        {{tooEarly, keyOf("up")}},
	} {
		for _, key := range []string{"a", "d"} {
			t.Run(name+" "+key, inBubble(func(t *testing.T) {
				for _, wait := range []time.Duration{0, tooEarly} {
					d := atTheConfirmation(t, key)
					for _, step := range steps {
						d.passes(t, step.before)
						d.gets(t, step.what)
					}
					d.passes(t, wait)
					d.saysYes(t)
					d.wantSent(t)
					d.passes(t, tooEarly-sentByNow)
					d.saysYes(t)
					d.wantSent(t)
					d.passes(t, longEnough)
					d.saysYes(t)
					d.wantSent(t, theAnswer(map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial}[key]))
				}
			}))
		}
	}
}

func TestNewsAndSizesDoNotStopAYes(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		d.passes(t, tooEarly)
		d.gets(t, d.inbox, tea.WindowSizeMsg{Width: 81, Height: 40}, d.inbox, timePassed{})
		d.passes(t, longEnough-tooEarly)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Approval))
	})(t)
}

func TestOnlyYesSendsAnAnswer(t *testing.T) {
	messages := map[string]tea.Msg{
		"Y": tea.KeyPressMsg{Code: 'y', ShiftedCode: 'Y', Mod: tea.ModShift, Text: "Y"}, "alt+y": pressed('y', tea.ModAlt), "ctrl+y": pressed('y', tea.ModCtrl),
		"the release of y": tea.KeyReleaseMsg{Code: 'y', Text: "y"}, "ctrl+j": pressed('j', tea.ModCtrl), "ctrl+m": pressed('m', tea.ModCtrl), "tab": tea.KeyPressMsg{Code: tea.KeyTab},
		"a paste of y": tea.PasteMsg{Content: "y"}, "a paste with a line break": tea.PasteMsg{Content: "y\n"}, "a paste of breaks": tea.PasteMsg{Content: "\r\n\r\n"},
		"the start of a paste": tea.PasteStartMsg{}, "the end of a paste": tea.PasteEndMsg{}, "the focus": tea.FocusMsg{},
	}
	for _, key := range []string{"enter", "space", "1", "2", "s", "?", "b", "p", "a", "d", "x", "m", "c", "z"} {
		messages[key] = keyOf(key)
	}
	for name, message := range messages {
		t.Run(name, inBubble(func(t *testing.T) {
			d := atTheConfirmation(t, "a", letters("BC")...)
			d.passes(t, longEnough)
			before := d.sees()
			d.gets(t, message)
			d.passes(t, time.Second)
			d.gets(t, message)
			if d.sees() != before || d.ends != 0 || d.pauses != 0 || len(d.asks) != 1 {
				t.Errorf("%d ends, %d pauses, %d asks, and the screen goes from\n%s\nto\n%s", d.ends, d.pauses, len(d.asks), before, d.sees())
			}
			d.wantSent(t)
		}))
	}
}

func TestNoAndEscGoBackToTheSameScreen(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		t.Run(key, inBubble(func(t *testing.T) {
			d := newDesk(t, 80, 24, func() Inbox {
				inbox := readyFor(gateWith(nil))
				inbox.Change = withChange(inbox, theGate(), manyFiles(3, 40)).Change
				return inbox
			}())
			d.types(t, "enter", "n", "down", "down")
			before := d.sees()
			d.types(t, "a", "down")
			if d.types(t, key); d.sees() != before {
				t.Errorf("after %s the screen is\n%s\nwant\n%s", key, d.sees(), before)
			}
			d.passes(t, longEnough)
			d.saysYes(t)
			d.wantSent(t)
			if d.types(t, "d"); !d.confirms() || !d.says(denyAsks) {
				t.Errorf("d after %s shows no confirmation:\n%s", key, d.sees())
			}
		}))
	}
}

func TestQAndCtrlCEndAndCtrlZPausesAConfirmation(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		if d.types(t, "q"); d.ends != 1 {
			t.Errorf("q ends the program %d times, want once", d.ends)
		}
		if d.gets(t, pressed('c', tea.ModCtrl)); d.ends != 2 {
			t.Error("Ctrl+C does not end the program")
		}
		if d.gets(t, pressed('z', tea.ModCtrl)); d.pauses != 1 {
			t.Error("Ctrl+Z does not pause the program")
		}
		d.wantSent(t)
	})(t)
}

func TestNewsThatChangesTheQuestionClosesTheConfirmation(t *testing.T) {
	others := letters("B")
	left := inboxOf(others...)
	becomes := func(change func(*tsunev1.Gate)) Inbox { return readyFor(gateWith(change), others...) }
	for name, test := range map[string]struct {
		news   Inbox
		notice string
	}{
		"the job left": {left, answered}, "a new run": {becomes(func(gate *tsunev1.Gate) { gate.RunId = "r_new" }), asksNew},
		"a new message": {becomes(func(gate *tsunev1.Gate) { gate.Message = "Read it again." }), asksNew}, "new details": {becomes(func(gate *tsunev1.Gate) { gate.Details = "It drops a table." }), asksNew},
		"other jobs": {becomes(startsTwoJobs), asksNew}, "a refused approve": {becomes(func(gate *tsunev1.Gate) { gate.ApprovalRefused = "The pipeline changed." }), asksNew},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := atTheConfirmation(t, "a", others...)
			d.passes(t, longEnough)
			d.gets(t, test.news)
			d.wantSays(t, test.notice)
			d.wantNotSays(t, approveAsks)
			if d.keyWorks("y") {
				t.Errorf("the last line is %q", d.lastLine())
			}
			before := d.sees()
			for _, wait := range []time.Duration{0, tooEarly, longEnough, time.Minute} {
				d.passes(t, wait)
				if d.saysYes(t); d.sees() != before {
					t.Fatalf("y goes past the notice after %s:\n%s", wait, d.sees())
				}
			}
			d.passes(t, tooEarly-sentByNow)
			if d.types(t, "x"); d.sees() != before {
				t.Errorf("x goes past the notice too early:\n%s", d.sees())
			}
			d.gets(t, tea.PasteMsg{Content: "x"})
			d.passes(t, tooEarly)
			if d.types(t, "x"); d.sees() != before {
				t.Errorf("x goes past the notice too early after a paste:\n%s", d.sees())
			}
			d.passes(t, longEnough)
			if d.types(t, "x"); d.says(test.notice) {
				t.Errorf("x does not go past the notice:\n%s", d.sees())
			}
			d.passes(t, longEnough)
			d.saysYes(t)
			d.wantSent(t)
		}))
	}
}

func TestAConfirmationHoldsItsQuestion(t *testing.T) {
	inBubble(func(t *testing.T) {
		others := letters("BC")
		d := atTheConfirmation(t, "a", others...)
		before := d.sees()
		older := gateJob("j_first", "Older", "harbor/api", time.Hour, "Me first.")
		news := readyFor(gateWith(nil), others[1])
		news.List = listOf(older, others[1], jobOf(news.Page.Read))
		d.gets(t, news)
		if withoutHead(d.sees()) != withoutHead(before) {
			t.Errorf("news changes the confirmation from\n%s\nto\n%s", before, d.sees())
		}
		d.page = pageOf(gateWith(func(gate *tsunev1.Gate) { gate.RunId = "r_other" }), "")
		d.passes(t, longEnough)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Approval))
	})(t)
}

func withoutHead(screen string) string {
	_, rest, _ := strings.Cut(screen, "\n\n")
	return rest
}

func TestTheScreenDoesNotChangeWhatTheServerGave(t *testing.T) {
	inBubble(func(t *testing.T) {
		others := letters("BC")
		d := atTheConfirmation(t, "a", others...)
		list, page := proto.CloneOf(d.inbox.List), proto.CloneOf(d.page)
		d.passes(t, longEnough)
		d.saysYes(t)
		d.gets(t, d.inbox)
		d.passes(t, longEnough)
		d.types(t, "x")
		if !proto.Equal(list, d.inbox.List) || !proto.Equal(page, d.page) {
			t.Error("an answer changes the list or the page that the server gave")
		}
	})(t)
}
