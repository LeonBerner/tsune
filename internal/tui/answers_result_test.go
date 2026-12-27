package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

func afterTheAnswer(t *testing.T, key string, answered Answered, others ...*tsunev1.Job) *desk {
	t.Helper()
	d := atTheConfirmation(t, key, others...)
	d.answered = answered
	d.passes(t, longEnough)
	d.saysYes(t)
	if len(d.sent) != 1 {
		t.Fatalf("the server gets %v, want one answer", d.sent)
	}
	return d
}

func pageAfter(state tsunev1.JobState, decision tsunev1.GateDecision, by string) *tsunev1.GetJobResponse {
	page := pageOf(gateWith(nil), "")
	page.Job.State, page.Job.Gate.Decision, page.Job.Gate.DecidedBy = state, decision, by
	page.Job.Group = tsunev1.JobGroup_JOB_GROUP_WORKING
	return page
}

func approvedBy(who string) *tsunev1.GetJobResponse {
	return pageAfter(tsunev1.JobState_JOB_STATE_RUNNING, tsunev1.GateDecision_GATE_DECISION_APPROVED, who)
}

func (d *desk) goesOnOnlyAfterAQuietMoment(t *testing.T, open string) {
	t.Helper()
	before := d.sees()
	for _, wait := range []time.Duration{0, tooEarly} {
		d.passes(t, wait)
		if d.types(t, "x"); d.sees() != before {
			t.Fatalf("a key goes on %s after the last one:\n%s", wait, d.sees())
		}
	}
	d.passes(t, longEnough)
	d.gets(t, tea.PasteMsg{Content: "x"})
	d.passes(t, tooEarly)
	if d.types(t, "x"); d.sees() != before {
		t.Fatalf("a key goes on too early after a paste:\n%s", d.sees())
	}
	d.passes(t, longEnough)
	if d.saysYes(t); d.sees() != before {
		t.Fatalf("y goes on:\n%s", d.sees())
	}
	d.passes(t, longEnough)
	if d.types(t, "x"); d.person().open() != open {
		t.Errorf("a key goes on to %q, want %q:\n%s", d.person().open(), open, d.sees())
	}
}

func TestTheResultStaysUntilAKeyGoesOn(t *testing.T) {
	for name, test := range map[string]struct {
		key  string
		says []string
	}{"approve": {"a", []string{"Approved", "goes on with the step after the gate"}}, "deny": {"d", []string{"Denied", "cancelled"}}} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := afterTheAnswer(t, test.key, Answered{Outcome: Taken}, letters("B")...)
			d.wantSays(t, test.says...)
			d.wantSays(t, "Load the config")
			d.wantNotSays(t, answered, approveAsks, denyAsks)
			if d.keyWorks("y") || d.keyWorks("a") || d.keyWorks("esc") {
				t.Errorf("the last line is %q", d.lastLine())
			}
			d.gets(t, inboxOf(letters("B")...), d.inbox)
			d.wantSays(t, test.says...)
			d.wantNotSays(t, answered)
			d.goesOnOnlyAfterAQuietMoment(t, "Job B")
			d.wantNotSays(t, test.says...)
		}))
	}
}

func TestAnAnsweredQuestionDoesNotComeBack(t *testing.T) {
	for name, outcome := range map[string]Answered{
		"taken":                         {Outcome: Taken},
		"refused, and the job moved on": {Outcome: Refused, Reason: "The gate is decided", Page: approvedBy("bea")},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := afterTheAnswer(t, "a", outcome, letters("BC")...)
			d.passes(t, longEnough)
			d.types(t, "x")
			for range 3 {
				d.gets(t, d.inbox)
				d.wantNotSays(t, "Load the config", answered, "3 jobs")
				if d.person().open() != "Job B" || !slices.Equal(d.person().rows(), []string{"Job C"}) {
					t.Errorf("the open job is %q beside %q:\n%s", d.person().open(), d.person().rows(), d.sees())
				}
			}
			d.types(t, "s", "s", "s")
			d.wantNotSays(t, "Load the config")
			d.gets(t, inboxOf(letters("BC")...), d.inbox, inboxOf(gateWith(nil)), inboxOf())
			d.wantNotSays(t, "Load the config")
		}))
	}
	t.Run("the counts", inBubble(func(t *testing.T) {
		others := []*tsunev1.Job{gateJob("j_2", "Second", "harbor/api", 0, ""), gateJob("j_3", "Third", "harbor/api", 0, "")}
		d := afterTheAnswer(t, "a", Answered{Outcome: Taken}, others...)
		d.passes(t, longEnough)
		d.types(t, "x")
		d.gets(t, d.inbox)
		d.wantSays(t, "2 jobs wait for your answer")
	}))
	t.Run("the only job", inBubble(func(t *testing.T) {
		d := afterTheAnswer(t, "a", Answered{Outcome: Taken})
		d.passes(t, longEnough)
		d.types(t, "x")
		d.gets(t, d.inbox)
		d.wantNotSays(t, "Load the config", "1 job waits")
		if d.keyWorks("s") || d.keyWorks("enter") {
			t.Errorf("the screen after the last job is\n%s", d.sees())
		}
	}))
}

