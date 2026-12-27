package tui

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// sectionKind has the order of the sections in the whole question.
type sectionKind int

const (
	titleSection sectionKind = iota
	reasonSection
	detailsSection
	startsSection
	jobSection
	changeSection
)

type section struct {
	kind sectionKind
	rows []string
}

// place names a row of the whole question by its text, because its number changes with the width and the rows above.
type place struct {
	section sectionKind
	// line is only for the change, where at counts the bytes of the line. In another section at counts the letters of the section.
	line, at int
	// blank counts the rows with no letter between at and the row.
	blank int
}

// here is the zero place if nobody reads, because readAbove is then a row of an old layout.
func (s state) here() place {
	row := s.readAbove
	if row == 0 || !s.reads {
		return place{}
	}
	for _, section := range s.sections() {
		if row < len(section.rows) {
			before := lettersBefore(section.rows)
			first := sort.SearchInts(before, before[row])
			there := place{section: section.kind, at: before[row], blank: row - first}
			if section.kind == changeSection {
				// The heading is the second line here, and also in the change that comes later.
				there.line = min(row, 1)
			}
			return there
		}
		row -= len(section.rows)
	}
	line, at := s.change.lineAt(row)
	return place{section: changeSection, line: line, at: at}
}

// goesBackTo shows the nearest row if the place is gone or the window ends before it.
func (s state) goesBackTo(there place) state {
	if !s.reads {
		return s
	}
	s.change = s.change.in(s.columns())
	s.readAbove = 0
	for _, section := range s.sections() {
		if section.kind == there.section {
			s.readAbove += rowWith(there, section.rows)
			return s
		}
		if section.kind > there.section {
			return s
		}
		s.readAbove += len(section.rows)
	}
	s.readAbove += s.change.rowOf(there.line, there.at)
	return s
}

func rowWith(there place, rows []string) int {
	before := lettersBefore(rows)
	first, after := sort.SearchInts(before, there.at), sort.SearchInts(before, there.at+1)
	if first == after {
		return max(first-1, 0)
	}
	return min(first+there.blank, after-1)
}

// lettersBefore leaves out the spaces and the bar of a quote, because they change with the width.
func lettersBefore(rows []string) []int {
	before, letters := make([]int, 0, len(rows)), 0
	for _, row := range rows {
		before = append(before, letters)
		for _, r := range strings.TrimPrefix(ansi.Strip(row), margin+quoteBar) {
			if !unicode.IsSpace(r) {
				letters++
			}
		}
	}
	return before
}

func (s state) question() (rows []string) {
	for _, section := range s.sections() {
		rows = append(rows, section.rows...)
	}
	return rows
}

func (v *changeView) lineAt(row int) (line, at int) {
	if v == nil {
		return 0, 0
	}
	line = sort.SearchInts(v.starts, row+1) - 1
	row -= v.starts[line]
	if row == 0 {
		return line, 0
	}
	room := v.lines[line].room(v.columns)
	at = row * room
	if breaks := v.breaks[line]; breaks != nil {
		at = breaks[row-1]
	}
	// In another width, a blank at the start can stand at the end of the row before.
	text := v.textOf(line, row, room)
	if words := strings.TrimLeftFunc(text, isBlank); words != "" {
		at += len(text) - len(words)
	}
	return line, at
}

func (v *changeView) rowOf(line, at int) int {
	if v == nil {
		return 0
	}
	row, rows := at/v.lines[line].room(v.columns), v.starts[line+1]-v.starts[line]
	if breaks := v.breaks[line]; breaks != nil {
		row, _ = slices.BinarySearch(breaks, at+1)
	}
	return v.starts[line] + min(row, rows-1)
}
