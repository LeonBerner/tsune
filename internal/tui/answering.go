package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

const (
	// A text that somebody pastes can hold each key of an answer, so a yes counts only after a moment with no key.
	quietBeforeAYes = 300 * time.Millisecond
	// The first letter of a word can be a y, so a yes also waits for the next key.
	quietAfterAYes = 100 * time.Millisecond
)

type answerStep int

const (
	noAnswer answerStep = iota
	asking
	confirming
	sending
	// closed says how it ended, until a key goes on.
	closed
)

// answer is what the person does about the question of open. Only one is open at a time.
type answer struct {
	step answerStep
	// attempt tells the late message of an older answer apart.
	attempt  int
	decision jobwords.Decision
	question Question
	// above is how many rows of the confirmation are above its window.
	above int
	// saidYes is true until the answer goes out, or until another key stops it.
	saidYes bool
	// wasNotAlone is true after a yes that did not count.
	wasNotAlone bool
	ending      ending
}

// ending is the zero value if the screen shows a new question, and notice says so.
type ending struct {
	notice notice
	// outcome is 0 if no answer went out.
	outcome  Outcome
	reason   string
	page     *tsunev1.GetJobResponse
	hasWords bool
}

// quiet is the time with no key and no paste. A new number makes the timer before it worthless.
type quiet struct {
	number int
	passed bool
}

type momentPassed struct{ number int }

type questionCame struct {
	attempt  int
	question Question
	none     NoQuestion
}

type answerCame struct {
	attempt  int
	answered Answered
}

func (s state) waitsForQuiet(wait time.Duration) (state, tea.Cmd) {
	s.quiet = quiet{number: s.quiet.number + 1}
	number := s.quiet.number
	return s, tea.Tick(wait, func(time.Time) tea.Msg { return momentPassed{number} })
}

func (s state) takesMoment(number int) state {
	switch {
	case number != s.quiet.number:
	case s.answer.step == confirming && s.answer.saidYes:
		s.answer.step, s.answer.saidYes = sending, false
	default:
		s.quiet.passed = true
	}
	return s
}

// needsQuiet says that the next key can do something that nobody can take back, or that it was perhaps for the screen before.
func (s state) needsQuiet() bool { return s.answer.step == confirming || s.answer.step == closed }

// takesDisturbance is for each key and each paste.
func (s state) takesDisturbance() (state, tea.Cmd) {
	if !s.needsQuiet() {
		return s, nil
	}
	if s.answer.saidYes {
		s.answer.saidYes, s.answer.wasNotAlone = false, true
	}
	return s.waitsForQuiet(quietBeforeAYes)
}

func (s state) takesKey(key string) (state, tea.Cmd) {
	command := s.situation().commandOf(key)
	if command != nil || s.answer.saidYes {
		after, timer := s.takesDisturbance()
		return after, tea.Batch(timer, command)
	}
	after := s.presses(key).inWindow()
	if !s.reads || after.readAbove != s.readAbove {
		after.chosen = after.here()
	}
	if after.answer.saidYes {
		return after.waitsForQuiet(quietAfterAYes)
	}
	after, timer := after.takesDisturbance()
	return after, timer
}

func (s state) isLost() bool { return !s.inbox.LostSince.IsZero() || s.inbox.Ended }

func (s state) asks(decision jobwords.Decision) state {
	s.attempts++
	s.answer = answer{step: asking, attempt: s.attempts, decision: decision}
	return s
}

func (s state) saysYes() state {
	s.answer.saidYes, s.answer.wasNotAlone = s.quiet.passed, !s.quiet.passed
	return s
}

// takesYes says if the window shows what a yes does, and if the server can get it.
func (s state) takesYes() bool {
	if s.answer.step != confirming || s.isLost() {
		return false
	}
	_, fits := s.confirmed()
	return fits
}

func (s state) goesBack() state {
	s.answer = answer{}
	return s
}

func (s state) closes(how ending) (state, tea.Cmd) {
	s.answer = answer{step: closed, attempt: s.answer.attempt, decision: s.answer.decision, ending: how}
	return s.waitsForQuiet(quietBeforeAYes)
}

// turnsTo shows the question that took the place of the one that the person read.
func (s state) turnsTo(job *tsunev1.Job, page *tsunev1.GetJobResponse) (state, tea.Cmd) {
	s.open, s.page, s.planned, s.change, s.readAbove, s.chosen = job, page, nil, nil, 0, place{}
	if page != nil {
		s.planned = plannedOf(page.GetJob().GetGate())
	} else {
		s = s.takesPage()
	}
	return s.takesChange().closes(ending{notice: newQuestion})
}

func (s state) takesQuestion(came questionCame) (state, tea.Cmd) {
	if s.answer.step != asking || s.answer.attempt != came.attempt {
		return s, nil
	}
	page := came.none.Page
	if came.question != nil {
		page = came.question.Page()
	}
	job := page.GetJob()
	switch {
	case came.question != nil && s.shows(job):
		s.answer.step, s.answer.question = confirming, came.question
		return s.waitsForQuiet(quietBeforeAYes)
	case page == nil || s.shows(job):
		return s.closes(ending{reason: came.none.Reason, hasWords: true})
	}
	if jobwords.QuestionOf(job) != jobwords.QuestionOf(s.open) {
		s = s.settles()
	}
	if jobwords.QuestionOf(job).Kind == jobwords.Approve {
		return s.turnsTo(job, page)
	}
	return s.closes(ending{notice: leftInbox, reason: came.none.Reason, page: page, hasWords: true})
}

