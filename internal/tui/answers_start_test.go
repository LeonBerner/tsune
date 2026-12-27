package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

var keysOfAnswers = map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial}

func otherQuestion(change func(*tsunev1.Gate), others ...*tsunev1.Job) Inbox {
	return readyFor(gateWith(func(gate *tsunev1.Gate) { startsTwoJobs(gate); change(gate) }), others...)
}

func toStaging(gate *tsunev1.Gate) { gate.Triggers[0].Jobs[0].Vars["target"] = "STAGING" }

func (d *desk) becomes(t *testing.T, news Inbox) {
	t.Helper()
	d.page = news.Page.Read
	d.gets(t, news)
}

func (d *desk) becomesByTheMinute(t *testing.T, news Inbox) {
	t.Helper()
	page := d.inbox
	page.Page.Read = news.Page.Read
	d.becomes(t, page)
}

func (d *desk) startsAgain(t *testing.T, key string, says ...string) {
	t.Helper()
	d.types(t, key)
	d.wantSays(t, asksNew)
	d.wantSays(t, says...)
	d.wantNotSays(t, approveAsks, denyAsks)
	for range 2 {
		d.passes(t, longEnough)
		d.saysYes(t)
	}
	d.wantSent(t)
	d.passes(t, longEnough)
	d.types(t, "x")
	d.wantNotSays(t, asksNew)
	d.wantSays(t, says...)
}

func (d *desk) answers(t *testing.T, key string) {
	t.Helper()
	d.types(t, key)
	d.wantSays(t, map[string]string{"a": approveAsks, "d": denyAsks}[key])
	d.wantNotSays(t, asksNew)
	d.passes(t, longEnough)
	d.saysYes(t)
	d.wantSent(t, theAnswer(keysOfAnswers[key]))
}

func TestAnAnswerCountsOnlyIfTheQuestionStayedTheSameSinceItsStart(t *testing.T) {
	t.Parallel()
	first, staging := otherQuestion(func(*tsunev1.Gate) {}), otherQuestion(toStaging)
	becomes := func(change func(*tsunev1.Gate)) func(*desk, *testing.T) {
		return func(d *desk, t *testing.T) { d.becomes(t, otherQuestion(change)) }
	}
	for name, test := range map[string]struct {
		changes func(*desk, *testing.T)
		says    string
	}{
		"the message":              {becomes(func(gate *tsunev1.Gate) { gate.Message = "Read it again." }), "Read it again."},
		"the details":              {becomes(func(gate *tsunev1.Gate) { gate.Details = "It drops a table." }), "It drops a table."},
		"a request":                {becomes(func(gate *tsunev1.Gate) { gate.Triggers[0].Jobs[1].Prompt = "Drop each table." }), "Drop each table."},
		"a job of a job":           {becomes(func(gate *tsunev1.Gate) { gate.Triggers[0].Jobs[0].OnMerge[0].Repo = "harbor/evil" }), "harbor/evil"},
		"a value":                  {becomes(toStaging), "target=STAGING"},
		"a value, by the minute":   {func(d *desk, t *testing.T) { d.becomesByTheMinute(t, staging) }, "target=STAGING"},
		"another change":           {func(d *desk, _ *testing.T) { d.change = manyFiles(4, 2) }, "file003.go"},
		"back again":               {func(d *desk, t *testing.T) { d.becomes(t, staging); d.becomes(t, first) }, "target=PRODUCTION"},
		"back in the second read":  {func(d *desk, t *testing.T) { d.becomes(t, staging); d.page = first.Page.Read }, "target=PRODUCTION"},
		"behind the help":          {func(d *desk, t *testing.T) { d.types(t, "?"); d.becomes(t, staging); d.types(t, "?") }, "target=STAGING"},
		"after a confirmation":     {func(d *desk, t *testing.T) { d.types(t, "a", "esc"); d.becomes(t, staging) }, "target=STAGING"},
		"after the person is back": {func(d *desk, t *testing.T) { d.becomes(t, staging); d.types(t, "esc", "enter"); d.becomes(t, first) }, "target=PRODUCTION"},
	} {
		for key := range keysOfAnswers {
			t.Run(name+" "+key, inBubble(func(t *testing.T) {
				d := atTheQuestion(t, 80, 90, gateWith(startsTwoJobs))
				test.changes(d, t)
				d.startsAgain(t, key, test.says)
				again := withPage(inboxOf(jobOf(d.page)), d.page)
				again.Change = d.inbox.Change
				d.gets(t, again)
				d.wantSays(t, test.says)
				d.answers(t, key)
			}))
		}
	}
}

