package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const (
	answered = "Somebody answered this job"
	asksNew  = "This job asks something new"
)

func (p *person) wantJobs(t *testing.T, open string, rows ...string) {
	t.Helper()
	if p.open() != open || !slices.Equal(p.rows(), rows) {
		t.Fatalf("the open job is %q and the line is %q, want %q and %q:\n%s", p.open(), p.rows(), open, rows, p.sees())
	}
}

func (p *person) wantNotice(t *testing.T, notice string) {
	t.Helper()
	for _, known := range []string{answered, asksNew} {
		if slices.ContainsFunc(p.lines(), func(line string) bool { return strings.Contains(line, known) }) != (known == notice) {
			t.Fatalf("want the line %q and no other one like it:\n%s", notice, p.sees())
		}
	}
}

func (p *person) seesBelowTheFirstLine() string { return strings.Join(p.lines()[1:], "\n") }

func letters(names string) (jobs []*tsunev1.Job) {
	for i, name := range strings.Split(names, "") {
		jobs = append(jobs, pullJob("j_"+name, "Job "+name, "harbor/web", 0, int32(i+1), nil))
	}
	return jobs
}

func titles(names string) (all []string) {
	for name := range strings.SplitSeq(names, "") {
		all = append(all, "Job "+name)
	}
	return all
}

func TestANumberOpensItsJobAndTheOthersKeepTheirOrder(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(letters("ABCDE")...))
	person.wantJobs(t, "Job A", titles("BCDE")...)
	person.types(t, "2")
	person.wantJobs(t, "Job C", titles("ABDE")...)
	person.types(t, "4")
	person.wantJobs(t, "Job E", titles("ABCD")...)
	person.types(t, "1")
	person.wantJobs(t, "Job A", titles("BCDE")...)
	person.types(t, "0", "9", "5")
	person.wantJobs(t, "Job A", titles("BCDE")...)
}

func TestANumberThatStartsAnotherOneWaitsForMore(t *testing.T) {
	jobs := manyJobs(14)
	begin := func() *person {
		person := sit(t, 120, 40, inboxOf(jobs...))
		if len(person.rows()) != 13 {
			t.Fatalf("the screen shows %d rows, want 13:\n%s", len(person.rows()), person.sees())
		}
		return person
	}
	typed := begin()
	typed.types(t, "1")
	if typed.open() != "Title 00" {
		t.Fatalf("1 opens %q, but 10 to 13 start with it too", typed.open())
	}
	foot := strings.Join(typed.lines()[38:], "\n")
	if !regexp.MustCompile(`\b1\b[^-]`).MatchString(foot) || !strings.Contains(foot, "enter") || !strings.Contains(foot, "esc") {
		t.Errorf("the foot does not show the 1 that the person typed, with enter and esc:\n%s", foot)
	}
	for name, test := range map[string]struct {
		keys []string
		open string
	}{
		"1 and Enter":        {[]string{"1", "enter"}, "Title 01"},
		"1 and 2":            {[]string{"1", "2"}, "Title 12"},
		"1 and 0":            {[]string{"1", "0"}, "Title 10"},
		"2":                  {[]string{"2"}, "Title 02"},
		"1 and Esc":          {[]string{"1", "esc"}, "Title 00"},
		"1 and Esc, then 2":  {[]string{"1", "esc", "2"}, "Title 02"},
		"1 and 9, too large": {[]string{"1", "9"}, "Title 00"},
	} {
		t.Run(name, func(t *testing.T) {
			person := begin()
			person.types(t, test.keys...)
			if person.open() != test.open {
				t.Errorf("the open job is %q, want %q:\n%s", person.open(), test.open, person.sees())
			}
		})
	}
	dropped := begin()
	before := dropped.sees()
	dropped.types(t, "1", "esc")
	if after := dropped.sees(); after != before {
		t.Errorf("after esc the screen is\n%s\nwant the one before the number:\n%s", after, before)
	}
}

func TestTheLineStandsStillWhileAPersonTypesANumber(t *testing.T) {
	jobs := manyJobs(14)
	person := sit(t, 120, 40, inboxOf(jobs...))
	person.types(t, "1")
	rows := person.rows()
	person.gets(t, inboxOf(append(letters("XY"), slices.Concat(jobs[:3], jobs[5:])...)...))
	if !slices.Equal(person.rows(), rows) || len(rows) != 13 {
		t.Fatalf("the line moved from %q to %q", rows, person.rows())
	}
	person.types(t, "2")
	if person.open() != "Title 12" {
		t.Errorf("12 opens %q, want the job that had this number on the screen", person.open())
	}
	if !slices.Equal(person.rows()[:3], []string{"Job X", "Job Y", "Title 00"}) {
		t.Errorf("after the number the line is %q, want the new list", person.rows())
	}
}

