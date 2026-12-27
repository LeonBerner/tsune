package tui

import (
	"fmt"
	"slices"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	keyOfOutput = "l"

	leastOutput = 4
	// The reason of a failed read never takes the whole window.
	linesAfterOutput = 4

	outputEnds = "The output ends here."
)

// output is what the person reads of a step. It has no step while nobody reads one.
type output struct {
	run, step string
	// shown can be older than the last answer, so that the lines that the person reads stay.
	shown Printed
	top   outputPlace
	// follows says that the person is at the end.
	follows bool
}

func (s state) readsOutput() bool { return s.output.step != "" }

// progress is also up to date when the job asks something new, because the output has nothing to do with the question.
func (s state) progress() []*tsunev1.StepProgress {
	if page := s.inbox.Page; s.open != nil && page.Job == s.open.GetId() && page.Read != nil {
		return page.Read.GetProgress()
	}
	return s.page.GetProgress()
}

// hasOutput leaves out a gate, because it prints nothing.
func hasOutput(step *tsunev1.StepProgress) bool {
	return step.GetRunId() != "" && step.GetName() != "" && !isGate(step)
}

// isGate goes by the start for the three states that a step can also have, because a gate has none.
func isGate(step *tsunev1.StepProgress) bool {
	switch step.GetState() {
	case tsunev1.StepState_STEP_STATE_WAITING, tsunev1.StepState_STEP_STATE_APPROVED, tsunev1.StepState_STEP_STATE_DENIED:
		return true
	case tsunev1.StepState_STEP_STATE_FAILED, tsunev1.StepState_STEP_STATE_TIMED_OUT, tsunev1.StepState_STEP_STATE_CANCELLED:
		return step.GetStartedAt() == nil
	}
	return false
}

// stepToRead is the last step that failed, else the one that works, else the last one that ran.
func stepToRead(steps []*tsunev1.StepProgress) (step *tsunev1.StepProgress) {
	most := 0
	for _, one := range steps {
		matters := 1
		switch one.GetState() {
		case tsunev1.StepState_STEP_STATE_FAILED, tsunev1.StepState_STEP_STATE_TIMED_OUT:
			matters = 3
		case tsunev1.StepState_STEP_STATE_RUNNING:
			matters = 2
		}
		if hasOutput(one) && matters >= most {
			step, most = one, matters
		}
	}
	return step
}

func (s state) opensOutput() state { return s.readsStep(stepToRead(s.progress())) }

func (s state) readsStep(step *tsunev1.StepProgress) state {
	if step != nil {
		s.output = output{run: step.GetRunId(), step: step.GetName(), follows: true}
	}
	return s
}

func (s state) placeOfStep() int {
	return slices.IndexFunc(s.progress(), func(step *tsunev1.StepProgress) bool { return step.GetName() == s.output.step })
}

// stepBeside is nil if no step before or after this one has an output.
func (s state) stepBeside(by int) *tsunev1.StepProgress {
	steps, at := s.progress(), s.placeOfStep()
	if at < 0 {
		return nil
	}
	for at += by; at >= 0 && at < len(steps); at += by {
		if hasOutput(steps[at]) {
			return steps[at]
		}
	}
	return nil
}

func (s state) goesToStep(by int) state { return s.readsStep(s.stepBeside(by)) }

func (s state) lastOutput() Output {
	if last := s.inbox.Output; last.Run == s.output.run && last.Step == s.output.step {
		return last
	}
	return Output{}
}

// takesOutput keeps the older text while the newer one does not have the lines that the person reads.
func (s state) takesOutput() state {
	if !s.readsOutput() {
		return s
	}
	last := s.lastOutput().Printed
	if s.output.follows || last.first <= max(s.output.top.line, s.output.shown.first) {
		s.output.shown = last
	}
	view := s.outputView()
	if end := view.end(); s.output.follows || !s.missesLines() && !s.output.top.isBefore(end) {
		s.output.top, s.output.follows = end, true
	} else {
		s.output.top = view.inside(s.output.top)
	}
	return s
}

// missesLines says that the lines between the text on the screen and the end are gone.
func (s state) missesLines() bool { return s.output.shown.first != s.lastOutput().Printed.first }

func (s state) scrollsOutput(by int) state {
	s.output.top, s.output.follows = s.outputView().moved(s.output.top, by), false
	return s
}

func (s state) goesToStart() state {
	s.output.top, s.output.follows = s.outputView().start(), false
	return s
}

func (s state) goesToEnd() state {
	s.output.follows = true
	return s
}

