// Package markdown puts the text of a stranger into a Markdown text, where it has no effect.
package markdown

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxCode is the most characters that Code shows between its backticks.
const MaxCode = 80

// Code shows text as code on one line. It writes a backtick and each character that a person cannot see as an escape.
func Code(text string) string {
	if text == "" {
		return "`\"\"`"
	}
	var shown strings.Builder
	length, whole := 0, 0
	for len(text) > 0 {
		_, size := utf8.DecodeRuneInString(text)
		piece := escaped(text[:size])
		text = text[size:]
		shown.WriteString(piece)
		if length += utf8.RuneCountInString(piece); length > MaxCode {
			return "`" + shown.String()[:whole] + "…`"
		}
		if length < MaxCode {
			whole = shown.Len()
		}
	}
	return "`" + shown.String() + "`"
}

func escaped(character string) string {
	switch character {
	case "`":
		return `\x60`
	case `"`:
		return character
	}
	quoted := strconv.Quote(character)
	return quoted[1 : len(quoted)-1]
}

// Cut keeps text up to at, and mark says where it ends. A cut inside a fenced block takes characters away until the closing fence
// has room before at. A cut inside code on a line takes all of that code away, because its start alone would be no code.
func Cut(text string, at int, mark string) string {
	var block fence
	opened, inside, paragraph := 0, 0, 0
	for start := 0; start < at; {
		end := endOfLine(text, start)
		line := text[start:end]
		found, isFence := fenceOf(line)
		switch {
		case block.marks != "":
			if end <= at && block.closedBy(line) {
				block, paragraph = fence{}, end
			}
		case isFence:
			block, opened, inside = found, start, end
		case strings.TrimSpace(line) == "":
			paragraph = end
		}
		start = end
	}
	if block.marks == "" {
		return withoutOpening(text[:startOfCode(text, paragraph, at)]) + mark
	}
	closing := "\n" + block.indent + block.marks
	kept := text[:at]
	for range closing {
		_, size := utf8.DecodeLastRuneInString(kept)
		kept = kept[:len(kept)-size]
	}
	if last := startOfLastLine(kept); last > 0 && block.closedBy(kept[last:]) {
		kept = kept[:last-1]
	}
	if len(kept) < inside {
		return text[:opened] + mark
	}
	return kept + mark + closing
}

type fence struct{ indent, marks, info string }

func fenceOf(line string) (fence, bool) {
	trimmed := strings.TrimLeft(line, " ")
	if trimmed == "" || trimmed[0] != '`' && trimmed[0] != '~' {
		return fence{}, false
	}
	info := strings.TrimLeft(trimmed, trimmed[:1])
	found := fence{line[:len(line)-len(trimmed)], trimmed[:len(trimmed)-len(info)], strings.TrimSpace(info)}
	isFence := len(found.indent) <= 3 && len(found.marks) >= 3 && (found.marks[0] == '~' || !strings.Contains(info, "`"))
	return found, isFence
}

func (f fence) closedBy(line string) bool {
	found, isFence := fenceOf(line)
	return isFence && found.info == "" && strings.HasPrefix(found.marks, f.marks)
}

// withoutOpening drops a last line that opens a block only because the cut took its end away.
func withoutOpening(kept string) string {
	last := startOfLastLine(kept)
	if _, isFence := fenceOf(kept[last:]); isFence {
		return kept[:last]
	}
	return kept
}

func endOfLine(text string, from int) int {
	if next := strings.IndexByte(text[from:], '\n'); next >= 0 {
		return from + next + 1
	}
	return len(text)
}

func startOfLastLine(text string) int { return strings.LastIndexByte(text, '\n') + 1 }

// startOfCode gives at, or the start of the code on a line that a cut there would leave open.
func startOfCode(text string, from, at int) int {
	for start := nextBacktick(text, from); start < at; {
		inside := start + backticksAt(text, start)
		end := endOfCode(text, inside, inside-start)
		if end > at {
			return start
		}
		start = nextBacktick(text, max(inside, end))
	}
	return at
}

// endOfCode is 0 for backticks that no equal ones close, because Markdown shows them as they are.
func endOfCode(text string, from, backticks int) int {
	for at := nextBacktick(text, from); at < len(text); at = nextBacktick(text, at) {
		count := backticksAt(text, at)
		if at += count; count == backticks {
			return at
		}
	}
	return 0
}

func nextBacktick(text string, from int) int {
	if next := strings.IndexByte(text[from:], '`'); next >= 0 {
		return from + next
	}
	return len(text)
}

func backticksAt(text string, at int) int {
	return len(text[at:]) - len(strings.TrimLeft(text[at:], "`"))
}
