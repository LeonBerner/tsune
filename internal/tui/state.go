// Package tui has the screens of the terminal interface.
package tui

import (
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

type state struct {
	inbox         Inbox
	width, height int
	profile       colorprofile.Profile
	ground        ground
	behind        ansi.RGBColor

	jobOnScreen
	browsing browsing
	skipped  []questionOfJob
	// settled has the questions that got their answer, so that an old list cannot bring them back.
	settled []questionOfJob

	typed string
	// still is the line that the person sees while they type a number.
	still line

	reads     bool
	readAbove int
	// chosen is the last place that a key showed, and a new size of the window goes back to it.
	chosen  place
	reading reading
	help    bool

	answer answer
	// attempts counts each answer that a person started.
	attempts int
	quiet    quiet
	pull     pull
	output   output
}

// jobOnScreen has all that comes back when a person returns from the other lists.
type jobOnScreen struct {
	// open is the job as the person saw it, also after it left the inbox or asked something new.
	open *tsunev1.Job
	// page is what GetJob said about the question of open, and it is nil before the first answer.
	page *tsunev1.GetJobResponse
	// planned has the jobs of page that an approval starts, and it is nil if there are none.
	planned *textView
	// above is how many rows of the line are above the window.
	above int
	// wantsChange lasts until another question opens, so that a person who goes back keeps the change.
	wantsChange bool
	// change is nil until the server gave the change of the question of open.
	change *textView
	// changeRead is what change shows.
	changeRead *tsunev1.GetGateChangeResponse
	// kitLeft lasts until another job opens or the window changes, so that news moves the open job at most once.
	kitLeft bool
}

// questionOfJob names one question of a job. A skipped one lasts until the job asks something new.
type questionOfJob struct {
	job      string
	question jobwords.Question
}

// line has the jobs beside the open one, and total also counts those that the server did not send.
type line struct {
	jobs  []*tsunev1.Job
	total int
}

type notice string

const (
	noNotice    notice = ""
	leftInbox   notice = "Somebody answered this job"
	newQuestion notice = "This job asks something new"
	goneJob     notice = "The server does not show this job now"
)

func update(before state, message tea.Msg) (state, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		return before.takesSize(message)
	case tea.ColorProfileMsg:
		before.profile = message.Profile
	case tea.BackgroundColorMsg:
		// The library gives no color for an answer that it cannot read.
		if message.Color != nil {
			before.ground, before.behind = groundOf(message), rgbOf(message)
		}
	case Inbox:
		after, timer := before.gets(message)
		after = after.comparesReading()
		if after.answer.step != closed || before.answer.step == closed {
			after = after.goesBackTo(before.here())
		}
		return after.inWindow(), timer
	case tea.KeyPressMsg:
		return before.takesKey(message.String())
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg:
		return before.takesDisturbance()
	case tea.ResumeMsg:
		return before.takesDisturbance()
	case momentPassed:
		return before.takesMoment(message.number), nil
	case questionCame:
		after, timer := before.takesQuestion(message)
		return after.inWindow(), timer
	case answerCame:
		return before.takesAnswer(message)
	case pullOpened:
		before = before.takesPull(message)
	case keyWasQuiet:
		before.pull.held = before.pull.held && message.holds != before.pull.holds
	}
	return before.inWindow(), nil
}

// takesSize asks for a new quiet moment before a confirmation that the person could not see.
func (s state) takesSize(size tea.WindowSizeMsg) (state, tea.Cmd) {
	saw := s.takesYes()
	s.width, s.height = size.Width, size.Height
	s.kitLeft, s.browsing.left.kitLeft = false, false
	s = s.goesBackTo(s.chosen).inWindow()
	if !saw && s.takesYes() && !s.answer.saidYes {
		return s.waitsForQuiet(quietBeforeAYes)
	}
	return s, nil
}

func (s state) gets(inbox Inbox) (state, tea.Cmd) {
	wasLost := s.isLost()
	if inbox.List == nil && s.answer.step == sending {
		inbox.List = s.inbox.List
	}
	hasNewPage := inbox.Page.Read != s.inbox.Page.Read
	s.inbox = inbox
	if inbox.List == nil {
		return s.goesBack(), nil
	}
	s.skipped = slices.DeleteFunc(slices.Clone(s.skipped), func(skipped questionOfJob) bool {
		job := s.current(skipped.job)
		return job != nil && jobwords.QuestionOf(job) != skipped.question
	})
	if s.browses() {
		return s.takesJob(), nil
	}
	s.inbox.Jobs = Jobs{}
	if s.open == nil {
		return s.opensNext(), nil
	}
	if s.answer.step == asking || s.answer.step == confirming {
		if after, timer := s.comparesNews(hasNewPage); after.answer.step == closed {
			return after, timer
		}
	}
	if job := s.current(s.open.GetId()); job != nil && s.answer.step == noAnswer && s.notice() == noNotice {
		s.open = job
	}
	// The page of a question that was read again is newer than the last one of the inbox.
	if hasNewPage || s.page == nil {
		s = s.takesPage()
	}
	s = s.takesChange()
	if s.answer.step == confirming && wasLost != s.isLost() {
		s.answer.saidYes = false
		return s.waitsForQuiet(quietBeforeAYes)
	}
	return s, nil
}

