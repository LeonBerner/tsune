package tui

import (
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

type reader struct {
	random *rand.Rand
	person *person
	story  []string
	made   int

	inbox    Inbox
	jobs     []*tsunev1.Job
	changes  map[string]*tsunev1.GetGateChangeResponse
	triggers map[string][]*tsunev1.GateTrigger

	anchor  string
	atStart bool
	// letters counts those between the title and the row at the top. It is -1 in the title and after a change of the text.
	letters int
	checks  map[string]int
}

func (r *reader) words(name string, most int) []string {
	return numberedWords(fmt.Sprintf("%s%d", name, r.made), r.random.IntN(most)+1)
}

func (r *reader) between(parts []string, gaps ...string) string {
	var text strings.Builder
	for _, part := range parts {
		text.WriteString(part + gaps[r.random.IntN(len(gaps))])
	}
	return text.String()
}

func (r *reader) newJob(id string) *tsunev1.Job {
	r.made++
	title := r.between(r.words("title", 25), " ")
	if r.random.IntN(5) == 0 {
		return failedJob(id, title, "harbor/api", time.Hour)
	}
	job := gateJob(id, title, "harbor/api", time.Hour, r.between(r.words("reason", 40), " ", " ", "\n"))
	job.Gate.RunId = fmt.Sprintf("r_%d", r.made)
	job.Gate.Details = r.between(r.words("detail", 80), [][]string{{" "}, {" ", " ", "設定 ", "\n", "\n\n"}, {" ", "\t", strings.Repeat(" ", 90), "e\u0301 ", "\n  ", "\u200b"}}[r.random.IntN(3)]...)
	r.changes[job.Gate.RunId] = r.newChange()
	for i := range r.random.IntN(3) * 4 {
		r.triggers[job.Gate.RunId] = append(r.triggers[job.Gate.RunId], &tsunev1.GateTrigger{Step: fmt.Sprintf("step%d", i), Jobs: r.newPlanned(fmt.Sprintf("p%d", i), 1)})
	}
	return job
}

func (r *reader) newPlanned(name string, deepest int) (jobs []*tsunev1.PlannedJob) {
	for i := range r.random.IntN(2) + 1 {
		name := fmt.Sprintf("%s_%d", name, i)
		job := &tsunev1.PlannedJob{
			Repo: "harbor/api", Title: r.between(r.words(name+"t", 20), " "), Pipeline: r.words(name+"r", 1)[0], Vars: map[string]string{r.words(name+"i", 1)[0]: r.between(r.words(name+"v", 12), " ", "=", "\n", "設")},
			Prompt: r.between(r.words(name+"a", 25), [][]string{{" "}, {" ", " ", "\n", "\n\n"}, {"", "\t", strings.Repeat(" ", 90), "e\u0301 ", "\n    ", "\u200b", "設"}}[r.random.IntN(3)]...),
		}
		if deepest > 0 && r.random.IntN(3) == 0 {
			job.OnPr, job.OnMerge = r.newPlanned(name+"o", deepest-1), r.newPlanned(name+"m", deepest-1)
		}
		jobs = append(jobs, job)
	}
	return jobs
}

func (r *reader) newChange() *tsunev1.GetGateChangeResponse {
	files := func(name string) (all []*tsunev1.FileChange) {
		for i := range r.random.IntN(3) + 1 {
			lines := make([]string, 0, 8)
			for at := range r.random.IntN(8) + 1 {
				gaps := [][]string{{" "}, {""}, {"設"}, {"e\u0301", "\t"}, {" ", strings.Repeat(" ", 90)}}[r.random.IntN(5)]
				lines = append(lines, []string{" ", "-", "+"}[r.random.IntN(3)]+r.between(r.words(fmt.Sprintf("%s%d_%d_", name, i, at), 15), gaps...))
			}
			all = append(all, file(changed, r.between(r.words(fmt.Sprintf("%spath%d_", name, i), 12), "/", " ", "設"), hunk(1, 1, lines...)))
		}
		return all
	}
	if r.random.IntN(12) == 0 {
		return &tsunev1.GetGateChangeResponse{NoRepository: true}
	}
	merge := commit(shaTwo, r.between(r.words("merge", 20), " "))
	merge.Parents = []*tsunev1.ParentChange{{Sha: shaOne, Files: files("one")}, {Sha: shaMain, BaseBranch: "main", Files: files("two")}}
	return &tsunev1.GetGateChangeResponse{
		Commits:     []*tsunev1.CommitChange{commit(shaOne, r.between(r.words("subject", 30), " ", "設"), files("own")...), merge},
		Uncommitted: files("rest"),
	}
}

const thePage, theChange, kindsOfNews = 3, 8, 24

func (r *reader) comes(kind int) (what string, message tea.Msg) {
	switch open := r.person.now.open; kind {
	case 0:
		at := r.random.IntN(len(r.jobs) + 1)
		r.jobs = slices.Insert(slices.Clone(r.jobs), at, r.newJob(fmt.Sprintf("j_%d", r.made)))
		what = "a new job comes"
	case 1:
		if len(r.jobs) == 0 {
			return r.comes(r.random.IntN(kindsOfNews))
		}
		at := r.random.IntN(len(r.jobs))
		r.jobs, what = slices.Delete(slices.Clone(r.jobs), at, at+1), "a job goes away"
	case 2:
		if len(r.jobs) == 0 {
			return r.comes(r.random.IntN(kindsOfNews))
		}
		at := r.random.IntN(len(r.jobs))
		r.jobs = slices.Clone(r.jobs)
		r.jobs[at], what = r.newJob(r.jobs[at].Id), "a job asks something new"
	case thePage, 4, 5, 6, 7:
		job := &tsunev1.Job{}
		if open != nil {
			job = proto.CloneOf(open)
		}
		if job.Gate != nil {
			job.Gate.Triggers = r.triggers[job.Gate.RunId]
			if count := len(job.Gate.Triggers); count > 0 && r.random.IntN(4) == 0 {
				job.Gate.Triggers = job.Gate.Triggers[:r.random.IntN(count)]
			}
		}
		r.inbox.Page, what = Page{Job: job.GetId(), Read: &tsunev1.GetJobResponse{Job: job}}, "the page of a job comes"
	case theChange, 9, 10, 11, 12:
		if run := open.GetGate().GetRunId(); run != "" {
			r.inbox.Change = Change{Job: open.GetId(), Run: run, Reason: "no answer"}
			if r.random.IntN(4) > 0 {
				read := proto.CloneOf(r.changes[run])
				read.RunId = run
				r.inbox.Change = Change{Job: open.GetId(), Run: run, Read: read}
			}
		}
		what = "the change of a gate comes"
	case 13, 14:
		r.inbox.LostSince, r.inbox.Ended, r.inbox.Reason = time.Time{}, false, ""
		if state := r.random.IntN(3); state > 0 {
			r.inbox.LostSince, r.inbox.Ended, r.inbox.Reason = noon, state == 2, r.between(r.words("why", 40), " ")
		}
		what = fmt.Sprintf("the connection is lost: %t, ended: %t", !r.inbox.LostSince.IsZero(), r.inbox.Ended)
	case 15, 16:
		return "a color comes", []tea.Msg{fullColors, sixteenColors, tea.BackgroundColorMsg{Color: ansi.RGBColor{R: 250, G: 250, B: 250}}}[r.random.IntN(3)]
	}
	if what == "" {
		what = "the same news come again"
	}
	inbox := r.inbox
	inbox.List = listOf(r.jobs...)
	if r.random.IntN(40) == 0 {
		inbox.List, what = nil, what+", with no list"
	}
	return what, inbox
}

func (r *reader) newSize() tea.WindowSizeMsg {
	most := [][2]int{{300, 100}, {130, 50}, {60, 30}, {40, 12}, {25, 8}}[r.random.IntN(5)]
	return tea.WindowSizeMsg{Width: r.random.IntN(most[0] + 1), Height: r.random.IntN(most[1] + 1)}
}

func rowsRead(now state) (rows []string) {
	if now.help = false; !now.reads || now.tooSmall() || now.inbox.List == nil {
		return nil
	}
	head, _ := now.headOfQuestion(noon)
	first := now.headLines() + len(head)
	for _, row := range strings.Split(ansi.Strip(view(now, noon)), "\n")[first : first+now.linesOfQuestion()] {
		rows = append(rows, wordsOf(row))
	}
	return rows
}

func wordsOf(row string) string {
	if at := strings.IndexAny(row, "│┆"); at >= 0 {
		row = row[at+len("│"):]
	}
	return strings.Join(strings.Fields(row), "")
}

func isLast(now state) bool {
	return now.readAbove >= now.rowsOfQuestion()-now.linesOfQuestion()
}

func allRows(now state) (rows []string) {
	for _, row := range now.rowsFrom(0, now.rowsOfQuestion()) {
		rows = append(rows, wordsOf(ansi.Strip(row)))
	}
	return rows
}

func lettersAbove(now state, row int) (letters int) {
	first := 0
	if start := now.sections()[0]; start.kind == titleSection {
		first = len(start.rows)
	}
	rows := allRows(now)
	for i, row := range rows {
		if isCutToItsRow := strings.HasPrefix(row, "Thejobs"); isCutToItsRow {
			rows[i] = "Thejobs"
		}
	}
	return utf8.RuneCountInString(strings.Join(rows[first:max(min(row, len(rows)), first)], ""))
}

func isOneOfAKind(text string) bool {
	return strings.ContainsFunc(text, unicode.IsDigit) || strings.HasPrefix(text, "Thechange")
}

func (r *reader) problemOfSize() string {
	now := r.person.now
	rows := rowsRead(now)
	if len(rows) == 0 {
		return ""
	}
	if r.atStart {
		if r.checks["start"]++; now.readAbove != 0 {
			return fmt.Sprintf("the person was at the start, and is now at row %d", now.readAbove)
		}
		return ""
	}
	all := allRows(now)
	if r.letters >= 0 {
		r.checks["letters"]++
		above, after := lettersAbove(now, now.readAbove), lettersAbove(now, now.readAbove+1)
		if above > r.letters || after < r.letters && !isLast(now) {
			return fmt.Sprintf("the row at the top had %d letters above it, and now it has %d", r.letters, above)
		}
	}
	if !isOneOfAKind(r.anchor) || !strings.Contains(strings.Join(all, ""), r.anchor) {
		return ""
	}
	r.checks["size"]++
	below := strings.Join(all[now.readAbove:], "")
	if at := strings.Index(below, r.anchor); at >= 0 && at < len(rows[0]) || isLast(now) && strings.Contains(strings.Join(rows, ""), r.anchor) {
		return ""
	}
	return fmt.Sprintf("the person was at %q, and now %q is at the top", r.anchor, rows[0])
}

func (r *reader) problemOfNews(before state) string {
	now := r.person.now
	isTheSame := before.reads && now.reads && slices.Equal(allRows(before), allRows(now))
	if !isTheSame {
		r.letters = -1
	}
	old, rows := rowsRead(before), rowsRead(now)
	if len(old) == 0 || len(rows) == 0 {
		return ""
	}
	if before.readAbove == 0 {
		if r.checks["start"]++; now.readAbove != 0 {
			return fmt.Sprintf("the person was at the start, and is now at row %d", now.readAbove)
		}
		return ""
	}
	if now.readAbove != before.readAbove && len(old) == len(rows) && isTheSame {
		return fmt.Sprintf("no row changed, and the person goes from row %d to %d", before.readAbove, now.readAbove)
	}
	isThere := func(row string) bool { return strings.HasPrefix(row, old[0]) }
	if !isOneOfAKind(old[0]) || !slices.ContainsFunc(allRows(now), isThere) {
		return ""
	}
	r.checks["news"]++
	if isThere(rows[0]) || isLast(now) && slices.Contains(rows, old[0]) {
		return ""
	}
	return fmt.Sprintf("the row at the top was %q, and it is now %q", old[0], rows[0])
}

var (
	keysOfAReader = []string{"space", "space", "space", "pgdown", "down", "down", "up", "b", "pgup", "n", "n", "p"}
	otherKeys     = []string{"esc", "esc", "enter", "?", "s", "1", "2", "3", "0", "x"}
)

func (r *reader) presses(t *testing.T, key string, goesOn bool) {
	t.Helper()
	r.story = append(r.story, fmt.Sprintf("the person presses %s, until nothing moves: %t", key, goesOn))
	before := r.person.now
	r.person.types(t, key)
	for last := before; goesOn && r.person.now.readAbove != last.readAbove; {
		last = r.person.now
		r.person.types(t, key)
	}
	if now := r.person.now; now.reads && (!before.reads || now.readAbove != before.readAbove) {
		r.atStart, r.anchor, r.letters = now.readAbove == 0, "", -1
		if now.here().section != titleSection {
			r.letters = lettersAbove(now, now.readAbove)
		}
		if rows := rowsRead(now); len(rows) > 0 {
			letters := []rune(rows[0])
			r.anchor = string(letters[:min(len(letters), 12)])
		}
	}
}

func (r *reader) pressesSomething(t *testing.T) {
	t.Helper()
	switch reads := r.person.now.reads; {
	case reads && r.random.IntN(6) > 0:
		r.presses(t, keysOfAReader[r.random.IntN(len(keysOfAReader))], r.random.IntN(8) == 0)
	case !reads && r.random.IntN(3) > 0:
		r.presses(t, "enter", false)
	default:
		r.presses(t, otherKeys[r.random.IntN(len(otherKeys))], false)
	}
}

func (r *reader) goesOneStep(t *testing.T) (problem string) {
	t.Helper()
	switch event := r.random.IntN(20); {
	case event == 0:
		r.presses(t, "space", true)
		r.presses(t, "esc", false)
		problem = r.getsAnotherSize(t)
	case event == 1:
		for _, key := range []string{"esc", "s", "enter"} {
			r.presses(t, key, false)
		}
		if problem = r.getsNews(t, theChange); problem == "" {
			r.presses(t, []string{"n", "space"}[r.random.IntN(2)], r.random.IntN(2) == 0)
			problem = r.getsNews(t, thePage)
		}
	case event < 9:
		r.pressesSomething(t)
	case event < 14:
		problem = r.getsAnotherSize(t)
	default:
		problem = r.getsNews(t, r.random.IntN(kindsOfNews))
	}
	r.person.at = r.person.at.Add(time.Duration(r.random.IntN(90)) * time.Second)
	r.person.requireFit(t, r.person.now.width, r.person.now.height)
	return problem
}

func (r *reader) getsNews(t *testing.T, kind int) (problem string) {
	t.Helper()
	before := r.person.now
	what, message := r.comes(kind)
	r.story = append(r.story, what)
	r.person.gets(t, message)
	return r.problemOfNews(before)
}

func (r *reader) getsAnotherSize(t *testing.T) (problem string) {
	t.Helper()
	size := r.newSize()
	r.story = append(r.story, fmt.Sprintf("the window is %d by %d", size.Width, size.Height))
	r.person.gets(t, size)
	return r.problemOfSize()
}

func readsForAWhile(t *testing.T, seed uint64, steps int, checks map[string]int) {
	t.Helper()
	r := &reader{random: rand.New(rand.NewPCG(seed, 919)), person: &person{at: noon}, inbox: Inbox{Address: address, ReadAt: noon}, letters: -1, changes: map[string]*tsunev1.GetGateChangeResponse{}, triggers: map[string][]*tsunev1.GateTrigger{}, checks: checks}
	defer func() {
		if crash := recover(); crash != nil {
			t.Errorf("the program crashes: %v\n%s", crash, debug.Stack())
		}
		if t.Failed() {
			t.Fatalf("seed %d, after this:\n  %s", seed, strings.Join(r.story, "\n  "))
		}
	}()
	r.jobs = []*tsunev1.Job{r.newJob("j_a"), r.newJob("j_b")}
	r.inbox.List = listOf(r.jobs...)
	r.person.gets(t, tea.WindowSizeMsg{Width: 80, Height: 24}, r.inbox)
	for range steps {
		if problem := r.goesOneStep(t); problem != "" {
			t.Fatalf("%s:\n%s", problem, r.person.sees())
		}
	}
}

func TestNothingCrashesOrMovesTheRowThatAPersonReads(t *testing.T) {
	t.Parallel()
	const readers, steps = 10, 100
	checks := map[string]int{}
	for seed := range uint64(readers) {
		readsForAWhile(t, seed, steps, checks)
	}
	for _, kind := range []string{"start", "size", "letters", "news"} {
		if checks[kind] < readers {
			t.Errorf("only %d checks of %s, so the steps do not reach the reader", checks[kind], kind)
		}
	}
	t.Log(checks)
}
