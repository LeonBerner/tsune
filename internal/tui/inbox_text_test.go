package tui

import (
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const longReason = "The change moves each order to a new table, and then it drops the old one. Read the migration before it runs, because nobody can take it back. " +
	"The second part changes the index, and that can lock the table for some minutes on a large database."

func longJobs() map[string]*tsunev1.Job {
	const title, repository = "Backfill the region column of each order", "harbor/api"
	return map[string]*tsunev1.Job{
		"a gate":         gateJob("j_long", title, repository, 14*time.Minute, longReason),
		"a pull request": pullJob("j_long", title, repository, 14*time.Minute, 212, &tsunev1.MergeGate{Risk: tsunev1.MergeRisk_MERGE_RISK_HIGH, Reason: longReason}),
		"a held push":    heldJob("j_long", title, repository, 14*time.Minute, longReason),
	}
}

func (p *person) requireFit(t *testing.T, columns, rows int) {
	t.Helper()
	lines := p.lines()
	if len(lines) > max(rows, 1) {
		t.Fatalf("%d by %d has %d lines:\n%s", columns, rows, len(lines), p.sees())
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > columns || termtext.Width(line) > columns {
			t.Fatalf("%d by %d has a line that is too wide, %q:\n%s", columns, rows, line, p.sees())
		}
	}
}

func TestASmallWindowDropsTheLineFirstAndThenTheEndOfTheReason(t *testing.T) {
	whole := joined(longReason)
	for name, job := range longJobs() {
		inbox := inboxOf(append([]*tsunev1.Job{job}, manyJobs(6)...)...)
		for columns := 0; columns < 130; columns += 5 {
			for rows := range 45 {
				person := sit(t, columns, rows, inbox)
				person.requireFit(t, columns, rows)
				if columns < 40 || rows < 14 {
					continue
				}
				seen := joined(person.sees())
				at := strings.Index(seen, whole[:10])
				shown := 0
				for at >= 0 && shown < len(whole) && at+shown < len(seen) && seen[at+shown] == whole[shown] {
					shown++
				}
				switch {
				case !person.says("Backfill the region") || !person.says(map[string]string{"a gate": "Approve?", "a pull request": "Merge?", "a held push": "Allow push?"}[name]):
					t.Fatalf("%s, %d by %d: the title or the word is not there:\n%s", name, columns, rows, person.sees())
				case shown == 0:
					t.Fatalf("%s, %d by %d: the reason is not there:\n%s", name, columns, rows, person.sees())
				case shown < len(whole) && (len(person.rows()) > 0 || !strings.HasPrefix(seen[at+shown:], cutMark)):
					t.Fatalf("%s, %d by %d: the reason is cut with no mark, or before the line goes away:\n%s", name, columns, rows, person.sees())
				case shown == len(whole) && strings.HasPrefix(seen[at+shown:], cutMark):
					t.Fatalf("%s, %d by %d: all of the reason is there, and still a mark:\n%s", name, columns, rows, person.sees())
				}
			}
		}
	}
}

func TestFourRowsFitBesideAReasonOfThreeLines(t *testing.T) {
	job := gateJob("j_long", "Backfill", "harbor/api", 0, longReason[:200])
	if person := sit(t, 80, 24, inboxOf(append([]*tsunev1.Job{job}, manyJobs(4)...)...)); len(person.rows()) != 4 {
		t.Errorf("the screen shows %d rows, want 4:\n%s", len(person.rows()), person.sees())
	}
}

func TestATitleThatIsTooLongIsCutWithAMark(t *testing.T) {
	jobs := letters("AB")
	jobs[0].Title, jobs[1].Title = "Open "+strings.Repeat("long title ", 20), "Next "+strings.Repeat("long title ", 20)
	person := sit(t, 80, 24, inboxOf(jobs...))
	if open := person.open(); !strings.HasPrefix(open, "Open long title") || !strings.HasSuffix(open, cutMark) {
		t.Errorf("the title of the open job is %q, want its start and the mark %s", open, cutMark)
	}
	if rows := person.rows(); len(rows) != 1 || !strings.HasPrefix(rows[0], "Next long title") || !strings.HasSuffix(rows[0], cutMark) {
		t.Errorf("the line is %q, want the start of the title and the mark %s:\n%s", rows, cutMark, person.sees())
	}
	if !strings.HasPrefix(person.lines()[person.rowsOfTheHead()+2], "  harbor/web") {
		t.Errorf("the long title moves the repository:\n%s", person.sees())
	}
}

func jobsSaying(text string) (jobs []*tsunev1.Job) {
	gate := gateJob("j_1", text, text, time.Hour, text)
	gate.Gate.Step, gate.Gate.Details, gate.Source = text, text, text
	pull := pullJob("j_2", text, text, time.Hour, -1, &tsunev1.MergeGate{Reason: text, Risk: 99})
	pull.PullRequest.Url = text
	held := heldJob("j_3", text, text, time.Hour, text, "", text)
	held.HeldPush.Step = text
	over := overBudgetJob("j_4", text, text, time.Hour)
	over.OverBudget.Scope, over.OverBudget.Unit, over.OverBudget.Step = text, text, text
	odd := failedJob("j_5", text, text, time.Hour)
	odd.State, odd.Group, odd.WaitingSince = 99, 99, nil
	return []*tsunev1.Job{gate, pull, held, over, odd, {}}
}

var styles = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

func TestTheTextOfAJobCannotControlTheScreen(t *testing.T) {
	for name, text := range map[string]string{
		"sequences":         "a\x1b[35;7mb\x1b]0;title\x07c\x1b[2J\x9b31md",
		"lines":             "a\r\n  All done.  No job needs you\n\n\tb\v\fc\u2028d\u2029e",
		"wide characters":   strings.Repeat("ファイル設定👩‍💻", 40),
		"accents":           "e\u0301\u0302\u0303 " + strings.Repeat("\u0301", 300),
		"hidden order":      "a\u202eb\u2066c\u200bd\ufeff",
		"no UTF-8":          "a\xffb\xfe\xc3",
		"long words":        strings.Repeat("word", 400),
		"nothing":           "",
		"only blanks":       " \t \n ",
		"flags and symbols": strings.Repeat("🇩🇪☰⚊❤️", 60),
		"a row of the line": "x\n  1  Merge?       Another title   9m",
	} {
		t.Run(name, func(t *testing.T) {
			jobs := jobsSaying(text)
			for open := range jobs {
				line := slices.Concat(jobs[open:], jobs[:open])
				for _, size := range [][2]int{{80, 24}, {120, 40}, {41, 15}, {20, 8}, {7, 3}} {
					person := sit(t, size[0], size[1], inboxOf(line...))
					for _, keys := range [][]string{nil, {"enter"}, {"down", "down"}, {"space", "pgdown", "b"}} {
						person.types(t, keys...)
						person.requireFit(t, size[0], size[1])
						raw := view(person.now, noon)
						if strings.Contains(raw, "\x1b[35;7") {
							t.Fatalf("job %d styles the screen: %q", open, raw)
						}
						for _, r := range styles.ReplaceAllString(raw, "") {
							if r != '\n' && (termtext.IsControl(r) || r == '\t' || unicode.In(r, unicode.Zl, unicode.Zp)) {
								t.Fatalf("%d by %d, job %d: the screen has the control character %q:\n%q", size[0], size[1], open, r, raw)
							}
						}
						if headline := person.headline(); size[0] >= 80 && !strings.HasPrefix(headline, "Kit needs you.") {
							t.Fatalf("job %d changes the headline to %q:\n%s", open, headline, person.sees())
						}
						if strings.Contains(person.sees(), "\n  All done.") {
							t.Fatalf("job %d makes a line that looks like one of Tsune:\n%s", open, person.sees())
						}
						if rows := person.rows(); len(text) < 50 && len(keys) == 0 && size[1] == 40 && len(rows) != len(jobs)-1 {
							t.Fatalf("job %d makes a row of the line, or takes one away, so the line has %d rows, want %d:\n%s", open, len(rows), len(jobs)-1, person.sees())
						}
					}
				}
			}
		})
	}
}

func TestTheTitleOfAJobWithNoTextStillHasItsWord(t *testing.T) {
	jobs := jobsSaying("")
	for open, word := range []string{"Approve?", "Merge?   Read and merge the pull request on the forge", "Allow push?", "Over budget"} {
		if person := sit(t, 80, 24, inboxOf(jobs[open])); !slices.Contains(person.lines(), "  "+word) {
			t.Errorf("the screen does not say %q:\n%s", word, person.sees())
		}
	}
}

func TestVeryLongTextsOfAJobDoNotHoldTheScreen(t *testing.T) {
	for name, text := range map[string]string{
		"one word": strings.Repeat("x", 1<<20), "many words": strings.Repeat("word ", 1<<18), "many lines": strings.Repeat("x\n", 1<<19), "many accents": strings.Repeat("\u0301", 1<<19),
		"many spaces": "x" + strings.Repeat(" ", 1<<20) + "x", "wide gaps": strings.Repeat("x"+strings.Repeat(" ", 99), 1<<13),
	} {
		t.Run(name, func(t *testing.T) {
			jobs := jobsSaying(text)
			done := make(chan struct{})
			go func() {
				defer close(done)
				for open := range jobs {
					now, _ := update(state{}, tea.WindowSizeMsg{Width: 80, Height: 24})
					now, _ = update(now, inboxOf(slices.Concat(jobs[open:], jobs[:open])...))
					for _, key := range []string{"enter", "space"} {
						now, _ = update(now, keyOf(key))
						_ = view(now, noon)
					}
				}
			}()
			select {
			case <-done:
			case <-time.After(time.Minute):
				t.Fatal("the screens are not ready after a minute")
			}
		})
	}
}

func TestTheColorsFollowTheTerminal(t *testing.T) {
	dark, light := tea.BackgroundColorMsg{Color: color.RGBA{0x11, 0x12, 0x10, 0xff}}, tea.BackgroundColorMsg{Color: color.White}
	full, sixteen := tea.ColorProfileMsg{Profile: colorprofile.TrueColor}, tea.ColorProfileMsg{Profile: colorprofile.ANSI}
	const needsOnDark, needsOnLight, stoppedOnDark, stoppedOnLight = "38;2;255;194;74", "38;2;138;82;0", "38;2;154;162;180", "38;2;91;98;115"
	for name, test := range map[string]struct {
		messages []tea.Msg
		want     []string
	}{
		"nothing is known":              {nil, nil},
		"no answer about the ground":    {[]tea.Msg{full}, nil},
		"16 colors":                     {[]tea.Msg{sixteen, dark}, nil},
		"full colors on a dark ground":  {[]tea.Msg{full, dark}, []string{needsOnDark, stoppedOnDark}},
		"the answers in another order":  {[]tea.Msg{dark, full}, []string{needsOnDark, stoppedOnDark}},
		"full colors on a light ground": {[]tea.Msg{full, light}, []string{needsOnLight, stoppedOnLight}},
	} {
		t.Run(name, func(t *testing.T) {
			person := sit(t, 80, 24, inboxOf(fiveJobs()...))
			plain := person.sees()
			person.gets(t, test.messages...)
			raw := view(person.now, noon)
			for _, code := range test.want {
				if !strings.Contains(raw, code) {
					t.Errorf("the screen has no %s:\n%q", code, raw)
				}
			}
			if test.want == nil && (strings.Contains(raw, "38;2;") || strings.Contains(raw, "38;5;") || !styles.MatchString(raw)) {
				t.Errorf("the screen has other colors than the 16 of the terminal, or none:\n%q", raw)
			}
			if person.sees() != plain {
				t.Errorf("the colors change the text to\n%s", person.sees())
			}
		})
	}
}