// takesPage leaves out a late answer for another job, and one that belongs to a question that the person does not see.
func (s state) takesPage() state {
	page := s.inbox.Page
	if s.open != nil && page.Job == s.open.GetId() && page.Read != nil && jobwords.QuestionOf(page.Read.GetJob()) == jobwords.QuestionOf(s.open) {
		if _, _, asks := s.gate(); asks && s.page != page.Read {
			s.planned = plannedOf(page.Read.GetJob().GetGate())
		}
		s.page = page.Read
	}
	return s
}

func (s state) gate() (job, run string, asks bool) {
	question := jobwords.QuestionOf(s.open)
	if s.open == nil || question.Kind != jobwords.Approve {
		return "", "", false
	}
	return s.open.GetId(), question.Value, true
}

func (s state) changeToRead() (job, run string) {
	if job, run, _ = s.gate(); !s.wantsChange || run == "" {
		return "", ""
	}
	return job, run
}

// takesChange has the rule of takesPage. The run in the answer decides, because the job can go on while the server reads.
func (s state) takesChange() state {
	read := s.inbox.Change.Read
	if _, run, _ := s.gate(); s.change == nil && s.isAnswered() && read != nil && run != "" && read.GetRunId() == run {
		s.change, s.changeRead = viewOf(read), read
	}
	return s
}

func (s state) presses(key string) state {
	if s.inbox.List == nil || s.tooSmall() {
		return s
	}
	_, notNumber := strconv.Atoi(key)
	now := s.situation()
	switch {
	case now.screen == typesNumber:
		switch {
		case notNumber == nil:
			return s.types(key)
		case key == "enter":
			return s.opensNumber(s.typed)
		case key == "esc":
			s.typed = ""
		}
		return s
	case now.screen == atConfirmation && slices.Contains([]string{"up", "down", "pgup", "pgdown"}, key):
		c, _ := s.confirmed()
		page := max(c.room-1, 1)
		s.answer.above += map[string]int{"up": -1, "down": 1, "pgup": -page, "pgdown": page}[key]
		return s
	case now.screen == atNotice && key != "?" && s.answer.step == closed && (!s.quiet.passed || key == "y"):
		return s
	case now.screen == atNotice && key != "?" && s.answer.ending.hasWords:
		return s.goesOn()
	case now.screen != inHelp && now.screen != onItsWay && now.screen != atAddress && (key == "up" || key == "down"):
		return s.scrolls(map[string]int{"up": -1, "down": 1}[key])
	case now.screen == atNotice && key != "?":
		return s.goesOn()
	case (now.screen == atJob || now.screen == inJobs) && notNumber == nil:
		s.still = s.line()
		return s.types(key)
	}
	if acts, works := now.actionOf(key); works {
		return acts(s)
	}
	return s
}

func (s state) opensQuestion() state {
	s.reads, s.readAbove, s.wantsChange, s.reading = true, 0, true, reading{}
	return s.takesChange().comparesReading()
}

// onePage keeps one line of the old one, so that a person finds their place.
func (s state) onePage() int {
	if s.readsOutput() {
		return max(s.outputView().rows-1, 1)
	}
	return max(s.linesOfQuestion()-1, 1)
}

func (s state) goesToFile(by int) state {
	above := s.rowsOfQuestion() - s.change.rows()
	if row, found := s.change.stop(s.readAbove-above, by); found {
		s.readAbove = above + row
	}
	return s
}

func (s state) scrolls(by int) state {
	if s.readsOutput() {
		return s.scrollsOutput(by)
	}
	if s.reads {
		s.readAbove += by
	} else {
		s.above += by
	}
	return s
}

// types opens a job at once if no other number on the screen starts with the digits.
func (s state) types(digit string) state {
	s.typed += digit
	if number, err := strconv.Atoi(s.typed); err == nil && number > 0 && number*10 <= s.rowsShown() {
		return s
	}
	return s.opensNumber(s.typed)
}

