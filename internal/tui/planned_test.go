package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func asksAbout(job *tsunev1.Job, triggers ...*tsunev1.GateTrigger) Inbox {
	page := &tsunev1.GetJobResponse{Job: proto.CloneOf(job)}
	page.Job.Gate.Triggers = triggers
	return withPage(inboxOf(job), page)
}

func readsPlanned(t *testing.T, columns, rows int, jobs ...*tsunev1.PlannedJob) *person {
	t.Helper()
	person := sit(t, columns, rows, asksAbout(theGate(), &tsunev1.GateTrigger{Step: "spread", From: "jobs.json", Jobs: jobs}))
	person.types(t, "enter")
	return person
}

func jobsThatFollow() []*tsunev1.PlannedJob {
	return []*tsunev1.PlannedJob{{
		Repo: "harbor/ops", Title: "Move the reports", Pipeline: "deploy", Vars: map[string]string{"target": "PRODUCTION", "dry_run": "false"},
		Prompt:  "Move the reports to the new bucket.\n\n  Then delete the old bucket, also the reports of the last year that nobody read.",
		OnPr:    []*tsunev1.PlannedJob{{Repo: "harbor/docs", Prompt: "Describe the bucket.\nName its owner."}},
		OnMerge: []*tsunev1.PlannedJob{{Repo: "harbor/infra", Title: "Close it", Prompt: "Take away the rights.", OnMerge: []*tsunev1.PlannedJob{{Repo: "harbor/last", Prompt: "Drop the table."}}}},
	}, {Repo: "harbor/web", Prompt: "Show the new reports."}}
}

func TestTheWholeQuestionShowsEachPlannedJobInFull(t *testing.T) {
	person := readsPlanned(t, 80, 60, jobsThatFollow()...)
	want := `
  The jobs   2 jobs, step spread
  │ harbor/ops
  │   title: Move the reports
  │   pipeline: deploy
  │   input: dry_run=false
  │   input: target=PRODUCTION
  │   > Move the reports to the new bucket.
  │   >
  │   >   Then delete the old bucket, also the reports of the last year that
  ┆   nobody read.
  │   when its pull request opens: harbor/docs
  │     > Describe the bucket.
  │     > Name its owner.
  │   when its pull request merges: harbor/infra
  │     title: Close it
  │     > Take away the rights.
  │     when its pull request merges: harbor/last
  │       > Drop the table.
  │ harbor/web
  │   > Show the new reports.

  tsune job show`
	if !strings.Contains(person.sees(), want) {
		t.Errorf("the whole question is\n%s\nwant in it%s", person.sees(), want)
	}
}

func TestAFileThatStartsNoJobSaysWhyInFull(t *testing.T) {
	why := strings.Join(numberedWords("why", 900), " ")
	person := sit(t, 80, 300, asksAbout(theGate(), &tsunev1.GateTrigger{Step: "later", From: "later.json", Missing: true}, &tsunev1.GateTrigger{Step: "broken", From: "broken.json", Invalid: why}))
	person.types(t, "enter")
	for _, want := range []string{"\n  The jobs   not known, step later\n  │ From later.json, but no step wrote this file yet\n", "\n  The jobs   not known, step broken\n  │ From broken.json, but this file is not valid now: why000"} {
		if !strings.Contains(person.sees(), want) {
			t.Errorf("the whole question does not have %q:\n%s", want, person.sees())
		}
	}
	for _, want := range []string{"this file is not valid now: " + why} {
		if !person.says(want) {
			t.Errorf("the whole question does not say %q:\n%s", want, person.sees())
		}
	}
}

func TestAFixedTriggerThatStartsNoJobNamesNoFile(t *testing.T) {
	person := sit(t, 80, 60, asksAbout(theGate(), &tsunev1.GateTrigger{Step: "deploy", Invalid: "missing required vars: target"}))
	person.types(t, "enter")
	if rows := strings.Join(person.planned(), " "); !strings.Contains(rows, "missing required vars: target") || strings.Contains(rows, "file") || strings.Contains(rows, "From") {
		t.Errorf("the rows are %q, want the reason and no file:\n%s", rows, person.sees())
	}
}

func (p *person) planned() (rows []string) {
	lines := p.rawLines()
	first := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "  The jobs   ") })
	if first < 0 {
		return nil
	}
	for _, line := range lines[first+1:] {
		if !strings.HasPrefix(line, "  │ ") && !strings.HasPrefix(line, "  ┆ ") {
			break
		}
		rows = append(rows, strings.TrimPrefix(line, "  "))
	}
	return rows
}