func TestANewGateOfAnAnsweredJobIsANewQuestion(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := afterTheAnswer(t, "a", Answered{Outcome: Taken}, letters("B")...)
		again := gateWith(func(gate *tsunev1.Gate) {
			gate.RunId, gate.Message, gate.Step = "r_second", "And now the release?", "approve-release"
		})
		news := readyFor(again)
		d.page = news.Page.Read
		d.gets(t, news)
		d.wantSays(t, "Approved")
		d.passes(t, longEnough)
		if d.types(t, "x"); d.person().open() != "Load the config" || !d.says("And now the release?") {
			t.Fatalf("the new gate of the job does not show:\n%s", d.sees())
		}
		d.gets(t, d.inbox)
		d.wantNotSays(t, answered)
		d.gets(t, news)
		d.wantSays(t, "And now the release?")
		d.wantNotSays(t, answered, asksNew)
		d.types(t, "enter", "a")
		d.wantSays(t, "approve-release")
		d.passes(t, longEnough)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Approval), sentAnswer{"j_load", "r_second", jobwords.Approval})
	})(t)
}

func TestTheScreenThatSendsStaysOnItsJob(t *testing.T) {
	others := letters("B")
	for name, inbox := range map[string]Inbox{
		"the job left": inboxOf(others...), "a new gate": readyFor(gateWith(func(gate *tsunev1.Gate) { gate.RunId = "r_second" }), others...),
		"nothing waits": inboxOf(), "the connection is lost": lostInbox(readyFor(gateWith(nil), others...)),
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := atTheConfirmation(t, "a", others...)
			d.sendTake = 10 * time.Second
			d.passes(t, longEnough)
			d.saysYes(t)
			d.wantSays(t, "sends", "Load the config")
			d.gets(t, inbox)
			d.wantSays(t, "sends", "Load the config")
			d.wantNotSays(t, answered, asksNew)
			before := d.sees()
			for _, key := range []string{"y", "n", "esc", "enter", "a", "d", "s", "2", "?", "space", "x"} {
				d.passes(t, longEnough)
				if d.types(t, key); d.sees() != before {
					t.Fatalf("%s changes the screen from\n%s\nto\n%s", key, before, d.sees())
				}
			}
			d.gets(t, pressed('z', tea.ModCtrl), tea.PasteMsg{Content: "y\n"})
			if d.pauses != 0 || d.keyWorks("esc") || d.keyWorks("y") || !d.keyWorks("q") {
				t.Errorf("%d pauses, and the last line is %q", d.pauses, d.lastLine())
			}
			d.wantSent(t, theAnswer(jobwords.Approval))
			d.passes(t, 10*time.Second)
			d.wantSays(t, "Approved", "Load the config")
			d.wantNotSays(t, answered, asksNew)
		}))
	}
}