func TestWhatIsNoOtherQuestionNeedsNoNewStart(t *testing.T) {
	others := letters("B")
	first, staging := otherQuestion(func(*tsunev1.Gate) {}, others...), otherQuestion(toStaging, others...)
	noPage, failed, later := first, first, otherQuestion(func(gate *tsunev1.Gate) { gate.WaitingSince = since(time.Hour) }, failedJob("j_B", "Job B", "harbor/web", 0))
	noPage.Page, failed.Page.Read, failed.Page.Reason = Page{}, nil, "no answer"
	for _, job := range []*tsunev1.Job{later.List.Jobs[0], later.Page.Read.Job} {
		job.UpdatedAt, job.WaitingSince = since(-time.Minute), since(time.Hour)
	}
	for name, happens := range map[string]func(*desk, *testing.T){
		"an age, an update and another job": func(d *desk, t *testing.T) { d.becomes(t, later) },
		"reads with no answer":              func(d *desk, t *testing.T) { d.gets(t, failed, noPage, lostInbox(noPage), first) },
		"another start":                     func(d *desk, t *testing.T) { d.becomes(t, staging); d.types(t, "esc", "enter") },
		"back from another job":             func(d *desk, t *testing.T) { d.becomes(t, staging); d.types(t, "esc", "1", "1", "enter") },
		"the first page after Enter": func(d *desk, t *testing.T) {
			d.types(t, "esc", "1")
			d.gets(t, noPage)
			d.types(t, "1", "enter")
			d.becomes(t, staging)
		},
	} {
		for key := range keysOfAnswers {
			t.Run(name+" "+key, inBubble(func(t *testing.T) {
				d := atTheQuestion(t, 80, 90, gateWith(startsTwoJobs), others...)
				happens(d, t)
				d.answers(t, key)
			}))
		}
	}
}

func TestAPersonFarDownInTheChangeReadsANewQuestionFromItsStart(t *testing.T) {
	inBubble(func(t *testing.T) {
		job := gateWith(startsTwoJobs)
		first, next := readyFor(job), otherQuestion(toStaging)
		first.Change = withChange(first, job, manyFiles(3, 40)).Change
		next.Change = first.Change
		d := newDesk(t, 80, 24, first)
		d.types(t, "enter", "n", "n", "pgdown", "down")
		d.wantSays(t, "of file001")
		top := d.person().topOfTheScroll()
		d.becomes(t, next)
		if after := d.person().topOfTheScroll(); after != top {
			t.Errorf("the row at the top is %q, want %q:\n%s", after, top, d.sees())
		}
		d.startsAgain(t, "a", "Read the change.")
		d.wantNotSays(t, "of file001")
		d.answers(t, "a")
	})(t)
}

func TestAReturnFromAPauseNeedsANewQuietMoment(t *testing.T) {
	for key, decision := range keysOfAnswers {
		for _, wait := range []time.Duration{-1, 0, 20 * time.Millisecond, 100 * time.Millisecond} {
			t.Run(key+" "+wait.String(), inBubble(func(t *testing.T) {
				d := atTheConfirmation(t, key)
				d.gets(t, pressed('z', tea.ModCtrl))
				d.passes(t, time.Minute)
				if isTypedBefore := wait < 0; isTypedBefore {
					d.types(t, "y")
					d.gets(t, tea.ResumeMsg{})
				} else {
					d.gets(t, tea.ResumeMsg{})
					d.passes(t, wait)
					d.types(t, "y")
				}
				d.wantSays(t, onlyYes)
				d.takesOnlyANewYes(t, theAnswer(decision))
			}))
		}
	}
}
