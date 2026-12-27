package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

func TestAWindowThatHidesHowManyJobsStartTakesNoApproval(t *testing.T) {
	inBubble(func(t *testing.T) {
		approved, refused := 0, 0
		for _, columns := range []int{20, 28, 29, 49, 80} {
			for rows := 6; rows <= 24; rows++ {
				size := fmt.Sprintf("%d by %d", columns, rows)
				d := atTheQuestion(t, columns, rows, gateWith(startsTwoJobs))
				d.types(t, "a")
				if !d.confirms() {
					refused++
					if len(d.asks) != 0 || !d.says("oo small") {
						t.Errorf("%s: asked %d times, and the screen does not say why a does nothing:\n%s", size, len(d.asks), d.sees())
					}
				} else if approved++; !d.says("An approval starts 2 jobs") {
					t.Errorf("%s: the confirmation does not say how many jobs start:\n%s", size, d.sees())
				}
				d.passes(t, longEnough)
				d.saysYes(t)
				if sends := len(d.sent) == 1; sends != (len(d.asks) == 1) {
					t.Errorf("%s: %d answers went out after %d confirmations", size, len(d.sent), len(d.asks))
				}
			}
		}
		if approved == 0 || refused == 0 {
			t.Errorf("%d windows took an approval and %d did not", approved, refused)
		}
	})(t)
}

func TestTheConfirmationSaysThatNobodyKnowsAllJobs(t *testing.T) {
	for name, trigger := range map[string]*tsunev1.GateTrigger{
		"a file that is missing":   {Step: "spread", From: "jobs.json", Missing: true},
		"a file that is not valid": {Step: "spread", From: "jobs.json", Invalid: "entry 3: prompt is required"},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := atTheQuestion(t, 80, 24, gateWith(func(gate *tsunev1.Gate) { gate.Triggers = []*tsunev1.GateTrigger{trigger} }))
			d.types(t, "a")
			d.wantSays(t, approveAsks, "Nobody knows all of these jobs yet")
			d.types(t, "esc", "d")
			d.wantSays(t, denyAsks)
			d.wantNotSays(t, "Nobody knows all of these jobs yet")
		}))
	}
}

func TestAConfirmationThatShowsAgainNeedsANewQuietMoment(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		d.passes(t, longEnough)
		d.gets(t, tea.WindowSizeMsg{Width: 80, Height: 7})
		d.wantNotSays(t, approveAsks)
		d.saysYes(t)
		d.wantSent(t)
		d.passes(t, longEnough)
		d.gets(t, tea.WindowSizeMsg{Width: 80, Height: 24})
		d.saysYes(t)
		d.wantSent(t)
		d.passes(t, longEnough)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Approval))
	})(t)
}

func TestAnAnswerThatNobodySentChangesNothing(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		d.gets(t, answerCame{d.program.now.answer.attempt, Answered{Outcome: Taken}})
		d.wantSays(t, approveAsks)
		d.passes(t, longEnough)
		d.types(t, "y")
		d.passes(t, notYetSent)
		d.gets(t, answerCame{d.program.now.answer.attempt - 1, Answered{Outcome: Taken}})
		d.wantSays(t, approveAsks)
	})(t)
}

func TestAConfirmationShowsTheRepositoryAndTheChangeInEachWindow(t *testing.T) {
	inBubble(func(t *testing.T) {
		job, scrolled := gateWith(startsTwoJobs), 0
		job.Title = strings.Repeat("Load the configuration only once. ", 12)
		for _, columns := range []int{29, 49, 80} {
			for rows := 6; rows <= 30; rows++ {
				d := atTheQuestion(t, columns, rows, job)
				d.types(t, "a")
				if !d.confirms() {
					continue
				}
				seen := d.sees()
				for range 40 {
					before := d.sees()
					if d.types(t, "down"); d.sees() == before {
						break
					}
					scrolled++
					seen += d.sees()
				}
				if !strings.Contains(seen, "repo │ ") || !strings.Contains(seen, "The change   ") {
					t.Errorf("%d by %d: a person never sees the repository or the change:\n%s", columns, rows, seen)
				}
			}
		}
		if scrolled == 0 {
			t.Error("no confirmation scrolls, so this test proves nothing")
		}
	})(t)
}

func TestAnOldPageDoesNotReplaceTheQuestionThatWasReadAgain(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 40, gateWith(startsTwoJobs))
		d.page = pageOf(gateWith(func(gate *tsunev1.Gate) { startsTwoJobs(gate); gate.ApprovalRefused = "The pipeline changed." }), "")
		d.types(t, "a")
		d.passes(t, longEnough)
		d.types(t, "enter")
		d.wantSays(t, "The pipeline changed.")
		again := d.inbox
		again.ReadAt = again.ReadAt.Add(time.Second)
		d.gets(t, again)
		d.wantSays(t, "The pipeline changed.")
	})(t)
}
