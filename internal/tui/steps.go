package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	betweenMarks = 2
	leastMark    = 9
	widestMark   = 16
)

// mark is one step, or some neighbours that joined.
type mark struct {
	state      tsunev1.StepState
	steps      int
	name, word string
	took       time.Duration
	// timed says that took has the time of each of the steps.
	timed bool
	// mixed says that the steps have different states.
	mixed bool
}

func markOf(step *tsunev1.StepProgress) mark {
	one := mark{state: step.GetState(), steps: 1, name: oneLine(step.GetName()), took: step.GetDuration().AsDuration(), timed: step.GetDuration() != nil}
	if termtext.Width(one.name) == 0 {
		one.name = "No name"
	}
	one.word = jobwords.StepWord(one.state)
	if one.state == tsunev1.StepState_STEP_STATE_SUCCEEDED && one.timed {
		one.word = lasted(one.took)
	}
	return one
}

// joinsAs is the state in which a step joins its neighbours, and a step that a person must see never joins.
func (m mark) joinsAs() (state tsunev1.StepState, joins bool) {
	switch m.state {
	case tsunev1.StepState_STEP_STATE_SUCCEEDED, tsunev1.StepState_STEP_STATE_APPROVED:
		return tsunev1.StepState_STEP_STATE_SUCCEEDED, true
	case tsunev1.StepState_STEP_STATE_PENDING, tsunev1.StepState_STEP_STATE_SKIPPED, tsunev1.StepState_STEP_STATE_CANCELLED:
		return m.state, true
	case tsunev1.StepState_STEP_STATE_RUNNING, tsunev1.StepState_STEP_STATE_WAITING, tsunev1.StepState_STEP_STATE_HELD,
		tsunev1.StepState_STEP_STATE_FAILED, tsunev1.StepState_STEP_STATE_DENIED, tsunev1.StepState_STEP_STATE_TIMED_OUT:
		return m.state, false
	}
	return tsunev1.StepState_STEP_STATE_UNKNOWN, true
}

func (m mark) look(colors palette) (line rune, style, name, word ansi.Style) {
	switch m.state {
	case tsunev1.StepState_STEP_STATE_SUCCEEDED, tsunev1.StepState_STEP_STATE_APPROVED:
		return '━', nil, nil, colors.second
	case tsunev1.StepState_STEP_STATE_RUNNING:
		return '╍', nil, bold(nil), nil
	case tsunev1.StepState_STEP_STATE_WAITING, tsunev1.StepState_STEP_STATE_HELD:
		return '═', colors.needs, bold(nil), colors.needs
	case tsunev1.StepState_STEP_STATE_FAILED, tsunev1.StepState_STEP_STATE_DENIED, tsunev1.StepState_STEP_STATE_TIMED_OUT:
		return '╳', bold(colors.stopped), bold(nil), colors.stopped
	case tsunev1.StepState_STEP_STATE_PENDING, tsunev1.StepState_STEP_STATE_SKIPPED:
		return '┄', colors.second, colors.second, colors.second
	}
	return '╌', colors.second, colors.second, colors.second
}

// stepRow gives the marks, their names and their words, one line each.
func stepRow(steps []*tsunev1.StepProgress, columns int, colors palette) []string {
	if len(steps) == 0 {
		return nil
	}
	marks := marksIn(steps, columns)
	width := widthOfMarks(len(marks), columns)
	var lines, names, words []part
	add := func(parts *[]part, style ansi.Style, text string) {
		text = cut(text, width)
		if len(*parts) > 0 {
			*parts = append(*parts, part{nil, strings.Repeat(" ", betweenMarks)})
		}
		*parts = append(*parts, part{style, text}, part{nil, strings.Repeat(" ", width-termtext.Width(text))})
	}
	for _, mark := range marks {
		line, style, name, word := mark.look(colors)
		if mark.mixed {
			line, style, name = '·', colors.second, colors.second
		}
		add(&lines, style, strings.Repeat(string(line), width))
		add(&names, name, mark.name)
		add(&words, word, mark.word)
	}
	return []string{drawn(lines), drawn(names), drawn(words)}
}

func widthOfMarks(count, columns int) int {
	return min(widestMark, (columns-betweenMarks*(count-1))/count)
}

