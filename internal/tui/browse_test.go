package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func workingJob(id, title string, started time.Duration) *tsunev1.Job {
	return &tsunev1.Job{
		Id: id, Title: title, Repository: "harbor/api", State: tsunev1.JobState_JOB_STATE_RUNNING, Group: tsunev1.JobGroup_JOB_GROUP_WORKING,
		CreatedAt: since(started), UpdatedAt: since(0),
	}
}

func endedJob(id, title string, state tsunev1.JobState, ended time.Duration) *tsunev1.Job {
	return &tsunev1.Job{
		Id: id, Title: title, Repository: "harbor/web", State: state, Group: tsunev1.JobGroup_JOB_GROUP_ENDED,
		CreatedAt: since(ended + time.Hour), UpdatedAt: since(ended),
	}
}

func manyWorking(count int) (jobs []*tsunev1.Job) {
	for i := range count {
		jobs = append(jobs, workingJob(fmt.Sprintf("j_w%d", i), fmt.Sprintf("Work %02d", i), time.Hour))
	}
	return jobs
}

func withJobs(inbox Inbox, total int, jobs ...*tsunev1.Job) Inbox {
	inbox.Jobs = Jobs{List: &tsunev1.ListJobsResponse{Jobs: jobs, DoneTotal: new(int32(total))}, ReadAt: noon}
	return inbox
}

func browses(t *testing.T, columns, rows int, key string, jobs ...*tsunev1.Job) *person {
	t.Helper()
	inbox := inboxOf(fiveJobs()...)
	person := sit(t, columns, rows, inbox)
	person.types(t, key)
	person.gets(t, withJobs(inbox, 0, jobs...))
	return person
}

func jobsOfToday() []*tsunev1.Job {
	queued := workingJob("j_w2", "Move the docs", 2*time.Minute)
	queued.State = tsunev1.JobState_JOB_STATE_QUEUED
	merged := endedJob("j_e1", "Add a dark mode", tsunev1.JobState_JOB_STATE_DONE, 20*time.Minute)
	merged.PullRequest = &tsunev1.PullRequest{Number: 230, Url: "https://github.com/harbor/web/pull/230", State: tsunev1.PullRequestState_PULL_REQUEST_STATE_MERGED}
	return []*tsunev1.Job{
		fiveJobs()[0], workingJob("j_w1", "Speed up the build", 12*time.Minute), queued,
		merged, fiveJobs()[3], endedJob("j_e2", "Rename the bucket", tsunev1.JobState_JOB_STATE_CANCELLED, 2*time.Hour),
	}
}

func TestTheScreenOfTheWorkingJobs(t *testing.T) {
	browses(t, 80, 15, "w", jobsOfToday()...).wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer            http://127.0.0.1:4711

  Working 2
  1  Running      Speed up the build                                       12m
  2  Queued       Move the docs                                             2m







  ────────────────────────────────────────────────────────────────────────────

  1-2 open   e ended   esc back   ? keys   q quit`[1:])
}

func TestTheScreenOfTheEndedJobsSaysWhereTheRestIs(t *testing.T) {
	person := browses(t, 80, 15, "e", jobsOfToday()...)
	person.gets(t, withJobs(inboxOf(fiveJobs()...), 134, jobsOfToday()...))
	person.wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer            http://127.0.0.1:4711

  Ended 3 of 134
  1  Done         Add a dark mode                                          20m
  2  Failed       Speed up search                                          31m
  3  Cancelled    Rename the bucket                                         2h

  The newest 3 of 134 are here. For the rest: tsune job list --all




  ────────────────────────────────────────────────────────────────────────────

  1-3 open   w working   esc back   ? keys   q quit`[1:])
}

