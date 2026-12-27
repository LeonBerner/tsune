package tui

import (
	"slices"
	"time"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	// The last line has y, esc and q from this width on.
	leastWidthOfAnswer = 29
	leastScroll        = 2
)

// confirmation has the rows that always stand there, and between them the rows that scroll.
type confirmation struct {
	above, rest, below []string
	// room is for the rest.
	room int
}

func (c confirmation) scrolls() bool { return len(c.rest) > c.room }

// confirmationOf fits only if a person sees at once which job it is, at which step, and what a yes does.
func (s state) confirmationOf(job *tsunev1.Job, decision jobwords.Decision) (c confirmation, fits bool) {
	if s.width < leastWidthOfAnswer || s.tooSmall() {
		return confirmation{}, false
	}
	title, columns := named(oneLine(job.GetTitle())), s.columns()-termtext.Width(quoteBar)
	inFull, inOneLine := s.titleBehindBar(slices.Collect(wrapped(title, columns))), s.titleBehindBar([]string{cut(title, columns)})
	question := s.indented(bold(s.palette().needs), slices.Collect(wrapped(decision.Asks(oneLine(job.GetId()), 0), s.columns()))...)
	facts := append(s.labeled("repo", job.GetRepository()), margin+cut("The change   "+s.changeInShort(), s.columns()))
	effect := append(s.labeled("step", job.GetGate().GetStep()), s.wrappedLines(decision.IfYes("", 0))...)
	if decision == jobwords.Approval {
		effect = append(effect, s.wrappedLines(jobsStarted(job.GetGate())...)...)
	}
	arranged := func(title, rest []string, gap ...string) confirmation {
		c := confirmation{above: slices.Concat(gap, question, gap, title), rest: rest, below: slices.Concat(gap, effect)}
		c.room = s.room() - len(c.above) - len(c.below)
		return c
	}
	for _, c := range []confirmation{arranged(inFull, facts, ""), arranged(inFull, facts)} {
		if !c.scrolls() {
			return c, true
		}
	}
	if len(inFull) > 1 {
		facts = slices.Concat(facts, inFull)
	}
	for _, c := range []confirmation{arranged(inOneLine, facts, ""), arranged(inOneLine, facts)} {
		if c.room >= leastScroll {
			return c, true
		}
	}
	return confirmation{}, false
}

func jobsStarted(gate *tsunev1.Gate) []string {
	starts := jobwords.StartsOf(gate)
	switch {
	case starts == "":
		return []string{"The server names no job that an approval starts"}
	case slices.ContainsFunc(gate.GetTriggers(), func(trigger *tsunev1.GateTrigger) bool { return trigger.GetMissing() || trigger.GetInvalid() != "" }):
		return []string{starts, "Nobody knows all of these jobs yet"}
	}
	return []string{starts}
}

func (s state) changeInShort() string {
	if s.change == nil {
		return "unknown"
	}
	return s.change.summary
}

func (s state) wrappedLines(texts ...string) (lines []string) {
	for _, text := range texts {
		lines = append(lines, s.indented(nil, slices.Collect(wrapped(text, s.columns()))...)...)
	}
	return lines
}

// labeled puts a name of others behind a bar, so that it cannot look like a line of Tsune.
func (s state) labeled(label, name string) []string {
	text := oneLine(name)
	view := (&textView{lines: []textLine{{kind: quoteLine, label: label, text: text, ascii: isPlainASCII(text)}}}).in(s.columns())
	return s.indentedRows(view.draw(0, view.rows(), s.palette()))
}

func (s state) confirmed() (confirmation, bool) {
	return s.confirmationOf(s.answer.question.Page().GetJob(), s.answer.decision)
}

func (s state) confirmationScreen() []string {
	c, fits := s.confirmed()
	if !fits {
		return s.withoutRoom()
	}
	last := min(s.answer.above+c.room, len(c.rest))
	return slices.Concat(c.above, c.rest[min(s.answer.above, last):last], c.below)
}