func TestANumberOfAJobThatLeftOpensNoOtherJob(t *testing.T) {
	jobs := manyJobs(14)
	person := sit(t, 120, 40, inboxOf(jobs...))
	person.types(t, "1")
	person.gets(t, inboxOf(jobs[:12]...))
	person.types(t, "2")
	if person.open() != "Title 12" {
		t.Fatalf("12 opens %q, want the job that had this number:\n%s", person.open(), person.sees())
	}
	person.wantNotice(t, answered)
}

func TestTheNumbersOfTheRowsThatThePersonMovesIntoView(t *testing.T) {
	jobs := manyJobs(30)
	begin := sit(t, 80, 24, inboxOf(jobs...))
	before := begin.sees()
	seen := map[string]bool{}
	for range 40 {
		numbered := regexp.MustCompile(`(?m)^ *([0-9]+)  ?Merge\? +(Title [0-9]+)`).FindAllStringSubmatch(begin.sees(), -1)
		if len(numbered) == 0 {
			t.Fatalf("the screen has no rows:\n%s", begin.sees())
		}
		for _, row := range numbered {
			if seen[row[2]] {
				continue
			}
			seen[row[2]] = true
			opened := *begin
			opened.types(t, strings.Split(row[1], "")...)
			if opened.open() == "Title 00" {
				opened.types(t, "enter")
			}
			if opened.open() != row[2] {
				t.Fatalf("%s opens %q, want %q as on this screen:\n%s", row[1], opened.open(), row[2], begin.sees())
			}
		}
		begin.types(t, "down")
		if begin.open() != "Title 00" {
			t.Fatalf("the arrow key opens %q", begin.open())
		}
	}
	if len(seen) != 29 {
		t.Errorf("the arrow keys show %d jobs of the line, want 29", len(seen))
	}
	for range 40 {
		begin.types(t, "up")
	}
	if begin.sees() != before {
		t.Errorf("back at the top the screen is\n%s\nwant\n%s", begin.sees(), before)
	}
}

func TestASkippedJobGoesToTheEndOfTheLine(t *testing.T) {
	jobs := letters("ABCD")
	person := sit(t, 80, 24, inboxOf(jobs...))
	person.types(t, "s")
	person.wantJobs(t, "Job B", titles("CDA")...)
	person.types(t, "s")
	person.wantJobs(t, "Job C", titles("DAB")...)
	person.types(t, "2")
	person.wantJobs(t, "Job A", titles("CDB")...)
	person.types(t, "1")
	person.wantJobs(t, "Job C", titles("DAB")...)

	person.gets(t, inboxOf(slices.Concat(letters("N"), jobs)...))
	person.wantJobs(t, "Job C", titles("NDAB")...)

	asks := proto.CloneOf(jobs[0])
	asks.PullRequest.Number = 99
	person.gets(t, inboxOf(slices.Concat(letters("N"), []*tsunev1.Job{asks}, jobs[1:])...))
	person.wantJobs(t, "Job C", titles("NADB")...)

	person.types(t, "s", "s", "s", "s")
	person.wantJobs(t, "Job B", titles("CNAD")...)
}

func TestASkipOfTheOnlyJobKeepsIt(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(letters("A")...))
	person.types(t, "s")
	person.wantJobs(t, "Job A")
}

func TestTheOpenJobStaysWhenTheListChanges(t *testing.T) {
	jobs := letters("ABCD")
	person := sit(t, 80, 24, inboxOf(jobs...))
	person.gets(t, inboxOf(slices.Concat(letters("XY"), jobs)...))
	person.wantJobs(t, "Job A", titles("XYBCD")...)
	person.wantNotice(t, "")
	person.gets(t, inboxOf(jobs[3], jobs[0], jobs[2]))
	person.wantJobs(t, "Job A", titles("DC")...)
	person.wantNotice(t, "")
}

