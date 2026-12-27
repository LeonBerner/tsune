package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const (
	longError = "exit status 1: 2 of 418 tests failed\n--- FAIL: TestSearchKeepsTheOrder (0.31s)\n    search_test.go:88: the third hit is wrong\n" +
		"--- FAIL: TestTheSecondPage (0.02s)\n    page_test.go:41: got 0 hits, want 20\nmake: *** [test] Error 1, and this is the end"
	hold = "Left open: the check build failed after the judgment. https://forge.example/harbor/web/pull/212"
)

func pageOf(job *tsunev1.Job, steps string) *tsunev1.GetJobResponse {
	return &tsunev1.GetJobResponse{Job: proto.CloneOf(job), Progress: stepsOf(steps)}
}

func pageOfFailure(job *tsunev1.Job, why string) *tsunev1.GetJobResponse {
	page := pageOf(job, "checkout=4s implement=11m8s check=failed publish=skipped")
	page.Runs = []*tsunev1.Run{{FailedStep: "check", Steps: []*tsunev1.StepResult{{Name: "check", Error: why}}}}
	return page
}

func withPage(inbox Inbox, page *tsunev1.GetJobResponse) Inbox {
	inbox.Page = Page{Job: page.GetJob().GetId(), Read: page}
	return inbox
}

func firstOf(jobs []*tsunev1.Job, first int) []*tsunev1.Job {
	return append([]*tsunev1.Job{jobs[first]}, slices.Delete(slices.Clone(jobs), first, first+1)...)
}

func pagesOfAll() map[string]*tsunev1.GetJobResponse {
	jobs := fiveJobs()
	unjudged := pullJob("j_free", "Keep the basket", "harbor/web", time.Hour, 87, nil)
	judged := pullJob("j_auto", "Rename a table", "harbor/web", time.Hour, 88, &tsunev1.MergeGate{Reason: "One file, and tests cover it."})
	pages := map[string]*tsunev1.GetJobResponse{
		"a gate": pageOf(jobs[0], "checkout=4s plan=6m2s check=1m12s approve=waits apply=to-come"), "a pull request": pageOf(jobs[1], "checkout=4s merge=held"),
		"a held push": pageOf(jobs[2], "checkout=4s publish=failed"), "a failure": pageOfFailure(jobs[3], longError), "a budget": pageOfFailure(jobs[4], longError),
		"a failure with a short error": pageOfFailure(jobs[3], "it broke"), "no merge gate": pageOf(unjudged, fourteenSteps), "a judged one that Tsune left open": pageOf(judged, ""),
	}
	pages["a gate"].Job.Gate.Triggers = []*tsunev1.GateTrigger{{Step: "apply", Jobs: []*tsunev1.PlannedJob{{Repo: "harbor/ops", Title: "Move"}}}}
	pages["a pull request"].Hold = "Left open: merge gate requires human review (medium risk): " + strings.TrimSuffix(jobs[1].MergeGate.Reason, ".") + ". https://forge.example/212"
	pages["no merge gate"].Hold, pages["a judged one that Tsune left open"].Hold = hold, hold
	return pages
}

func jobOf(page *tsunev1.GetJobResponse) *tsunev1.Job {
	job := proto.CloneOf(page.Job)
	if job.Gate != nil {
		job.Gate.Triggers = nil
	}
	return job
}

