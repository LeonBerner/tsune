package tui

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	bar = "│ "
	// The other bar says that a row goes on with the line above it.
	barOfTheRest = "┆ "

	leastTextBesideNumbers = 26
	leastLabel             = 4

	deepest = 8
	// An indent never takes more than a quarter of the columns.
	columnsOfADepth = 4 * len(margin)
)

type textView struct {
	summary string
	lines   []textLine
	// stops has the line at which each file starts, with all that stands between it and the file before.
	stops []int

	columns int
	// starts has the first row of each line, and then the number of all rows.
	starts []int
	// breaks has the place in the text at which each later row of a line starts, except for a line of ASCII in a file.
	breaks map[int][]int
}

func viewOf(change *tsunev1.GetGateChangeResponse) *textView {
	lines, stops := linesOfChange(change)
	summary := inOneLine(change)
	if change.GetNoRepository() {
		summary = "The change is unknown"
	}
	return &textView{summary: summary, lines: lines, stops: stops}
}

func (v *textView) in(columns int) *textView {
	if v == nil || v.columns == columns {
		return v
	}
	next := *v
	next.columns, next.starts, next.breaks = columns, make([]int, 0, len(v.lines)+1), map[int][]int{}
	row := 0
	for i, line := range v.lines {
		next.starts = append(next.starts, row)
		room := line.room(columns)
		switch {
		case line.kind == headingInOneRow, line.ascii && len(line.text) <= room:
			row++
		case line.ascii && line.kind == fileLine:
			row += (len(line.text) + room - 1) / room
		default:
			next.breaks[i] = breaksOf(line.text, room, line.kind != fileLine)
			row += len(next.breaks[i]) + 1
		}
	}
	next.starts = append(next.starts, row)
	return &next
}

// breaksOf keeps each character, and between words it breaks after the space.
func breaksOf(text string, columns int, betweenWords bool) (breaks []int) {
	at := 0
	for {
		row, _ := startOf(text[at:], columns)
		if at+len(row) == len(text) {
			return breaks
		}
		if row == "" {
			_, size := utf8.DecodeRuneInString(text[at:])
			row = text[at : at+size]
		}
		if space := strings.LastIndexByte(row, ' '); betweenWords && space > 0 {
			row = row[:space+1]
		}
		at += len(row)
		breaks = append(breaks, at)
	}
}

func (v *textView) rows() int {
	if v == nil {
		return 0
	}
	return v.starts[len(v.lines)]
}

func (l textLine) room(columns int) int { return columns - termtext.Width(l.gutter(columns, true)) }

func (l textLine) gutter(columns int, first bool) string {
	first = first && !l.goesOn
	end := bar
	if !first {
		end = barOfTheRest
	}
	switch l.kind {
	case quoteLine:
		if l.label != "" {
			label := l.label + strings.Repeat(" ", max(leastLabel-len(l.label), 0)) + " "
			if !first {
				label = strings.Repeat(" ", len(label))
			}
			return label + end
		}
		return end + strings.Repeat(margin, min(l.depth, deepest, columns/columnsOfADepth))
	case fileLine:
		number := ""
		if l.hasNumber(columns) {
			number = strings.Repeat(" ", l.digits+1)
			if first && l.number > 0 {
				number = fmt.Sprintf("%*d ", l.digits, l.number)
			}
		}
		return number + string(l.sign) + " " + end
	}
	return ""
}

func (l textLine) hasNumber(columns int) bool {
	return columns-l.digits-1-len("+ ")-len("| ") >= leastTextBesideNumbers
}

func (l textLine) look(colors palette) (gutter, text ansi.Style) {
	switch {
	case l.kind == headingLine, l.kind == headingInOneRow:
		return nil, bold(nil)
	case l.kind == secondLine:
		return nil, colors.second
	case l.sign == '+':
		return colors.added, colors.added
	case l.sign == '−':
		return colors.removed, colors.removed
	case l.sign == '\\':
		return colors.second, colors.second
	}
	return colors.second, nil
}

func (v *textView) draw(first, count int, colors palette) (rows []string) {
	if v == nil || first >= v.rows() {
		return nil
	}
	line := sort.SearchInts(v.starts, first+1) - 1
	for row := first; row < min(first+count, v.rows()); row++ {
		for row >= v.starts[line+1] {
			line++
		}
		one := v.lines[line]
		gutter := one.gutter(v.columns, row == v.starts[line])
		beside, style := one.look(colors)
		rows = append(rows, painted(beside, gutter)+painted(style, v.textOf(line, row-v.starts[line], v.columns-termtext.Width(gutter))))
	}
	return rows
}

func (v *textView) textOf(line, row, columns int) string {
	text := v.lines[line].text
	if v.lines[line].kind == headingInOneRow {
		return cut(text, columns)
	}
	breaks, hasBreaks := v.breaks[line]
	if !hasBreaks {
		return text[min(row*columns, len(text)):min((row+1)*columns, len(text))]
	}
	start, end := 0, len(text)
	if row > 0 {
		start = breaks[row-1]
	}
	if row < len(breaks) {
		end = breaks[row]
	}
	return text[start:end]
}

func (v *textView) files() int {
	if v == nil {
		return 0
	}
	return len(v.stops)
}

// fileAt is the number of the file that the row belongs to, and 0 before the first one.
func (v *textView) fileAt(row int) int {
	if v == nil || row < 0 {
		return 0
	}
	return sort.Search(len(v.stops), func(i int) bool { return v.starts[v.stops[i]] > row })
}

// stop is the first row of the next file, or of the one before when by is negative.
func (v *textView) stop(row, by int) (first int, found bool) {
	at := v.fileAt(row)
	if by < 0 {
		at = v.fileAt(row-1) - 1
	}
	if at < 0 || at >= v.files() {
		return 0, false
	}
	return v.starts[v.stops[at]], true
}