func TestAJobThatSomebodyAnsweredStaysUntilAKey(t *testing.T) {
	jobs := letters("ABCD")
	for _, key := range []string{"s", "1", "3", "enter", "space", "a", "m", "y"} {
		t.Run(key, func(t *testing.T) {
			person := sit(t, 80, 24, inboxOf(jobs...))
			person.gets(t, inboxOf(jobs[1:]...))
			person.wantNotice(t, answered)
			person.wantJobs(t, "Job A", titles("BCD")...)
			if !person.says("Then 3") {
				t.Errorf("the line does not have 3 jobs:\n%s", person.sees())
			}
			person.gets(t, inboxOf(jobs[2:]...))
			person.wantNotice(t, answered)
			person.wantJobs(t, "Job A", titles("CD")...)
			person.types(t, key)
			person.wantNotice(t, "")
			person.wantJobs(t, "Job C", titles("D")...)
		})
	}
	t.Run("the last job", func(t *testing.T) {
		person := sit(t, 80, 24, inboxOf(jobs[0]))
		person.gets(t, inboxOf())
		person.wantNotice(t, answered)
		if person.open() != "Job A" {
			t.Fatalf("the open job is %q:\n%s", person.open(), person.sees())
		}
		person.types(t, "space")
		if !person.says("All done.") || person.says("Job A") || !person.says("tsune job start") {
			t.Errorf("after the last job the screen is\n%s", person.sees())
		}
		person.gets(t, inboxOf(jobs[1]))
		person.wantJobs(t, "Job B")
		person.wantNotice(t, "")
	})
}

func TestAJobThatAsksSomethingNewWaitsForAKey(t *testing.T) {
	jobs := fiveJobs()
	asks := proto.CloneOf(jobs[0])
	asks.Gate.RunId, asks.Gate.Message = "r_2", "Read the second plan."
	list := inboxOf(append([]*tsunev1.Job{asks}, jobs[1:]...)...)
	for _, key := range []string{"s", "2", "enter", "space", "a"} {
		t.Run(key, func(t *testing.T) {
			person := sit(t, 80, 24, inboxOf(jobs...))
			person.gets(t, list)
			person.wantNotice(t, asksNew)
			if person.open() != asks.Title {
				t.Fatalf("the open job is %q", person.open())
			}
			person.types(t, key)
			person.wantNotice(t, "")
			if person.open() != asks.Title || !person.says(asks.Gate.Message) || person.says(jobs[0].Gate.Message) {
				t.Errorf("after the key the screen does not show the new question:\n%s", person.sees())
			}
		})
	}
	t.Run("only other fields changed", func(t *testing.T) {
		person := sit(t, 80, 24, inboxOf(jobs...))
		same := proto.CloneOf(jobs[0])
		same.UpdatedAt = since(-1)
		person.gets(t, inboxOf(append([]*tsunev1.Job{same}, jobs[1:]...)...))
		person.wantNotice(t, "")
	})
}

func TestEnterShowsTheWholeQuestion(t *testing.T) {
	job := gateJob("j_1", "Backfill", "harbor/api", 0, strings.Repeat("Read the migration with care. ", 60)+"This is the end of the message.")
	var details strings.Builder
	for i := range 100 {
		fmt.Fprintf(&details, "detail %d of the change\n", i)
	}
	job.Gate.Details = details.String()
	person := sit(t, 80, 24, inboxOf(append([]*tsunev1.Job{job}, letters("BCD")...)...))
	before := person.sees()
	if person.says("detail 0 of") || person.says("This is the end of the message.") {
		t.Fatalf("the head shows more than the start of the message:\n%s", before)
	}
	person.types(t, "enter")
	top := person.seesBelowTheFirstLine()
	if !person.says("Read the migration with care.") || !strings.Contains(person.lines()[23], "esc") || len(person.rows()) > 0 {
		t.Errorf("the whole question starts with\n%s", top)
	}
	parts := []string{"This is the end of the message.", "detail 0 of the change", "detail 57 of the change", "detail 99 of the change"}
	seen := map[string]bool{}
	for range 300 {
		for _, part := range parts {
			seen[part] = seen[part] || person.says(part)
		}
		person.types(t, "down")
	}
	if len(slices.DeleteFunc(slices.Clone(parts), func(part string) bool { return seen[part] })) > 0 {
		t.Errorf("a person who scrolls down sees of these %q only %v", parts, seen)
	}
	bottom := person.seesBelowTheFirstLine()
	person.types(t, "1", "3")
	person.gets(t, inboxOf(append([]*tsunev1.Job{job}, letters("XBCD")...)...))
	if person.seesBelowTheFirstLine() != bottom {
		t.Errorf("a number or a new list changes the question to\n%s\nwant\n%s", person.sees(), bottom)
	}
	for range 300 {
		person.types(t, "up")
	}
	if person.seesBelowTheFirstLine() != top {
		t.Errorf("back at the top the question is\n%s\nwant\n%s", person.sees(), top)
	}
	person.gets(t, inboxOf(append([]*tsunev1.Job{job}, letters("BCD")...)...))
	person.types(t, "esc")
	if person.sees() != before {
		t.Errorf("after esc the screen is\n%s\nwant\n%s", person.sees(), before)
	}
}