func TestTheScreenOfAFailureSaysWhereAndWhy(t *testing.T) {
	jobs := firstOf(fiveJobs(), 3)
	person := sit(t, 49, 24, inboxOf(jobs...))
	person.gets(t, withPage(inboxOf(jobs...), pageOfFailure(jobs[0], longError)))
	person.wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer

  Speed up search
  harbor/api   31m ago

  ━━━━━━━━━  ━━━━━━━━━  ╳╳╳╳╳╳╳╳╳  ┄┄┄┄┄┄┄┄┄
  checkout   implement  check      publish
  4s         11m 08s    failed     skipped

  Failed at check
  exit status 1: 2 of 418 tests failed ---
  FAIL: TestSearchKeepsTheOrder (0.31s)
  search_test.go:88: the third hit is wrong ---
  FAIL: TestTheSecondPage (0.02s)…

  Then 4
  1  Approve?     Backfill the region co…   14m
  2  Merge?       Add CSV export             9m
  3  Allow push?  Move uploads to the ne…    2m
  4  Over budget  Update dependencies        3h

  ─────────────────────────────────────────────

  1-4 open  s skip  enter read  ? keys  q quit`)
	person.types(t, "enter")
	for _, text := range []string{"Failed at check", "│ exit status 1: 2 of 418 tests failed", "│     page_test.go:41", "Error 1, and this is the"} {
		if !strings.Contains(person.sees(), text) {
			t.Errorf("the whole question does not say %q:\n%s", text, person.sees())
		}
	}
}

func TestTheScreenOfAGateWithStepsAnEndAndJobsThatStart(t *testing.T) {
	jobs := fiveJobs()
	jobs[0].Gate.TimeoutAt = timestamppb.New(noon.Add(46 * time.Minute))
	person := sit(t, 80, 24, inboxOf(jobs...))
	page := pageOf(jobs[0], "checkout=4s plan=6m2s check=1m12s approve=waits apply=to-come")
	page.Job.Gate.Triggers = []*tsunev1.GateTrigger{{Step: "apply", Jobs: []*tsunev1.PlannedJob{
		{Repo: "harbor/ops", Title: "Move the\nreports", Prompt: "Move them.", OnMerge: []*tsunev1.PlannedJob{{Repo: "harbor/docs", Title: "Describe it", Prompt: "Write."}}}, {Repo: "harbor/web", Title: "Show it", Prompt: "Show them."},
	}}}
	person.gets(t, withPage(inboxOf(jobs...), page))
	person.wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer            http://127.0.0.1:4711

  Backfill the region column
  harbor/api   waits 14m   times out in 46m

  ━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ═════════════  ┄┄┄┄┄┄┄┄┄┄┄┄┄
  checkout       plan           check          approve        apply
  4s             6m 02s         1m 12s         waits          to come

  Approve?   An approval starts 2 jobs
  Changes the orders table. Read the migration before it runs.
  Enter shows the jobs and the change

  Then 4
  1  Merge?       Add CSV export                                            9m
  2  Allow push?  Move uploads to the new bucket                            2m
  3  Failed       Speed up search                                          31m
  4  Over budget  Update dependencies                                       3h



  ────────────────────────────────────────────────────────────────────────────

  1-4 open   s skip   enter the whole question   ? keys   q quit`)
	person.types(t, "enter")
	if want := `
  │ Starts: after an approval, step apply starts 2 jobs
  │   harbor/ops
  │     title: Move the\nreports
  │     > Move them.
  │     when its pull request merges: harbor/docs
  │       title: Describe it
  │       > Write.
  │   harbor/web
  │     title: Show it
  │     > Show them.
`; !strings.Contains(person.sees(), want) {
		t.Errorf("the whole question is\n%s\nwant in it%s", person.sees(), want)
	}
	person.at = noon.Add(time.Hour)
	if !person.says("times out now") {
		t.Errorf("after the end of the time the screen is\n%s", person.sees())
	}
}

func TestAHoldSaysWhyThePullRequestWaits(t *testing.T) {
	for name, says := range map[string]bool{"no merge gate": true, "a judged one that Tsune left open": true, "a pull request": false} {
		page := pagesOfAll()[name]
		for _, key := range []string{"esc", "enter"} {
			person := sit(t, 80, 30, withPage(inboxOf(jobOf(page)), page))
			person.types(t, key)
			if person.says("Left open") != says || says && !person.says(page.Hold) || person.says("No merge gate judged it") || !person.says(page.Job.MergeGate.GetReason()) {
				t.Errorf("%s, %s: the screen is\n%s", name, key, person.sees())
			}
		}
	}
}