func TestThePlannedJobsBelongToTheQuestionOnTheScreen(t *testing.T) {
	first, second := theGate(), letters("G")[0]
	inbox := asksAbout(first, &tsunev1.GateTrigger{Step: "spread", Jobs: jobsThatFollow()})
	inbox.List = listOf(first, gateJob("j_2", "Another gate", "harbor/api", 0, "Read it."), second)
	person := sit(t, 80, 60, inbox)
	if person.types(t, "enter"); person.planned() == nil {
		t.Fatalf("the gate shows no planned job:\n%s", person.sees())
	}
	person.types(t, "esc", "s", "enter")
	if person.planned() != nil || !person.says("Another gate") {
		t.Errorf("the next gate shows the jobs of the first one:\n%s", person.sees())
	}

	merge := &tsunev1.GetJobResponse{Job: proto.CloneOf(second)}
	merge.Job.Gate = &tsunev1.Gate{Step: "approve", Triggers: []*tsunev1.GateTrigger{{Step: "spread", Jobs: jobsThatFollow()}}}
	person = sit(t, 80, 60, withPage(inboxOf(merge.Job), merge))
	if person.types(t, "enter"); person.planned() != nil {
		t.Errorf("a pull request shows the jobs of the gate before it:\n%s", person.sees())
	}
}

func TestADeepPlanKeepsRoomForItsText(t *testing.T) {
	var jobs []*tsunev1.PlannedJob
	for range 32 {
		jobs = []*tsunev1.PlannedJob{{Repo: "harbor/api", Prompt: "Go on.\r\nThen stop.", OnMerge: jobs}}
	}
	for _, columns := range []int{20, 80, 300} {
		for _, row := range readsPlanned(t, columns, 900, jobs...).planned() {
			if spaces := leadingSpaces(row[len("│ "):]); spaces > min(16, columns/4) || strings.Contains(row, `\r`) {
				t.Fatalf("%d columns: the row is %q", columns, row)
			}
		}
	}
}

func TestNoWidthLosesAPartOfAPlannedJob(t *testing.T) {
	for name, text := range map[string]string{
		"words": strings.Join(numberedWords("word", 60), " "), "one long word": strings.Repeat("0123456789", 30), "wide characters": strings.Repeat("設定 ファイル", 20), "gaps": "a" + strings.Repeat(" ", 130) + "b",
		"accents": strings.Repeat("e\u0301\u0302", 90), "code": "if true {\n    drop()\n}", "blanks at the start": "x\n" + strings.Repeat(" ", 60) + "delete",
	} {
		var job *tsunev1.PlannedJob
		for i := range 12 {
			next := &tsunev1.PlannedJob{Repo: fmt.Sprintf("harbor/r%d", i), Title: text, Prompt: text, Pipeline: text, Vars: map[string]string{"input": text}}
			if job != nil {
				next.OnPr = []*tsunev1.PlannedJob{job}
			}
			job = next
		}
		shown := strings.ReplaceAll(text, "\n", `\n`)
		one := []string{"title: " + shown, "pipeline: " + shown, "input: input=" + shown}
		for line := range strings.SplitSeq(text, "\n") {
			one = append(one, "> "+line)
		}
		for _, columns := range []int{20, 21, 27, 49, 80, 120} {
			person := readsPlanned(t, columns, 9000, job)
			person.requireFit(t, columns, 9000)
			var lines []string
			for _, row := range person.planned() {
				mark, rest := row[:len("│ ")], row[len("│ "):]
				if mark == "│ " {
					lines = append(lines, "")
				}
				indent := leadingSpaces(rest)
				if mark == "┆ " {
					indent = min(indent, leadingSpaces(lines[len(lines)-1]))
				}
				if mark == "│ " {
					lines[len(lines)-1] = rest
				} else {
					lines[len(lines)-1] += rest[indent:]
				}
			}
			got := make([]string, 0, len(lines))
			for _, line := range lines {
				got = append(got, strings.TrimLeft(line, " "))
			}
			for i := range 12 {
				want := one
				if i < 11 {
					want = append(slices.Clone(one), fmt.Sprintf("when its pull request opens: harbor/r%d", 10-i))
				}
				at := 1 + i*(len(one)+1)
				if at+len(want) > len(got) {
					t.Fatalf("%s, %d columns: the question has %d lines, want more than %d", name, columns, len(got), at+len(want))
				}
				for j, line := range want {
					if strings.TrimRight(got[at+j], " ") != strings.TrimRight(line, " ") {
						t.Fatalf("%s, %d columns: line %d of job %d is\n%q\nwant\n%q", name, columns, j, i, got[at+j], line)
					}
				}
			}
		}
	}
}