func TestAPersonOpensAJobOfAListAndComesBackToTheirPlace(t *testing.T) {
	jobs := jobsOfToday()
	person := browses(t, 80, 24, "w", append(jobs, manyWorking(30)...)...)
	person.now.inbox.Page = withSteps(jobs[1], works).Page
	withList := person.now.inbox
	person.types(t, "down", "down")
	place := person.sees()
	person.types(t, "esc")
	if person.open() != "Backfill the region column" {
		t.Fatalf("Esc does not go back to the open job of the inbox:\n%s", person.sees())
	}
	person.types(t, "s", "3")
	inbox := person.sees()
	person.types(t, "w", "e", "esc")
	if person.sees() != inbox {
		t.Errorf("the inbox is now\n%s\nwant\n%s", person.sees(), inbox)
	}
	if person.types(t, "w"); person.says("Work 01") {
		t.Errorf("an old list comes back as a new one:\n%s", person.sees())
	}
	person.gets(t, withList)
	person.types(t, "1", "enter")
	person.gets(t, withPage(person.now.inbox, withSteps(jobs[1], works).Page.Read))
	person.wantSays(t, "Speed up the build", "started 12m ago", "check", "works", "Running")
	person.types(t, "l")
	person.wantSays(t, "Output of check")
	person.types(t, "esc", "esc", "down", "down")
	if person.sees() != place {
		t.Errorf("the list is now\n%s\nwant\n%s", person.sees(), place)
	}
	person.types(t, "3", "esc")
	if person.sees() != place {
		t.Errorf("after a job in the middle the list is\n%s\nwant\n%s", person.sees(), place)
	}
}

func TestNewsNeverPutsAnotherJobOrQuestionInThePlaceOfTheOneThatAPersonOpened(t *testing.T) {
	person := readsChange(t, 80, 24, smallChange())
	person.types(t, "esc", "w")
	next := theGate()
	next.Gate.RunId, next.Gate.Message = "r_next", "Is the next run right?"
	person.gets(t, inboxOf(next))
	person.types(t, "esc")
	if person.wantSays(t, string(newQuestion)); person.says(next.Gate.Message) {
		t.Errorf("the new question stands there with the old change:\n%s", person.sees())
	}

	person = browses(t, 80, 24, "w", jobsOfToday()...)
	person.types(t, "1", "esc", "2")
	person.gets(t, withPage(person.now.inbox, pageOf(jobsOfToday()[1], works)))
	if person.wantSays(t, "Move the docs"); person.says("Speed up the build") {
		t.Errorf("a late page changes the open job:\n%s", person.sees())
	}

	jobs := manyWorking(40)
	person = browses(t, 80, 24, "w", jobs...)
	person.types(t, "down", "down", "down", "1")
	person.gets(t, withJobs(person.now.inbox, 0, jobs[5:]...))
	person.types(t, "2")
	person.wantSays(t, "Work 14", "started 1h ago")
}

func TestKitDoesNotComeBackWithAWayThroughAList(t *testing.T) {
	inbox := inboxOf(letters("A")...)
	person := sit(t, 80, 24, inbox)
	person.gets(t, inboxOf(append(letters("A"), manyJobs(30)...)...))
	person.gets(t, inbox)
	before := person.sees()
	if person.types(t, "w", "esc"); person.sees() != before {
		t.Errorf("after a list the screen is\n%s\nwant\n%s", person.sees(), before)
	}
}

func TestANarrowLastLineOfTheInboxStillNamesTheLists(t *testing.T) {
	job := theGate()
	job.PullRequest = readyPull().PullRequest
	inbox := withSteps(job, works)
	inbox.List = listOf(append([]*tsunev1.Job{job}, manyJobs(3)...)...)
	for columns, want := range map[int]string{
		80: "1-3 open  enter read  l output  o open  w works  e ended  ? keys  q quit",
		67: "1-3 open  enter read  l output  o open  w e lists  ? keys  q quit",
		66: "1-3 open  s skip  enter read  l output  o open  ? keys  q quit",
	} {
		lines := sit(t, columns, 24, inbox).lines()
		if got := strings.TrimSpace(lines[len(lines)-1]); got != want {
			t.Errorf("%d columns: the last line is %q, want %q", columns, got, want)
		}
	}
}

func TestAnEndedJobSaysHowItEnded(t *testing.T) {
	jobs := jobsOfToday()
	jobs[5].Gate = &tsunev1.Gate{Step: "approve", Decision: tsunev1.GateDecision_GATE_DECISION_DENIED, DecidedBy: "ana", Reason: "Not now"}
	const moves = "\x1b[5A"
	for key, texts := range map[string][]string{
		"1": {"Add a dark mode", "20m ago", "Done", "Pull request #230: merged", "o open #230"},
		"2": {"Speed up search", "31m ago", "Failed at check", "the third hit is wrong"},
		"3": {"Rename the bucket", "2h ago", "Cancelled", "step approve denied by ana: Not now"},
	} {
		person := browses(t, 80, 24, "e", jobs...)
		person.types(t, key)
		page := pageOf(person.now.open, "checkout=4s check=failed")
		page.Runs = []*tsunev1.Run{{FailedStep: "check", Steps: []*tsunev1.StepResult{{Name: "check", Error: "the third hit is wrong" + moves}}}}
		person.gets(t, withPage(person.now.inbox, page))
		person.wantSays(t, texts...)
		if strings.Contains(person.rawScreen(), moves) {
			t.Error("an escape sequence of the agent goes to the terminal")
		}
		if person.says("approve the") || person.says("skip") {
			t.Errorf("the job has a key of the inbox:\n%s", person.sees())
		}
	}
}

