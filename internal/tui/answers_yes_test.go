package tui

import (
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

const (
	onlyYes      = "only y"
	noConnection = "no connection"
)

func afterAYes(t *testing.T, key string, wait time.Duration, others ...*tsunev1.Job) *desk {
	t.Helper()
	d := atTheConfirmation(t, key, others...)
	d.passes(t, longEnough)
	d.types(t, "y")
	d.passes(t, wait)
	d.wantSent(t)
	return d
}

func (d *desk) offersYes() bool {
	return slices.ContainsFunc(d.person().lines(), func(line string) bool { return namesKey(line, "y") })
}

func (d *desk) takesOnlyANewYes(t *testing.T, want sentAnswer) {
	t.Helper()
	d.passes(t, tooEarly)
	d.saysYes(t)
	d.wantSent(t)
	d.passes(t, longEnough)
	d.wantSent(t)
	d.types(t, "y")
	d.passes(t, notYetSent)
	d.wantSent(t)
	d.passes(t, sentByNow-notYetSent)
	d.wantSent(t, want)
	d.passes(t, time.Minute)
	d.wantSent(t, want)
}

func TestAYesWaitsAMomentBeforeItSends(t *testing.T) {
	for key, decision := range map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial} {
		t.Run(key, inBubble(func(t *testing.T) {
			d := afterAYes(t, key, notYetSent)
			d.wantNotSays(t, "sends your", onlyYes)
			d.passes(t, sentByNow-notYetSent)
			d.wantSent(t, theAnswer(decision))
			d.wantNotSays(t, onlyYes)
		}))
	}
}

func TestAKeyOrAPasteDirectlyAfterAYesStopsIt(t *testing.T) {
	t.Parallel()
	messages := map[string]tea.Msg{
		"alt+y": pressed('y', tea.ModAlt), "a y that repeats": tea.KeyPressMsg{Code: 'y', Text: "y", IsRepeat: true}, "ctrl+z": pressed('z', tea.ModCtrl),
		"a paste": tea.PasteMsg{Content: "es"}, "a paste of a yes": tea.PasteMsg{Content: "y"}, "the start of a paste": tea.PasteStartMsg{},
	}
	for _, key := range []string{"y", "enter", "esc", "n", "a", "d", "e", "x", "space", "down", "pgdown", "1", "?", "s"} {
		messages[key] = keyOf(key)
	}
	for name, message := range messages {
		for key, decision := range map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial} {
			for _, wait := range []time.Duration{0, notYetSent} {
				t.Run(name+" "+key+" "+wait.String(), inBubble(func(t *testing.T) {
					d := afterAYes(t, key, wait, letters("BC")...)
					d.gets(t, message)
					if !d.confirms() || !d.says(onlyYes) || d.ends != 0 || len(d.asks) != 1 {
						t.Fatalf("%d ends, %d asks, and the screen is\n%s", d.ends, len(d.asks), d.sees())
					}
					d.takesOnlyANewYes(t, theAnswer(decision))
					d.wantNotSays(t, onlyYes)
				}))
			}
		}
	}
}

func TestTheScreenSaysToPressOnlyYesInEachWindow(t *testing.T) {
	inBubble(func(t *testing.T) {
		for _, size := range [][2]int{{32, 24}, {49, 16}, {80, 24}, {120, 50}} {
			d := afterAYes(t, "a", 0)
			d.gets(t, tea.WindowSizeMsg{Width: size[0], Height: size[1]}, keyOf("enter"))
			d.wantSays(t, onlyYes, approveAsks)
			d.passes(t, time.Minute)
			d.gets(t, d.inbox)
			d.wantSays(t, onlyYes, approveAsks)
			d.person().requireFit(t, size[0], size[1])
			d.types(t, "esc", "a")
			d.wantSays(t, approveAsks)
			d.wantNotSays(t, onlyYes)
		}
	})(t)
}

func TestAYesThatRepeats(t *testing.T) {
	const gap = 30 * time.Millisecond
	t.Run("at once", inBubble(func(t *testing.T) {
		d := afterAYes(t, "a", gap)
		for range 50 {
			d.types(t, "y")
			d.passes(t, gap)
		}
		d.passes(t, time.Minute)
		d.wantSent(t)
		d.wantSays(t, approveAsks, onlyYes)
	}))
	t.Run("after the delay of a keyboard", inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		d.passes(t, longEnough)
		d.sendTake = time.Second
		d.types(t, "y")
		d.passes(t, 400*time.Millisecond)
		for range 50 {
			d.types(t, "y")
			d.passes(t, gap)
		}
		d.passes(t, time.Minute)
		d.wantSent(t, theAnswer(jobwords.Approval))
		d.wantSays(t, "Approved")
	}))
}

func TestWhatIsNoKeyDoesNotStopAYes(t *testing.T) {
	inbox := readyFor(gateWith(nil))
	for name, message := range map[string]tea.Msg{
		"the same news": inbox, "another job": readyFor(gateWith(nil), letters("B")...), "the time": timePassed{}, "the release of y": tea.KeyReleaseMsg{Code: 'y', Text: "y"},
		"the focus": tea.FocusMsg{}, "no focus": tea.BlurMsg{}, "a new size": tea.WindowSizeMsg{Width: 81, Height: 39}, "a small window": tea.WindowSizeMsg{Width: 49, Height: 16},
		"a window with no room": tea.WindowSizeMsg{Width: 10, Height: 3},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := afterAYes(t, "a", notYetSent)
			d.gets(t, message)
			d.wantSent(t)
			d.passes(t, sentByNow-notYetSent)
			d.wantSent(t, theAnswer(jobwords.Approval))
		}))
	}
}

