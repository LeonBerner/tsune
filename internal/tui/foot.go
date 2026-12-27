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
	if s.readsOutput() {
		return margin + painted(second, cut(s.placeInOutput(), columns))
	}
	if text := s.statusOfAnswer(); text != "" {
		return margin + painted(bold(s.palette().needs), text)
	}
	choice, why := noGate, ""
	if s.reads && s.answer.step == noAnswer {
		choice = s.choice()
		why = s.whyNoAnswer(choice)
	}
	if choice == notConnected {
		return margin + painted(bold(s.palette().needs), why)
	}
	if text := s.ageOfList(at); text != "" {
		return margin + painted(second, cut(text, columns))
	}
	if text := s.statusOfPull(); text != "" && why == "" {
		return margin + painted(bold(nil), text)
	}
	if place := s.placeInWords(); place != "" {
		switch {
		case choice == noRoom || choice == needsWebApp:
			place = s.firstThatFits(place+"   "+why, why)
		case why != "" && !(choice == notRead && s.isNotRead() && !s.hasUnknownJobs()):
			// The head of the question already says that the change is not read.
			place = s.firstThatFits(place+"   "+why, place)
		}
		return margin + painted(second, cut(place, columns))
	}
	if why != "" {
		return margin + painted(second, why)
	}
	if s.browses() {
		return ""
	}
	if others := int(list.GetCounts().GetQueued() + list.GetCounts().GetRunning()); others > 0 {
		return margin + painted(second, cut(counted(others, "other job works or waits", "other jobs work or wait")+" for a runner", columns))
	}
	return ""
}

// ageOfList is empty while the list on the screen is up to date.
func (s state) ageOfList(at time.Time) string {
	readAt, reason, isOld := s.inbox.ReadAt, s.inbox.Reason, !s.inbox.LostSince.IsZero()
	if s.browses() {
		readAt = s.inbox.Jobs.ReadAt
		if !isOld && s.inbox.Jobs.Reason != "" {
			reason, isOld = s.inbox.Jobs.Reason, true
		}
	}
	if !isOld {
		return ""
	}
	var texts []string
	if !readAt.IsZero() {
		texts = append(texts, "This list is "+inWords(at.Sub(readAt))+" old.")
	}
	if !s.inbox.Ended {
		texts = append(texts, "Tsune tries again: "+oneLine(reason))
	}
	return strings.Join(texts, " ")
}

// placeInWords is empty if all of the question is on the screen.
func (s state) placeInWords() string {
	if !s.reads || s.answer.step != noAnswer {
		return ""
	}
	all, shown := s.rowsOfQuestion(), s.linesOfQuestion()
	if all <= shown {
		return ""
	}
	place := fmt.Sprintf("Lines %d to %d of %d", s.readAbove+1, min(s.readAbove+shown, all), all)
	if file := s.change.fileAt(s.readAbove - all + s.change.rows()); file > 0 {
		place += fmt.Sprintf("   File %d of %d", file, s.change.files())
	}
	return place
}

// lastLine names only keys that work now. The keys of the other lists take only the place of the keys to move and to skip.
func (s state) lastLine() string {
	works := s.keysThatWork()
	parts, named := s.partsThatFit(works)
	if !hasKey(works, keyOfWorking, keyOfEnded) || hasKey(named, keyOfWorking, keyOfEnded) {
		return margin + drawn(parts)
	}
	inShort := key{keyOfWorking + " " + keyOfEnded, "lists", 7, ""}
	if at := slices.IndexFunc(works, func(key key) bool { return key.name == keyOfWorking }); hasKey(works, keyOfEnded) && at >= 0 {
		short := withoutKeys(slices.Insert(slices.Clone(works), at, inShort), keyOfWorking, keyOfEnded, keyOfSkip)
		if parts, named = s.partsThatFit(short); hasKey(named, inShort.name) {
			return margin + drawn(parts)
		}
	}
	parts, _ = s.partsThatFit(withoutKeys(works, keyOfWorking, keyOfEnded))
	return margin + drawn(parts)
}

func hasKey(keys []key, names ...string) bool {
	return slices.ContainsFunc(keys, func(key key) bool { return slices.Contains(names, key.name) })
}

func withoutKeys(keys []key, names ...string) []key {
	return slices.DeleteFunc(slices.Clone(keys), func(key key) bool { return slices.Contains(names, key.name) })
}

// partsThatFit takes the margin at the right before a key leaves.
func (s state) partsThatFit(works []key) (parts []part, named []key) {
	named = slices.Clone(works)
	parts = s.partsOf(named, "   ")
	if widthOf(parts) <= s.columns() {
		return parts, named
	}
	for i, key := range named {
		named[i].does = cmp.Or(key.brief, key.does)
	}
	for parts = s.partsOf(named, "  "); widthOf(parts) > s.columns()+len(margin); parts = s.partsOf(named, "  ") {
		least := slices.MaxFunc(named, func(one, other key) int { return one.dropped - other.dropped })
		named = slices.DeleteFunc(named, func(key key) bool { return key.dropped == least.dropped })
	}
	return parts, named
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
		if one.name == keyOfPull {
			one.does += " " + pullInShort(s.open.GetPullRequest().GetNumber())
		}
		works = append(works, one.key)
	}
	if now.screen == atNotice {
		name := "any other key"
		if s.answer.step == closed {
			name += " but y"
		}
		works = append(works, key{name, "goes on", 6, ""})
	}
	return works
}

func (s state) keysInWords() []string {
	const nameColumns = 9
	columns := s.columns() - nameColumns
	var inFull, inShort []string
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
	heading := []string{"", margin + painted(bold(nil), "Keys"), ""}
	switch room := s.room(); {
	case len(heading)+len(inFull) <= room:
		return append(heading, inFull...)
	case len(inFull) <= room:
		return inFull
	}
	return inShort[max(len(inShort)-s.room(), 0):]
}