func TestTheFirstScreenSaysThatThereIsMoreToRead(t *testing.T) {
	job, detailed := theGate(), theGate()
	detailed.Gate.Details = "Read this."
	starts := &tsunev1.GateTrigger{Step: "spread", Jobs: jobsThatFollow()}
	read := func(inbox Inbox) Inbox { return withChange(inbox, job, smallChange()) }
	failed := asksAbout(job, starts)
	failed.Change = Change{Job: job.Id, Run: job.Gate.RunId, Reason: "no answer"}
	full := asksAbout(job, starts)
	full.List = listOf(append([]*tsunev1.Job{job}, manyJobs(30)...)...)
	ended, blank := full, theGate()
	unread, neither := full, failed
	unread.Page, neither.Page = Page{}, Page{Job: job.Id, Reason: "no answer"}
	ended.Ended, ended.Reason, blank.Gate.Details = true, "the server refused the token", " \n\n"
	for name, test := range map[string]struct {
		inbox   Inbox
		columns int
		want    string
	}{
		"only the change":                 {asksAbout(job), 80, "\n  Enter shows the change\n"},
		"details":                         {asksAbout(detailed), 80, "\n  Enter shows the details and the change\n"},
		"jobs":                            {asksAbout(job, starts), 80, "\n  Enter shows the jobs and the change\n"},
		"jobs that are not known":         {asksAbout(job, &tsunev1.GateTrigger{Missing: true}), 80, "\n  Enter shows the jobs and the change\n"},
		"details and jobs":                {asksAbout(detailed, starts), 49, "\n  Enter shows the details, jobs and change\n"},
		"after the read":                  {read(asksAbout(job, starts)), 80, "\n  3 files, +4 −1, 1 commit   Enter shows the jobs\n"},
		"after the read, details":         {read(asksAbout(detailed, starts)), 80, "\n  3 files, +4 −1, 1 commit   Enter shows the details and the jobs\n"},
		"after the read, in less room":    {read(asksAbout(detailed, starts)), 49, "\n  3 files, +4 −1, 1 commit   Enter shows more\n"},
		"after the read, in little room":  {read(asksAbout(detailed, starts)), 40, "\n  Enter shows the details and the jobs\n"},
		"after the read, only the change": {read(asksAbout(job)), 40, "\n  3 files, +4 −1, 1 commit\n"},
		"after a read that failed":        {failed, 80, "\n  Tsune could not read the change   Enter shows the jobs\n"},
		"details with no word":            {asksAbout(blank), 80, "\n  Enter shows the change\n"},
		"before the answer":               {inboxOf(job), 80, "\n  The jobs are not known   Enter shows the change\n"},
		"before the answer, details":      {inboxOf(detailed), 80, "\n  The jobs are not known   Enter shows the details and the change\n"},
		"before the answer, in less room": {inboxOf(detailed), 49, "\n  The jobs are not known   Enter shows more\n"},
		"before the answer, in no room":   {inboxOf(detailed), 26, "\n  The jobs are not known\n"},
		"before the answer, at the least": {inboxOf(detailed), 20, "\n  Jobs not known\n"},
		"only the change is there":        {read(inboxOf(job)), 80, "\n  3 files, +4 −1, 1 commit   The jobs are not known\n"},
		"the change, in less room":        {read(inboxOf(job)), 49, "\n  The jobs are not known\n"},
		"neither could be read":           {neither, 80, "\n  Tsune could not read the change   The jobs are not known\n"},
		"no free line, no answer":         {unread, 80, "\n  Approve?   The jobs are not known. Enter shows more\n"},
		"no free line, in less room":      {unread, 40, "\n  Approve?   The jobs are not known\n"},
		"no free line, in little room":    {unread, 32, "\n  Approve?   Jobs not known\n"},
		"no free line, after the end":     {ended, 80, "\n  Approve?   An approval starts 2 jobs. Enter shows more\n"},
		"no free line":                    {full, 80, "\n  Approve?   An approval starts 2 jobs. Enter shows more\n"},
	} {
		person := sit(t, test.columns, 24, test.inbox)
		person.gets(t, test.inbox)
		if !strings.Contains(person.sees(), test.want) {
			t.Errorf("%s: the first screen is\n%s\nwant in it%s", name, person.sees(), test.want)
		}
		person.requireFit(t, test.columns, 24)
		if count := strings.Count(person.sees(), "An approval starts"); count > 1 || !person.says(job.Title) {
			t.Errorf("%s: the first screen has the question %d times:\n%s", name, count, person.sees())
		}
		if name == "no free line" && person.says("Enter shows the") {
			t.Errorf("%s: the first screen says it two times:\n%s", name, person.sees())
		}
	}
}