func (s state) takesAnswer(came answerCame) (state, tea.Cmd) {
	if s.answer.step != sending || s.answer.attempt != came.attempt {
		return s, nil
	}
	answered := came.answered
	if answered.Outcome != Taken && answered.Outcome != Refused {
		answered.Outcome = NotKnown
	}
	movedOn := answered.Page != nil && jobwords.QuestionOf(answered.Page.GetJob()) != jobwords.QuestionOf(s.open)
	if answered.Outcome == Taken || answered.Outcome == Refused && movedOn {
		s = s.settles()
	}
	return s.closes(ending{outcome: answered.Outcome, reason: answered.Reason, page: answered.Page, hasWords: true})
}

// settles keeps the question of open away, because an old list can still have it.
func (s state) settles() state {
	s.settled = append(slices.Clone(s.settled), questionOfJob{s.open.GetId(), jobwords.QuestionOf(s.open)})
	return s
}

func (s state) isSettled(job *tsunev1.Job) bool {
	return len(s.settled) > 0 && slices.Contains(s.settled, questionOfJob{job.GetId(), jobwords.QuestionOf(job)})
}

// shows compares each text that a person decides about, because a server can give a new one for the same run.
func (s state) shows(job *tsunev1.Job) bool {
	gate, seen := job.GetGate(), s.page.GetJob().GetGate()
	return job.GetId() == s.open.GetId() && s.showsTextOf(job) &&
		gate.GetSendBackTo() == seen.GetSendBackTo() && gate.GetApprovalRefused() == seen.GetApprovalRefused() &&
		slices.EqualFunc(gate.GetTriggers(), seen.GetTriggers(), func(one, other *tsunev1.GateTrigger) bool { return proto.Equal(one, other) })
}

// showsTextOf compares only what a list of jobs has too.
func (s state) showsTextOf(job *tsunev1.Job) bool {
	gate, seen := job.GetGate(), s.open.GetGate()
	return jobwords.QuestionOf(job) == jobwords.QuestionOf(s.open) && gate.GetMessage() == seen.GetMessage() && gate.GetDetails() == seen.GetDetails()
}

// comparesNews closes an answer that did not go out yet when its question is no longer the one that the person read.
func (s state) comparesNews(hasNewPage bool) (state, tea.Cmd) {
	page := s.inbox.Page.Read
	switch job := s.listed(s.open.GetId()); {
	case job == nil:
		return s.closes(ending{notice: leftInbox})
	case s.isSettled(job):
		// The list is older than the question.
	case !s.showsTextOf(job):
		return s.turnsTo(job, nil)
	}
	if job := page.GetJob(); hasNewPage && job.GetId() == s.open.GetId() && jobwords.QuestionOf(job) == jobwords.QuestionOf(s.open) && !s.shows(job) {
		return s.turnsTo(job, page)
	}
	return s, nil
}

// noChoice is why the keys of an answer do not work.
type noChoice int

const (
	hasChoice noChoice = iota
	noGate
	needsWebApp
	notConnected
	notRead
	noRoom
)

// needsWebApp is for a gate whose run or change nobody can know here.
func (s state) needsWebApp() bool {
	_, run, asks := s.gate()
	change := s.inbox.Change
	return asks && (run == "" || s.isAnswered() && (change.Ended && s.change == nil || change.Read.GetNoRepository()))
}

func (s state) isNotRead() bool {
	_, _, asks := s.gate()
	return asks && !s.needsWebApp() && s.change == nil
}

func (s state) choice() noChoice {
	_, _, asks := s.gate()
	switch {
	case !asks:
		return noGate
	case s.needsWebApp():
		return needsWebApp
	case s.isLost():
		return notConnected
	case s.page == nil || s.change == nil:
		return notRead
	}
	for _, decision := range []jobwords.Decision{jobwords.Approval, jobwords.Denial} {
		if _, fits := s.confirmationOf(s.page.GetJob(), decision); !fits {
			return noRoom
		}
	}
	return hasChoice
}

// whyNoAnswer is for the status line, because a low window can hide the rest of the reason.
func (s state) whyNoAnswer(choice noChoice) string {
	const keys = "a and d "
	switch choice {
	case needsWebApp:
		return s.firstThatFits("Answer this question in the web app", "Answer in the web app", "Use the web app")
	case notConnected:
		known := "There is no connection. "
		switch {
		case s.page != nil && s.change != nil:
			return s.firstThatFits("There is no connection, so "+keys+"do not work now", "There is no connection", "no connection")
		case s.change != nil:
			known += "The change is read, the jobs are not"
		case s.page != nil:
			known += "The jobs are read, the change is not"
		default:
			known += "The jobs and the change are not read"
		}
		return s.firstThatFits(known, "There is no connection", "no connection")
	case notRead:
		switch {
		case s.change != nil:
			return s.firstThatFits("The change is read. "+keys+"wait for the jobs", keys+"wait for the jobs", "Jobs not read")
		case s.page != nil:
			return s.firstThatFits(keys+"wait for the change", "Change not read")
		}
		return s.firstThatFits(keys+"wait for the jobs and the change", keys+"wait for the jobs", "Jobs not read")
	case noRoom:
		return s.firstThatFits("The window is too small for an answer", "Too small for an answer", "Too small")
	}
	if s.page.GetJob().GetGate().GetApprovalRefused() != "" {
		return s.firstThatFits("Nobody can approve this gate now")
	}
	return ""
}
