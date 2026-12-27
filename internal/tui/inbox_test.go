package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

var noon = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func since(wait time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(-wait)) }

func gateJob(id, title, repository string, wait time.Duration, message string) *tsunev1.Job {
	return &tsunev1.Job{
		Id: id, Title: title, Repository: repository, State: tsunev1.JobState_JOB_STATE_WAITING, Group: tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON,
		WaitingSince: since(wait), UpdatedAt: since(0), Gate: &tsunev1.Gate{Step: "approve", Message: message, RunId: "r_" + id, WaitingSince: since(wait)},
	}
}

func pullJob(id, title, repository string, wait time.Duration, number int32, judged *tsunev1.MergeGate) *tsunev1.Job {
	return &tsunev1.Job{
		Id: id, Title: title, Repository: repository, State: tsunev1.JobState_JOB_STATE_PR_READY, Group: tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON,
		WaitingSince: since(wait), UpdatedAt: since(0), PullRequest: &tsunev1.PullRequest{Number: number, StateChangedAt: since(wait)}, MergeGate: judged,
	}
}

func failedJob(id, title, repository string, wait time.Duration) *tsunev1.Job {
	return &tsunev1.Job{
		Id: id, Title: title, Repository: repository, State: tsunev1.JobState_JOB_STATE_FAILED, Group: tsunev1.JobGroup_JOB_GROUP_FAILED,
		WaitingSince: since(wait), UpdatedAt: since(wait),
	}
}

func heldJob(id, title, repository string, wait time.Duration, findings ...string) *tsunev1.Job {
	job := failedJob(id, title, repository, wait)
	job.HeldPush = &tsunev1.HeldPush{Step: "publish", Findings: findings}
	return job
}

func overBudgetJob(id, title, repository string, wait time.Duration) *tsunev1.Job {
	job := failedJob(id, title, repository, wait)
	job.OverBudget = &tsunev1.OverBudget{Scope: "job", Unit: "usd", Limit: 5, Spent: 7, Step: "implement"}
	return job
}

func fiveJobs() []*tsunev1.Job {
	return []*tsunev1.Job{
		gateJob("j_7c1f", "Backfill the region column", "harbor/api", 14*time.Minute, "Changes the orders table. Read the migration before it runs."),
		pullJob("j_4kd1", "Add CSV export", "harbor/web", 9*time.Minute, 212, &tsunev1.MergeGate{
			Decision: tsunev1.MergeDecision_MERGE_DECISION_HUMAN_REVIEW, Risk: tsunev1.MergeRisk_MERGE_RISK_MEDIUM,
			Reason: "The file has only the orders that are loaded, so a long list can miss some.",
		}),
		heldJob("j_b20e", "Move uploads to the new bucket", "harbor/ops", 2*time.Minute, "a key in config/upload.yml, line 12"),
		failedJob("j_91aa", "Speed up search", "harbor/api", 31*time.Minute),
		overBudgetJob("j_d03c", "Update dependencies", "harbor/web", 3*time.Hour),
	}
}

func manyJobs(count int) (jobs []*tsunev1.Job) {
	for i := range count {
		jobs = append(jobs, pullJob(fmt.Sprintf("j_%d", i), fmt.Sprintf("Title %02d", i), "harbor/web", time.Hour, int32(100+i), nil))
	}
	return jobs
}

func listOf(jobs ...*tsunev1.Job) *tsunev1.ListJobsResponse {
	list := &tsunev1.ListJobsResponse{Jobs: jobs, Total: int32(len(jobs)), Limit: 200, Counts: &tsunev1.JobCounts{}}
	for _, job := range jobs {
		if job.GetGroup() == tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON {
			list.Counts.NeedsPerson++
		}
	}
	return list
}

func inboxOf(jobs ...*tsunev1.Job) Inbox {
	return Inbox{Address: address, List: listOf(jobs...), ReadAt: noon}
}

type person struct {
	now state
	at  time.Time
	// seen has the lines of the screen that was drawn at seenAt, until the next message.
	seen   []string
	seenAt time.Time
}

func sit(t *testing.T, columns, rows int, inbox Inbox) *person {
	t.Helper()
	p := &person{at: noon}
	p.gets(t, tea.WindowSizeMsg{Width: columns, Height: rows}, inbox)
	return p
}

func (p *person) gets(t *testing.T, messages ...tea.Msg) {
	t.Helper()
	for _, message := range messages {
		next, command := update(p.now, message)
		if command != nil {
			t.Fatalf("the message %#v starts a command, want only a new state", message)
		}
		p.now, p.seen = next, nil
	}
}

