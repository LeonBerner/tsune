package tui

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

type afternoon struct {
	random *rand.Rand
	person *person
	size   [2]int
	story  []string
	made   int

	jobs    []*tsunev1.Job
	opened  *tsunev1.Job
	skipped []*tsunev1.Job
	reads   bool
	typed   string
	atTyped []*tsunev1.Job
}

func (a *afternoon) newJob(id, title string) *tsunev1.Job {
	var job *tsunev1.Job
	switch a.random.IntN(3) {
	case 0:
		job = gateJob(id, title, "harbor/api", 0, "Read it.")
	case 1:
		job = failedJob(id, title, "harbor/api", 0)
	default:
		job = pullJob(id, title, "harbor/web", 0, int32(a.made), nil)
	}
	if job.Gate != nil {
		job.Gate.RunId = fmt.Sprintf("r_%d", a.made)
		job.Gate.Details = strings.Repeat("One more line of the details.\n", a.random.IntN(3)*40)
	}
	job.UpdatedAt = since(-time.Duration(a.made) * time.Second)
	return job
}

func (a *afternoon) theServerChanges(t *testing.T) {
	t.Helper()
	for range 1 + a.random.IntN(4) {
		a.made++
		switch change := a.random.IntN(7); {
		case change <= 2 && len(a.jobs) < 16:
			a.jobs = slices.Insert(a.jobs, a.random.IntN(len(a.jobs)+1), a.newJob(fmt.Sprintf("j_%d", a.made), fmt.Sprintf("Title %d", a.made)))
		case change <= 4 && len(a.jobs) > 0:
			at := a.random.IntN(len(a.jobs))
			a.jobs = slices.Delete(a.jobs, at, at+1)
		case change == 5 && len(a.jobs) > 0:
			at := a.random.IntN(len(a.jobs))
			a.jobs[at] = a.newJob(a.jobs[at].Id, a.jobs[at].Title)
		case change == 6:
			a.random.Shuffle(len(a.jobs), func(i, j int) { a.jobs[i], a.jobs[j] = a.jobs[j], a.jobs[i] })
		}
	}
	inbox := inboxOf(slices.Clone(a.jobs)...)
	if a.random.IntN(4) == 0 {
		inbox.LostSince, inbox.Reason = noon, "no answer"
	}
	names := make([]string, 0, len(a.jobs))
	for _, job := range a.jobs {
		names = append(names, job.Title+" of "+job.UpdatedAt.AsTime().Format("15:04:05"))
	}
	a.story = append(a.story, "the server has "+strings.Join(names, ", "))
	a.person.gets(t, inbox)
	if a.opened == nil && a.typed == "" {
		a.openNext()
	}
}

func (a *afternoon) now(job *tsunev1.Job) *tsunev1.Job {
	at := slices.IndexFunc(a.jobs, func(other *tsunev1.Job) bool { return other.Id == job.Id })
	if at < 0 {
		return nil
	}
	return a.jobs[at]
}

func (a *afternoon) line() (line []*tsunev1.Job) {
	a.skipped = slices.DeleteFunc(a.skipped, func(job *tsunev1.Job) bool { return a.now(job) != job })
	for _, job := range a.jobs {
		if !slices.Contains(a.skipped, job) {
			line = append(line, job)
		}
	}
	return slices.DeleteFunc(append(line, a.skipped...), func(job *tsunev1.Job) bool { return a.opened != nil && job.Id == a.opened.Id })
}

func (a *afternoon) openNext() {
	a.opened = nil
	if line := a.line(); len(line) > 0 {
		a.opened = line[0]
	}
}

func (a *afternoon) notice() string {
	switch {
	case a.opened == nil || a.now(a.opened) == a.opened:
		return ""
	case a.now(a.opened) == nil:
		return answered
	}
	return asksNew
}

func (a *afternoon) goOn() {
	if a.opened = a.now(a.opened); a.opened == nil {
		a.openNext()
	}
	a.reads = strings.Contains(a.person.lines()[a.size[1]-1], "esc")
}

var scrolls = []string{"up", "down", "pgup", "pgdown", "b"}

func (a *afternoon) thePersonPresses(t *testing.T, key string) {
	t.Helper()
	line, notice := a.line(), a.notice()
	a.story = append(a.story, "the person presses "+key)
	a.person.types(t, key)
	digit, err := strconv.Atoi(key)
	isDigit := err == nil
	switch {
	case a.typed != "":
		a.goesOnWithTheNumber(key, isDigit, notice)
	case notice != "" && slices.Contains(scrolls, key) && a.person.says(notice):
	case notice != "":
		a.goOn()
	case a.opened == nil:
	case key == "esc":
		a.reads = false
	case a.reads:
	case key == "enter":
		a.reads = true
	case key == "s":
		a.skipped = append(slices.DeleteFunc(a.skipped, func(job *tsunev1.Job) bool { return job == a.opened }), a.opened)
		a.openNext()
	case isDigit && digit > 0 && digit*10 <= len(line):
		a.typed, a.atTyped = key, line
	case isDigit && digit > 0 && digit <= len(line):
		a.opened = line[digit-1]
	}
}

