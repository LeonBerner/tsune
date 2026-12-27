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
			if file := s.change.fileAt(s.readAbove - all + s.change.rows()); file > 0 {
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

// lastLine names only keys that work now, and a key takes the margin at the right before it leaves.
func (s state) lastLine() string {
	works := s.keysThatWork()
	parts := s.partsOf(works, "   ")
	if widthOf(parts) > s.columns() {
		for i, key := range works {
			works[i].does = cmp.Or(key.brief, key.does)
		}
		for parts = s.partsOf(works, "  "); widthOf(parts) > s.columns()+len(margin); parts = s.partsOf(works, "  ") {
			least := slices.MaxFunc(works, func(one, other key) int { return one.dropped - other.dropped })
			works = slices.DeleteFunc(works, func(key key) bool { return key == least })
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
	now := s.situation()
	if now.screen == typesNumber {
		works = []key{{"enter", "go to job " + s.typed, 1, ""}, {s.typed, "and another digit", 3, ""}, {"esc", "drop the number", 2, "drop it"}}
	}
	for i, one := range actions {
		if one.does == "" || !one.works(now) || one.showsNothing != nil && one.showsNothing(now) {
			continue
		}
		if i == 0 && now.shown > 1 {
			one.name = fmt.Sprintf("1-%d", now.shown)
		}
		works = append(works, one.key)
	}
	if now.screen == atNotice {
		works = append(works, key{"any other key", "goes on", 3, ""})
	}
	return works
}

func (s state) keysInWords() []string {
	const nameColumns = 9
	columns := s.columns() - nameColumns
	inFull, inShort := []string{"", margin + painted(bold(nil), "Keys"), ""}, []string(nil)
	for _, one := range actions {
		key := one.inHelp
		if key.does == "" {
			continue
		}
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