func headOfTheJob(person *person) []string {
	lines := person.lines()
	for i, line := range lines {
		word, _, _ := strings.Cut(strings.TrimPrefix(line, "  "), "   ")
		if word == "Merge?" || word == "Approve?" || word == "Allow push?" || word == "Over budget" || strings.HasPrefix(word, "Failed") {
			return append(slices.Clone(lines[:max(i-stepLines-1, 0)]), fmt.Sprintf("the word is on line %d", i))
		}
	}
	return lines
}

func TestTheAnswerOfTheServerMovesNoHeadAndRenumbersNoJob(t *testing.T) {
	for name, page := range pagesOfAll() {
		for _, others := range []int{0, 4, 7} {
			list := inboxOf(append([]*tsunev1.Job{jobOf(page)}, manyJobs(others)...)...)
			for _, columns := range []int{20, 49, 80} {
				for rows := 6; rows <= 40; rows++ {
					person := sit(t, columns, rows, list)
					head, numbered, kit := headOfTheJob(person), person.rows(), person.hasKitInTheHead()
					person.gets(t, withPage(list, page))
					person.requireFit(t, columns, rows)
					if after := headOfTheJob(person); !slices.Equal(after, head) || person.hasKitInTheHead() != kit {
						t.Fatalf("%s, %d others, %d by %d: the head was\n%s\nand it is\n%s\non the screen\n%s", name, others, columns, rows, strings.Join(head, "\n"), strings.Join(after, "\n"), person.sees())
					}
					after := person.rows()
					if short := min(len(after), len(numbered)); !slices.Equal(after[:short], numbered[:short]) {
						t.Fatalf("%s, %d by %d: the numbers were for %q, and now for %q", name, columns, rows, numbered, after)
					}
				}
			}
		}
	}
}

func (p *person) lineOf(title string) int {
	return slices.IndexFunc(p.lines(), func(line string) bool { return strings.HasPrefix(line, "  "+title) })
}

func TestTheTitleMovesAtMostOnceWhenTheAnswerAndMoreJobsCome(t *testing.T) {
	for name, page := range pagesOfAll() {
		for _, size := range [][2]int{{80, 24}, {80, 27}, {49, 30}, {120, 36}} {
			for others := range 10 {
				job := jobOf(page)
				start := []rune(job.Title)
				title := string(start[:min(len(start), 12)])
				all := append([]*tsunev1.Job{job}, manyJobs(others+4)...)
				person := sit(t, size[0], size[1], inboxOf(all[:others+1]...))
				at, moves := person.lineOf(title), 0
				for more := range 5 {
					person.gets(t, withPage(inboxOf(all[:others+1+more]...), page))
					person.requireFit(t, size[0], size[1])
					now := person.lineOf(title)
					if more == 0 && now != at {
						t.Errorf("%s, %d others, %v: the answer moves the title from line %d to %d", name, others, size, at, now)
					}
					if now != at {
						at, moves = now, moves+1
					}
				}
				if at < 0 || moves > 1 {
					t.Errorf("%s, %d others, %v: the title is on line %d after %d moves, want at most one:\n%s", name, others, size, at, moves, person.sees())
				}
			}
		}
	}
}

func TestAFailureKeepsItsReasonAndTheOtherJobsTheirRows(t *testing.T) {
	jobs := append(fiveJobs()[3:4], manyJobs(8)...)
	for rows := 7; rows <= 40; rows++ {
		person := sit(t, 80, rows, inboxOf(jobs...))
		if before := len(person.rows()); rows >= 24 && before != 8 {
			t.Errorf("80 by %d: before the answer the line has %d rows, want 8:\n%s", rows, before, person.sees())
		}
		person.gets(t, withPage(inboxOf(jobs...), pageOfFailure(jobs[0], longError)))
		if !person.says("Failed at check exit status 1") {
			t.Errorf("80 by %d: the screen does not say why the job failed:\n%s", rows, person.sees())
		}
	}
}