func (s state) opensNumber(typed string) state {
	number, err := strconv.Atoi(typed)
	if err != nil || number < 1 || number > s.rowsShown() {
		s.typed = ""
		return s
	}
	named := s.line().jobs[s.above+number-1]
	s.typed = ""
	if s.browses() {
		return s.opensFromJobs(named)
	}
	if job := s.current(named.GetId()); job != nil {
		named = job
	}
	return s.opens(named)
}

func (s state) skips() state {
	id := s.open.GetId()
	others := slices.DeleteFunc(slices.Clone(s.skipped), func(skipped questionOfJob) bool { return skipped.job == id })
	s.skipped = append(others, questionOfJob{id, jobwords.QuestionOf(s.open)})
	return s.opensNext()
}

// goesOn is the only way from a question that is gone to the next one, so that no key for the old one reaches it.
func (s state) goesOn() state {
	how := s.answer.ending
	isOnScreen := s.answer.step == closed && how.outcome == 0 && how.notice != leftInbox
	s = s.goesBack()
	if isOnScreen {
		return s
	}
	if job := s.current(s.open.GetId()); job != nil {
		return s.opens(job)
	}
	return s.opensNext()
}

func (s state) opensNext() state {
	s.open = nil
	if jobs := s.line().jobs; len(jobs) > 0 {
		return s.opens(jobs[0])
	}
	return s.opens(nil)
}

func (s state) opens(job *tsunev1.Job) state {
	s.jobOnScreen, s.reads, s.readAbove, s.output = jobOnScreen{open: job}, false, 0, output{}
	return s.takesPage()
}

// current is nil also for a question that got its answer.
func (s state) current(id string) *tsunev1.Job {
	if job := s.listed(id); job != nil && !s.isSettled(job) {
		return job
	}
	return nil
}

func (s state) listed(id string) *tsunev1.Job {
	for _, job := range s.inbox.List.GetJobs() {
		if job.GetId() == id {
			return job
		}
	}
	return nil
}

func (s state) notice() notice {
	if s.browses() {
		if page := s.inbox.Page; s.open != nil && page.Job == s.open.GetId() && page.Gone {
			return goneJob
		}
		return noNotice
	}
	if s.open == nil || s.answer.step != noAnswer {
		return s.answer.ending.notice
	}
	switch job := s.listed(s.open.GetId()); {
	case job == nil || s.isSettled(s.open):
		return leftInbox
	case s.isSettled(job):
		return noNotice
	case jobwords.QuestionOf(job) != jobwords.QuestionOf(s.open):
		return newQuestion
	}
	return noNotice
}

// line has the order of the server, and then the skipped jobs in the order of the skips.
func (s state) line() line {
	if s.typed != "" {
		return s.still
	}
	if s.browses() {
		jobs := s.jobsOfList()
		return line{jobs, len(jobs)}
	}
	places := make(map[string]int, len(s.skipped))
	for i, skipped := range s.skipped {
		places[skipped.job] = i
	}
	last := make([]*tsunev1.Job, len(s.skipped))
	all := line{total: int(s.inbox.List.GetTotal()) - s.settledInList()}
	for _, job := range s.inbox.List.GetJobs() {
		place, isSkipped := places[job.GetId()]
		switch {
		case s.isSettled(job):
		case s.open != nil && job.GetId() == s.open.GetId():
			all.total--
		case isSkipped:
			last[place] = job
		default:
			all.jobs = append(all.jobs, job)
		}
	}
	all.jobs = append(all.jobs, slices.DeleteFunc(last, func(job *tsunev1.Job) bool { return job == nil })...)
	all.total = max(all.total, len(all.jobs))
	return all
}

func (s state) settledInList() (count int) {
	for _, job := range s.inbox.List.GetJobs() {
		if s.isSettled(job) {
			count++
		}
	}
	return count
}

func (s state) inWindow() state {
	if s.answer.step == confirming || s.answer.step == sending {
		c, _ := s.confirmed()
		s.answer.above = between(0, s.answer.above, len(c.rest)-c.room)
	}
	s.kitLeft = s.kitLeft || !s.hasRoomForSmallKit()
	if shown := s.rowsShown(); shown > 0 {
		s.above = between(0, s.above, len(s.line().jobs)-shown)
	} else {
		s.above = 0
	}
	if s.reads {
		s = s.laidOut()
		s.readAbove = between(0, s.readAbove, s.rowsOfQuestion()-s.linesOfQuestion())
	}
	return s.takesOutput()
}

// laidOut gives the long texts their rows, which each key would count again.
func (s state) laidOut() state {
	s.planned, s.change = s.planned.in(s.columns()), s.change.in(s.columns())
	return s
}

func between(least, value, most int) int { return max(least, min(value, most)) }