func TestARefusedAnswerSaysWhyAndHowTheJobStands(t *testing.T) {
	const why = "The person who started the job cannot approve it, because the pipeline asks for a second person. Ask bea or cem of the team harbor to read the change, or change the setting in the pipeline"
	for key, decision := range map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial} {
		t.Run(key, inBubble(func(t *testing.T) {
			d := afterTheAnswer(t, key, Answered{Outcome: Refused, Reason: why, Page: pageOf(gateWith(nil), "")}, letters("B")...)
			d.gets(t, tea.WindowSizeMsg{Width: 80, Height: 24})
			d.wantSays(t, "refused", why, "waiting")
			d.wantNotSays(t, "Approved.", "Denied.", "may have")
			d.passes(t, longEnough)
			d.types(t, "x")
			d.gets(t, d.inbox)
			if !slices.Contains(append(d.person().rows(), d.person().open()), "Load the config") {
				t.Errorf("the job still waits, and it is gone:\n%s", d.sees())
			}
			d.wantSent(t, theAnswer(decision))
		}))
	}
	for name, test := range map[string]struct {
		page *tsunev1.GetJobResponse
		says []string
		next string
	}{
		"controls":  {approvedBy("bea\x1b[2J\r\n\u202e"), []string{"running", "bea"}, "Job B"},
		"approved":  {approvedBy("bea"), []string{"running", "bea approved"}, "Job B"},
		"denied":    {pageAfter(tsunev1.JobState_JOB_STATE_CANCELLED, tsunev1.GateDecision_GATE_DECISION_DENIED, "cem"), []string{"cancelled", "cem denied"}, "Job B"},
		"sent back": {pageAfter(tsunev1.JobState_JOB_STATE_QUEUED, tsunev1.GateDecision_GATE_DECISION_SENT_BACK, "bea"), []string{"queued", "bea sent the job back"}, "Job B"},
		"no page":   {nil, nil, "Load the config"},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := afterTheAnswer(t, "a", Answered{Outcome: Refused, Reason: "The gate is decided", Page: test.page}, letters("B")...)
			d.wantSays(t, "refused", "The gate is decided")
			d.wantSays(t, test.says...)
			if raw := styles.ReplaceAllString(view(d.program.now, noon), ""); strings.ContainsAny(raw, "\x1b\r\u202e") {
				t.Errorf("the name of a person controls the screen: %q", raw)
			}
			d.goesOnOnlyAfterAQuietMoment(t, test.next)
		}))
	}
}

func TestTheResultOfAJobThatMovedOnDoesNotSayThatItWaits(t *testing.T) {
	inBubble(func(t *testing.T) {
		for _, answered := range []Answered{{Outcome: Taken}, {Outcome: Refused, Reason: "The gate is decided", Page: approvedBy("bea")}} {
			job := gateWith(nil)
			job.WaitingSince = since(9 * time.Minute)
			d := atTheQuestion(t, 80, 40, job)
			d.answered = answered
			d.answers(t, "a")
			d.wantNotSays(t, "waits 9m")
		}
	})(t)
}

func TestALostAnswerIsNotSentAgain(t *testing.T) {
	for name, test := range map[string]struct {
		outcome Outcome
		page    *tsunev1.GetJobResponse
		says    []string
	}{
		"nobody knows the job": {NotKnown, nil, []string{"No answer came."}},
		"it still waits":       {NotKnown, pageOf(gateWith(nil), ""), []string{"No answer came.", "waiting"}},
		"it goes on":           {NotKnown, approvedBy("ada"), []string{"No answer came.", "running", "ada approved"}},
		"no clear answer":      {NotClear, nil, []string{"The server gave no clear answer."}},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := afterTheAnswer(t, "a", Answered{Outcome: test.outcome, Reason: "The server gave no answer in 30 seconds", Page: test.page}, letters("B")...)
			d.wantSays(t, "may have", "The server gave no answer in 30 seconds", "Load the config")
			d.wantSays(t, test.says...)
			d.wantNotSays(t, "Approved.", "refused")
			if test.outcome == NotClear {
				d.wantNotSays(t, "No answer came.")
			}
			d.passes(t, time.Hour)
			d.gets(t, d.inbox)
			d.saysYes(t)
			d.passes(t, time.Hour)
			d.wantSent(t, theAnswer(jobwords.Approval))
			d.types(t, "x")
			d.gets(t, d.inbox)
			if !slices.Contains(append(d.person().rows(), d.person().open()), "Load the config") {
				t.Errorf("nobody knows if the decision counts, and the question is gone:\n%s", d.sees())
			}
		}))
	}
}

func TestAnAnswerAtOneJobLeavesTheOthersAsTheyAre(t *testing.T) {
	inBubble(func(t *testing.T) {
		others := []*tsunev1.Job{gateJob("j_two", "Second", "harbor/api", 0, "Read me too."), gateJob("j_three", "Third", "harbor/api", 0, "")}
		d := afterTheAnswer(t, "d", Answered{Outcome: Taken}, others...)
		d.passes(t, longEnough)
		d.types(t, "x")
		if d.person().open() != "Second" || d.says("The change") {
			t.Errorf("after the answer the open job is not at its first screen:\n%s", d.sees())
		}
		second := readyFor(others[0], others[1])
		d.page = proto.CloneOf(second.Page.Read)
		d.gets(t, second)
		d.types(t, "enter", "a")
		d.passes(t, longEnough)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Denial), sentAnswer{"j_two", "r_j_two", jobwords.Approval})
	})(t)
}
