package contract

import (
	"strings"
	"unicode/utf8"
)

// maxNoteRunes caps the error a pull request shows for a control file, which
// can quote any name in it.
const maxNoteRunes = 300

func OneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// Note is why a control file cannot be used, short enough to show.
func Note(err error) string { return clip(err.Error(), maxNoteRunes) }

func clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n]) + "…"
}