func (a *afternoon) theWindowIsTooSmallForAMoment(t *testing.T) (problem string) {
	t.Helper()
	size := tooSmall[a.random.IntN(len(tooSmall))]
	patient := *a.person
	a.person.resizes(t, size)
	for range 1 + a.random.IntN(4) {
		if a.random.IntN(3) == 0 {
			a.theServerChanges(t)
			patient.gets(t, a.person.now.inbox)
			continue
		}
		key := slices.Concat([]string{"s", "enter", "esc", "?", "space", "1", "2", "3"}, scrolls)[a.random.IntN(8+len(scrolls))]
		a.story = append(a.story, fmt.Sprintf("the person presses %s at %d by %d", key, size[0], size[1]))
		a.person.types(t, key)
	}
	a.person.resizes(t, a.size)
	patient.resizes(t, a.size)
	if a.person.sees() != patient.sees() {
		return "the keys in the small window did something, without them the screen is\n" + patient.sees()
	}
	return ""
}

func (a *afternoon) goesOnWithTheNumber(key string, isDigit bool, notice string) {
	number, _ := strconv.Atoi(a.typed)
	if isDigit {
		number, _ = strconv.Atoi(a.typed + key)
	}
	a.typed = ""
	named := a.atTyped[number-1]
	if notice != "" && a.person.open() != named.Title {
		if !a.person.says(notice) {
			a.goOn()
		}
		return
	}
	if key == "esc" {
		return
	}
	a.opened = named
	if a.notice() == asksNew && !a.person.says(asksNew) {
		a.opened = a.now(named)
	}
}

func (a *afternoon) nextKey() string {
	switch {
	case a.typed != "":
		return []string{"enter", "esc", strconv.Itoa(a.random.IntN(len(a.atTyped) - 9))}[a.random.IntN(3)]
	case a.random.IntN(2) == 0:
		return strconv.Itoa(a.random.IntN(10))
	case a.reads:
		return slices.Concat([]string{"esc", "x", "space"}, scrolls)[a.random.IntN(3+len(scrolls))]
	}
	return slices.Concat([]string{"s", "enter", "esc", "x", "a", "space"}, scrolls)[a.random.IntN(6+len(scrolls))]
}

func (a *afternoon) problem() string {
	if a.typed != "" {
		var want []string
		for _, job := range a.atTyped {
			want = append(want, job.Title)
		}
		if got := a.person.rows(); !slices.Equal(got, want) {
			return fmt.Sprintf("while the person types a number, the line is %q, want %q", got, want)
		}
	}
	if a.opened == nil {
		if !a.person.says("All done.") || len(a.person.rows()) > 0 {
			return "want a screen with no job"
		}
		return ""
	}
	if open := a.person.open(); open != a.opened.Title {
		return fmt.Sprintf("the open job is %q, want %q", open, a.opened.Title)
	}
	if a.typed != "" {
		return ""
	}
	for _, notice := range []string{answered, asksNew} {
		if a.person.says(notice) != (a.notice() == notice) {
			return fmt.Sprintf("want the notice %q, and no other one", a.notice())
		}
	}
	var want []string
	if !a.reads {
		for _, job := range a.line() {
			want = append(want, job.Title)
		}
	}
	if got := a.person.rows(); !slices.Equal(got, want) {
		return fmt.Sprintf("the line is %q, want %q", got, want)
	}
	return ""
}

func TestNoKeyReachesAnotherJobThanTheOneOnTheScreen(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		size          [2]int
		afternoons    uint64
		with, without bool
	}{
		"always with Kit":                    {[2]int{120, 40}, 100, true, false},
		"Kit comes and goes":                 {[2]int{120, 32}, 30, true, true},
		"Kit comes and goes, narrow":         {[2]int{49, 32}, 30, true, true},
		"no Kit, because of the few columns": {[2]int{48, 40}, 30, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			seen := map[bool]int{}
			for seed := range test.afternoons {
				a := &afternoon{random: rand.New(rand.NewPCG(seed, 919)), person: sit(t, test.size[0], test.size[1], inboxOf()), size: test.size}
				for range 80 {
					problem := ""
					switch event := a.random.IntN(12); {
					case event == 0:
						problem = a.theWindowIsTooSmallForAMoment(t)
					case event <= 4:
						a.theServerChanges(t)
					default:
						a.thePersonPresses(t, a.nextKey())
					}
					if problem = cmp.Or(problem, a.problem()); problem != "" {
						t.Fatalf("seed %d: %s\nafter this:\n  %s\nthe screen is\n%s", seed, problem, strings.Join(a.story, "\n  "), a.person.sees())
					}
					if a.opened != nil && !a.reads {
						seen[a.person.hasKitInTheHead()]++
					}
				}
			}
			if seen[true] > 0 != test.with || seen[false] > 0 != test.without {
				t.Errorf("%d screens of a job have Kit and %d have none", seen[true], seen[false])
			}
		})
	}
}
