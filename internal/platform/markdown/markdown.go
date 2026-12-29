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

// CutAt gives at, or the start of the code that a cut there would leave open.
func CutAt(text string, at int) int {
	for start := nextBacktick(text, 0); start < at; {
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
