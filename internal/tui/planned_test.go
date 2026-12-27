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
  │ Starts: after an approval, step spread starts 2 jobs
  │   harbor/ops
  │     title: Move the reports
  │     pipeline: deploy
  │     input: dry_run=false
  │     input: target=PRODUCTION
  │     > Move the reports to the new bucket.
  │     >
  │     >   Then delete the old bucket, also the reports of the last year
  ┆     that nobody read.
  │     when its pull request opens: harbor/docs
  │       > Describe the bucket.
  │       > Name its owner.
  │     when its pull request merges: harbor/infra
  │       title: Close it
  │       > Take away the rights.
  │       when its pull request merges: harbor/last
  │         > Drop the table.
  │   harbor/web
  │     > Show the new reports.

  tsune job show`
	if !strings.Contains(person.sees(), want) {
		t.Errorf("the whole question is\n%s\nwant in it%s", person.sees(), want)
	}
}

func TestAFileThatStartsNoJobSaysWhyInFull(t *testing.T) {
	why := strings.Join(numberedWords("why", 900), " ")
	person := sit(t, 80, 300, asksAbout(theGate(), &tsunev1.GateTrigger{Step: "later", From: "later.json", Missing: true}, &tsunev1.GateTrigger{Step: "broken", From: "broken.json", Invalid: why}))
	person.types(t, "enter")
	for _, want := range []string{"step later starts the jobs of later.json, but no step wrote this file yet", "step broken starts the jobs of broken.json, but this file is not valid now: " + why} {
		if !person.says(want) {
			t.Errorf("the whole question does not say %q:\n%s", want, person.sees())
		}
	}
}

func (p *person) planned() (rows []string) {
	lines := p.rawLines()
	first := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "  │ Starts: ") })
	if first < 0 {
		return nil
	}
	for _, line := range lines[first:] {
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
				at := 2 + i*(len(one)+1)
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
	ended.Ended, ended.Reason, blank.Gate.Details = true, "the server refused the token", " \n\n"
	for name, test := range map[string]struct {
		inbox   Inbox
		columns int
		want    string
	}{
		"only the change":                 {inboxOf(job), 80, "\n  Enter shows the change\n"},
		"details":                         {inboxOf(detailed), 80, "\n  Enter shows the details and the change\n"},
		"jobs":                            {asksAbout(job, starts), 80, "\n  Enter shows the jobs and the change\n"},
		"jobs that are not known":         {asksAbout(job, &tsunev1.GateTrigger{Missing: true}), 80, "\n  Enter shows the jobs and the change\n"},
		"details and jobs":                {asksAbout(detailed, starts), 49, "\n  Enter shows the details, jobs and change\n"},
		"after the read":                  {read(asksAbout(job, starts)), 80, "\n  3 files, +4 −1, 1 commit   Enter shows the jobs\n"},
		"after the read, details":         {read(asksAbout(detailed, starts)), 80, "\n  3 files, +4 −1, 1 commit   Enter shows the details and the jobs\n"},
		"after the read, in less room":    {read(asksAbout(detailed, starts)), 49, "\n  3 files, +4 −1, 1 commit   Enter shows more\n"},
		"after the read, in little room":  {read(asksAbout(detailed, starts)), 40, "\n  Enter shows the details and the jobs\n"},
		"after the read, only the change": {read(inboxOf(job)), 40, "\n  3 files, +4 −1, 1 commit\n"},
		"after a read that failed":        {failed, 80, "\n  Tsune could not read the change   Enter shows the jobs\n"},
		"no job in the answer":            {asksAbout(job), 80, "\n  Enter shows the change\n"},
		"details with no word":            {inboxOf(blank), 80, "\n  Enter shows the change\n"},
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

func TestNoTextOfOthersInTheWholeQuestionLooksLikeTheInterface(t *testing.T) {
	const word = "Zebra"
	fill := func(text string) (*tsunev1.Job, []*tsunev1.GateTrigger) {
		job := theGate()
		job.Title, job.Gate.Step, job.Gate.Message, job.Gate.Details = text, text, text, text
		planned := &tsunev1.PlannedJob{Repo: text, Title: text, Prompt: text, Pipeline: text, Vars: map[string]string{text: text}}
		planned.OnPr, planned.OnMerge = []*tsunev1.PlannedJob{proto.CloneOf(planned)}, []*tsunev1.PlannedJob{proto.CloneOf(planned)}
		return job, []*tsunev1.GateTrigger{{Step: text, From: text, Jobs: []*tsunev1.PlannedJob{planned}}, {Step: text, From: text, Missing: true}, {Step: text, From: text, Invalid: text}}
	}
	copies := []string{"Approve?   An approval starts 1 job", "1  Merge?       Add CSV export   9m", "Then 4", "The change   No file changed", "tsune job show j_1 says more about this job", "Lines 1 to 9 of 9", "esc back   ? keys   q quit",
		"Kit needs you.  1 job waits for your answer", "harbor/api   waits 14m", "Enter shows the change", "Approve the gate of j_1?   y yes   n no"}
	texts := map[string]string{
		"many spaces": strings.Repeat(" ", 200) + "The change " + word, "sequences": "\x1b[2J\x1b[H\x1b]0;" + word + "\x07 \x9b31m " + word, "the order of the text": "\u202e" + word + "\u2066 " + word + "\u200f",
		"zero width": word + "\u200b\u200d\ufeff\U000e0041" + word, "tabs": "\t\tThe change\t" + word, "no UTF-8": word + "\xff\xfe" + word, "wide": strings.Repeat("設定", 60) + word, "accents": word + strings.Repeat("\u0301", 400) + word,
	}
	for _, line := range copies {
		texts[line] = line + " " + word
		texts[line+", on lines of its own"] = "x\n\n  " + line + " " + word + "\r\n\u2028  " + line + " " + word + "\n"
		texts[line+", where a row ends"] = strings.Repeat("x ", 7) + strings.Repeat(line+" "+word+" ", 9)
	}
	own := func(person *person) (rows []string) {
		for _, line := range person.lines() {
			if !regexp.MustCompile(`^  [│┆]( |$)`).MatchString(line) && !strings.HasPrefix(line, "  Lines ") {
				rows = append(rows, line)
			}
		}
		return slices.CompactFunc(rows, func(one, other string) bool { return one == "" && other == "" })
	}
	plainJob, plainTriggers := fill("x")
	for _, size := range [][2]int{{20, 3000}, {33, 3000}, {49, 3000}, {80, 3000}, {80, 14}, {20, 8}} {
		plain := sit(t, size[0], size[1], asksAbout(plainJob, plainTriggers...))
		plain.types(t, "enter")
		for name, text := range texts {
			job, triggers := fill(text)
			person := sit(t, size[0], size[1], asksAbout(job, triggers...))
			person.types(t, "enter")
			for range 12 {
				person.requireFit(t, size[0], size[1])
				for _, line := range person.lines() {
					if before, _, found := strings.Cut(line, word); found && !strings.HasPrefix(line, "  │") && !strings.HasPrefix(line, "  ┆") {
						t.Fatalf("%s, %v: the row %q has no bar before %q:\n%s", name, size, line, before, person.sees())
					}
				}
				raw := styles.ReplaceAllString(view(person.now, noon), "")
				if hidden := regexp.MustCompile(`[\p{Cf}\p{Zl}\p{Zp}\x00-\x09\x0b-\x1f\x7f-\x9f]`).FindString(raw); hidden != "" {
					t.Fatalf("%s, %v: the screen has the hidden sign %+q", name, size, hidden)
				}
				if size[1] == 3000 {
					break
				}
				person.types(t, "space")
			}
			if got, want := own(person), own(plain); size[1] == 3000 && !slices.Equal(got, want) {
				t.Errorf("%s, %v: the rows of Tsune are\n%s\nwant\n%s", name, size, strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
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
			if want := []string{"Starts:", "harbor/ops", "title:", "input:", ">"}; !slices.Equal(starts, want) {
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
