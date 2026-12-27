package tui

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func printed(texts ...string) Printed {
	var recorder Recorder
	for _, text := range texts {
		recorder.Add(text)
	}
	return recorder.Printed()
}

func numbered(from, to int) string {
	var text strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&text, "line %d\n", i)
	}
	return text.String()
}

func withSteps(job *tsunev1.Job, steps string) Inbox {
	page := pageOf(job, steps)
	for _, step := range page.Progress {
		if step.State != tsunev1.StepState_STEP_STATE_PENDING && step.State != tsunev1.StepState_STEP_STATE_SKIPPED {
			step.RunId = "r_1"
			if step.Name != "gate" {
				step.StartedAt = since(time.Minute)
			}
		}
	}
	return withPage(inboxOf(job), page)
}

func withOutput(inbox Inbox, step string, state OutputState, text Printed) Inbox {
	inbox.Output = Output{Run: "r_1", Step: step, State: state, Printed: text}
	return inbox
}

const works = "checkout=4s check=works publish=to-come"

func readsOutputOf(t *testing.T, columns, rows int, state OutputState, text Printed) *person {
	t.Helper()
	inbox := withSteps(fiveJobs()[3], works)
	person := sit(t, columns, rows, inbox)
	person.types(t, "l")
	person.gets(t, withOutput(inbox, "check", state, text))
	return person
}

func (p *person) wantSays(t *testing.T, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !p.says(text) {
			t.Errorf("the screen does not say %q:\n%s", text, p.sees())
		}
	}
}

func TestTheScreenOfTheOutputOfAFailedStep(t *testing.T) {
	inbox := withSteps(fiveJobs()[3], "checkout=4s implement=11m8s check=failed publish=skipped")
	person := sit(t, 80, 16, inbox)
	person.types(t, "l")
	person.wantSays(t, "Tsune reads the output.")
	person.gets(t, withOutput(inbox, "check", OutputComplete, printed(numbered(1, 30), "\x1b[31mFAIL\x1b[0m\tsearch\n")))
	person.wantScreen(t, `
  Kit stopped.  1 job failed                             http://127.0.0.1:4711

  │ Speed up search
  Output of check   failed   step 3 of 4

  │ line 26
  │ line 27
  │ line 28
  │ line 29
  │ line 30
  │ FAIL    search

  The output ends here.
  ────────────────────────────────────────────────────────────────────────────
  Lines 26 to 31 of 31
  b prev  ↑↓ move  g start  p prev step  esc back  ? keys  q quit`[1:])
}

func TestLOpensTheStepThatMattersMost(t *testing.T) {
	for steps, want := range map[string]string{
		"a=failed b=works":          "a",
		"a=works b=5s":              "a",
		"a=timed-out b=5s":          "a",
		"a=4s gate=waits c=to-come": "a",
		"a=4s gate=timed-out":       "a",
		"a=4s gate=failed":          "a",
	} {
		person := sit(t, 80, 24, withSteps(fiveJobs()[3], steps))
		if person.types(t, "l"); person.now.output.step != want {
			t.Errorf("%s: l opens the step %q, want %q", steps, person.now.output.step, want)
		}
	}
}

func TestTheOutputFollowsOnlyAtTheEnd(t *testing.T) {
	person := readsOutputOf(t, 80, 24, OutputGoesOn, printed(numbered(1, 100)))
	comes := func(text Printed) { person.gets(t, withOutput(person.now.inbox, "check", OutputGoesOn, text)) }
	person.wantSays(t, "│ line 100", "of 100   Follows the output", "The step still works.")
	comes(printed(numbered(1, 200)))
	person.wantSays(t, "│ line 200")
	person.types(t, "up", "b")
	place := person.lines()[5]
	stays := func(what string) {
		t.Helper()
		if got := person.lines()[5]; got != place {
			t.Errorf("after %s the first row is %q, want %q", what, got, place)
		}
	}
	comes(printed(numbered(1, 300)))
	stays("new output")
	person.gets(t, tea.WindowSizeMsg{Width: 9 + 20, Height: 24})
	stays("a new size")
	comes(printed(numbered(1, 200_000)))
	stays("output that takes the place of its lines")
	for range 40 {
		person.types(t, "space")
	}
	person.wantSays(t, "Some lines after this one are not here", "│ line 300")
	person.types(t, "G")
	person.wantSays(t, "│ line 200000")
	person.types(t, "g")
	person.wantSays(t, "The start of this output is not here", "For more of it, use this command: tsune job log j_91aa --run r_1")
}