func TestALateAnswerForAnotherJobChangesNothing(t *testing.T) {
	jobs := letters("ABC")
	person := sit(t, 80, 24, inboxOf(jobs...))
	person.types(t, "s")
	before := person.sees()
	person.gets(t, withPage(inboxOf(jobs...), pageOf(jobs[0], "checkout=4s")))
	if person.sees() != before {
		t.Errorf("a late answer changes the screen to\n%s\nwant\n%s", person.sees(), before)
	}
	failed := inboxOf(jobs...)
	failed.Page = Page{Job: jobs[0].Id, Reason: "no answer"}
	if person.gets(t, failed); person.sees() != before {
		t.Errorf("a late error changes the screen to\n%s\nwant\n%s", person.sees(), before)
	}
	person.gets(t, withPage(inboxOf(jobs...), pageOf(jobs[1], "checkout=4s")))
	if !person.says("checkout") {
		t.Errorf("the answer for the open job is not there:\n%s", person.sees())
	}
	if person.types(t, "s"); person.says("checkout") {
		t.Errorf("the next job has the steps of the last one:\n%s", person.sees())
	}
}

func TestALateAnswerForAJobWithTheSameQuestionChangesNothing(t *testing.T) {
	first := fiveJobs()[3]
	second := proto.CloneOf(first)
	second.Id = "j_same"
	person := sit(t, 80, 24, inboxOf(first, second))
	person.types(t, "s")
	before := person.sees()
	if person.now.open.Id != second.Id {
		t.Fatalf("the open job is %s, want %s", person.now.open.Id, second.Id)
	}
	if person.gets(t, withPage(inboxOf(first, second), pageOfFailure(first, longError))); person.sees() != before {
		t.Errorf("a late answer changes the screen to\n%s\nwant\n%s", person.sees(), before)
	}
}

func TestTheStepsBelongToTheQuestionOnTheScreen(t *testing.T) {
	jobs := fiveJobs()
	asks := proto.CloneOf(jobs[0])
	asks.Gate.RunId, asks.Gate.Message = "r_2", "Read the second plan."
	old, next := pageOf(jobs[0], "plan=4s approve=waits second=to-come"), pageOf(asks, "plan=4s approve=approved second=waits")
	newList := append([]*tsunev1.Job{asks}, jobs[1:]...)

	person := sit(t, 80, 24, withPage(inboxOf(jobs...), old))
	person.gets(t, withPage(inboxOf(jobs...), next))
	person.gets(t, withPage(inboxOf(newList...), next))
	person.wantNotice(t, asksNew)
	if !person.says("plan approve second 4s waits to come") {
		t.Errorf("the steps go on under the old question:\n%s", person.sees())
	}
	person.types(t, "x")
	if !person.says("plan approve second 4s approved waits") || !person.says("Read the second plan.") {
		t.Errorf("after the key the steps of the new question are not there:\n%s", person.sees())
	}
	left := pageOf(asks, "plan=4s approve=approved second=works")
	left.Job.State, left.Job.Group = tsunev1.JobState_JOB_STATE_RUNNING, tsunev1.JobGroup_JOB_GROUP_WORKING
	person.gets(t, withPage(inboxOf(jobs[1:]...), left))
	person.wantNotice(t, answered)
	if person.says("works") {
		t.Errorf("the steps go on after the job left:\n%s", person.sees())
	}
}

