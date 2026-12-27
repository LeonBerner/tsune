package tui

// outputView shows an output between lines of Tsune in the columns and the rows that it gets.
type outputView struct {
	printed       Printed
	above, below  []string
	columns, rows int
}

// outputPlace names a row by the first byte of its text, because its number changes with the width.
type outputPlace struct{ line, at int }

func (p outputPlace) isBefore(other outputPlace) bool {
	return p.line < other.line || p.line == other.line && p.at < other.at
}

func (v outputView) start() outputPlace { return outputPlace{line: v.printed.first - len(v.above)} }

func (v outputView) lineAfter() int { return v.printed.end() + len(v.below) }

func (v outputView) isPrinted(line int) bool {
	return line >= v.printed.first && line < v.printed.end()
}

func (v outputView) laidOut(line int) *textView {
	one := v.printed.line(line)
	text := textLine{kind: quoteLine, text: one.text, goesOn: one.goesOn, ascii: isPlainASCII(one.text)}
	return (&textView{lines: []textLine{text}}).in(v.columns)
}

func (v outputView) rowsOf(line int) int {
	if !v.isPrinted(line) {
		return 1
	}
	return v.laidOut(line).rows()
}

func (v outputView) placeOf(line, row int) outputPlace {
	if row == 0 || !v.isPrinted(line) {
		return outputPlace{line: line}
	}
	_, at := v.laidOut(line).lineAt(row)
	return outputPlace{line, at}
}

func (v outputView) rowIn(there outputPlace) int {
	if there.at == 0 || !v.isPrinted(there.line) {
		return 0
	}
	return v.laidOut(there.line).rowOf(0, there.at)
}

// end is the place at the top of the window when the last row is at the bottom.
func (v outputView) end() outputPlace {
	left := v.rows
	for line := v.lineAfter() - 1; line >= v.start().line; line-- {
		rows := v.rowsOf(line)
		if rows >= left {
			return v.placeOf(line, rows-left)
		}
		left -= rows
	}
	return v.start()
}

func (v outputView) moved(from outputPlace, by int) outputPlace {
	line, row := from.line, v.rowIn(from)+by
	for row < 0 && line > v.start().line {
		line--
		row += v.rowsOf(line)
	}
	for row > 0 && line < v.lineAfter() {
		rows := v.rowsOf(line)
		if row < rows {
			break
		}
		line, row = line+1, row-rows
	}
	return v.inside(v.placeOf(line, max(row, 0)))
}

func (v outputView) inside(there outputPlace) outputPlace {
	if there.isBefore(v.start()) {
		return v.start()
	}
	if end := v.end(); end.isBefore(there) {
		return end
	}
	return there
}

// draw also gives the numbers of the first and the last line of the output on the screen, and 0 if there is none.
func (v outputView) draw(top outputPlace, colors palette) (rows []string, first, last int) {
	skipped := v.rowIn(top)
	for line := top.line; line < v.lineAfter() && len(rows) < v.rows; line++ {
		switch {
		case line < v.printed.first:
			rows = append(rows, v.above[line-v.start().line])
		case line >= v.printed.end():
			rows = append(rows, v.below[line-v.printed.end()])
		default:
			for _, row := range v.laidOut(line).draw(skipped, v.rows-len(rows), colors) {
				rows = append(rows, margin+row)
			}
			last = v.printed.line(line).number
			if first == 0 {
				first = last
			}
		}
		skipped = 0
	}
	return rows, first, last
}