func (p *person) types(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		p.gets(t, keyOf(key))
	}
}

func keyOf(key string) tea.KeyPressMsg {
	named := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "up": tea.KeyUp, "down": tea.KeyDown, "space": tea.KeySpace, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown}
	if code, ok := named[key]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	return pressed([]rune(key)[0], 0)
}

func (p *person) lines() []string {
	if p.seen == nil || !p.at.Equal(p.seenAt) {
		p.seen, p.seenAt = strings.Split(ansi.Strip(view(p.now, p.at)), "\n"), p.at
		for i := range p.seen {
			p.seen[i] = strings.TrimRight(p.seen[i], " ")
		}
	}
	return slices.Clone(p.seen)
}

func (p *person) sees() string { return strings.Join(p.lines(), "\n") }

func (p *person) says(text string) bool { return strings.Contains(joined(p.sees()), joined(text)) }

func (p *person) wantScreen(t *testing.T, want string) {
	t.Helper()
	if got := p.sees(); got != strings.TrimPrefix(want, "\n") {
		t.Errorf("the screen is\n%s\nwant\n%s", got, strings.TrimPrefix(want, "\n"))
	}
}

var rowOfAJob = regexp.MustCompile(`^ ?( [0-9]|[0-9]{2})  (Approve\?|Merge\?|Allow push\?|Over budget|Failed|Look)(?: +(.*))?$`)

func (p *person) rows() (titles []string) {
	for _, line := range p.lines() {
		if row := rowOfAJob.FindStringSubmatch(line); row != nil {
			title, _, _ := strings.Cut(row[3], "  ")
			if strings.TrimSpace(row[1]) != strconv.Itoa(len(titles)+1) {
				title += " with the wrong number " + row[1]
			}
			titles = append(titles, title)
		}
	}
	return titles
}

func (p *person) open() string {
	lines, at := p.lines(), p.rowsOfTheHead()+1
	if at < 2 || at >= len(lines) {
		return ""
	}
	title := strings.TrimPrefix(strings.TrimSpace(lines[at]), "│ ")
	for i, line := range lines {
		if i != at && title != "" && line == lines[at] {
			return title + ", and again on line " + strconv.Itoa(i+1)
		}
	}
	return title
}

func TestTheScreenOfAJobAtAGate(t *testing.T) {
	inbox := inboxOf(fiveJobs()...)
	inbox.List.Counts.Queued, inbox.List.Counts.Running, inbox.List.Counts.Failed = 1, 1, 40
	inbox.Page = asksAbout(fiveJobs()[0]).Page
	sit(t, 80, 24, inbox).wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer            http://127.0.0.1:4711

  Backfill the region column
  harbor/api   waits 14m





  Approve?
  Changes the orders table. Read the migration before it runs.
  Enter shows the change

  Then 4
  1  Merge?       Add CSV export                                            9m
  2  Allow push?  Move uploads to the new bucket                            2m
  3  Failed       Speed up search                                          31m
  4  Over budget  Update dependencies                                       3h



  ────────────────────────────────────────────────────────────────────────────
  2 other jobs work or wait for a runner
  1-4 open   s skip   enter the whole question   ? keys   q quit`)
}

func TestTheScreenOfAPullRequestThatAPersonOpened(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(fiveJobs()...))
	person.types(t, "1")
	person.wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer            http://127.0.0.1:4711

  Add CSV export
  harbor/web   #212   Medium risk   waits 9m





  Merge?   Read and merge #212 on the forge
  The file has only the orders that are loaded, so a long list can miss some.

  Then 4
  1  Approve?     Backfill the region column                               14m
  2  Allow push?  Move uploads to the new bucket                            2m
  3  Failed       Speed up search                                          31m
  4  Over budget  Update dependencies                                       3h




  ────────────────────────────────────────────────────────────────────────────

  1-4 open   s skip   enter the whole question   ? keys   q quit`)
}

func TestTheScreenWhenKitStopped(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(fiveJobs()[2:4]...))
	person.wantScreen(t, person.smallKitBeside("Kit stopped.", "2 jobs failed", address)+`

  Move uploads to the new bucket
  harbor/ops   2m ago





  Allow push?
  a key in config/upload.yml, line 12

  Then 1
  1  Failed       Speed up search                                          31m


  ────────────────────────────────────────────────────────────────────────────

  1 open   s skip   enter the whole question   ? keys   q quit`)
}

