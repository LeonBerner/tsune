package tui

import (
	"strings"

	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	mostOfAnOutput = 1 << 20
	tabStop        = 8
	// costOfALine is the memory of a line beside its text.
	costOfALine = 32
)

// Printed is the end of what a step printed. Only a Recorder makes one, so nothing in it controls a terminal.
type Printed struct {
	lines []printedLine
	// last is the line that has no end yet.
	last    printedLine
	hasLast bool
	// first is how many of the lines before lines[0] are left out.
	first int
}

// printedLine is a line, or a part of one that is very long.
type printedLine struct {
	text   string
	number int
	// goesOn says that the line starts in the part before.
	goesOn bool
}

func (p Printed) end() int {
	if p.hasLast {
		return p.first + len(p.lines) + 1
	}
	return p.first + len(p.lines)
}

func (p Printed) isEmpty() bool { return p.end() == p.first }

// count is the number of all lines, also of those that are left out.
func (p Printed) count() int {
	if p.isEmpty() {
		return 0
	}
	return p.line(p.end() - 1).number
}

func (p Printed) line(at int) printedLine {
	if at -= p.first; at < len(p.lines) {
		return p.lines[at]
	}
	return p.last
}

// Recorder keeps at most the last 1 MiB of an output that comes in parts.
type Recorder struct {
	log  termtext.Log
	last strings.Builder
	// column counts from the start of the line, for the tabs.
	column int
	goesOn bool
	ended  int

	lines []printedLine
	first int
	size  int
}

func (r *Recorder) Add(output string) {
	text := r.log.Clean([]byte(output))
	for {
		line, rest, ends := strings.Cut(text, "\n")
		r.extend(line)
		if !ends {
			break
		}
		r.keep(false)
		r.ended++
		r.column = 0
		text = rest
	}
	for r.size+r.last.Len() > mostOfAnOutput {
		r.size -= len(r.lines[0].text) + costOfALine
		r.lines = r.lines[1:]
		r.first++
	}
}

// Printed stays as it is when more output comes, because Add only appends to the lines that it has.
func (r *Recorder) Printed() Printed {
	return Printed{
		lines: r.lines[:len(r.lines):len(r.lines)], first: r.first,
		last: printedLine{r.last.String(), r.ended + 1, r.goesOn}, hasLast: r.last.Len() > 0,
	}
}

func (r *Recorder) extend(text string) {
	for i, part := range strings.Split(text, "\t") {
		if i > 0 {
			r.write(strings.Repeat(" ", tabStop-r.column%tabStop))
		}
		r.write(part)
	}
}

func (r *Recorder) write(text string) {
	if isPlainASCII(text) {
		r.column += len(text)
	} else {
		r.column += termtext.Width(text)
	}
	for text != "" {
		if mostOfALine-r.last.Len() < len(text) && r.last.Len() > mostOfALine-mostOfACharacter {
			r.keep(true)
		}
		head, _ := headOf(text, mostOfALine-r.last.Len())
		r.last.WriteString(head)
		text = text[len(head):]
	}
}

func (r *Recorder) keep(goesOn bool) {
	r.lines = append(r.lines, printedLine{r.last.String(), r.ended + 1, r.goesOn})
	r.size += r.last.Len() + costOfALine
	r.last = strings.Builder{}
	r.goesOn = goesOn
}