func (s state) headOfOutput() []string {
	above, line := s.whyEnded(), s.stepInWords()
	title := s.titleBehindBar([]string{cut(named(oneLine(s.open.GetTitle())), s.columns()-termtext.Width(quoteBar))})
	if head := slices.Concat(above, []string{""}, title, []string{line, ""}); s.room()-len(head) >= leastOutput {
		return head
	}
	return append(above, line)
}

func (s state) stepInWords() string {
	steps, at, second := s.progress(), s.placeOfStep(), s.palette().second
	var rest []part
	if at >= 0 {
		switch step := steps[at]; {
		case step.GetRunId() != s.output.run:
			rest = append(rest, part{second, "   from an earlier run"})
		case s.stepStillWorks() && s.lastOutput().State >= OutputComplete:
			// The run ended, and the server did not give the new state of the step yet.
		default:
			_, _, _, style := markOf(step).look(s.palette())
			rest = append(rest, part{style, "   " + jobwords.StepWord(step.GetState())})
		}
		rest = append(rest, part{second, fmt.Sprintf("   step %d of %d", at+1, len(steps))})
	}
	const before = "Output of "
	name := cut(oneLine(s.output.step), max(s.columns()-len(before)-widthOf(rest), leastTitle))
	return margin + drawn(cutParts(append([]part{{bold(nil), before + name}}, rest...), s.columns()))
}

func (s state) outputView() outputView {
	view := outputView{printed: s.output.shown, columns: s.columns(), rows: max(s.room()-len(s.headOfOutput()), 1)}
	if s.output.shown.first > 0 {
		const start = "The start of this output is not here, because the terminal keeps at most the last 1 MiB of a step. For more of it, use this command:"
		command := "tsune job log " + oneLine(s.open.GetId()) + " --run " + oneLine(s.output.run)
		view.above = slices.Concat(s.sentence(start, false, len(start)), s.sentence(command, false, linesAfterOutput), []string{""})
	}
	text, again := s.afterOutput()
	view.below = s.sentence(text, again, linesAfterOutput)
	if text == outputEnds {
		view.below = s.indented(s.palette().second, cut(text, s.columns()))
	}
	switch {
	case s.output.shown.isEmpty():
	case view.rows < leastOutput:
		view.below = nil
	default:
		view.below = append([]string{""}, view.below...)
	}
	return view
}

// afterOutput says why the text ends there, and it never says that it is complete before the server does.
func (s state) afterOutput() (text string, again bool) {
	last, isEmpty := s.lastOutput(), s.output.shown.isEmpty()
	what := "more of the output"
	if isEmpty {
		what = "the output"
	}
	switch {
	case !isEmpty && s.missesLines():
		return "Some lines after this one are not here, because newer ones took their place. G goes to the end.", false
	case last.State == OutputGone:
		return "The server has no output of this run now. It deletes the output of an old run, as its setting server.retention_days says.", false
	case last.State == OutputComplete && isEmpty:
		return "Tsune has no output of this step.", false
	case last.State == OutputComplete:
		return outputEnds, false
	case last.Reason != "":
		return "Tsune could not read " + what + ": " + last.Reason, !last.Ended && !s.inbox.Ended
	case s.inbox.Ended:
		return "Tsune does not read " + what + ", because the connection ended.", false
	case !s.inbox.LostSince.IsZero():
		return "Tsune reads " + what + " when the connection is back.", false
	case last.State != OutputGoesOn:
		return "Tsune reads " + what + ".", false
	case s.stepStillWorks() && isEmpty:
		return "Tsune has no output of this step. New output shows here.", false
	case s.stepStillWorks():
		return "The step still works. New output shows here.", false
	case isEmpty:
		return "Tsune has no output of this step.", false
	}
	return "The step ended, and its run goes on.", false
}

func (s state) stepStillWorks() bool {
	at := s.placeOfStep()
	if at < 0 {
		return false
	}
	step := s.progress()[at]
	return step.GetRunId() == s.output.run && step.GetState() == tsunev1.StepState_STEP_STATE_RUNNING
}

func (s state) outputScreen() []string {
	rows, _, _ := s.outputView().draw(s.output.top, s.palette())
	return append(s.headOfOutput(), rows...)
}

func (s state) placeInOutput() string {
	_, first, last := s.outputView().draw(s.output.top, s.palette())
	if first == 0 {
		return ""
	}
	answer := s.lastOutput()
	place := fmt.Sprintf("Lines %d to %d of %d", first, last, max(s.output.shown.count(), answer.Printed.count()))
	if answer.State < OutputGoesOn {
		place += " until now"
	}
	if s.output.follows && answer.State == OutputGoesOn && answer.Reason == "" && !s.isLost() && s.stepStillWorks() {
		return s.firstThatFits(place+"   Follows the output", place)
	}
	return place
}
