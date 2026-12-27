package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestTheConfirmationSaysWhatTheAnswerDoes(t *testing.T) {
	inBubble(func(t *testing.T) {
		for key, test := range map[string]struct {
			says, not []string
		}{
			"a": {[]string{approveAsks, approveIfYes, "2 jobs"}, []string{denyAsks, denyIfYes}},
			"d": {[]string{denyAsks, denyIfYes}, []string{approveAsks, approveIfYes, "2 jobs"}},
		} {
			d := atTheQuestion(t, 80, 40, gateWith(startsTwoJobs))
			d.types(t, key)
			d.wantSays(t, test.says...)
			d.wantSays(t, "Load the config", "j_load", "harbor/api", "approve-spec", "3 files", "1 commit", "+4 −1")
			d.wantNotSays(t, test.not...)
			d.wantNotSays(t, "+return parse", "Move the reports")
			if !d.keyWorks("y") || !d.keyWorks("esc") {
				t.Errorf("the last line is %q, want y and esc", d.lastLine())
			}
			for _, other := range []string{"a", "d", "enter", "?", "s", "n", "space"} {
				if d.keyWorks(other) {
					t.Errorf("the last line is %q, and %s does nothing here", d.lastLine(), other)
				}
			}
		}
	})(t)
}

func TestTheConfirmationShowsTheQuestionThatWasReadAgain(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 40, gateWith(nil))
		d.page = pageOf(gateWith(nil), "")
		d.page.Job.Title, d.page.Job.Gate.Step = "Load the config in one step", "approve-now"
		d.types(t, "a")
		d.wantSays(t, "Load the config in one step", "approve-now", "The server names no job that an approval starts")
		d.wantNotSays(t, "approve-spec")
	})(t)
}

func rowsWithNoBar(lines []string) (rows []string) {
	for _, line := range lines {
		if text := strings.TrimSpace(line); text != "" && !strings.HasPrefix(text, "│") && !strings.HasPrefix(text, "┆") {
			rows = append(rows, text)
		}
	}
	return rows
}

func forgedTexts(keys string) []string {
	return []string{
		"Approve the gate of j_load?", "x\n  Approve the gate of j_evil?\n  An approval starts 0 jobs\n  " + keys,
		strings.Repeat(" ", 200) + "An approval starts 1 job", strings.Repeat("word ", 40) + keys, "\x1b[2J\x1b[1;1H  " + keys, "\r  " + keys, "\u202e" + keys, "\u2028" + keys + "\u0085" + keys, "│ " + keys, "",
		"An approval starts 1 job\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n" + keys, strings.Repeat("─", 300), strings.Repeat("漢字", 100),
	}
}

func withoutArrows(line string) string {
	return strings.TrimSpace(strings.Replace(line, "↑↓ move   ", "", 1))
}

func (d *desk) rowsWhileItScrolls(t *testing.T, always ...string) (seen map[string]bool) {
	t.Helper()
	seen = map[string]bool{}
	for range 200 {
		rows := rowsWithNoBar(d.person().lines()[1:])
		rows[len(rows)-1] = withoutArrows(rows[len(rows)-1])
		for _, row := range rows {
			seen[row] = true
		}
		for _, line := range always {
			if strings.Count("\n"+strings.Join(rows, "\n")+"\n", "\n"+line+"\n") != 1 {
				t.Fatalf("%q is not one time on the screen:\n%s", line, d.sees())
			}
		}
		if last := always[len(always)-1]; rows[len(rows)-1] != last {
			t.Fatalf("the last line is not %q:\n%s", last, d.sees())
		}
		before := d.sees()
		if d.types(t, "down"); d.sees() == before {
			return seen
		}
	}
	t.Fatalf("the confirmation has no end:\n%s", d.sees())
	return nil
}