func TestTheScreenWhenAllIsDone(t *testing.T) {
	person := sit(t, 80, 24, inboxOf())
	person.wantScreen(t, strings.Replace(`
  All done.  No job needs you                            http://127.0.0.1:4711

KIT

  Start a job with tsune job start, or from an issue





  ────────────────────────────────────────────────────────────────────────────

  ? keys   q quit`, "KIT", person.largeKit(), 1))
}

func TestTheHeadSaysWhatAPersonMustKnow(t *testing.T) {
	judged := func(risk tsunev1.MergeRisk, reason string) *tsunev1.MergeGate {
		return &tsunev1.MergeGate{Risk: risk, Reason: reason}
	}
	afterGate := pullJob("j_1", "Add CSV export", "harbor/web", 9*time.Minute, 7, judged(tsunev1.MergeRisk_MERGE_RISK_LOW, "One file."))
	afterGate.Gate = &tsunev1.Gate{Step: "approve", Message: "Read the plan.", Decision: tsunev1.GateDecision_GATE_DECISION_APPROVED}
	failedAfterGate := failedJob("j_1", "Speed up search", "harbor/api", 31*time.Minute)
	failedAfterGate.Gate, failedAfterGate.PullRequest = afterGate.Gate, &tsunev1.PullRequest{Number: 8}
	eval := pullJob("j_1", "Try the new model", "harbor/web", 9*time.Minute, 7, nil)
	eval.Source = "eval"
	for name, test := range map[string]struct {
		job  *tsunev1.Job
		want []string
	}{
		"a gate": {gateJob("j_1", "Backfill", "harbor/api", 14*time.Minute, "Read it."), []string{"Backfill", "harbor/api   waits 14m", "Approve?", "Read it.", "The jobs are not known   Enter shows the change"}},
		"a pull request with a high risk": {pullJob("j_1", "Add CSV export", "harbor/web", 3*time.Hour, 7, judged(tsunev1.MergeRisk_MERGE_RISK_HIGH, "It drops a table.")),
			[]string{"Add CSV export", "harbor/web   #7   High risk   waits 3h", "Merge?   Read and merge #7 on the forge", "It drops a table."}},
		"a pull request with no risk": {pullJob("j_1", "Add CSV export", "harbor/web", 9*time.Minute, 7, judged(0, "It is odd.")),
			[]string{"Add CSV export", "harbor/web   #7   waits 9m", "Merge?   Read and merge #7 on the forge", "It is odd."}},
		"a pull request with no merge gate": {pullJob("j_1", "Add CSV export", "harbor/web", 9*time.Minute, 7, nil),
			[]string{"Add CSV export", "harbor/web   #7   waits 9m", "Merge?   Read and merge #7 on the forge", "The pull request is ready. No merge gate judged it."}},
		"a pull request after a gate": {afterGate, []string{"Add CSV export", "harbor/web   #7   Low risk   waits 9m", "Merge?   Read and merge #7 on the forge", "One file."}},
		"a held push with two findings": {heldJob("j_1", "Move uploads", "harbor/ops", 2*time.Minute, "changes protected path .github/workflows/ci.yml", "a key in upload.yml"),
			[]string{"Move uploads", "harbor/ops   2m ago", "Allow push?", "changes protected path .github/workflows/ci.yml", "a key in upload.yml"}},
		"a failure":                    {failedJob("j_1", "Speed up search", "harbor/api", 31*time.Minute), []string{"Speed up search", "harbor/api   31m ago", "Failed"}},
		"a failure of a job at a gate": {failedAfterGate, []string{"Speed up search", "harbor/api   #8   31m ago", "Failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			person := sit(t, 80, 24, inboxOf(test.job))
			for _, line := range person.lines()[max(person.rowsOfTheHead(), 0):21] {
				if line != "" {
					got = append(got, strings.TrimPrefix(line, "  "))
				}
			}
			if strings.Join(got, "\n") != strings.Join(test.want, "\n") {
				t.Errorf("the job shows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(test.want, "\n"))
			}
		})
	}
	t.Run("a job over its budget", func(t *testing.T) {
		person := sit(t, 80, 24, inboxOf(overBudgetJob("j_1", "Update dependencies", "harbor/web", 3*time.Hour)))
		for _, part := range []string{"Update dependencies", "harbor/web   3h ago", "Over budget", "7 of 5 usd", "implement"} {
			if !strings.Contains(person.sees(), part) {
				t.Errorf("the screen does not say %q:\n%s", part, person.sees())
			}
		}
	})
	t.Run("a pull request of an eval", func(t *testing.T) {
		person := sit(t, 80, 24, inboxOf(eval))
		if !strings.Contains(person.sees(), "\n  Look\n") || person.says("Merge?") {
			t.Errorf("the screen does not ask to look:\n%s", person.sees())
		}
	})
}

func TestTheFirstLineSaysHowItStands(t *testing.T) {
	jobs := fiveJobs()
	lost := inboxOf(jobs...)
	lost.LostSince, lost.Reason = noon.Add(-2*time.Minute), "no answer"
	lostAndDone := inboxOf()
	lostAndDone.LostSince, lostAndDone.Reason = noon.Add(-3*time.Hour), "no answer"
	ended := Inbox{Address: address, Reason: "the server is too old, so update the server", Ended: true}
	endedWithAList := inboxOf(jobs...)
	endedWithAList.LostSince, endedWithAList.Reason, endedWithAList.Ended = noon.Add(-2*time.Minute), "invalid token", true
	for name, test := range map[string]struct {
		inbox       Inbox
		left, right string
	}{
		"one job needs a person":   {inboxOf(jobs[0], jobs[3]), "Kit needs you.  1 job waits for your answer", address},
		"two jobs need a person":   {inboxOf(jobs...), "Kit needs you.  2 jobs wait for your answer", address},
		"one job failed":           {inboxOf(jobs[3]), "Kit stopped.  1 job failed", address},
		"three jobs failed":        {inboxOf(jobs[2:]...), "Kit stopped.  3 jobs failed", address},
		"no job":                   {inboxOf(), "All done.  No job needs you", address},
		"no connection":            {lost, "Kit needs you.  2 jobs wait for your answer", "No connection for 2m"},
		"no connection and no job": {lostAndDone, "All done.  No job needs you", "No connection for 3h"},
		"ended before a list":      {ended, "", "Not connected"},
		"ended after a list":       {endedWithAList, "", "Not connected"},
	} {
		t.Run(name, func(t *testing.T) {
			first := sit(t, 80, 24, test.inbox).headline()
			if !strings.HasPrefix(first, test.left) || !strings.HasSuffix(first, " "+test.right) {
				t.Errorf("the first line is %q, want %q on the left and %q on the right", first, test.left, test.right)
			}
		})
	}
}

func TestTheScreenBeforeTheFirstList(t *testing.T) {
	for name, test := range map[string]struct {
		inbox      Inbox
		says, omit []string
	}{
		"nothing is known":  {Inbox{}, []string{"Tsune looks for the server."}, []string{"All done", "Not connected", "tries again"}},
		"no answer yet":     {Inbox{Address: address}, []string{"Connecting to " + address}, []string{"All done", "Not connected", "tries again"}},
		"no server":         {Inbox{Reason: reason}, []string{"Not connected: " + reason, "Tsune tries again"}, []string{"All done"}},
		"the first failed":  {Inbox{Address: address, Reason: "no answer"}, []string{"Not connected: no answer", "Tsune tries again"}, []string{"All done"}},
		"the server is old": {Inbox{Address: address, Reason: "update the server", Ended: true}, []string{"Not connected", "update the server"}, []string{"All done", "again"}},
	} {
		t.Run(name, func(t *testing.T) {
			person := sit(t, 80, 24, test.inbox)
			for _, text := range test.says {
				if !person.says(text) {
					t.Errorf("the screen does not say %q:\n%s", text, person.sees())
				}
			}
			for _, text := range append(test.omit, "Kit", "tsune job start") {
				if person.says(text) {
					t.Errorf("the screen says %q:\n%s", text, person.sees())
				}
			}
		})
	}
}

func TestALostConnectionKeepsTheListAndGivesItsAge(t *testing.T) {
	inbox := inboxOf(fiveJobs()...)
	person := sit(t, 80, 24, inbox)
	open, rows := person.open(), person.rows()
	inbox.ReadAt, inbox.LostSince, inbox.Reason = noon.Add(-7*time.Minute), noon.Add(-2*time.Minute), "no answer"
	person.gets(t, inbox)
	below := strings.Join(person.lines()[1:], "\n")
	if person.open() != open || strings.Join(person.rows(), ",") != strings.Join(rows, ",") || len(rows) != 4 {
		t.Errorf("the lost connection changes the jobs:\n%s", person.sees())
	}
	if !strings.Contains(below, "7m") {
		t.Errorf("the screen does not say that the list is from 7m ago:\n%s", person.sees())
	}
	person.at = noon.Add(4 * time.Minute)
	if first := person.lines()[0]; !strings.HasSuffix(first, "No connection for 6m") {
		t.Errorf("4 minutes later the first line is %q", first)
	}
	person.at = noon
	inbox.ReadAt, inbox.LostSince, inbox.Reason = noon, time.Time{}, ""
	person.gets(t, inbox)
	if first := person.lines()[0]; !strings.HasSuffix(first, address) {
		t.Errorf("after the connection came back, the first line is %q", first)
	}
}

func TestTheEndOfTheConnectionGivesTheReasonAlsoAfterAList(t *testing.T) {
	inbox := inboxOf(fiveJobs()...)
	person := sit(t, 80, 24, inbox)
	inbox.LostSince, inbox.Reason, inbox.Ended = noon, "invalid token. Pass another one with --token", true
	person.gets(t, inbox)
	if !person.says(inbox.Reason) || person.says("again") {
		t.Errorf("the screen does not give the reason, or it promises a new try:\n%s", person.sees())
	}
}

func TestTheTimeOfAJobGoesOn(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(fiveJobs()...))
	person.at = noon.Add(5 * time.Minute)
	if seen := person.sees(); !strings.Contains(seen, "waits 19m") || !strings.Contains(seen, " 36m") {
		t.Errorf("5 minutes later the screen is\n%s", seen)
	}
}