func TestAPersonWhoReadsTheQuestionLearnsThatTheJobLeft(t *testing.T) {
	jobs := fiveJobs()
	person := sit(t, 80, 24, inboxOf(jobs...))
	person.types(t, "enter")
	person.gets(t, inboxOf(jobs[1:]...))
	person.wantNotice(t, answered)
	if !person.says(jobs[0].Gate.Message) {
		t.Errorf("the question went away under the eyes of the person:\n%s", person.sees())
	}
	person.types(t, "space")
	person.wantNotice(t, "")
	if person.open() != jobs[1].Title {
		t.Errorf("after the key the open job is %q, want %q:\n%s", person.open(), jobs[1].Title, person.sees())
	}
}

func TestTheHelpNamesEachKey(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(letters("ABCD")...))
	before := person.sees()
	person.types(t, "?")
	for _, key := range []string{"1", "s", "enter", "esc", "[?]", "q"} {
		if !regexp.MustCompile(`(?m)^ +` + key + `\b|(?m)^ +` + key + ` `).MatchString(person.sees()) {
			t.Errorf("no line of the help starts with the key %s:\n%s", key, person.sees())
		}
	}
	person.types(t, "2", "s", "esc")
	if person.sees() != before {
		t.Errorf("after the help the screen is\n%s\nwant\n%s", person.sees(), before)
	}
}

func everySituation(t *testing.T) map[string]*person {
	t.Helper()
	jobs := manyJobs(14)
	all := map[string]*person{
		"nothing is known": sit(t, 120, 40, Inbox{}),
		"no answer yet":    sit(t, 120, 40, Inbox{Address: address}),
		"no server":        sit(t, 120, 40, Inbox{Reason: reason}),
		"ended":            sit(t, 120, 40, Inbox{Reason: reason, Ended: true}),
		"all done":         sit(t, 120, 40, inboxOf()),
		"a job":            sit(t, 120, 40, inboxOf(jobs...)),
		"a number":         sit(t, 120, 40, inboxOf(jobs...)),
		"the question":     sit(t, 120, 40, inboxOf(jobs...)),
		"the help":         sit(t, 120, 40, inboxOf(jobs...)),
		"a long question":  readsALongQuestion(t, 120, 40),
		"a job that left":  sit(t, 120, 40, inboxOf(jobs...)),
		"no connection":    sit(t, 120, 40, Inbox{Address: address, List: listOf(jobs...), ReadAt: noon, LostSince: noon, Reason: "no answer"}),
	}
	all["a number"].types(t, "1")
	all["the question"].types(t, "enter")
	all["the help"].types(t, "?")
	all["a job that left"].gets(t, inboxOf(jobs[1:]...))
	return all
}

func TestEachScreenEndsWithQAndCtrlC(t *testing.T) {
	for name, person := range everySituation(t) {
		for _, key := range []tea.KeyPressMsg{pressed('q', 0), pressed('c', tea.ModCtrl)} {
			_, command := update(person.now, key)
			if command == nil {
				t.Errorf("%s: %s does nothing, want the end", name, key)
				continue
			}
			if message := command(); message != tea.Quit() {
				t.Errorf("%s: %s gives %#v, want the end", name, key, message)
			}
		}
	}
}

func TestCtrlZPausesEachScreen(t *testing.T) {
	for name, person := range everySituation(t) {
		_, command := update(person.now, pressed('z', tea.ModCtrl))
		if command == nil {
			t.Errorf("%s: Ctrl+Z does nothing, want a pause", name)
			continue
		}
		if message := command(); message != tea.Suspend() {
			t.Errorf("%s: Ctrl+Z gives %#v, want a pause", name, message)
		}
	}
}