func TestNewsDirectlyAfterAYesStopsIt(t *testing.T) {
	others := letters("B")
	becomes := func(change func(*tsunev1.Gate)) Inbox { return readyFor(gateWith(change), others...) }
	for name, test := range map[string]struct {
		news Inbox
		says string
	}{
		"the job left": {inboxOf(others...), answered}, "a new run": {becomes(func(gate *tsunev1.Gate) { gate.RunId = "r_new" }), asksNew},
		"a new message": {becomes(func(gate *tsunev1.Gate) { gate.Message = "Read it again." }), asksNew}, "other jobs": {becomes(startsTwoJobs), asksNew},
		"no list":                {Inbox{Address: address, Reason: "no access", Ended: true}, "no access"},
		"no list, and a new try": {Inbox{Address: address, Reason: "no answer"}, "no answer"},
	} {
		t.Run(name, inBubble(func(t *testing.T) {
			d := afterAYes(t, "a", notYetSent, others...)
			d.gets(t, test.news)
			d.wantSays(t, test.says)
			d.wantNotSays(t, approveAsks, onlyYes)
			for range 3 {
				d.passes(t, time.Minute)
				d.saysYes(t)
			}
			d.wantSent(t)
		}))
	}
}

func TestAnEndDirectlyAfterAYesSendsNothing(t *testing.T) {
	for name, message := range map[string]tea.Msg{"q": keyOf("q"), "Ctrl+C": pressed('c', tea.ModCtrl)} {
		t.Run(name, inBubble(func(t *testing.T) {
			for _, wait := range []time.Duration{0, notYetSent} {
				d := afterAYes(t, "a", wait)
				d.gets(t, message)
				d.passes(t, time.Minute)
				if d.wantSent(t); d.ends != 1 {
					t.Errorf("the program ends %d times, want once", d.ends)
				}
			}
		}))
	}
}

func lostForAllTime(inbox Inbox) Inbox {
	inbox = lostInbox(inbox)
	inbox.Ended = true
	return inbox
}

func TestAConfirmationWithNoConnectionTakesNoYes(t *testing.T) {
	for name, loses := range map[string]func(Inbox) Inbox{"lost": lostInbox, "lost for all time": lostForAllTime} {
		for key, decision := range map[string]jobwords.Decision{"a": jobwords.Approval, "d": jobwords.Denial} {
			for when, starts := range map[string]func(t *testing.T) *desk{
				"at the confirmation": func(t *testing.T) *desk {
					d := atTheConfirmation(t, key)
					d.passes(t, longEnough)
					d.gets(t, loses(d.inbox))
					return d
				},
				"directly after a yes": func(t *testing.T) *desk {
					d := afterAYes(t, key, notYetSent)
					d.gets(t, loses(d.inbox))
					return d
				},
				"during the second read": func(t *testing.T) *desk {
					d := atTheQuestion(t, 80, 40, gateWith(nil))
					d.askTakes = time.Second
					d.types(t, key)
					d.gets(t, loses(d.inbox))
					d.passes(t, 2*time.Second)
					return d
				},
			} {
				t.Run(name+" "+key+" "+when, inBubble(func(t *testing.T) {
					d := starts(t)
					for range 3 {
						d.wantSays(t, "the gate of j_load?", noConnection)
						if d.offersYes() || !d.keyWorks("esc") || !d.keyWorks("q") {
							t.Errorf("the screen offers y, or not esc and q:\n%s", d.sees())
						}
						d.passes(t, longEnough)
						d.saysYes(t)
						d.wantSent(t)
					}
					d.types(t, "y")
					d.gets(t, d.inbox)
					d.wantNotSays(t, noConnection)
					if !d.confirms() {
						t.Errorf("the connection is back, and the screen is\n%s", d.sees())
					}
					d.takesOnlyANewYes(t, theAnswer(decision))
				}))
			}
		}
	}
}

func TestAConnectionThatIsBackNeedsANewQuietMoment(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		d.passes(t, longEnough)
		d.gets(t, lostInbox(d.inbox))
		d.passes(t, time.Minute)
		d.gets(t, d.inbox)
		d.takesOnlyANewYes(t, theAnswer(jobwords.Approval))
	})(t)
	inBubble(func(t *testing.T) {
		d := afterAYes(t, "a", 0)
		d.gets(t, lostInbox(d.inbox), d.inbox)
		d.passes(t, time.Minute)
		d.wantSent(t)
		d.saysYes(t)
		d.wantSent(t, theAnswer(jobwords.Approval))
	})(t)
}

func TestAConfirmationWithNoConnectionLetsAPersonGoBack(t *testing.T) {
	for _, key := range []string{"esc", "n"} {
		t.Run(key, inBubble(func(t *testing.T) {
			d := atTheConfirmation(t, "a")
			d.gets(t, lostInbox(d.inbox))
			d.types(t, key)
			d.wantSays(t, "The change")
			d.wantNotSays(t, approveAsks)
			d.gets(t, d.inbox)
			d.passes(t, longEnough)
			d.saysYes(t)
			d.wantSent(t)
		}))
	}
}

func TestAnotherQuestionAfterALostConnectionClosesTheConfirmation(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheConfirmation(t, "a")
		d.passes(t, longEnough)
		d.gets(t, lostInbox(d.inbox), readyFor(gateWith(func(gate *tsunev1.Gate) { gate.Message = "Read it again." })))
		d.wantSays(t, asksNew)
		d.wantNotSays(t, approveAsks, noConnection)
		d.passes(t, longEnough)
		d.saysYes(t)
		d.wantSent(t)
	})(t)
}