// marksIn shows as many marks as fit with whole names, or else with the most of the name of the important step.
func marksIn(steps []*tsunev1.StepProgress, columns int) []mark {
	all := make([]mark, 0, len(steps))
	for _, step := range steps {
		all = append(all, markOf(step))
	}
	most := max(min(len(all), (columns+betweenMarks)/(leastMark+betweenMarks)), 1)
	best := joinedTo(most, all)
	if len(best) > most {
		return aroundTheImportant(most, best)
	}
	for read := 0; most > 0; most-- {
		marks := joinedTo(most, all)
		if len(marks) > most {
			break
		}
		width := widthOfMarks(len(marks), columns)
		if !slices.ContainsFunc(marks, func(mark mark) bool { return termtext.Width(mark.name) > width }) {
			return marks
		}
		if shown := min(termtext.Width(marks[important(marks)].name), width); shown > read {
			best, read = marks, shown
		}
	}
	return best
}

// joinedTo joins only as many steps as it must: first the earliest that passed, then the last to come, then the others.
func joinedTo(most int, all []mark) (marks []mark) {
	excess := len(all) - most
	groups := neighbours(all)
	joins := make([]int, len(groups))
	join := func(i int) {
		joins[i] = max(min(excess, len(groups[i])-1), 0)
		excess -= joins[i]
	}
	isIn := func(i int, state tsunev1.StepState) bool {
		joined, _ := groups[i][0].joinsAs()
		return joined == state
	}
	const passed, toCome = tsunev1.StepState_STEP_STATE_SUCCEEDED, tsunev1.StepState_STEP_STATE_PENDING
	for i := range groups {
		if isIn(i, passed) {
			join(i)
		}
	}
	for _, others := range []bool{false, true} {
		for i := range slices.Backward(groups) {
			if !isIn(i, passed) && isIn(i, toCome) != others {
				join(i)
			}
		}
	}
	for i, group := range groups {
		switch count := joins[i] + 1; {
		case count == 1:
			marks = append(marks, group...)
		case isIn(i, passed):
			marks = append(append(marks, joinedMark(group[:count])), group[count:]...)
		default:
			alone := len(group) - count
			marks = append(append(marks, group[:alone]...), joinedMark(group[alone:]))
		}
	}
	return marks
}

// neighbours gives the steps in groups that can join.
func neighbours(all []mark) (groups [][]mark) {
	start := 0
	for i := range all {
		if i+1 < len(all) {
			state, joins := all[i].joinsAs()
			if next, _ := all[i+1].joinsAs(); joins && next == state {
				continue
			}
		}
		groups = append(groups, all[start:i+1])
		start = i + 1
	}
	return groups
}

func joinedMark(group []mark) mark {
	state, _ := group[0].joinsAs()
	joined := mark{state: state, steps: len(group), name: fmt.Sprintf("%d %s", len(group), jobwords.StepWord(state))}
	timed := state == tsunev1.StepState_STEP_STATE_SUCCEEDED
	for _, one := range group {
		joined.took += one.took
		timed = timed && (one.timed || one.state == tsunev1.StepState_STEP_STATE_APPROVED)
	}
	if timed && joined.took > 0 {
		joined.word = lasted(joined.took)
	}
	return joined
}

// important is the place of the last step that waits, works or failed, else of the last step that ended.
func important(marks []mark) int {
	ended := 0
	for i, mark := range slices.Backward(marks) {
		if _, joins := mark.joinsAs(); !joins {
			return i
		}
		notStarted := mark.state == tsunev1.StepState_STEP_STATE_PENDING || mark.state == tsunev1.StepState_STEP_STATE_SKIPPED
		if ended == 0 && !notStarted {
			ended = i
		}
	}
	return ended
}

// aroundTheImportant joins also steps of different states, and it keeps the most important step in each window.
func aroundTheImportant(most int, marks []mark) []mark {
	excess, at := len(marks)-most, important(marks)
	before, after := marks[:at], marks[at+1:]
	if count := min(excess+1, len(before)); count > 1 {
		before = append([]mark{mixedMark(before[:count], "before")}, before[count:]...)
		excess -= count - 1
	}
	if count := min(excess+1, len(after)); count > 1 {
		alone := len(after) - count
		after = append(slices.Clone(after[:alone]), mixedMark(after[alone:], "after"))
		excess -= count - 1
	}
	if excess > 0 && len(after) > 0 {
		after = nil
		excess--
	}
	if excess > 0 {
		before = nil
	}
	return slices.Concat(before, marks[at:at+1], after)
}

func mixedMark(group []mark, where string) mark {
	steps := 0
	for _, one := range group {
		steps += one.steps
	}
	return mark{mixed: true, steps: steps, name: fmt.Sprintf("%d %s", steps, where)}
}

func lasted(took time.Duration) string {
	seconds := int64(took.Round(time.Second) / time.Second)
	switch {
	case seconds < 1:
		return "under 1s"
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 60*60:
		return fmt.Sprintf("%dm %02ds", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%dh %02dm", seconds/3600, seconds/60%60)
}
