package tui

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	moreMark = "…"
	// The bar marks each line of others, so that none looks like a line of Tsune.
	quoteBar = "│ "

	mostOfALine = 4 << 10
	// A whole text can join into one character, and each line would read it to its end again.
	mostOfACharacter = 128
	// The server keeps at most 64 KB of the details of a gate.
	mostOfAQuestion = 128 << 10
)

func headOf(text string, most int) (head string, all bool) {
	if len(text) <= most {
		return text, true
	}
	for most > 0 && !utf8.RuneStart(text[most]) {
		most--
	}
	return text[:most], false
}

// oneLine makes a text of others safe to show on a line of Tsune.
func oneLine(text string) string {
	head, all := headOf(text, mostOfALine)
	line := strings.Join(strings.Fields(termtext.OneLine(head)), " ")
	if !all {
		line += moreMark
	}
	return line
}

func cut(text string, columns int) string {
	if start, _ := startOf(text, columns); start == text {
		return text
	}
	if columns < 1 {
		return ""
	}
	start, _ := startOf(text, columns-1)
	return start + moreMark
}

func startOf(text string, columns int) (start string, used int) {
	end := 0
	// It stops at the last column that fits, because a word of a server can have a megabyte.
	for end < len(text) {
		near, _ := headOf(text[end:], mostOfACharacter)
		cluster, width := ansi.FirstGraphemeCluster(near, ansi.GraphemeWidth)
		width = max(width, termtext.Width(cluster))
		if used+width > columns {
			if end > 0 {
				break
			}
			return startOfCluster(cluster, columns)
		}
		end, used = end+len(cluster), used+width
	}
	return text[:end], used
}

// A character with many marks can be wider than a whole line.
func startOfCluster(cluster string, columns int) (start string, used int) {
	for at, r := range cluster {
		width := termtext.Width(string(r))
		if used+width > columns {
			return cluster[:at], used
		}
		used += width
	}
	return cluster, used
}

func firstLines(text string, width, most int) (lines []string, all bool) {
	for line := range wrapped(text, width) {
		if len(lines) == most {
			return lines, false
		}
		lines = append(lines, line)
	}
	return lines, true
}

func linesWithMark(text string, width, most int) (lines []string, all bool) {
	lines, all = firstLines(text, width, most)
	if last := len(lines) - 1; !all && last >= 0 {
		start, _ := startOf(lines[last], width-1)
		lines[last] = start + moreMark
	}
	return lines, all
}

func wrapped(text string, width int) iter.Seq[string] {
	return func(yield func(string) bool) {
		for paragraph := range strings.SplitSeq(text, "\n") {
			indent := ""
			// The commands indent each later line of the server, so that it does not look like a line of Tsune.
			if strings.HasPrefix(paragraph, "  ") {
				indent = "  "
			}
			for line := range wrappedLine(strings.Join(strings.Fields(paragraph), " "), width, indent, indent) {
				if !yield(line) {
					return
				}
			}
		}
	}
}

// wrappedLine keeps the spaces between two words, except where a new line starts.
func wrappedLine(rest string, width int, first, later string) iter.Seq[string] {
	return func(yield func(string) bool) {
		line, left, gap := first, width-len(first), ""
		for rest != "" {
			word, _, _ := strings.Cut(rest, " ")
			rest = rest[len(word):]
			start, used := startOf(word, left-len(gap))
			if start != word && gap != "" {
				if !yield(line) {
					return
				}
				line, left, gap = later, width-len(later), ""
				start, used = startOf(word, left)
			}
			for start != word {
				if !yield(line + start) {
					return
				}
				word = word[len(start):]
				line, left = later, width-len(later)
				start, used = startOf(word, left)
			}
			line, left = line+gap+start, left-len(gap)-used
			next := strings.TrimLeft(rest, " ")
			gap, rest = rest[:len(rest)-len(next)], next
		}
		yield(line)
	}
}

// quoted keeps the lines and the spaces of a text of others.
func quoted(text string, width int) (lines []string) {
	head, all := headOf(strings.TrimRight(text, "\r\n\t "), mostOfAQuestion)
	for line := range strings.SplitSeq(head, "\n") {
		clean := strings.TrimRight(termtext.OneLine(strings.ReplaceAll(line, "\t", "    ")), " ")
		words := strings.TrimLeft(clean, " ")
		indent := strings.Repeat(" ", min(len(clean)-len(words), width/2))
		if start, _ := startOf(clean, width); start == clean {
			indent = clean[:len(clean)-len(words)]
		}
		lines = slices.AppendSeq(lines, wrappedLine(words, width, indent, ""))
	}
	if !all {
		lines = append(lines, moreMark)
	}
	return lines
}

func isPlainASCII(text string) bool {
	for i := range len(text) {
		if text[i] < ' ' || text[i] > '~' {
			return false
		}
	}
	return true
}

// inFull keeps each character of a text of others on one line, and it writes those that a person cannot see as an escape.
func inFull(text string) string { return withSpaces(termtext.VisibleSigns(text)) }

// subjectInFull lets an emoji have its sign, because a subject has a meaning only for a person.
func subjectInFull(text string) string { return withSpaces(termtext.VisibleControls(text)) }

func withSpaces(text string) string {
	if isPlainASCII(text) {
		return text
	}
	const stop = 4
	var line strings.Builder
	column := 0
	for i, part := range strings.Split(strings.ReplaceAll(text, "\n", `\n`), "\t") {
		if i > 0 {
			spaces := stop - column%stop
			line.WriteString(strings.Repeat(" ", spaces))
			column += spaces
		}
		line.WriteString(part)
		column += termtext.Width(part)
	}
	return line.String()
}

func isBlank(r rune) bool { return r == '\t' || r == '\u2800' || unicode.Is(unicode.Zs, r) }

func blanksAsCodes(text string) string {
	var codes strings.Builder
	for _, r := range text {
		switch {
		case !isBlank(r):
			codes.WriteRune(r)
		case r == '\t':
			codes.WriteString(`\t`)
		case r == ' ':
			codes.WriteString(`\x20`)
		default:
			fmt.Fprintf(&codes, `\u%04x`, r)
		}
	}
	return codes.String()
}

// nameInFull shows each blank that is not a space inside the name as a code, because two names can differ only there.
func nameInFull(name string) string {
	if name == "" {
		return "No name"
	}
	text := strings.ReplaceAll(termtext.VisibleSigns(name), "\n", `\n`)
	inner := strings.Trim(text, " ")
	before := strings.Index(text, inner)
	words := strings.Split(inner, " ")
	for i := range words {
		words[i] = blanksAsCodes(words[i])
	}
	return blanksAsCodes(text[:before]) + strings.Join(words, " ") + blanksAsCodes(text[before+len(inner):])
}

// changedInFull also shows the blanks at the end of a line.
func changedInFull(line string) string {
	text := strings.TrimRightFunc(line, isBlank)
	return inFull(text) + blanksAsCodes(line[len(text):])
}

func age(at *timestamppb.Timestamp, now time.Time) string {
	if at == nil {
		return ""
	}
	return ageOf(now.Sub(at.AsTime()))
}

func ageOf(passed time.Duration) string {
	switch {
	case passed < time.Minute:
		return "now"
	case passed < time.Hour:
		return fmt.Sprintf("%dm", int(passed.Minutes()))
	case passed < 24*time.Hour:
		return fmt.Sprintf("%dh", int(passed.Hours()))
	}
	return fmt.Sprintf("%dd", int(passed.Hours()/24))
}

func inWords(passed time.Duration) string {
	if passed < time.Minute {
		return "under 1m"
	}
	return ageOf(passed)
}