func TestAJobWithNoTimeOrATimeInTheFutureShowsNoOddTime(t *testing.T) {
	odd := regexp.MustCompile(`-[0-9]|[0-9]{4,}[a-z]`)
	for name, at := range map[string]*timestamppb.Timestamp{"no time": nil, "the clock of the server is ahead": since(-10 * time.Minute)} {
		jobs := fiveJobs()
		for _, job := range jobs {
			job.WaitingSince, job.Gate, job.PullRequest = at, nil, nil
		}
		jobs[0].Gate = &tsunev1.Gate{Message: "Read it."}
		for _, line := range sit(t, 80, 24, inboxOf(jobs...)).lines()[1:21] {
			if odd.MatchString(line) || at == nil && regexp.MustCompile(` [0-9]+[smhd]\b`).MatchString(line) {
				t.Errorf("%s: the line %q shows an odd time", name, line)
			}
		}
	}
}

func TestTheLineSaysHowManyJobsDoNotFit(t *testing.T) {
	inbox := inboxOf(manyJobs(30)...)
	for _, total := range []int32{30, 250} {
		inbox.List.Total, inbox.List.HasMore = total, total > 30
		for _, size := range [][2]int{{80, 24}, {120, 36}, {80, 20}} {
			person := sit(t, size[0], size[1], inbox)
			shown := len(person.rows())
			if shown == 0 || shown >= 29 {
				t.Fatalf("%d by %d shows %d rows:\n%s", size[0], size[1], shown, person.sees())
			}
			if seen := person.sees(); !strings.Contains(seen, fmt.Sprintf("\n  Then %d\n", total-1)) || !strings.Contains(seen, fmt.Sprintf("and %d more\n", int(total)-1-shown)) {
				t.Errorf("%d by %d shows %d of the %d jobs in the line, and says this:\n%s", size[0], size[1], shown, total-1, seen)
			}
		}
	}
	if fits := sit(t, 80, 24, inboxOf(fiveJobs()...)); fits.says("more") {
		t.Errorf("all jobs fit, but the screen says that there are more:\n%s", fits.sees())
	}
}

func TestTheOtherJobsAreInOneLine(t *testing.T) {
	for _, test := range []struct {
		queued, running int32
		says            string
	}{{0, 1, "1 other job works or waits for a runner"}, {3, 0, "3 other jobs work or wait for a runner"}, {2, 3, "5 other jobs work or wait for a runner"}} {
		inbox := inboxOf(fiveJobs()...)
		inbox.List.Counts.Queued, inbox.List.Counts.Running = test.queued, test.running
		if person := sit(t, 80, 24, inbox); !strings.Contains(person.sees(), "\n  "+test.says+"\n") {
			t.Errorf("%d queued and %d running jobs: the screen does not say %q:\n%s", test.queued, test.running, test.says, person.sees())
		}
	}
}