func TestTheListsFollowTheJobs(t *testing.T) {
	jobs := jobsOfToday()
	person := browses(t, 80, 24, "w", jobs...)
	person.types(t, "1")
	ended := endedJob("j_w1", "Speed up the build", tsunev1.JobState_JOB_STATE_DONE, 0)
	after := withJobs(inboxOf(fiveJobs()...), 0, jobs[0], jobs[2], ended)
	person.gets(t, after)
	person.wantSays(t, "Speed up the build", "Done")
	asks := gateJob("j_w1", "Speed up the build", "harbor/api", 0, "Go on?")
	person.gets(t, withJobs(inboxOf(asks), 0, asks))
	person.wantSays(t, "Waiting", "Its question is in the inbox")
	if person.types(t, "a", "d", "enter", "s"); !person.says("Its question is in the inbox") {
		t.Errorf("a key of the inbox does something here:\n%s", person.sees())
	}
	gone := after
	gone.Page = Page{Job: "j_w1", Gone: true}
	person.gets(t, gone)
	person.wantSays(t, string(goneJob))
	person.types(t, "esc")
	if person.wantSays(t, "Working 1", "Move the docs"); person.says("Speed up the build") {
		t.Errorf("the job that ended is still there:\n%s", person.sees())
	}
}

func TestAnEmptyListSaysSoOnlyAfterTheServerDid(t *testing.T) {
	inbox := inboxOf(fiveJobs()...)
	person := sit(t, 80, 24, inbox)
	for key, empty := range map[string]string{"w": "No job works now.", "e": "No job ended yet."} {
		inbox.Jobs = Jobs{}
		person.gets(t, inbox)
		person.types(t, key)
		person.wantSays(t, "Tsune reads the jobs.")
		if person.says(empty) {
			t.Errorf("the list is empty before the answer:\n%s", person.sees())
		}
		person.gets(t, withJobs(inbox, 0, fiveJobs()[0]))
		person.wantSays(t, empty)
	}
}

func TestAListSaysHowOldItIsWithoutAConnection(t *testing.T) {
	person := browses(t, 80, 24, "w", jobsOfToday()...)
	lost := person.now.inbox
	lost.LostSince, lost.Reason, lost.Jobs.ReadAt = noon.Add(-time.Minute), "the server is away", noon.Add(-4*time.Minute)
	person.gets(t, lost)
	person.wantSays(t, "No connection", "Speed up the build", "This list is 4m old. Tsune tries again: the server is away")
	lost.LostSince, lost.Reason, lost.Jobs.Reason = time.Time{}, "", "a break"
	person.gets(t, lost)
	person.wantSays(t, "This list is 4m old. Tsune tries again: a break")
}

func TestTheListsFitEachWindow(t *testing.T) {
	t.Parallel()
	jobs := jobsOfToday()
	for _, job := range jobs {
		job.Title = strings.Repeat("長い名前 and a long name ", 20)
		job.Repository = strings.Repeat("harbor/", 40)
	}
	for _, key := range []string{"w", "e"} {
		person := browses(t, 80, 24, key, append(jobs, manyWorking(20)...)...)
		person.gets(t, withJobs(person.now.inbox, 134, person.now.inbox.Jobs.List.Jobs...))
		for _, opens := range []bool{false, true} {
			if opens {
				person.now = person.now.opensFromJobs(person.now.line().jobs[0]).inWindow()
				person.now.open.CreatedAt = timestamppb.New(noon)
			}
			for columns := 1; columns <= 90; columns += 3 {
				for rows := 1; rows <= 26; rows += 5 {
					person.gets(t, tea.WindowSizeMsg{Width: columns, Height: rows})
					person.requireFit(t, columns, rows)
				}
			}
			if !opens {
				for _, columns := range []int{32, 49} {
					person.gets(t, tea.WindowSizeMsg{Width: columns, Height: 24})
					if len(person.now.line().jobs) == 0 || !strings.Contains(person.sees(), "\n  1  ") {
						t.Errorf("%d columns show no job:\n%s", columns, person.sees())
					}
				}
			}
		}
	}
}