func (s state) withoutRoom() []string {
	lines, _ := linesWithMark("The window is too small to show what your answer does. Make it larger", s.columns(), s.room())
	return s.indented(nil, lines...)
}

func (s state) endingScreen(at time.Time) []string {
	how, second := s.answer.ending, s.palette().second
	title := s.titleBehindBar([]string{cut(named(oneLine(s.open.GetTitle())), s.columns()-termtext.Width(quoteBar))})
	said, after := s.wrappedLines(s.whatBecame()), s.stateNow()
	head := slices.Concat([]string{""}, title, []string{s.about(at), ""}, said)
	if s.room() < len(head)+len(after)+min(len(how.reason), 2) {
		head = append(title, said...)
	}
	var reason []string
	if how.reason != "" {
		lines, _ := linesWithMark(how.reason, s.columns()-termtext.Width(quoteBar), max(s.room()-len(head)-len(after), 1))
		for _, line := range lines {
			reason = append(reason, margin+painted(second, quoteBar)+line)
		}
	}
	all := slices.Concat(head, reason, after)
	return all[:min(len(all), s.room())]
}

func (s state) whatBecame() string {
	yours := "your " + s.answer.decision.Noun()
	switch how := s.answer.ending; how.outcome {
	case Taken:
		done := map[jobwords.Decision]string{jobwords.Approval: "Approved. ", jobwords.Denial: "Denied. "}
		return done[s.answer.decision] + s.answer.decision.IfYes("", 0)
	case Refused:
		return "Tsune refused " + yours + ":"
	case NotKnown, NotClear:
		came := map[Outcome]string{NotKnown: "No answer came.", NotClear: "The server gave no clear answer."}
		return came[how.outcome] + " Tsune may have taken " + yours + ", and the terminal does not send it again."
	default:
		if how.notice == leftInbox {
			return "Nothing went out, because the job moved on."
		}
		return "Nothing went out, because Tsune could not read the question again."
	}
}

// movedOn is false if nobody knows whether the job still waits at the question of open.
func (s state) movedOn() bool {
	how := s.answer.ending
	return how.outcome == Taken || how.page != nil && jobwords.QuestionOf(how.page.GetJob()) != jobwords.QuestionOf(s.open)
}

// stateNow has a name of others, so a bar stands before each row after the first one.
func (s state) stateNow() []string {
	job := s.answer.ending.page.GetJob()
	if job == nil {
		return nil
	}
	text := "The state of the job is now " + jobwords.State(job.GetState()) + "."
	if gate := job.GetGate(); gate.GetDecision() != tsunev1.GateDecision_GATE_DECISION_UNSPECIFIED {
		text += " At the gate, " + jobwords.WhoDecided(oneLine(gate.GetDecidedBy()), gate.GetDecision()) + "."
	}
	rows := slices.Collect(wrapped(text, s.columns()-termtext.Width(barOfTheRest)))
	for i := range rows[1:] {
		rows[i+1] = painted(s.palette().second, barOfTheRest) + rows[i+1]
	}
	return s.indented(nil, rows...)
}

func (s state) statusOfAnswer() string {
	yours := s.answer.decision.Noun()
	switch s.answer.step {
	case asking:
		return s.firstThatFits("Tsune reads the question again before you confirm your "+yours, "Tsune reads the question again")
	case sending:
		return s.firstThatFits("Tsune sends your "+yours, "Tsune sends it")
	case confirming:
		switch {
		case s.isLost():
			return s.firstThatFits("There is no connection, so y sends nothing now", "There is no connection", "no connection")
		case s.answer.wasNotAlone:
			const nothing = "Nothing went out. Wait a moment, then press only y"
			return s.firstThatFits(nothing+" to "+s.answer.decision.Verb(), nothing, "Not sent. Press only y", "Press only y")
		}
	}
	return ""
}
