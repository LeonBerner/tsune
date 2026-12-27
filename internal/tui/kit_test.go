package tui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	blocks       = "▘▝▀▖▌▞▛▗▚▐▜▄▙▟█"
	smallColumns = 14
	smallRows    = 6
	largeRows    = 12
)

var (
	onDark  = tea.BackgroundColorMsg{Color: color.RGBA{0x18, 0x19, 0x1c, 0xff}}
	onLight = tea.BackgroundColorMsg{Color: color.White}
)

func partOf(line string, from, to int) string {
	columns := []rune(line)
	return string(columns[min(from, len(columns)):min(to, len(columns))])
}

func isDrawn(text string) bool {
	return strings.ContainsAny(text, blocks) && strings.Trim(text, blocks+" ") == ""
}

func (p *person) rowsOfTheHead() int {
	rows, lines := 0, p.lines()
	for rows < len(lines) && isDrawn(partOf(lines[rows], 0, 2+smallColumns)) {
		rows++
	}
	if rows == 0 {
		return 1
	}
	if beside := p.besideKit(); rows != smallRows || beside[0]+beside[1]+beside[5] != "" {
		return -1
	}
	return smallRows
}

func (p *person) besideKit() (texts [smallRows]string) {
	for i, line := range p.lines()[:min(smallRows, len(p.lines()))] {
		texts[i] = strings.TrimSpace(partOf(line, 2+smallColumns, 1000))
	}
	return texts
}

func (p *person) hasKitInTheHead() bool { return p.rowsOfTheHead() == smallRows }

func (p *person) headline() string {
	if !p.hasKitInTheHead() {
		return strings.TrimPrefix(p.lines()[0], "  ")
	}
	beside := p.besideKit()
	return beside[headlineLine] + "  " + beside[headlineLine+1] + "  " + beside[headlineLine+2]
}