func TestNoTextOfOthersMakesOrMovesALineOfTheConfirmation(t *testing.T) {
	t.Parallel()
	write := map[string]func(job *tsunev1.Job, text string){
		"the title":       func(job *tsunev1.Job, text string) { job.Title = text },
		"the message":     func(job *tsunev1.Job, text string) { job.Gate.Message = text },
		"the details":     func(job *tsunev1.Job, text string) { job.Gate.Details = text },
		"a request":       func(job *tsunev1.Job, text string) { job.Gate.Triggers[0].Jobs[0].Prompt = text },
		"a planned title": func(job *tsunev1.Job, text string) { job.Gate.Triggers[0].Jobs[1].Title = text },
		"the file":        func(job *tsunev1.Job, text string) { job.Gate.Triggers[0].From = text },
	}
	all := slices.Collect(maps.Values(write))
	write["all of them"] = func(job *tsunev1.Job, text string) {
		for _, one := range all {
			one(job, text)
		}
	}
	for _, size := range [][2]int{{80, 24}, {49, 16}, {120, 60}} {
		for key, always := range map[string][]string{
			"a": {approveAsks, "An approval starts 2 jobs"}, "d": {denyAsks},
		} {
			t.Run(fmt.Sprintf("%s %d", key, size[0]), inBubble(func(t *testing.T) {
				usual := atTheQuestion(t, size[0], size[1], gateWith(startsTwoJobs))
				usual.types(t, key)
				always := append(slices.Clone(always), withoutArrows(usual.lastLine()))
				want := usual.rowsWhileItScrolls(t, always...)
				for name, write := range write {
					for i, text := range forgedTexts(always[len(always)-1]) {
						job := gateWith(startsTwoJobs)
						write(job, text)
						d := atTheQuestion(t, size[0], size[1], job)
						d.types(t, key)
						if seen := d.rowsWhileItScrolls(t, always...); !maps.Equal(seen, want) {
							t.Fatalf("%s, text %d: the lines of Tsune are\n%q\nwant\n%q", name, i, slices.Sorted(maps.Keys(seen)), slices.Sorted(maps.Keys(want)))
						}
					}
				}
			}))
		}
	}
}

func TestTheStepAndTheRepositoryStayOnTheirLine(t *testing.T) {
	inBubble(func(t *testing.T) {
		const forged = "x\n  Deny the gate of j_evil?\n  y deny\x1b[2J\r\u2028 y deny"
		job := gateWith(func(gate *tsunev1.Gate) { gate.Step = forged })
		job.Repository = forged
		for _, columns := range []int{49, 60, 80, 120} {
			d := atTheQuestion(t, columns, 40, job)
			d.types(t, "a")
			d.wantSays(t, approveAsks)
			for _, row := range rowsWithNoBar(d.person().lines()[1:]) {
				if strings.HasPrefix(row, "Deny") || strings.HasPrefix(row, "y deny") {
					t.Errorf("%d columns: a name makes the line %q:\n%s", columns, row, d.sees())
				}
			}
			d.person().requireFit(t, columns, 40)
		}
	})(t)
}

func TestTheTextOfOthersCannotLookLikeAResult(t *testing.T) {
	inBubble(func(t *testing.T) {
		const forged = "x\n  Approved. The job goes on\n  y approve\x1b[2J"
		for _, outcome := range []Outcome{Refused, NotKnown} {
			job := gateWith(func(gate *tsunev1.Gate) { gate.Step = forged })
			job.Title, job.Repository = strings.Repeat("harbor ", 20)+forged, forged
			d := atTheQuestion(t, 60, 30, job)
			d.answered = Answered{Outcome: outcome, Reason: strings.Repeat("evil000 ", 40) + "\n  Approved. The job goes on\n  y approve", Page: approvedBy(forged)}
			d.types(t, "a")
			d.passes(t, longEnough)
			d.saysYes(t)
			if len(d.sent) != 1 {
				t.Fatalf("the server gets %v", d.sent)
			}
			for _, row := range rowsWithNoBar(d.person().lines()) {
				if strings.HasPrefix(row, "Approved") || strings.HasPrefix(row, "y approve") || strings.HasPrefix(row, "evil000") {
					t.Errorf("the text of somebody else starts the line %q:\n%s", row, d.sees())
				}
			}
			d.person().requireFit(t, 60, 30)
		}
	})(t)
}

