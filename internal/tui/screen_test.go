package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	cutMark = "…"
	address = "http://127.0.0.1:4711"
	reason  = "no control plane runs from /home/octo/.tsune; run tsune start, name the settings file of another control plane with --config, " +
		"or pass --url and --token (or set TSUNE_URL and TSUNE_TOKEN)"
)

var longPath = "read /home/" + strings.Repeat("folder/", 20) + "config.yaml"

func shown(now state, width, height int) string {
	now, _ = update(now, tea.WindowSizeMsg{Width: width, Height: height})
	return ansi.Strip(view(now, noon))
}

func with(inbox Inbox) state {
	now, _ := update(state{}, inbox)
	return now
}

func joined(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r >= '─' && r <= '╿' {
			return -1
		}
		return r
	}, text)
}

func says(now state, width, height int, text string) bool {
	return strings.Contains(joined(shown(now, width, height)), joined(text))
}

func pressed(code rune, modifier tea.KeyMod) tea.KeyPressMsg {
	key := tea.KeyPressMsg{Code: code, Mod: modifier}
	if modifier == 0 && unicode.IsPrint(code) {
		key.Text = string(code)
	}
	return key
}

func TestAScreenWithNoAnswerYetNamesTheServerOnOneLine(t *testing.T) {
	now := with(Inbox{Address: address})
	for _, size := range [][2]int{{80, 24}, {40, 10}, {200, 60}} {
		lines := strings.Split(shown(now, size[0], size[1]), "\n")
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, address) }) {
			t.Errorf("%d by %d shows %q, want one line with %s", size[0], size[1], lines, address)
		}
	}
}

func TestAScreenWithNoServerGivesTheWholeReason(t *testing.T) {
	for _, ended := range []bool{false, true} {
		now := with(Inbox{Reason: reason, Ended: ended})
		for _, size := range [][2]int{{80, 24}, {60, 20}, {200, 60}} {
			if !says(now, size[0], size[1], reason) {
				t.Errorf("%d by %d shows this, want all of %q:\n%s", size[0], size[1], reason, shown(now, size[0], size[1]))
			}
		}
	}
}

func TestEachSizeShowsTheTextOrTheStartOfTheReasonOrThatTheWindowIsTooSmall(t *testing.T) {
	for name, answer := range map[string]struct {
		inbox Inbox
		text  string
	}{
		"no answer yet":                {Inbox{Address: address}, address},
		"a long reason":                {Inbox{Reason: reason}, reason},
		"a reason of more lines":       {Inbox{Reason: "the server refuses:\n  one\n\n  two"}, "the server refuses: one two"},
		"a reason with a long word":    {Inbox{Reason: longPath}, longPath},
		"a reason in wide characters":  {Inbox{Reason: "ファイル 設定 を読めません 👩‍💻"}, "ファイル 設定 を読めません"},
		"a reason with joined accents": {Inbox{Reason: "le de\u0301po\u0302t n'existe pas"}, "le de\u0301po\u0302t n'existe pas"},
	} {
		t.Run(name, func(t *testing.T) {
			now := with(answer.inbox)
			for width := range 90 {
				for height := range 30 {
					requireFit(t, now, width, height, answer.text)
				}
			}
			for _, size := range [][2]int{{80, 24}, {400, 200}} {
				if !says(now, size[0], size[1], answer.text) {
					t.Errorf("%d by %d does not show the text:\n%s", size[0], size[1], shown(now, size[0], size[1]))
				}
			}
		})
	}
}

func requireFit(t *testing.T, now state, width, height int, text string) {
	t.Helper()
	screen := shown(now, width, height)
	lines := strings.Split(screen, "\n")
	problem := ""
	for _, line := range lines {
		if ansi.StringWidth(line) > width {
			problem = fmt.Sprintf("the line %q is too wide", line)
		}
	}
	switch {
	case len(lines) > max(height, 1):
		problem = fmt.Sprintf("it has %d lines", len(lines))
	case width == 0 || height == 0 || problem != "":
	case says(now, width, height, text):
	case now.inbox.Reason == "" && strings.HasPrefix(screen, "  Connecting to") && strings.Contains(screen, cutMark):
	case now.inbox.Reason != "" && startOfReason(now, width, height) != "":
	case now.inbox.Reason != "" && width >= 20 && height >= 6:
		problem = "it does not show the start of the reason and the mark " + cutMark
	case len(lines) > 1:
		problem = "it shows a part of the text and no mark"
	case width >= 20 && !strings.Contains(screen, "small"):
		problem = "it does not say that the window is too small"
	case strings.TrimSpace(screen) == "":
		problem = "it is empty"
	}
	if problem != "" {
		t.Fatalf("%d by %d: %s:\n%s", width, height, problem, screen)
	}
}

func startOfReason(now state, width, height int) string {
	screen, whole := joined(shown(now, width, height)), joined(now.inbox.Reason)
	at := strings.Index(screen, string([]rune(whole)[:min(4, len([]rune(whole)))]))
	if at < 0 {
		return ""
	}
	start, _, marked := strings.Cut(screen[at:], cutMark)
	if !marked || !strings.HasPrefix(whole, start) {
		return ""
	}
	return start
}

func TestAReasonThatDoesNotFitFillsTheWindow(t *testing.T) {
	for name, long := range map[string]string{
		"many words":    strings.Repeat("the server refuses ", 500),
		"many lines":    strings.Repeat("the server refuses all of the calls of this person\n  ", 200),
		"one long word": strings.Repeat("refuses", 1500),
	} {
		t.Run(name, func(t *testing.T) {
			now := with(Inbox{Reason: long})
			requireFit(t, now, 80, 24, long)
			if start := startOfReason(now, 80, 24); len(start) < 500 {
				t.Errorf("80 by 24 shows %d characters of the reason, want 500 or more:\n%s", len(start), shown(now, 80, 24))
			}
		})
	}
}

func TestAReasonThatFitsHasNoMark(t *testing.T) {
	now := with(Inbox{Reason: reason})
	if screen := shown(now, 80, 24); strings.Contains(screen, cutMark) {
		t.Errorf("the screen says that the reason is cut, but all of it is there:\n%s", screen)
	}
}

func TestOneVeryLongWordDoesNotHoldTheScreen(t *testing.T) {
	now := with(Inbox{Reason: strings.Repeat("x", 1<<20)})
	drawn := make(chan string, 1)
	go func() { drawn <- shown(now, 80, 24) }()
	select {
	case screen := <-drawn:
		if len(strings.Split(screen, "\n")) > 24 {
			t.Error("the screen has more than 24 lines")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the screen is not ready after 10 seconds")
	}
}