func TestAnOutputNamesItsStepAndSaysOnlyWhatIsTrue(t *testing.T) {
	some := printed("one\n")
	person := readsOutputOf(t, 80, 24, OutputNotRead, Printed{})
	shows := func(output Output, want string) {
		t.Helper()
		inbox := person.now.inbox
		inbox.Output = output
		person.gets(t, inbox)
		person.wantSays(t, want)
	}
	shows(Output{Run: "r_1", Step: "checkout", State: OutputComplete, Printed: some}, "Tsune reads the output.")
	shows(Output{Run: "r_0", Step: "check", State: OutputComplete, Printed: some}, "Tsune reads the output.")
	shows(Output{Run: "r_1", Step: "check", State: OutputHasMore, Printed: some, Reason: "no answer"}, "Tsune could not read more of the output: no answer Tsune tries again")
	person.wantSays(t, "of 1 until now")
	person.now.inbox.Page.Read.Progress[1].RunId = "r_2"
	shows(Output{Run: "r_1", Step: "check", State: OutputComplete, Printed: some}, "Output of check   from an earlier run   step 2 of 3")
}

func TestNoKeyInAnOutputAnswersAGate(t *testing.T) {
	inBubble(func(t *testing.T) {
		gate := theGate()
		inbox := asksAbout(gate)
		inbox.Page.Read.Progress = withSteps(gate, "plan=4s approve=waits").Page.Read.Progress
		d := newDesk(t, 80, 24, inbox)
		d.types(t, "enter", "l", "p")
		before := d.sees()
		if d.types(t, "a", "y", "d", "y", "enter", "o", "s", "1", "n"); d.sees() != before || len(d.asks)+len(d.sent) != 0 {
			t.Errorf("the keys ask %v, send %v and show\n%s", d.asks, d.sent, d.sees())
		}
		d.gets(t, inboxOf(fiveJobs()[3]))
		d.wantSays(t, string(leftInbox))
		if d.types(t, "g", "b", "a"); !strings.Contains(d.sees(), "Output of plan") {
			t.Errorf("a key goes on to the next job:\n%s", d.sees())
		}
	})(t)
}

var (
	onlyStyles = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	fake       = regexp.MustCompile(`(?m)^ *Output of check   passed`)
)

func TestAFastStreamOfEscapeSequencesOnlyShowsText(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(8, 1))
	parts := []string{
		"\x1b[2J", "\x1b[1;1H", "\x1b]0;title\a", "\x1b]52;c;aGk=\x1b\\", "\x1bPq", "\x1b[31m", "\x9b5A", "\u009b2J", "\x1b", "\r", "\n", "\b", "\t", "\a", "\x00", "\xff",
		"\u202e", "\u2028", "\u200b", "設", "e\u0301", "👩\u200d💻", "word ", strings.Repeat("x", 300), "\n  Output of check   passed   step 1 of 3\n", "\x1b[?1049l", "\x1b]8;;http://x\x1b\\",
	}
	inbox := withSteps(fiveJobs()[3], works)
	person := sit(t, 80, 24, inbox)
	person.gets(t, tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	person.types(t, "l")
	var recorder Recorder
	for range 120 {
		var text strings.Builder
		for range 1000 {
			text.WriteString(parts[random.IntN(len(parts))])
		}
		recorder.Add(text.String())
		person.gets(t, withOutput(inbox, "check", OutputGoesOn, recorder.Printed()))
		columns, rows := random.IntN(100), random.IntN(40)
		person.gets(t, tea.WindowSizeMsg{Width: columns, Height: rows})
		person.types(t, []string{"up", "b", "space", "G", "g", "down"}[random.IntN(6)])
		screen := person.rawScreen()
		if plain := onlyStyles.ReplaceAllString(screen, ""); strings.ContainsFunc(plain, func(r rune) bool {
			return r != '\n' && (r < ' ' || r >= 0x7f && r < 0xa0 || r == '\u202e' || r == '\u200b')
		}) {
			t.Fatalf("a control reaches the terminal: %q", plain)
		}
		person.requireFit(t, columns, rows)
		if fake.MatchString(person.sees()) {
			t.Fatalf("a line of the output looks like one of Tsune:\n%s", person.sees())
		}
	}
}
