package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/LeonBerner/tsune/internal/jobwords"
)

const keyOfPull = "o"

type screen int

const (
	noList screen = iota
	inHelp
	typesNumber
	readsAgain
	atConfirmation
	onItsWay
	atAddress
	noOpenJob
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
	case s.typed != "":
		return situation{screen: typesNumber}
	case s.open == nil:
		return situation{screen: noOpenJob}
	case s.answer.step == closed || s.notice() != noNotice:
		return situation{screen: atNotice}
	case s.reads:
		now := situation{screen: inQuestion, scrolls: s.rowsOfQuestion() > s.linesOfQuestion(), files: s.change.files(), opens: s.hasPage(), merges: s.asksToMerge()}
		now.denies = s.choice() == hasChoice
		now.approves = now.denies && s.page.GetJob().GetGate().GetApprovalRefused() == ""
		return now
	}
	return situation{screen: atJob, shown: s.rowsShown(), others: len(s.line().jobs), opens: s.hasPage(), merges: s.asksToMerge()}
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
func canScroll(now situation) bool       { return now.scrolls }
func scrollsQuestion(now situation) bool { return now.scrolls && now.screen == inQuestion }
func hasFiles(now situation) bool        { return scrollsQuestion(now) && now.files > 0 }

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
		key: key{"s", "skip", 7, ""}, inHelp: key{name: "s", does: "skip this job, on this screen only"}, pressed: []string{"s"},
		works: func(now situation) bool { return now.screen == atJob }, showsNothing: func(now situation) bool { return now.others == 0 }, acts: state.skips,
	},
	{
		key: key{"↑↓", "move", 8, ""}, inHelp: key{name: "↑ ↓", does: "move the lines, or the question"},
		works: func(now situation) bool { return now.shown > 0 && now.others > now.shown },
	},
	{
		key: key{"enter", "the whole question", 1, "read"}, inHelp: key{name: "enter", does: "the whole question of the open job"}, pressed: []string{"enter"},
		works: func(now situation) bool { return now.screen == atJob }, acts: state.opensQuestion,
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
		key: key{"space", "next page", 3, "next"}, inHelp: key{name: "space", does: "the next page of the whole question, as Page Down does"}, pressed: []string{"space", "pgdown"},
		works: scrollsQuestion, acts: func(s state) state { return s.scrolls(s.onePage()) },
	},
	{
		key: key{"b", "previous page", 7, "prev"}, inHelp: key{name: "b", does: "the page before in the whole question, as Page Up does"}, pressed: []string{"b", "pgup"},
		works: scrollsQuestion, acts: func(s state) state { return s.scrolls(-s.onePage()) },
	},
	{key: key{"↑↓", "move", 8, ""}, works: canScroll},
	{
		key: key{"n", "next file", 4, "file"}, inHelp: key{name: "n p", does: "the next or the previous file"}, pressed: []string{"n"},
		works: hasFiles, acts: func(s state) state { return s.goesToFile(1) },
	},
	{key: key{"p", "previous file", 9, "prev file"}, pressed: []string{"p"}, works: hasFiles, acts: func(s state) state { return s.goesToFile(-1) }},
	{
		key: key{"esc", "back", 1, ""}, inHelp: key{name: "esc", does: "back, or drop a number"}, pressed: []string{"esc"},
		works: readsQuestion, acts: func(s state) state { s.reads = false; return s },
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
		works: func(now situation) bool { return now.screen >= noOpenJob }, acts: func(s state) state { s.help = true; return s },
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
