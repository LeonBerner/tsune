package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

type screen int

const (
	noList screen = iota
	inHelp
	typesNumber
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
}

func (s state) situation() situation {
	switch {
	case s.inbox.List == nil:
		return situation{screen: noList}
	case s.help:
		return situation{screen: inHelp}
	case s.typed != "":
		return situation{screen: typesNumber}
	case s.open == nil:
		return situation{screen: noOpenJob}
	case s.notice() != noNotice:
		return situation{screen: atNotice}
	case s.reads:
		return situation{screen: inQuestion, scrolls: s.rowsOfQuestion() > s.linesOfQuestion(), files: s.change.files()}
	}
	return situation{screen: atJob, shown: s.rowsShown(), others: len(s.line().jobs)}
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
	// command is for the whole program, so its keys work on each screen.
	command tea.Cmd
}

func always(situation) bool              { return true }
func readsQuestion(now situation) bool   { return now.screen == inQuestion }
func scrollsQuestion(now situation) bool { return now.scrolls }
func hasFiles(now situation) bool        { return now.scrolls && now.files > 0 }

// actions has the order of the last line and of the help.
var actions = []action{
	{
		key: key{"1", "open", 3, ""}, inHelp: key{name: "1 2 3", does: "open the job with this number. Enter ends a number that can go on"},
		works: func(now situation) bool { return now.shown > 0 },
	},
	{
		key: key{"s", "skip", 4, ""}, inHelp: key{name: "s", does: "skip: this job goes to the end of the line, on this screen only"}, pressed: []string{"s"},
		works: func(now situation) bool { return now.screen == atJob }, showsNothing: func(now situation) bool { return now.others == 0 }, acts: state.skips,
	},
	{
		key: key{"↑↓", "move", 5, ""}, inHelp: key{name: "↑ ↓", does: "move the short lines, or the whole question"},
		works: func(now situation) bool { return now.shown > 0 && now.others > now.shown },
	},
	{
		key: key{"enter", "the whole question", 1, "read"}, inHelp: key{name: "enter", does: "the whole question of the open job"}, pressed: []string{"enter"},
		works: func(now situation) bool { return now.screen == atJob }, acts: state.opensQuestion,
	},
	{
		key: key{"space", "next page", 2, "next"}, inHelp: key{name: "space", does: "the next page of the whole question, as Page Down does"}, pressed: []string{"space", "pgdown"},
		works: scrollsQuestion, acts: func(s state) state { return s.scrolls(s.onePage()) },
	},
	{
		key: key{"b", "previous page", 4, "prev"}, inHelp: key{name: "b", does: "the page before in the whole question, as Page Up does"}, pressed: []string{"b", "pgup"},
		works: scrollsQuestion, acts: func(s state) state { return s.scrolls(-s.onePage()) },
	},
	{key: key{"↑↓", "move", 5, ""}, works: scrollsQuestion},
	{
		key: key{"n", "next file", 3, "file"}, inHelp: key{name: "n p", does: "the next or the previous file"}, pressed: []string{"n"},
		works: hasFiles, acts: func(s state) state { return s.goesToFile(1) },
	},
	{key: key{"p", "previous file", 6, "prev file"}, pressed: []string{"p"}, works: hasFiles, acts: func(s state) state { return s.goesToFile(-1) }},
	{
		key: key{"esc", "back", 1, ""}, inHelp: key{name: "esc", does: "back, or drop a number"}, pressed: []string{"esc"},
		works: readsQuestion, acts: func(s state) state { s.reads = false; return s },
	},
	{
		key: key{"esc", "back", 1, ""}, pressed: []string{"esc", "?"},
		works: func(now situation) bool { return now.screen == inHelp }, acts: func(s state) state { s.help = false; return s },
	},
	{
		key: key{"?", "keys", 2, ""}, inHelp: key{name: "?", does: "these keys"}, pressed: []string{"?"},
		works: func(now situation) bool { return now.screen >= noOpenJob }, acts: func(s state) state { s.help = true; return s },
	},
	{inHelp: key{name: "ctrl+z", does: "pause, and fg in the shell brings the screen back"}, pressed: []string{"ctrl+z"}, works: always, command: tea.Suspend},
	{key: key{"q", "quit", 0, ""}, inHelp: key{name: "q", does: "quit, as Ctrl+C does"}, pressed: []string{"q", "ctrl+c"}, works: always, command: tea.Quit},
}

func commandOf(pressed string) tea.Cmd {
	for _, one := range actions {
		if one.command != nil && slices.Contains(one.pressed, pressed) {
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