func (p *person) smallKitBeside(texts ...string) string {
	lines := p.now.kit(smallKit)
	for i := range lines {
		lines[i] = "  " + lines[i]
		if at := i - headlineLine; at >= 0 && at < len(texts) {
			lines[i] += "   " + texts[at]
		}
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

func (p *person) rowsOfKit() (rows int) {
	for _, line := range p.lines() {
		if strings.ContainsAny(line, blocks) {
			rows++
		}
	}
	return rows
}

func (p *person) largeKit() string {
	lines := p.now.kit(largeKit)
	for i, line := range lines {
		lines[i] = strings.TrimRight("  "+line, " ")
	}
	return strings.Join(lines, "\n")
}

func lostInbox(inbox Inbox) Inbox {
	inbox.LostSince, inbox.Reason = noon.Add(-2*time.Minute), "no answer"
	return inbox
}

func TestKitIsLargeWithNoJobSmallWithOneAndAwayInALowWindow(t *testing.T) {
	jobs := fiveJobs()
	noJobs := map[string]Inbox{
		"nothing is known": {}, "no answer yet": {Address: address}, "no server": {Reason: reason}, "refused": {Reason: "invalid token", Ended: true}, "all done": inboxOf(),
	}
	few := map[string]Inbox{"a job waits": inboxOf(jobs[0]), "a job failed": inboxOf(jobs[3])}
	three := map[string]Inbox{"three jobs": inboxOf(jobs[:3]...)}
	five, fiveWithAPlaceForTheHold := map[string]Inbox{"five jobs": inboxOf(jobs...)}, map[string]Inbox{"five other jobs": inboxOf(letters("ABCDE")...)}
	for _, test := range []struct {
		size                             [2]int
		large, few, three, five, andHold int
	}{
		{[2]int{49, 30}, largeRows, smallRows, smallRows, smallRows, smallRows}, {[2]int{120, 36}, largeRows, smallRows, smallRows, smallRows, smallRows},
		{[2]int{80, 27}, largeRows, smallRows, smallRows, smallRows, smallRows}, {[2]int{80, 26}, largeRows, smallRows, smallRows, smallRows, 0}, {[2]int{80, 25}, largeRows, smallRows, smallRows, 0, 0},
		{[2]int{80, 24}, largeRows, smallRows, smallRows, 0, 0}, {[2]int{120, 23}, 0, smallRows, 0, 0, 0}, {[2]int{80, 17}, 0, 0, 0, 0, 0},
		{[2]int{48, 40}, largeRows, 0, 0, 0, 0}, {[2]int{32, 40}, largeRows, 0, 0, 0, 0}, {[2]int{31, 40}, 0, 0, 0, 0, 0},
	} {
		for _, group := range []struct {
			inboxes map[string]Inbox
			want    int
		}{{noJobs, test.large}, {few, test.few}, {three, test.three}, {five, test.five}, {fiveWithAPlaceForTheHold, test.andHold}} {
			for name, inbox := range group.inboxes {
				person := sit(t, test.size[0], test.size[1], inbox)
				if got := person.rowsOfKit(); got != group.want {
					t.Errorf("%s, %v: Kit has %d lines, want %d:\n%s", name, test.size, got, group.want, person.sees())
				}
			}
		}
	}
}

func TestTheHelpAndTheWholeQuestionHaveNoKit(t *testing.T) {
	for _, key := range []string{"?", "enter"} {
		person := sit(t, 80, 36, inboxOf(fiveJobs()...))
		before := person.sees()
		if person.types(t, key); person.rowsOfKit() != 0 {
			t.Errorf("%s shows Kit:\n%s", key, person.sees())
		}
		if person.types(t, "esc"); person.sees() != before || person.rowsOfKit() != smallRows {
			t.Errorf("%s and esc change the screen to\n%s", key, person.sees())
		}
	}
}

func (p *person) belowTheHead(foot int) string {
	lines := p.lines()
	return strings.TrimRight(strings.Join(lines[p.rowsOfTheHead():len(lines)-foot], "\n"), "\n")
}

func (p *person) withoutKit() *person {
	plain := *p
	plain.now.kitLeft, plain.seen = true, nil
	return &plain
}

func TestKitTakesOnlyEmptyLines(t *testing.T) {
	long := fiveJobs()
	long[0].Gate.Message = longReason
	ended := inboxOf(fiveJobs()...)
	ended.LostSince, ended.Reason, ended.Ended = noon, longReason, true
	const foot = 3
	for name, inbox := range map[string]Inbox{
		"five jobs": inboxOf(fiveJobs()...), "a long question": inboxOf(long...), "one job": inboxOf(fiveJobs()[0]), "many jobs": inboxOf(manyJobs(30)...),
		"an old list": ended, "eleven jobs": inboxOf(manyJobs(11)...),
		"five pull requests": inboxOf(letters("ABCDE")...), "a failure and more": inboxOf(firstOf(fiveJobs(), 3)...),
	} {
		seen := map[bool]int{}
		for _, columns := range []int{49, 80, 120} {
			for rows := 6; rows <= 60; rows++ {
				person := sit(t, columns, rows, inbox)
				person.requireFit(t, columns, rows)
				plain := person.withoutKit()
				kit := person.hasKitInTheHead()
				seen[kit]++
				if got, want := person.belowTheHead(foot), plain.belowTheHead(foot); got != want {
					t.Fatalf("%s, %d by %d: with Kit the job is\n%s\nwant\n%s", name, columns, rows, got, want)
				}
				if free := strings.Count(plain.sees()+"\n", "\n") - 1 - foot - strings.Count(plain.belowTheHead(foot)+"\n", "\n"); kit != (free >= smallRows-1) {
					t.Fatalf("%s, %d by %d: %d lines are free, and Kit is there: %t\n%s", name, columns, rows, free, kit, person.sees())
				}
			}
		}
		if seen[true] == 0 || seen[false] == 0 {
			t.Errorf("%s: %d windows have Kit and %d have none", name, seen[true], seen[false])
		}
	}
}

func TestEachSizeWithALargeKitKeepsTheText(t *testing.T) {
	refused := inboxOf()
	refused.Ended, refused.Reason, refused.LostSince = true, "invalid token. Pass another one with --token", noon
	for name, inbox := range map[string]Inbox{"no server": {Reason: reason}, "all done": inboxOf(), "refused": refused} {
		for columns := 20; columns <= 130; columns += 3 {
			for rows := 6; rows <= 45; rows++ {
				person := sit(t, columns, rows, inbox)
				person.requireFit(t, columns, rows)
				if person.rowsOfKit() > 0 && (strings.Contains(person.sees(), cutMark) || inbox.List != nil && !person.says("Start a job with tsune job start, or from an issue") || !person.says(inbox.Reason)) {
					t.Fatalf("%s, %d by %d: Kit takes a line of the text:\n%s", name, columns, rows, person.sees())
				}
			}
		}
	}
}

func TestTheHeadlineStandsBesideKit(t *testing.T) {
	jobs := inboxOf(fiveJobs()...)
	ended := lostInbox(jobs)
	ended.Ended = true
	for name, test := range map[string]struct {
		inbox Inbox
		want  [3]string
	}{
		"jobs wait":     {jobs, [3]string{"Kit needs you.", "2 jobs wait for your answer", address}},
		"a job failed":  {inboxOf(fiveJobs()[3]), [3]string{"Kit stopped.", "1 job failed", address}},
		"no connection": {lostInbox(jobs), [3]string{"Kit needs you.", "2 jobs wait for your answer", "No connection for 2m"}},
		"ended":         {ended, [3]string{"Tsune", "Not connected"}},
	} {
		for _, size := range [][2]int{{49, 30}, {120, 36}} {
			person := sit(t, size[0], size[1], test.inbox)
			if got := person.besideKit(); !person.hasKitInTheHead() || [3]string(got[headlineLine:]) != test.want {
				t.Errorf("%s, %v: beside Kit stands %q, want %q:\n%s", name, size, got, test.want, person.sees())
			}
		}
	}
	far := inboxOf(manyJobs(3)...)
	far.Address, far.List.Counts.NeedsPerson = longAddress, 123456
	person := sit(t, 49, 30, far)
	if person.requireFit(t, 49, 30); !person.hasKitInTheHead() || strings.Count(person.sees(), cutMark) != 2 {
		t.Errorf("want Kit, and a cut count and address:\n%s", person.sees())
	}
}

func TestTheEyesFollowTheState(t *testing.T) {
	eyes := func(inbox Inbox) string {
		person := sit(t, 80, 24, inbox)
		return strings.Join(person.lines()[2:2+largeRows], "\n")
	}
	open := eyes(Inbox{})
	for name, inbox := range map[string]Inbox{"no answer yet": {Address: address}, "no server": {Reason: reason}, "a lost connection": lostInbox(inboxOf())} {
		if got := eyes(inbox); got != open {
			t.Errorf("%s: the eyes are not open:\n%s", name, got)
		}
	}
	if closed := eyes(inboxOf()); closed == open {
		t.Errorf("all is done, and the eyes are still open:\n%s", closed)
	}
	small := func(person *person) string {
		var drawn []string
		for _, line := range person.lines()[:smallRows] {
			drawn = append(drawn, partOf(line, 0, 2+smallColumns))
		}
		return strings.Join(drawn, "\n")
	}
	person := sit(t, 80, 36, inboxOf(letters("A")...))
	waits := small(person)
	if person.gets(t, inboxOf()); !person.hasKitInTheHead() || small(person) == waits {
		t.Errorf("somebody answered the last job, and the eyes are still open:\n%s", person.sees())
	}
}

func TestNewsMovesTheOpenJobAtMostOnce(t *testing.T) {
	const columns, rows, fit = 49, 30, 8
	person := sit(t, columns, rows, inboxOf(letters("ABCDEFGHIJKLM"[:fit])...))
	want := func(kit bool, after string) {
		t.Helper()
		if person.hasKitInTheHead() != kit {
			t.Fatalf("%s: Kit is there: %t, want %t:\n%s", after, !kit, kit, person.sees())
		}
	}
	want(true, "a list that just fits")
	person.gets(t, inboxOf(letters("ABCDEFG")...))
	want(true, "a job less")
	person.gets(t, inboxOf(letters("ABCDEFGHIJK")...))
	want(false, "three jobs more")
	for _, names := range []string{"ABCDEFG", "ABCDEFGHI", "AB", "ABC"} {
		person.gets(t, inboxOf(letters(names)...))
		want(false, "news after Kit left")
	}
	for _, key := range []string{"down", "x", "?", "esc", "enter", "esc"} {
		person.types(t, key)
		want(false, key)
	}
	left := *person
	person.types(t, "1")
	want(true, "another job")
	left.resizes(t, [2]int{columns + 1, rows})
	person = &left
	want(true, "another size")
}

func TestNewsWhileAPersonReadsTakesKitAwayOnlyIfItIsStillInTheWay(t *testing.T) {
	few, many := inboxOf(letters("ABC")...), inboxOf(letters("ABCDEFGHIJK")...)
	for _, key := range []string{"enter", "?"} {
		for _, test := range []struct {
			news []tea.Msg
			kit  bool
		}{{[]tea.Msg{many, few}, true}, {[]tea.Msg{many}, false}} {
			person := sit(t, 49, 30, few)
			person.types(t, key)
			person.gets(t, test.news...)
			if person.types(t, "esc"); person.hasKitInTheHead() != test.kit {
				t.Errorf("%s, %d changes and esc: Kit is there: %t, want %t:\n%s", key, len(test.news), !test.kit, test.kit, person.sees())
			}
		}
	}
}

func TestTheColorsOfKit(t *testing.T) {
	full, sixteen, none := tea.ColorProfileMsg{Profile: colorprofile.TrueColor}, tea.ColorProfileMsg{Profile: colorprofile.ANSI}, tea.ColorProfileMsg{Profile: colorprofile.ASCII}
	many, onPurple := tea.ColorProfileMsg{Profile: colorprofile.ANSI256}, tea.BackgroundColorMsg{Color: color.RGBA{64, 16, 96, 0xff}}
	const white, dark, quarterOfWhiteOnPurple = "\x1b[38;2;255;255;255m", "\x1b[38;2;40;41;46m", "8;2;112;76;136m"
	for name, test := range map[string]struct {
		messages    []tea.Msg
		has, hasNot []string
	}{
		"full colors on a dark ground":   {[]tea.Msg{full, onDark}, []string{white, "48;2;"}, []string{dark}},
		"full colors on a light ground":  {[]tea.Msg{full, onLight}, []string{dark, "48;2;"}, []string{white}},
		"full colors, no known ground":   {[]tea.Msg{full}, nil, []string{"\x1b"}},
		"full colors on a purple ground": {[]tea.Msg{full, onPurple}, []string{white, quarterOfWhiteOnPurple}, []string{dark}},
		"256 colors on a dark ground":    {[]tea.Msg{many, onDark}, []string{"\x1b[97m"}, []string{"38;", "48;"}},
		"256 colors on a light ground":   {[]tea.Msg{many, onLight}, []string{"\x1b[30m"}, []string{"38;", "48;"}},
		"16 colors on a dark ground":     {[]tea.Msg{sixteen, onDark}, []string{"\x1b[97m"}, []string{"38;", "48;"}},
		"16 colors on a light ground":    {[]tea.Msg{sixteen, onLight}, []string{"\x1b[30m"}, []string{"38;", "48;"}},
		"16 colors, no known ground":     {[]tea.Msg{sixteen}, nil, []string{"\x1b"}},
		"an answer without a color":      {[]tea.Msg{full, tea.BackgroundColorMsg{}}, nil, []string{"\x1b"}},
		"no colors on a dark ground":     {[]tea.Msg{none, onDark}, nil, []string{"\x1b"}},
		"no colors on a light ground":    {[]tea.Msg{none, onLight}, nil, []string{"\x1b"}},
	} {
		for size, inbox := range map[string]Inbox{"large": inboxOf(), "small": {List: &tsunev1.ListJobsResponse{Jobs: letters("A"), Total: 1}}} {
			person := sit(t, 80, 36, inbox)
			person.gets(t, test.messages...)
			var drawn strings.Builder
			for i, line := range strings.Split(view(person.now, noon), "\n") {
				if plain := partOf(person.lines()[i], 0, 2+smallColumns); isDrawn(plain) && (size == "large" || i < headlineLine) {
					drawn.WriteString(line + "\n")
				}
			}
			for _, code := range test.has {
				if !strings.Contains(drawn.String(), code) {
					t.Errorf("%s, %s: Kit has no %q:\n%q", name, size, code, drawn.String())
				}
			}
			for _, code := range test.hasNot {
				if drawn.Len() == 0 || strings.Contains(drawn.String(), code) {
					t.Errorf("%s, %s: Kit has %q:\n%q", name, size, code, drawn.String())
				}
			}
		}
	}
}

func TestEachDrawingHasItsSize(t *testing.T) {
	for _, one := range []drawing{largeKit, smallKit} {
		for _, now := range []state{with(Inbox{}), with(inboxOf())} {
			lines := now.kit(one)
			for _, line := range lines {
				if termtext.Width(line) != one.columns {
					t.Errorf("the line %q has %d columns, want %d", line, termtext.Width(line), one.columns)
				}
			}
			if len(lines) != one.lines || strings.ContainsAny(strings.Join(lines, ""), "o-") {
				t.Errorf("the drawing is\n%s\nwant %d lines of blocks", strings.Join(lines, "\n"), one.lines)
			}
		}
	}
}
