package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/LeonBerner/tsune/internal/jobwords"
)

const (
	keyOfPull    = "o"
	keyOfWorking = "w"
	keyOfEnded   = "e"
	keyOfSkip    = "s"
)

type screen int

const (
	noList screen = iota
	inHelp
	typesNumber
	readsAgain
	atConfirmation
	onItsWay
	atAddress
	inOutput
	noOpenJob
	inJobs
	atJobOfList
	atNotice
	inQuestion
	atJob
)

// situation is all that decides which keys work, so that each screen counts its rows only once for them.
type situation struct {
	screen screen
	// shown and others count the jobs beside the open one, and only those that are shown have a number.
	shown, others int
	// scrolls says that the whole question does not fit.
	scrolls bool
	files   int
	// approves, denies and takesYes say which keys of an answer work now, and answer is what a yes sends.
	approves, denies bool
	takesYes         bool
	answer           jobwords.Decision
	// opens says that there is a page of a pull request, and merges that the person must go there to answer.
	opens, merges bool
	// hasOutput says that a step has an output to read, and the others say where the person can go in it.
	hasOutput                   bool
	hasAbove, hasBelow          bool
	hasStepBefore, hasStepAfter bool
	// list says which jobs the person looks at, and it is the inbox at first.
	list listOfJobs
}

func (s state) situation() situation {
	switch {
	case s.inbox.List == nil:
		return situation{screen: noList}
	case s.answer.step == asking:
		return situation{screen: readsAgain}
	case s.answer.step == confirming:
		c, _ := s.confirmed()
		return situation{screen: atConfirmation, scrolls: c.scrolls(), takesYes: s.takesYes(), answer: s.answer.decision}
	case s.answer.step == sending:
		return situation{screen: onItsWay}
	case s.pull.step == notOpened:
		return situation{screen: atAddress}
	case s.help:
		return situation{screen: inHelp}
	case s.readsOutput():
		return situation{
			screen: inOutput, hasAbove: s.output.top != s.outputView().start(), hasBelow: !s.output.follows,
			hasStepBefore: s.stepBeside(-1) != nil, hasStepAfter: s.stepBeside(1) != nil,
		}
	case s.typed != "":
		return situation{screen: typesNumber}
	case s.showsJobs():
		return situation{screen: inJobs, list: s.browsing.list, shown: s.rowsShown(), others: len(s.line().jobs)}
	case s.browses():
		return situation{screen: atJobOfList, opens: s.hasPage(), hasOutput: stepToRead(s.progress()) != nil}
	case s.open == nil:
		return situation{screen: noOpenJob}
	case s.answer.step == closed || s.notice() != noNotice:
		return situation{screen: atNotice}
	case s.reads:
		now := situation{screen: inQuestion, scrolls: s.rowsOfQuestion() > s.linesOfQuestion(), files: s.change.files(), opens: s.hasPage(), merges: s.asksToMerge(), hasOutput: stepToRead(s.progress()) != nil}
		now.denies = s.choice() == hasChoice
		now.approves = now.denies && s.page.GetJob().GetGate().GetApprovalRefused() == ""
		return now
	}
	return situation{screen: atJob, shown: s.rowsShown(), others: len(s.line().jobs), opens: s.hasPage(), merges: s.asksToMerge(), hasOutput: stepToRead(s.progress()) != nil}
}

// An action with no effect here has its keys in presses, and one with no word is not in the last line.
type action struct {
	key
	inHelp  key
	pressed []string
	works   func(situation) bool
	// showsNothing leaves a key that works out of the last line.
	showsNothing func(situation) bool
	acts         func(state) state
	// command is for the whole program.
	command tea.Cmd
}

func always(situation) bool              { return true }
func readsQuestion(now situation) bool   { return now.screen == inQuestion }
func scrollsQuestion(now situation) bool { return now.scrolls && now.screen == inQuestion }
func goesDown(now situation) bool {
	return scrollsQuestion(now) || now.screen == inOutput && now.hasBelow
}
func goesUp(now situation) bool {
	return scrollsQuestion(now) || now.screen == inOutput && now.hasAbove
}
func opensList(list listOfJobs) func(situation) bool {
	return func(now situation) bool {
		return now.screen == atJob || now.screen == noOpenJob || now.screen == inJobs && now.list != list
	}
}
func hasFiles(now situation) bool { return scrollsQuestion(now) && now.files > 0 }

