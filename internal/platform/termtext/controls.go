// Package termtext fits text to a terminal. Filter the text of others first. Then cut it, wrap it or put it in a table,
// because these functions do not filter.
package termtext

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// IsControl leaves out the end of a line and a tab.
func IsControl(r rune) bool {
	return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r))
}

// showsNothing leaves out the marks that stand on the character before them, such as an accent.
func showsNothing(r rune) bool {
	return IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// asEmojiSign asks for the picture of the character before it.
const asEmojiSign = '\ufe0f'

// emojis has the blocks with the characters that can be a picture. It leaves out the digits, which start a key such as 1️⃣.
var emojis = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00a9, Hi: 0x00ae, Stride: 5}, {Lo: 0x203c, Hi: 0x203c, Stride: 1}, {Lo: 0x2049, Hi: 0x2049, Stride: 1}, {Lo: 0x2122, Hi: 0x2122, Stride: 1}, {Lo: 0x2139, Hi: 0x2139, Stride: 1},
		{Lo: 0x2194, Hi: 0x21aa, Stride: 1}, {Lo: 0x2300, Hi: 0x23ff, Stride: 1}, {Lo: 0x24c2, Hi: 0x24c2, Stride: 1}, {Lo: 0x25aa, Hi: 0x25ff, Stride: 1}, {Lo: 0x2600, Hi: 0x27bf, Stride: 1},
		{Lo: 0x2934, Hi: 0x2935, Stride: 1}, {Lo: 0x2b05, Hi: 0x2b55, Stride: 1}, {Lo: 0x3030, Hi: 0x3030, Stride: 1}, {Lo: 0x303d, Hi: 0x303d, Stride: 1}, {Lo: 0x3297, Hi: 0x3299, Stride: 2},
	},
	R32:         []unicode.Range32{{Lo: 0x1f000, Hi: 0x1faff, Stride: 1}},
	LatinOffset: 1,
}

// VisibleControls writes each character that could hide or change what a person reads as an escape. The sign that makes an emoji
// stays behind one, because it hides nothing there.
func VisibleControls(text string) string { return visible(text, true) }

// VisibleSigns also writes the sign of an emoji as an escape, for texts that a person compares.
func VisibleSigns(text string) string { return visible(text, false) }

func visible(text string, keepsEmojis bool) string {
	var visible strings.Builder
	last := utf8.RuneError
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&visible, `\x%02x`, text[0])
		case !showsNothing(r), keepsEmojis && r == asEmojiSign && unicode.Is(emojis, last):
			visible.WriteString(text[:size])
		case r == '\r':
			visible.WriteString(`\r`)
		case r < utf8.RuneSelf:
			fmt.Fprintf(&visible, `\x%02x`, r)
		case r > 0xffff:
			fmt.Fprintf(&visible, `\U%08x`, r)
		default:
			fmt.Fprintf(&visible, `\u%04x`, r)
		}
		last, text = r, text[size:]
	}
	return visible.String()
}

// OneLine keeps text of an issue or an agent from moving the cursor of the
// terminal.
func OneLine(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, text)
}
