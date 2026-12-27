package tui

import (
	"fmt"
	"slices"
	"time"

	"github.com/charmbracelet/x/ansi"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

type listOfJobs int

const (
	theInbox listOfJobs = iota
	workingJobs
	endedJobs
)

// A failed job also stands in the inbox, but a person who looks for how a job ended looks here.
var groupsOfList = map[listOfJobs][]tsunev1.JobGroup{
	workingJobs: {tsunev1.JobGroup_JOB_GROUP_WORKING},
	endedJobs:   {tsunev1.JobGroup_JOB_GROUP_FAILED, tsunev1.JobGroup_JOB_GROUP_ENDED},
}

const (
	commandForTheRest = "tsune job list --all"
	leastRows         = 3
)

// browsing is the zero value in the inbox.
type browsing struct {
	list listOfJobs
	// above is the place in the list while a job of it is open.
	above int
	// left is what the inbox showed.
	left jobOnScreen
}

func (s state) browses() bool { return s.browsing.list != theInbox }

func (s state) showsJobs() bool { return s.browses() && s.open == nil }

func (s state) jobsOfList() (jobs []*tsunev1.Job) {
	for _, job := range s.inbox.Jobs.List.GetJobs() {
		if slices.Contains(groupsOfList[s.browsing.list], job.GetGroup()) {
			jobs = append(jobs, job)
		}
	}
	return jobs
}

func (s state) opensJobs(list listOfJobs) state {
	if !s.browses() {
		s.browsing.left = s.jobOnScreen
	}
	s.browsing.list, s.jobOnScreen = list, jobOnScreen{}
	return s
}

func (s state) opensFromJobs(job *tsunev1.Job) state {
	s.browsing.above, s.jobOnScreen = s.above, jobOnScreen{open: job}
	return s.takesJob()
}

func (s state) goesToJobs() state {
	s.jobOnScreen = jobOnScreen{above: s.browsing.above}
	return s
}

// goesToInbox forgets the jobs, because nobody reads them again until the person comes back.
func (s state) goesToInbox() state {
	s.inbox.Jobs = Jobs{}
	s.jobOnScreen, s.browsing, s.kitLeft = s.browsing.left, browsing{}, false
	if s.open == nil {
		return s.opensNext()
	}
	if job := s.current(s.open.GetId()); job != nil && s.notice() == noNotice {
		s.open = job
	}
	return s
}

// takesJob needs no rule about the question of the job, because nobody can answer one here.
func (s state) takesJob() state {
	if s.open == nil {
		return s
	}
	if page := s.inbox.Page; page.Job == s.open.GetId() && page.Read.GetJob() != nil {
		s.open, s.page = page.Read.GetJob(), page.Read
		return s
	}
	for _, job := range s.inbox.Jobs.List.GetJobs() {
		if job.GetId() == s.open.GetId() {
			s.open = job
		}
	}
	return s
}

func (s state) toneInJobs(job *tsunev1.Job) ansi.Style {
	if job.GetState() == tsunev1.JobState_JOB_STATE_FAILED {
		return s.palette().stopped
	}
	return nil
}

func (s state) jobsScreen(at time.Time) []string {
	above, below := s.aroundJobs()
	return slices.Concat(above, s.shownRows(at), below)
}

func (s state) aroundJobs() (above, below []string) {
	heading, count := "Working", ""
	if s.browsing.list == endedJobs {
		heading = "Ended"
	}
	shown, all := len(s.line().jobs), len(s.line().jobs)
	if s.browsing.list == endedJobs {
		all = max(all, int(s.inbox.Jobs.List.GetDoneTotal()))
	}
	switch {
	case shown == 0:
	case shown < all:
		count = fmt.Sprintf(" %d of %d", shown, all)
	default:
		count = fmt.Sprintf(" %d", all)
	}
	above = s.whyEnded()
	if s.room() > leastRows {
		above = append(above, "")
	}
	above = append(above, margin+painted(bold(nil), heading)+painted(s.palette().second, count))
	switch {
	case shown == 0:
		return above, s.sentence(s.insteadOfJobs(), false, max(s.room()-len(above), 1))
	case s.columns() < leastRow:
		return above, s.sentence("The window is too narrow for the list.", false, max(s.room()-len(above), 1))
	case shown < all:
		below = s.whereTheRestIs(shown, all)
		if s.room()-len(above)-len(below) < leastRows {
			below = nil
		}
	}
	return above, below
}

func (s state) whereTheRestIs(shown, all int) []string {
	const rest = "For the rest: "
	for _, text := range []string{fmt.Sprintf("The newest %d of %d are here. ", shown, all) + rest + commandForTheRest, rest + commandForTheRest} {
		if termtext.Width(text) <= s.columns() {
			return append([]string{""}, s.indented(s.palette().second, text)...)
		}
	}
	return slices.Concat([]string{""}, s.sentence(rest, false, 1), s.sentence(commandForTheRest, false, len(commandForTheRest)))
}

// insteadOfJobs never says that there is no job before the server said so.
func (s state) insteadOfJobs() string {
	jobs := s.inbox.Jobs
	switch {
	case jobs.List != nil && s.browsing.list == workingJobs:
		return "No job works now."
	case jobs.List != nil:
		return "No job ended yet."
	case jobs.Reason != "":
		return "Tsune could not read the jobs."
	case s.inbox.Ended:
		return "Tsune did not read the jobs, because the connection ended."
	case !s.inbox.LostSince.IsZero():
		return "Tsune reads the jobs when the connection is back."
	}
	return "Tsune reads the jobs."
}

func (s state) jobOfList(at time.Time) []string {
	above := s.whyEnded()
	var texts []string
	if s.page != nil {
		texts = asked(jobwords.WhyItStands(s.page))
	}
	if s.open.GetGroup() == tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON {
		texts = []string{"This job needs a person now. Its question is in the inbox."}
	}
	room := s.room() - len(above)
	lines := append(above, s.headOfJob(at, room-min(len(texts), 1))...)
	for _, text := range texts {
		reason, _ := linesWithMark(text, min(s.columns(), widestReason), s.room()-len(lines))
		lines = append(lines, s.indented(nil, reason...)...)
	}
	return lines
}