func TestNothingElseEndsOrChangesAScreen(t *testing.T) {
	for name, person := range everySituation(t) {
		before := person.sees()
		messages := []tea.Msg{
			pressed('q', tea.ModAlt), pressed('s', tea.ModCtrl), pressed('2', tea.ModAlt), tea.PasteMsg{Content: "q"}, tea.PasteMsg{Content: "s2"}, tea.PasteMsg{Content: " b"}, pressed(' ', tea.ModAlt),
			tea.ResumeMsg{}, tea.FocusMsg{}, tea.BlurMsg{}, tea.KeyReleaseMsg{Code: 's', Text: "s"}, tea.WindowSizeMsg{Width: 120, Height: 40},
		}
		if name != "a job that left" {
			messages = append(messages, pressed('c', 0), pressed('z', 0), pressed('x', 0), pressed('a', 0), pressed('m', 0), pressed('y', 0))
		}
		for _, message := range messages {
			now := *person
			now.gets(t, message)
			if name == "a job that left" {
				continue
			}
			if after := now.sees(); after != before {
				t.Errorf("%s: %#v changes the screen from\n%s\nto\n%s", name, message, before, after)
			}
		}
	}
}

func TestNothingElseChangesAScreenOfAnAnswer(t *testing.T) {
	for name, person := range situationsOfAnAnswer(t) {
		messages := []tea.Msg{
			pressed('a', tea.ModAlt), pressed('d', tea.ModCtrl), pressed('y', tea.ModAlt), pressed('n', tea.ModCtrl), tea.PasteMsg{Content: "a"}, tea.PasteMsg{Content: "d"}, tea.PasteMsg{Content: "y\n"},
			tea.ResumeMsg{}, tea.FocusMsg{}, tea.BlurMsg{}, tea.KeyReleaseMsg{Code: 'y', Text: "y"}, tea.WindowSizeMsg{Width: person.now.width, Height: person.now.height},
			pressed('c', 0), pressed('z', 0), pressed('x', 0), pressed('m', 0),
		}
		if !strings.HasPrefix(name, "a gate") {
			messages = append(messages, pressed('a', 0), pressed('d', 0), pressed('s', 0), pressed('1', 0), pressed('?', 0), pressed(' ', 0), pressed('b', 0), keyOf("enter"))
		}
		if name != "an approval" && name != "a denial" && name != "the middle of a long confirmation" && name != "an approval after a yes that did not stand alone" {
			messages = append(messages, pressed('y', 0))
		}
		for _, message := range messages {
			after := *person
			if after.now, _ = update(person.now, message); after.rawScreen() != person.rawScreen() {
				t.Errorf("%s: %#v changes the screen from\n%s\nto\n%s", name, message, person.rawScreen(), after.rawScreen())
			}
		}
	}
}

func TestTheLastLineHasOnlyKeysThatWork(t *testing.T) {
	later := regexp.MustCompile(`(?i)approve|merge|deny|allow|send|again|output|browser|editor`)
	situations := everySituation(t)
	situations["one job"] = sit(t, 120, 40, inboxOf(letters("A")...))
	for name, person := range situations {
		last := person.lines()[39]
		if later.MatchString(last) || !strings.Contains(last, "q quit") && name != "a number" && name != "a job that left" {
			t.Errorf("%s: the last line is %q", name, last)
		}
		if name != "a job" && name != "no connection" && (strings.Contains(last, "skip") || strings.Contains(last, " open")) {
			t.Errorf("%s: the last line is %q, but there is no other job to open now", name, last)
		}
	}
	answers := situationsOfAnAnswer(t)
	for name, keys := range map[string]string{
		"a gate": "ad", "a gate in a small window": "ad", "a gate with no approval": "d", "the question is read again": "", "an approval": "y", "a denial": "y", "the middle of a long confirmation": "y",
		"an approval on its way": "", "a denial on its way": "",
		"an approval with no connection": "", "an approval with no connection for all time": "", "an approval after a yes that did not stand alone": "y",
	} {
		lines := answers[name].lines()
		last := lines[len(lines)-1]
		for _, key := range []string{"a", "d", "y"} {
			if namesKey(last, key) != strings.Contains(keys, key) {
				t.Errorf("%s: the last line is %q, want the keys %q of an answer", name, last, keys)
			}
		}
		if !namesKey(last, "q") {
			t.Errorf("%s: the last line is %q, want q", name, last)
		}
	}
}