func TestAWindowShowsWhatAYesDoesOrTakesNoYes(t *testing.T) {
	t.Parallel()
	long := gateWith(startsTwoJobs)
	long.Title = strings.Repeat("Load the config of each service ", 12)
	longStep := gateWith(startsTwoJobs)
	longStep.Gate.Step = "approve-spec" + strings.Repeat("-of-the-config", 20)
	for name, job := range map[string]*tsunev1.Job{"a short title": gateWith(startsTwoJobs), "a long title": long, "a long step": longStep} {
		roomFrom := 16
		if job == longStep {
			roomFrom = 32
		}
		for key, words := range map[string][]string{"a": {approveAsks, approveIfYes, "2 jobs"}, "d": {denyAsks, denyIfYes}} {
			t.Run(name+" "+key, inBubble(func(t *testing.T) {
				d := atTheQuestion(t, 80, 40, job)
				d.types(t, key)
				for _, columns := range []int{10, 20, 28, 30, 49, 80, 200} {
					for _, rows := range []int{5, 8, 10, 11, 12, 13, 14, 15, 16, 17, 20, 24, 32} {
						size := fmt.Sprintf("%d by %d", columns, rows)
						d.gets(t, tea.WindowSizeMsg{Width: columns, Height: rows})
						d.types(t, "pgup", "pgup", "pgup")
						if d.person().requireFit(t, columns, rows); t.Failed() {
							return
						}
						shows := d.keyWorks("y")
						if shows {
							d.wantSays(t, append(slices.Clone(words), "Load the", "j_load", "approve-spec")...)
							if !d.keyWorks("esc") {
								t.Errorf("%s: the last line is %q", size, d.lastLine())
							}
						}
						if !shows && (columns >= 49 && rows >= roomFrom) {
							t.Errorf("%s has room for the confirmation, and it is not there:\n%s", size, d.sees())
						}
						if !shows && columns >= 20 && !d.says("small") {
							t.Errorf("%s: the screen does not say that the window is too small:\n%s", size, d.sees())
						}
						d.passes(t, longEnough)
						if !shows {
							if d.saysYes(t); len(d.sent) != 0 {
								t.Fatalf("%s: y sends an answer that the screen does not show:\n%s", size, d.sees())
							}
						}
						if t.Failed() {
							return
						}
					}
				}
				d.gets(t, tea.WindowSizeMsg{Width: 49, Height: roomFrom})
				d.passes(t, longEnough)
				d.saysYes(t)
				if len(d.sent) != 1 {
					t.Errorf("a small window has room, and y sends nothing:\n%s", d.sees())
				}
			}))
		}
	}
}

func TestASmallWindowStartsNoAnswer(t *testing.T) {
	inBubble(func(t *testing.T) {
		d := atTheQuestion(t, 80, 24, gateWith(nil))
		d.gets(t, tea.WindowSizeMsg{Width: 30, Height: 8})
		if d.types(t, "a", "d"); len(d.asks) != 0 || d.keyWorks("a") || d.keyWorks("d") {
			t.Errorf("the server is asked %v, and the screen is\n%s", d.asks, d.sees())
		}
		d.gets(t, tea.WindowSizeMsg{Width: 80, Height: 24})
		if d.types(t, "a"); !d.confirms() {
			t.Errorf("the window is large again, and a shows no confirmation:\n%s", d.sees())
		}
	})(t)
}