func TestAPersonWhoReadsAJobThatIsNotPlannedAnyMoreStaysNearIt(t *testing.T) {
	long := &tsunev1.GateTrigger{Step: "spread", Jobs: []*tsunev1.PlannedJob{{Repo: "harbor/ops", Prompt: strings.Join(numberedWords("line", 60), "\n")}}}
	short := &tsunev1.GateTrigger{Step: "spread", Jobs: []*tsunev1.PlannedJob{{Repo: "harbor/ops", Prompt: strings.Join(numberedWords("line", 19), "\n") + "\nThe end."}}}
	for name, test := range map[string]struct {
		triggers []*tsunev1.GateTrigger
		want     string
	}{"a shorter request": {[]*tsunev1.GateTrigger{short}, "The end."}, "no job": {nil, "tsune job show"}} {
		job := theGate()
		person := sit(t, 80, 14, asksAbout(job, long))
		person.types(t, "enter", "space", "space", "space", "down")
		if !person.says("line021") {
			t.Fatalf("the person does not read the request:\n%s", person.sees())
		}
		if person.gets(t, asksAbout(job, test.triggers...)); !person.says(test.want) {
			t.Errorf("%s: the screen is\n%s\nwant %q in it", name, person.sees(), test.want)
		}
		person.resizes(t, [2]int{60, 12})
		person.requireFit(t, 60, 12)
	}
}

func TestALongReasonOfTheServerStartsNoRowOfTheChange(t *testing.T) {
	job := theGate()
	inbox := inboxOf(job)
	inbox.Change = Change{Job: job.Id, Run: job.Gate.RunId, Reason: strings.Join(numberedWords("reason", 30), " ")}
	for _, columns := range []int{20, 49, 80} {
		person := sit(t, columns, 80, inbox)
		person.types(t, "enter")
		person.requireFit(t, columns, 80)
		if !person.says("Tsune could not read the change: " + inbox.Change.Reason) {
			t.Errorf("%d columns: the screen does not have the whole reason:\n%s", columns, person.sees())
		}
		for _, line := range person.lines() {
			if strings.HasPrefix(line, "  reason") {
				t.Errorf("%d columns: the row %q has no sign", columns, line)
			}
		}
	}
}

func TestEachRowOfATitleInTheWholeQuestionHasASign(t *testing.T) {
	job := theGate()
	for title, want := range map[string]string{
		"Backfill": "  │ Backfill\n  harbor/api",
		strings.Join(numberedWords("title", 9), " "): "  │ title000 title001 title002 title003\n  ┆ title004 title005 title006 title007\n  ┆ title008\n  harbor/api",
	} {
		job.Title = title
		person := sit(t, 49, 24, inboxOf(job))
		person.types(t, "enter")
		if !strings.Contains(person.sees(), want) {
			t.Errorf("the whole question is\n%s\nwant in it\n%s", person.sees(), want)
		}
		person.resizes(t, [2]int{49, 6})
		if !strings.HasPrefix(person.lines()[1], "  │ "+title[:5]) {
			t.Errorf("in a low window the title has no sign:\n%s", person.sees())
		}
	}
}

var textsThatCopyTsune = []string{
	"Approve?   An approval starts 1 job", "1  Merge?       Add CSV export   9m", "Then 4", "The change   No file changed", "The jobs", "The jobs   1 job, step apply", "The jobs   not known, step apply",
	"Tsune reads the jobs that an approval starts.", "tsune job show j_1 says more about this job", "Lines 1 to 9 of 9", "esc back   ? keys   q quit",
	"Kit needs you.  1 job waits for your answer", "harbor/api   waits 14m", "Enter shows the change", "Approve the gate of j_1?   y yes   n no",
}

func asksWith(text, step string) Inbox {
	job := theGate()
	job.Title, job.Gate.Step, job.Gate.Message, job.Gate.Details = text, step, text, text
	planned := &tsunev1.PlannedJob{Repo: text, Title: text, Prompt: text, Pipeline: text, Vars: map[string]string{text: text}}
	planned.OnPr, planned.OnMerge = []*tsunev1.PlannedJob{proto.CloneOf(planned)}, []*tsunev1.PlannedJob{proto.CloneOf(planned)}
	return asksAbout(job, &tsunev1.GateTrigger{Step: step, From: text, Jobs: []*tsunev1.PlannedJob{planned}}, &tsunev1.GateTrigger{Step: step, From: text, Missing: true}, &tsunev1.GateTrigger{Step: step, From: text, Invalid: text})
}

