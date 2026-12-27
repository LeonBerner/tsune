package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

// The key with the highest value of dropped leaves a narrow last line first.
type key struct {
	name, does string
	dropped    int
	// brief takes the place of does in a narrow window.
	brief string
}

var (
	keys = key{"?", "keys", 1, ""}
	quit = key{"q", "quit", 0, ""}
)

func (s state) foot(at time.Time) []string {
	return []string{margin + painted(s.palette().second, strings.Repeat("─", s.columns())), s.status(at), s.lastLine()}
}

func (s state) status(at time.Time) string {
	columns, second := s.columns(), s.palette().second
	list := s.inbox.List
	if list == nil {
		return ""
	}
	if notice := s.notice(); notice != noNotice {
		return margin + painted(bold(s.palette().needs), cut(string(notice), columns))
	}
	if !s.inbox.LostSince.IsZero() {
		text := "This list is " + inWords(at.Sub(s.inbox.ReadAt)) + " old."
		if !s.inbox.Ended {
			text += " Tsune tries again: " + oneLine(s.inbox.Reason)
		}
		return margin + painted(second, cut(text, columns))
	}
	if s.reads {
		if all, shown := s.rowsOfQuestion(), s.linesOfQuestion(); all > shown {
			place := fmt.Sprintf("Lines %d to %d of %d", s.readAbove+1, min(s.readAbove+shown, all), all)
			if file := s.change.fileAt(s.readAbove - len(s.question())); file > 0 {
				place += fmt.Sprintf("   File %d of %d", file, s.change.files())
			}
			return margin + painted(second, cut(place, columns))
		}
	}
	if others := int(list.GetCounts().GetQueued() + list.GetCounts().GetRunning()); others > 0 {
		return margin + painted(second, cut(counted(others, "other job works or waits", "other jobs work or wait")+" for a runner", columns))
	}
	return ""
}

// lastLine names only keys that work now.
func (s state) lastLine() string {
	works := s.keysThatWork()
	parts := s.partsOf(works, "   ")
	for widthOf(parts) > s.columns() {
		for i, key := range works {
			works[i].does = cmp.Or(key.brief, key.does)
		}
		if parts = s.partsOf(works, "  "); widthOf(parts) > s.columns() {
			least := slices.MaxFunc(works, func(one, other key) int { return one.dropped - other.dropped })
			works = slices.DeleteFunc(works, func(key key) bool { return key == least })
			parts = s.partsOf(works, "  ")
		}
	}
	return margin + drawn(parts)
}

func (s state) partsOf(works []key, gap string) (parts []part) {
	for i, key := range works {
		if i > 0 {
			parts = append(parts, part{nil, gap})
		}
		parts = append(parts, part{bold(nil), key.name}, part{s.palette().second, " " + key.does})
	}
	return parts
}

func (s state) keysThatWork() (works []key) {
	shown := s.rowsShown()
	switch {
	case s.inbox.List == nil:
		return []key{quit}
	case s.help:
		return []key{{"esc", "back", 1, ""}, quit}
	case s.typed != "":
		return []key{{"enter", "go to job " + s.typed, 1, ""}, {s.typed, "and another digit", 3, ""}, {"esc", "drop the number", 2, "drop it"}, quit}
	case s.open == nil:
		return []key{keys, quit}
	case s.notice() != noNotice:
		return []key{keys, quit, {"any other key", "goes on", 2, ""}}
	case s.reads:
		if s.rowsOfQuestion() > s.linesOfQuestion() {
			works = append(works, key{"space", "next page", 2, "next"}, key{"b", "previous page", 4, "prev"}, key{"↑↓", "move", 5, ""})
			if s.change.files() > 0 {
				works = append(works, key{"n", "next file", 3, "file"}, key{"p", "previous file", 6, "prev file"})
			}
		}
		return append(works, key{"esc", "back", 1, ""}, keys, quit)
	case shown == 1:
		works = append(works, key{"1", "open", 3, ""})
	case shown > 1:
		works = append(works, key{fmt.Sprintf("1-%d", shown), "open", 3, ""})
	}
	if others := len(s.line().jobs); others > 0 {
		works = append(works, key{"s", "skip", 4, ""})
		if others > shown && shown > 0 {
			works = append(works, key{"↑↓", "move", 5, ""})
		}
	}
	return append(works, key{"enter", "the whole question", 2, "read"}, keys, quit)
}

func (s state) keysInWords() []string {
	const nameColumns = 9
	columns := s.columns() - nameColumns
	inFull, inShort := []string{"", margin + painted(bold(nil), "Keys"), ""}, []string(nil)
	for _, key := range []struct{ name, does string }{
		{"1 2 3", "open the job with this number. Enter ends a number that can go on"},
		{"s", "skip: this job goes to the end of the line, on this screen only"},
		{"↑ ↓", "move the short lines, or the whole question"},
		{"enter", "the whole question of the open job"},
		{"space", "the next page of the whole question, as Page Down does"},
		{"b", "the page before in the whole question, as Page Up does"},
		{"n p", "the next or the previous file"},
		{"esc", "back, or drop a number"},
		{"?", "these keys"},
		{"ctrl+z", "pause, and fg in the shell brings the screen back"},
		{"q", "quit, as Ctrl+C does"},
	} {
		name := margin + painted(bold(nil), key.name) + strings.Repeat(" ", nameColumns-termtext.Width(key.name))
		inShort = append(inShort, name+cut(key.does, columns))
		for line := range wrapped(key.does, columns) {
			inFull = append(inFull, name+line)
			name = margin + strings.Repeat(" ", nameColumns)
		}
	}
	if len(inFull) <= s.room() {
		return inFull
	}
	return inShort[max(len(inShort)-s.room(), 0):]
}
