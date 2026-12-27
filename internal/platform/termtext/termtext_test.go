package termtext

import (
	"slices"
	"strings"
	"testing"
)

func TestATextFitsTheColumnsOfATerminal(t *testing.T) {
	for text, want := range map[string]int{"abc": 3, "漢字": 4, "e\u0301": 1, "": 0} {
		if got := Width(text); got != want {
			t.Errorf("the width of %q is %d, want %d", text, got, want)
		}
	}
	for text, want := range map[string]string{"short": "short", "a longer text": "a lon…", "漢字漢字": "漢字…"} {
		if got := Cut(6, text); got != want {
			t.Errorf("Cut gives %q, want %q", got, want)
		}
	}
	if got := Wrap("one two abcdefghij", 7); !slices.Equal(got, []string{"one two", "abcdefg", "hij"}) {
		t.Errorf("Wrap gives %q", got)
	}
}

func TestATableLeavesOutColumnsBeforeItCutsTheText(t *testing.T) {
	table := Table{
		Columns: []Column{{"ID", []string{"ID", "j_1"}}, {"TITLE", []string{"TITLE", "a title that is long"}}, {"STATE", []string{"STATE", "running"}}},
		Cut:     "TITLE", AtLeast: 10, LeftOut: []string{"STATE"},
	}
	for terminal, want := range map[int][]string{
		0:  {"ID   TITLE                 STATE", "j_1  a title that is long  running"},
		24: {"ID   TITLE       STATE", "j_1  a title t…  running"},
		18: {"ID   TITLE", "j_1  a title that…"},
	} {
		table.Terminal = terminal
		if got := table.Lines(); !slices.Equal(got, want) {
			t.Errorf("with %d columns the table is %q, want %q", terminal, got, want)
		}
	}
}

func TestNoTextControlsTheTerminal(t *testing.T) {
	const text = "a\x1b[2Jb\nc\u202ed"
	if got := OneLine(text); got != "a [2Jb c d" {
		t.Errorf("OneLine gives %q", got)
	}
	if got := VisibleControls(text); got != "a\\x1b[2Jb\nc\\u202ed" {
		t.Errorf("VisibleControls gives %q", got)
	}
}

func TestASignThatShowsNothingIsVisible(t *testing.T) {
	for sign, want := range map[string]string{
		"\u200b": `\u200b`, "\u200d": `\u200d`, "\ufeff": `\ufeff`, "\u2066": `\u2066`, "\u061c": `\u061c`, "\u00ad": `\u00ad`,
		"\ufe0f": `\ufe0f`, "\U000e0101": `\U000e0101`, "\U000e0041": `\U000e0041`, "\u034f": `\u034f`, "\u3164": `\u3164`, "\u1160": `\u1160`, "\uffa0": `\uffa0`,
		"\u2028": `\u2028`, "\u2029": `\u2029`, "\u0085": `\u0085`, "\x7f": `\x7f`, "\xff": `\xff`,
		"e\u0301": "e\u0301", "漢": "漢", "👩": "👩", "\u3000": "\u3000", "\t": "\t", "\n": "\n",
	} {
		if got := VisibleControls("a" + sign + "b"); got != "a"+want+"b" {
			t.Errorf("%+q becomes %+q, want %+q", sign, got, "a"+want+"b")
		}
	}
}

func TestASignThatMakesAnEmojiStaysBehindOne(t *testing.T) {
	for text, want := range map[string]string{
		"⚠\ufe0f": "⚠\ufe0f", "♻\ufe0f ❤\ufe0f": "♻\ufe0f ❤\ufe0f", "👍\ufe0f": "👍\ufe0f", "↔\ufe0f": "↔\ufe0f", "™\ufe0f": "™\ufe0f",
		"\ufe0f": `\ufe0f`, "a\ufe0f": `a\ufe0f`, "1\ufe0f": `1\ufe0f`, "設\ufe0f": `設\ufe0f`, "⚠\ufe0f\ufe0f": "⚠\ufe0f" + `\ufe0f`, "⚠\ufe0e": `⚠\ufe0e`, "⚠\u200b\ufe0f": `⚠\u200b\ufe0f`, "│\ufe0f": `│\ufe0f`,
	} {
		if got := VisibleControls(text); got != want {
			t.Errorf("%+q becomes %+q, want %+q", text, got, want)
		}
		if got, want := VisibleSigns(text), strings.ReplaceAll(want, "\ufe0f", `\ufe0f`); got != want {
			t.Errorf("%+q becomes %+q with each sign, want %+q", text, got, want)
		}
	}
}

func TestALogIsTheSameHoweverItIsCut(t *testing.T) {
	const output, want = "\x1b[31mred 漢\x1b[0m\r\n== step fake ==\n\x1b]0;title\aend", "red 漢\n == step fake ==\nend\n"
	for size := 1; size <= len(output); size++ {
		log := Log{Reserved: '='}
		var got strings.Builder
		for part := range slices.Chunk([]byte(output), size) {
			got.WriteString(log.Clean(part))
		}
		got.WriteString(log.End())
		if got.String() != want {
			t.Errorf("in parts of %d bytes the log is %q, want %q", size, got.String(), want)
		}
	}
}