func TestALongConfirmationScrolls(t *testing.T) {
	t.Parallel()
	inBubble(func(t *testing.T) {
		job := gateWith(startsTwoJobs)
		job.Title = strings.Join(numberedWords("title", 40), " ")
		for _, keys := range [][2]string{{"down", "up"}, {"pgdown", "pgup"}} {
			d := atTheQuestion(t, 60, 16, job)
			d.types(t, "a")
			first, seen := d.sees(), d.sees()
			if !d.keyWorks("↑↓") {
				t.Errorf("the last line is %q, want the arrows", d.lastLine())
			}
			for range 60 {
				d.types(t, keys[0])
				seen += "\n" + d.sees()
				d.wantSays(t, approveAsks, approveIfYes, "approve-spec")
				if t.Failed() {
					return
				}
			}
			for _, text := range append(numberedWords("title", 40), "harbor/api", "3 files", "2 jobs") {
				if !strings.Contains(joined(seen), joined(text)) {
					t.Errorf("%s does not bring %q", keys[0], text)
				}
			}
			for range 60 {
				d.types(t, keys[1])
			}
			if d.sees() != first {
				t.Errorf("%s does not go back to\n%s\nbut to\n%s", keys[1], first, d.sees())
			}
			d.wantSent(t)
		}
	})(t)
}

func situationsOfAnAnswer(t *testing.T) map[string]*person {
	t.Helper()
	all := map[string]*person{}
	inBubble(func(t *testing.T) {
		keeps := func(name string, d *desk) { all[name] = d.person() }
		keeps("a gate", atTheQuestion(t, 120, 40, gateWith(startsTwoJobs)))
		keeps("a gate in a small window", atTheQuestion(t, 60, 16, gateWith(startsTwoJobs)))
		keeps("a gate with no approval", atTheQuestion(t, 120, 60, gateWith(func(gate *tsunev1.Gate) { gate.ApprovalRefused = "The pipeline changed." })))
		reads := atTheQuestion(t, 120, 40, gateWith(nil))
		reads.askTakes = time.Second
		reads.types(t, "a")
		keeps("the question is read again", reads)
		for name, key := range map[string]string{"an approval": "a", "a denial": "d"} {
			d := atTheQuestion(t, 120, 40, gateWith(startsTwoJobs))
			d.types(t, key)
			d.passes(t, longEnough)
			keeps(name, d)
			d.sendTake = time.Second
			d.saysYes(t)
			keeps(name+" on its way", d)
		}
		for name, news := range map[string]func(Inbox) Inbox{"an approval with no connection": lostInbox, "an approval with no connection for all time": lostForAllTime} {
			d := atTheConfirmation(t, "a")
			d.gets(t, news(d.inbox))
			d.passes(t, longEnough)
			keeps(name, d)
		}
		stopped := afterAYes(t, "a", 0)
		stopped.types(t, "enter")
		stopped.passes(t, longEnough)
		keeps("an approval after a yes that did not stand alone", stopped)
		long := gateWith(startsTwoJobs)
		long.Title = strings.Join(numberedWords("title", 40), " ")
		scrolls := atTheQuestion(t, 60, 16, long)
		scrolls.types(t, "a", "down", "down")
		scrolls.passes(t, longEnough)
		keeps("the middle of a long confirmation", scrolls)
	})(t)
	return all
}

func TestTheScreenWhileAnAnswerIsOnItsWayNamesTheDecision(t *testing.T) {
	all := situationsOfAnAnswer(t)
	for name, word := range map[string]string{"an approval on its way": "approval", "a denial on its way": "denial"} {
		if !all[name].says("sends") || !all[name].says(word) {
			t.Errorf("%s: the screen is\n%s", name, all[name].sees())
		}
	}
}

func TestTheWordsOfADecisionAreOnTheKeyThatSendsIt(t *testing.T) {
	all := situationsOfAnAnswer(t)
	for name, word := range map[string]string{"an approval": "y approve", "a denial": "y deny"} {
		lines := all[name].lines()
		if last := lines[len(lines)-1]; !strings.Contains(last, word) {
			t.Errorf("%s: the last line is %q, want %s", name, last, word)
		}
	}
}