func TestAFailedReadStandsInThePlaceOfTheSteps(t *testing.T) {
	jobs := firstOf(fiveJobs(), 3)
	failed := inboxOf(jobs...)
	failed.Page = Page{Job: jobs[0].Id, Reason: "the database does not answer. " + strings.Repeat("It tried again. ", 40)}
	for _, columns := range []int{49, 80, 120} {
		person := sit(t, columns, 30, inboxOf(jobs...))
		before := headOfTheJob(person)
		person.gets(t, failed)
		person.requireFit(t, columns, 30)
		if !person.says("Tsune could not read the steps: the database does not answer.") || !strings.Contains(person.sees(), "\n  Tsune tries again\n") || !person.says(cutMark) {
			t.Errorf("%d columns: the screen does not say that the read failed:\n%s", columns, person.sees())
		}
		if after := headOfTheJob(person); !slices.Equal(after, before) {
			t.Errorf("%d columns: the error moves the head:\n%s", columns, person.sees())
		}
	}

	page := pageOfFailure(jobs[0], "2 tests failed")
	person := sit(t, 80, 24, withPage(inboxOf(jobs...), page))
	failed.Page.Read = page
	person.gets(t, failed)
	if !person.says("could not read the steps") || !person.says("Failed at check 2 tests failed") {
		t.Errorf("a later read that failed takes the reason away, or it says nothing:\n%s", person.sees())
	}
	person.gets(t, lostInbox(failed))
	if person.says("could not read the steps") || !person.says("checkout implement check publish") {
		t.Errorf("a lost connection takes the old steps away:\n%s", person.sees())
	}
	failed.Page.Read, failed.Ended = nil, true
	person = sit(t, 80, 24, failed)
	if strings.Contains(person.sees(), "Tsune tries again") {
		t.Errorf("after the end the screen promises a new try:\n%s", person.sees())
	}
}

func TestTheTextOfAnAnswerCannotControlTheScreen(t *testing.T) {
	for name, text := range map[string]string{
		"sequences": "a\x1b[35;7mb\x1b]0;title\x07c\x1b[2J\x9b31md", "lines": "a\r\n  All done.  No job needs you\n\n\tb\v\fc\u2028d\u2029e",
		"wide characters": strings.Repeat("ファイル設定👩‍💻", 40), "accents": strings.Repeat("\u0301", 300), "hidden order": "a\u202eb\u2066c\u200bd\ufeff",
		"no UTF-8": "a\xffb\xfe\xc3", "a long word": strings.Repeat("word", 1<<11), "many lines": strings.Repeat("x\n", 1<<11), "nothing": "",
		"a row of the line": "x\n  1  Merge?       Another title   9m",
	} {
		for _, kind := range []string{"a gate", "a failure", "a judged one that Tsune left open"} {
			page := pagesOfAll()[kind]
			for _, step := range page.Progress {
				step.Name = text
			}
			if page.Hold != "" {
				page.Hold = text
			}
			if gate := page.Job.Gate; gate != nil {
				gate.Triggers = []*tsunev1.GateTrigger{{Step: text, From: text, Invalid: text}, {Step: text, Jobs: []*tsunev1.PlannedJob{{Repo: text, Title: text, OnPr: []*tsunev1.PlannedJob{{Repo: text}}}}}}
			}
			for _, run := range page.Runs {
				run.FailedStep, run.Steps = text, []*tsunev1.StepResult{{Name: text, Error: text}}
			}
			for _, size := range [][2]int{{80, 24}, {49, 30}, {20, 14}} {
				person := sit(t, size[0], size[1], withPage(inboxOf(append([]*tsunev1.Job{jobOf(page)}, letters("BC")...)...), page))
				for _, key := range []string{"x", "enter", "space"} {
					person.types(t, key)
					person.requireFit(t, size[0], size[1])
					raw := styles.ReplaceAllString(view(person.now, noon), "")
					if strings.ContainsAny(raw, "\x1b\x07\r\t\v\f\u202e\u2066\u200b\u2028\u2029") || strings.Contains(view(person.now, noon), "\x1b[35;7") || strings.Contains(raw, "\n  All done.") {
						t.Fatalf("%s, %s, %v: the text controls the screen:\n%q", kind, name, size, raw)
					}
				}
				if person.types(t, "esc"); size[1] >= 24 && len(person.rows()) != 2 {
					t.Fatalf("%s, %s, %v: the line has %q, want 2 rows:\n%s", kind, name, size, person.rows(), person.sees())
				}
			}
		}
	}
}