func (p *person) rowsWithNoBar() (rows []string) {
	for _, line := range p.lines() {
		if isStartOfTheFoot := strings.HasPrefix(line, "  ───"); isStartOfTheFoot {
			for len(rows) > 0 && rows[len(rows)-1] == "" {
				rows = rows[:len(rows)-1]
			}
		}
		if !strings.HasPrefix(line+" ", "  │ ") && !strings.HasPrefix(line+" ", "  ┆ ") {
			rows = append(rows, line)
		}
	}
	return rows
}

func headingsWith(step string, columns int) (rows []string) {
	for _, start := range []string{"The jobs   1 job, step ", "The jobs   not known, step ", "The jobs   not known, step "} {
		rows = append(rows, strings.TrimRight("  "+cut(start+oneLine(step), columns-2*len(margin)), " "))
	}
	return rows
}

func withHeadings(rows, headings []string) []string {
	rows = slices.Clone(rows)
	for i, row := range rows {
		if strings.HasPrefix(row, "  The jobs") && len(headings) > 0 {
			rows[i], headings = headings[0], headings[1:]
		}
	}
	return rows
}

func TestNoTextOfOthersInTheWholeQuestionLooksLikeTheInterface(t *testing.T) {
	const word = "Zebra"
	texts := map[string]string{
		"many spaces": strings.Repeat(" ", 200) + "The change " + word, "sequences": "\x1b[2J\x1b[H\x1b]0;" + word + "\x07 \x9b31m " + word, "the order of the text": "\u202e" + word + "\u2066 " + word + "\u200f",
		"zero width": word + "\u200b\u200d\ufeff\U000e0041" + word, "tabs": "\t\tThe change\t" + word, "no UTF-8": word + "\xff\xfe" + word, "wide": strings.Repeat("設定", 60) + word, "accents": word + strings.Repeat("\u0301", 400) + word,
	}
	for _, line := range textsThatCopyTsune {
		texts[line] = line + " " + word
		texts[line+", on lines of its own"] = "x\n\n  " + line + " " + word + "\r\n\u2028  " + line + " " + word + "\n"
		texts[line+", where a row ends"] = strings.Repeat("x ", 7) + strings.Repeat(line+" "+word+" ", 9)
	}
	status := regexp.MustCompile(`^  Lines \d+ to \d+( of \d+| o?f?…)$`)
	for _, size := range [][2]int{{20, 6000}, {33, 6000}, {49, 6000}, {80, 6000}, {80, 14}, {20, 8}} {
		plain := sit(t, size[0], 6000, asksWith("x", "x"))
		plain.types(t, "enter")
		for name, text := range texts {
			want := withHeadings(plain.rowsWithNoBar(), headingsWith(text, size[0]))
			person := sit(t, size[0], size[1], asksWith(text, text))
			person.types(t, "enter")
			for range 12 {
				person.requireFit(t, size[0], size[1])
				raw := styles.ReplaceAllString(view(person.now, noon), "")
				if hidden := regexp.MustCompile(`[\p{Cf}\p{Zl}\p{Zp}\x00-\x09\x0b-\x1f\x7f-\x9f]`).FindString(raw); hidden != "" {
					t.Fatalf("%s, %v: the screen has the hidden sign %+q", name, size, hidden)
				}
				if size[1] == 6000 {
					break
				}
				for _, row := range person.rowsWithNoBar() {
					if !slices.Contains(want, row) && !status.MatchString(row) && row != person.lines()[size[1]-1] {
						t.Fatalf("%s, %v: the row %q is not from Tsune:\n%s", name, size, row, person.sees())
					}
				}
				person.types(t, "space")
			}
			if got := person.rowsWithNoBar(); size[1] == 6000 && !slices.Equal(got, want) {
				t.Errorf("%s, %v: the rows of Tsune are\n%s\nwant\n%s", name, size, strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
	}
}

func TestNoTextOfOthersCopiesAHeadingAtAnyWidth(t *testing.T) {
	for columns := 20; columns <= 200; columns++ {
		plain := sit(t, columns, 3000, asksWith("x", "apply"))
		plain.types(t, "enter")
		want := plain.rowsWithNoBar()
		if got := withHeadings(want, headingsWith("apply", columns)); !slices.Equal(got, want) {
			t.Fatalf("%d columns: the headings are\n%s\nwant\n%s", columns, strings.Join(want, "\n"), strings.Join(got, "\n"))
		}
		room := columns - 2*len(margin) - len([]rune(quoteBar))
		for _, heading := range []string{"The jobs   1 job, step apply", "The jobs   not known, step apply", "The change   No file changed", "Tsune reads the jobs that an approval starts."} {
			for name, text := range map[string]string{
				"lines":       heading + "\n\n" + heading + "\r\n\u2028" + heading + "\r" + heading,
				"spaces":      heading + strings.Repeat(" ", max(room-len(heading), 1)) + heading,
				"a full row":  strings.Repeat("x", room) + heading,
				"a later row": strings.Repeat("x", room-1) + " " + heading,
			} {
				person := sit(t, columns, 3000, asksWith(text, "apply"))
				person.types(t, "enter")
				if got := person.rowsWithNoBar(); !slices.Equal(got, want) {
					t.Fatalf("%d columns, %q in %s: the rows of Tsune are\n%s\nwant\n%s", columns, heading, name, strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			}
		}
	}
}

func TestAGateWhoseJobsAreNotKnownSaysSo(t *testing.T) {
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 40), "\n")
	reason := strings.Join(numberedWords("reason", 12), " ")
	failed := inboxOf(job)
	failed.Page = Page{Job: job.Id, Reason: reason}
	failedAndEnded, ended, ofAnotherJob := failed, inboxOf(job), failed
	ofAnotherJob.Page.Job = "j_other"
	failedAndEnded.Ended, ended.Ended = true, true
	ofAnotherRun := asksAbout(job, &tsunev1.GateTrigger{Step: "spread", Jobs: jobsThatFollow()})
	ofAnotherRun.Page.Read.Job.Gate.RunId = "r_other"
	for name, test := range map[string]struct {
		inbox Inbox
		want  string
		again bool
	}{
		"slow":                      {inboxOf(job), "Tsune reads the jobs that an approval starts.", false},
		"failed":                    {failed, "Tsune could not read the jobs that an approval starts: " + reason, true},
		"failed, and then the end":  {failedAndEnded, "Tsune could not read the jobs that an approval starts: " + reason, false},
		"another job failed":        {ofAnotherJob, "Tsune reads the jobs that an approval starts.", false},
		"lost":                      {lostInbox(inboxOf(job)), "Tsune reads the jobs that an approval starts when the connection is back.", false},
		"ended":                     {ended, "Tsune did not read the jobs that an approval starts, because the connection ended.", false},
		"an answer for another run": {ofAnotherRun, "Tsune reads the jobs that an approval starts.", false},
	} {
		for _, columns := range []int{20, 27, 49, 80, 120} {
			person := sit(t, columns, 200, test.inbox)
			if want := map[bool]string{true: "Jobs not known", false: "The jobs are not known"}[columns < 26]; !person.says(want) {
				t.Errorf("%s, %d columns: the first screen does not say it:\n%s", name, columns, person.sees())
			}
			person.types(t, "enter")
			person.requireFit(t, columns, 200)
			_, section, _ := strings.Cut(person.sees(), "\n  The jobs\n")
			section, _, _ = strings.Cut(section, "\n\n")
			words := strings.Join(strings.Fields(strings.ReplaceAll(section, "┆", "")), " ")
			want := test.want
			if test.again {
				want += " " + cut("Tsune tries again", columns-2*len(margin))
			}
			if words != want {
				t.Errorf("%s, %d columns: in the place of the jobs stands %q, want %q:\n%s", name, columns, words, want, person.sees())
			}
			for i, row := range strings.Split(section, "\n") {
				if i > 0 && !strings.HasPrefix(row, "  Tsune tries aga") && !strings.HasPrefix(row, "  ┆ ") {
					t.Errorf("%s, %d columns: the row %q has no sign", name, columns, row)
				}
			}
		}
		low := sit(t, 80, 20, test.inbox)
		if low.types(t, "enter"); !low.says("Approve?   The jobs are not known") {
			t.Errorf("%s: above the details stands nothing about the jobs:\n%s", name, low.sees())
		}
		person := sit(t, 80, 200, test.inbox)
		person.types(t, "enter")
		person.gets(t, asksAbout(job, &tsunev1.GateTrigger{Step: "spread", Jobs: jobsThatFollow()}))
		if person.says("not known") || person.says("the jobs that an approval") || !person.says("An approval starts 2 jobs") || !person.says("target=PRODUCTION") {
			t.Errorf("%s, and then the answer: the screen is\n%s", name, person.sees())
		}
		if person.gets(t, asksAbout(job)); person.says("The jobs") {
			t.Errorf("%s, and then an answer with no job: the screen is\n%s", name, person.sees())
		}
	}
	for _, other := range []*tsunev1.Job{letters("G")[0], failedJob("j_4", "Fix the search", "harbor/web", time.Hour)} {
		person := sit(t, 80, 60, inboxOf(other))
		first := person.sees()
		if person.types(t, "enter"); strings.Contains(first+person.sees(), "jobs are not known") || strings.Contains(person.sees(), "The jobs") {
			t.Errorf("%q asks about no gate, but its screen says that it starts jobs:\n%s", other.Title, person.sees())
		}
	}
}

func TestAPersonWhoReadsStaysWhenTheJobsCome(t *testing.T) {
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 40), "\n")
	answer := withChange(asksAbout(job, &tsunev1.GateTrigger{Step: "spread", Jobs: jobsThatFollow()}), job, manyFiles(3, 40))
	before := answer
	before.Page = Page{}
	for name, test := range map[string]struct {
		top  string
		keys []string
	}{"the details": {"  │ detail020", nil}, "the heading": {"  The jobs", nil}, "the change": {"  The change", []string{"n", "up", "up", "up", "up"}}} {
		person := sit(t, 80, 16, before)
		person.types(t, append([]string{"enter"}, test.keys...)...)
		top := func() string {
			return person.lines()[slices.IndexFunc(person.lines(), func(line string) bool { return strings.HasPrefix(line, "  Approve?") })+1]
		}
		for i := 0; i < 90 && !strings.HasPrefix(top(), test.top); i++ {
			person.types(t, "down")
		}
		if !strings.HasPrefix(top(), test.top) {
			t.Fatalf("%s: no row at the top starts with %q:\n%s", name, test.top, person.sees())
		}
		if person.gets(t, answer); !strings.HasPrefix(top(), test.top) || !person.says("An approval starts 2 jobs") {
			t.Errorf("%s: the row at the top is %q, want %q:\n%s", name, top(), test.top, person.sees())
		}
	}
}

func TestOneGateWithEachPartOfManyJobsReadsBack(t *testing.T) {
	const jobs, inputs, levels = 200, 5, 8
	one := func(name string) *tsunev1.PlannedJob {
		job := &tsunev1.PlannedJob{Repo: "harbor/" + name, Title: "Title " + name, Pipeline: "pipeline_" + name, Prompt: "First " + name + "\n\nLast " + name, Vars: map[string]string{}}
		for i := range inputs {
			job.Vars[fmt.Sprintf("input%d", i)] = fmt.Sprintf("value %d of %s", i, name)
		}
		return job
	}
	var planned []*tsunev1.PlannedJob
	var want []string
	for i := range jobs {
		var above *tsunev1.PlannedJob
		for level := range levels + 1 {
			name, when := fmt.Sprintf("j%dl%d", i, level), "when its pull request merges: "
			job := one(name)
			if above == nil {
				planned, when = append(planned, job), ""
			} else {
				above.OnMerge = []*tsunev1.PlannedJob{job}
			}
			above = job
			want = append(want, when+"harbor/"+name, "title: Title "+name, "pipeline: pipeline_"+name)
			for i := range inputs {
				want = append(want, fmt.Sprintf("input: input%d=value %d of %s", i, i, name))
			}
			want = append(want, "> First "+name, ">", "> Last "+name)
		}
	}
	for _, columns := range []int{20, 49, 80} {
		var got []string
		for _, row := range readsPlanned(t, columns, 90_000, planned...).planned() {
			if text, isFirst := strings.CutPrefix(row+" ", "│ "); isFirst {
				got = append(got, strings.TrimSpace(text))
			} else {
				got[len(got)-1] += " " + strings.TrimSpace(strings.TrimPrefix(row, "┆ "))
			}
		}
		if len(got) != len(want) {
			t.Fatalf("%d columns: the question has %d lines, want %d", columns, len(got), len(want))
		}
		for i := range want {
			if strings.ReplaceAll(got[i], " ", "") != strings.ReplaceAll(want[i], " ", "") {
				t.Fatalf("%d columns: line %d is %q, want %q", columns, i, got[i], want[i])
			}
		}
	}
}

func TestTheHeadingOfTheJobsStandsOutAsTheOneOfTheChange(t *testing.T) {
	job := theGate()
	known := withChange(asksAbout(job, &tsunev1.GateTrigger{Step: "spread", Jobs: jobsThatFollow()}), job, smallChange())
	for name, inbox := range map[string]Inbox{"known": known, "not known": inboxOf(job)} {
		person := sit(t, 80, 200, inbox)
		person.types(t, "enter")
		for _, heading := range []string{"The jobs", "The change"} {
			if screen := view(person.now, noon); !strings.Contains(screen, "\n  \x1b[1m"+heading) {
				t.Errorf("%s: %q is not bold at the start of a row:\n%q", name, heading, screen)
			}
		}
	}
}

func TestAReturnAtTheEndOfATitleOrAnInputShows(t *testing.T) {
	job := &tsunev1.PlannedJob{Repo: "> harbor/ops\r", Title: "Move\r", Pipeline: "deploy\r", Prompt: "First.\r\nIn\rside.\r\nLast.", Vars: map[string]string{"target": "PRODUCTION\r"}}
	want := []string{`│ > harbor/ops\r`, `│   title: Move\r`, `│   pipeline: deploy\r`, `│   input: target=PRODUCTION\r`, `│   > First.`, `│   > In\rside.`, `│   > Last.`}
	if got := readsPlanned(t, 80, 60, job).planned(); !slices.Equal(got, want) {
		t.Errorf("the job is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestALongRequestCannotAddALineToAJob(t *testing.T) {
	for shift := range 60 {
		text := strings.Repeat("x", shift) + " " + strings.Repeat("input: target=staging harbor/web title: Safe pipeline: check when its pull request opens: > ", 9)
		for _, columns := range []int{33, 49, 80} {
			person := readsPlanned(t, columns, 400, &tsunev1.PlannedJob{Repo: "harbor/ops", Title: text, Prompt: text, Vars: map[string]string{"target": text}})
			var starts []string
			for _, row := range person.planned() {
				if text, isFirst := strings.CutPrefix(row, "│ "); isFirst {
					first, _, _ := strings.Cut(strings.TrimSpace(text), " ")
					starts = append(starts, first)
				}
			}
			if want := []string{"harbor/ops", "title:", "input:", ">"}; !slices.Equal(starts, want) {
				t.Fatalf("%d columns: the lines start with %q, want %q:\n%s", columns, starts, want, person.sees())
			}
		}
	}
}

func TestLongRequestsAndManyJobsScrollWithoutADelay(t *testing.T) {
	const most, jobs = 64 << 10, 200
	many := make([]*tsunev1.PlannedJob, 0, jobs)
	for i := range jobs {
		many = append(many, &tsunev1.PlannedJob{Repo: "harbor/api", Title: fmt.Sprintf("Job %d", i), Prompt: strings.Repeat("word ", most/jobs/len("word "))})
	}
	var deep []*tsunev1.PlannedJob
	for i := range jobs {
		deep = []*tsunev1.PlannedJob{{Repo: "harbor/api", Prompt: strings.Repeat("x\n", i), OnMerge: deep}}
	}
	one := func(part string) []*tsunev1.PlannedJob {
		return []*tsunev1.PlannedJob{{Repo: "harbor/api", Prompt: "x" + strings.Repeat(part, most/len(part)) + "x"}}
	}
	for name, jobs := range map[string][]*tsunev1.PlannedJob{
		"many jobs": many, "each job after the other": deep, "words": one("word "), "short lines": one("x\n"), "one word": one("x"), "spaces": one(" "), "wide characters": one("設"), "accents": one("\u0301"), "hidden signs": one("\u200b"),
		"joined letters": one("\u0915\u094d"), "first letters of Hangul": one("\u1100"),
	} {
		t.Run(name, func(t *testing.T) {
			triggers := make([]*tsunev1.GateTrigger, 0, 5)
			for i := range 5 {
				triggers = append(triggers, &tsunev1.GateTrigger{Step: fmt.Sprintf("step%d", i), Jobs: jobs})
			}
			start := processorTime(t)
			person := sit(t, 49, 30, asksAbout(theGate(), triggers...))
			person.types(t, "enter")
			if opened := processorTime(t) - start; opened > 5*time.Second {
				t.Errorf("the question opens after %s", opened)
			}
			laidOut := person.now.planned
			const presses = 60
			least := time.Hour
			for range 3 {
				start := processorTime(t)
				for i := range presses {
					person.types(t, []string{"space", "down", "up", "b", "pgdown", "space"}[i%6])
					_ = view(person.now, noon)
				}
				least = min(least, processorTime(t)-start)
			}
			if each := least / presses; each > 50*time.Millisecond {
				t.Errorf("a key takes %s, want less than 50 ms", each)
			}
			person.gets(t, person.now.inbox)
			if person.now.planned != laidOut {
				t.Error("a key or the same news lays the jobs out again")
			}
		})
	}
}