func saysYesTo(decision jobwords.Decision) func(situation) bool {
	return func(now situation) bool { return now.takesYes && now.answer == decision }
}

// actions has the order of the last line and of the help.
var actions = []action{
	{
		key: key{"1", "open", 6, ""}, inHelp: key{name: "1 2 3", does: "open this job. Enter ends the number"},
		works: func(now situation) bool { return now.shown > 0 },
	},
	{
		key: key{keyOfSkip, "skip", 8, ""}, inHelp: key{name: keyOfSkip, does: "skip this job, on this screen only"}, pressed: []string{keyOfSkip},
		works: func(now situation) bool { return now.screen == atJob }, showsNothing: func(now situation) bool { return now.others == 0 }, acts: state.skips,
	},
	{
		key: key{"↑↓", "move", 9, ""}, inHelp: key{name: "↑ ↓", does: "move the lines or the text"},
		works: func(now situation) bool { return now.shown > 0 && now.others > now.shown },
	},
	{
		key: key{"enter", "the whole question", 1, "read"}, inHelp: key{name: "enter", does: "the whole question of the open job"}, pressed: []string{"enter"},
		works: func(now situation) bool { return now.screen == atJob }, acts: state.opensQuestion,
	},
	{
		key: key{keyOfOutput, "output", 3, ""}, inHelp: key{name: keyOfOutput, does: "the output of a step of this job"}, pressed: []string{keyOfOutput},
		works: func(now situation) bool { return (now.screen == atJob || now.screen == atJobOfList) && now.hasOutput }, acts: state.opensOutput,
	},
	{
		key: key{keyOfPull, "open", 0, "open"}, inHelp: key{name: keyOfPull, does: "the pull request in the browser"}, pressed: []string{keyOfPull},
		works: func(now situation) bool { return now.opens && now.merges }, acts: state.opensPull,
	},
	{
		key: key{"a", "approve", 2, ""}, inHelp: key{name: "a", does: "approve the gate, after a question"}, pressed: []string{"a"},
		works: func(now situation) bool { return now.approves }, acts: func(s state) state { return s.asks(jobwords.Approval) },
	},
	{
		key: key{"d", "deny", 2, ""}, inHelp: key{name: "d", does: "deny the gate, after a question"}, pressed: []string{"d"},
		works: func(now situation) bool { return now.denies }, acts: func(s state) state { return s.asks(jobwords.Denial) },
	},
	{
		key: key{keyOfPull, "open", 6, "open"}, pressed: []string{keyOfPull},
		works: func(now situation) bool { return now.opens && !now.merges }, acts: state.opensPull,
	},
	{
		key: key{"y", "approve", 1, ""}, inHelp: key{name: "y", does: "yes, send this answer"}, pressed: []string{"y"},
		works: saysYesTo(jobwords.Approval), acts: state.saysYes,
	},
	{key: key{"y", "deny", 1, ""}, pressed: []string{"y"}, works: saysYesTo(jobwords.Denial), acts: state.saysYes},
	{
		key: key{"space", "next page", 3, "next"}, inHelp: key{name: "space b", does: "the next page, or the page before"}, pressed: []string{"space", "pgdown"},
		works: goesDown, acts: func(s state) state { return s.scrolls(s.onePage()) },
	},
	{
		key: key{"b", "previous page", 7, "prev"}, pressed: []string{"b", "pgup"},
		works: goesUp, acts: func(s state) state { return s.scrolls(-s.onePage()) },
	},
	{key: key{"↑↓", "move", 8, ""}, works: func(now situation) bool { return now.scrolls || now.hasAbove || now.hasBelow }},
	{
		key: key{"g", "start", 9, ""}, inHelp: key{name: "g G", does: "the start or the end of the output"}, pressed: []string{"g", "home"},
		works: func(now situation) bool { return now.hasAbove }, acts: state.goesToStart,
	},
	{
		key: key{"G", "end", 2, ""}, pressed: []string{"G", "end"},
		works: func(now situation) bool { return now.hasBelow }, acts: state.goesToEnd,
	},
	{
		key: key{"n", "next file", 4, "file"}, inHelp: key{name: "n p", does: "the next or previous file or step"}, pressed: []string{"n"},
		works: hasFiles, acts: func(s state) state { return s.goesToFile(1) },
	},
	{key: key{"p", "previous file", 9, "prev file"}, pressed: []string{"p"}, works: hasFiles, acts: func(s state) state { return s.goesToFile(-1) }},
	{
		key: key{"n", "next step", 6, "step"}, pressed: []string{"n"},
		works: func(now situation) bool { return now.hasStepAfter }, acts: func(s state) state { return s.goesToStep(1) },
	},
	{
		key: key{"p", "previous step", 4, "prev step"}, pressed: []string{"p"},
		works: func(now situation) bool { return now.hasStepBefore }, acts: func(s state) state { return s.goesToStep(-1) },
	},
	{
		key: key{keyOfOutput, "output", 10, ""}, pressed: []string{keyOfOutput},
		works: func(now situation) bool { return now.screen == inQuestion && now.hasOutput }, acts: state.opensOutput,
	},
	{
		key: key{keyOfWorking, "working", 7, "works"}, inHelp: key{name: keyOfWorking + " " + keyOfEnded, does: "the working jobs, or the ended ones"}, pressed: []string{keyOfWorking},
		works: opensList(workingJobs), acts: func(s state) state { return s.opensJobs(workingJobs) },
	},
	{
		key: key{keyOfEnded, "ended", 7, ""}, pressed: []string{keyOfEnded},
		works: opensList(endedJobs), acts: func(s state) state { return s.opensJobs(endedJobs) },
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc"},
		works: func(now situation) bool { return now.screen == inJobs }, acts: state.goesToInbox,
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc"},
		works: func(now situation) bool { return now.screen == atJobOfList }, acts: state.goesToJobs,
	},
	{
		key: key{"esc", "back", 1, ""}, inHelp: key{name: "esc", does: "back, or drop a number"}, pressed: []string{"esc"},
		works: readsQuestion, acts: func(s state) state { s.reads = false; return s },
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc"},
		works: func(now situation) bool { return now.screen == inOutput }, acts: func(s state) state { s.output = output{}; return s },
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc"},
		works: func(now situation) bool { return now.screen == atAddress }, acts: func(s state) state { s.pull.step = noPull; return s },
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc"},
		works: func(now situation) bool { return now.screen == readsAgain }, acts: state.goesBack,
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc", "n"},
		works: func(now situation) bool { return now.screen == atConfirmation }, acts: state.goesBack,
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc", "?"},
		works: func(now situation) bool { return now.screen == inHelp }, acts: func(s state) state { s.help = false; return s },
	},
	{
		key: key{"?", "keys", 5, ""}, inHelp: key{name: "?", does: "these keys"}, pressed: []string{"?"},
		works: func(now situation) bool { return now.screen >= inOutput }, acts: func(s state) state { s.help = true; return s },
	},
	{inHelp: key{name: "ctrl+z", does: "pause. fg brings the screen back"}, pressed: []string{"ctrl+z"}, works: func(now situation) bool { return now.screen != onItsWay }, command: tea.Suspend},
	{key: key{"q", "quit", 0, ""}, inHelp: key{name: "q", does: "quit, as Ctrl+C does"}, pressed: []string{"q", "ctrl+c"}, works: always, command: tea.Quit},
}

func (now situation) commandOf(pressed string) tea.Cmd {
	for _, one := range actions {
		if one.command != nil && slices.Contains(one.pressed, pressed) && one.works(now) {
			return one.command
		}
	}
	return nil
}

func (now situation) actionOf(pressed string) (does func(state) state, found bool) {
	for _, one := range actions {
		if one.acts != nil && slices.Contains(one.pressed, pressed) && one.works(now) {
			return one.acts, true
		}
	}
	return nil, false
}
