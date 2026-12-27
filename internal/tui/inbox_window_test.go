package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

const longAddress = "https://tsune.internal.example-company.com"

var tooSmall = [][2]int{{19, 40}, {120, 5}, {80, 1}, {5, 5}, {1, 1}, {0, 0}}

func (p *person) resizes(t *testing.T, size [2]int) {
	t.Helper()
	p.gets(t, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
}

func TestALongAddressIsCutAndTheScreenStays(t *testing.T) {
	t.Parallel()
	for _, address := range []string{longAddress, "https://" + strings.Repeat("設定.", 60) + "example.com"} {
		for columns := 20; columns <= 90; columns++ {
			for _, rows := range []int{6, 24} {
				person := sit(t, columns, rows, Inbox{Address: address})
				person.requireFit(t, columns, rows)
				lines := person.lines()
				said := strings.TrimPrefix(lines[0], "  ")
				start, isCut := strings.CutSuffix(said, cutMark)
				whole := "Connecting to " + address
				if !strings.HasPrefix(said, "Connecting to") || !strings.HasPrefix(whole, start) || !isCut && said != whole {
					t.Fatalf("%d by %d: the first line is %q, want %q or its start with the mark %s:\n%s", columns, rows, said, whole, cutMark, person.sees())
				}
				if !strings.HasSuffix(lines[len(lines)-1], "q quit") || len(lines) != rows {
					t.Fatalf("%d by %d: the screen does not end with q quit:\n%s", columns, rows, person.sees())
				}
			}
		}
	}
	if person := sit(t, 80, 24, Inbox{Address: longAddress}); person.lines()[0] != "  Connecting to "+longAddress {
		t.Errorf("a wide window does not show the whole address:\n%s", person.sees())
	}
}

func TestALostConnectionHidesNoJobInANarrowWindow(t *testing.T) {
	t.Parallel()
	for _, lost := range []time.Duration{0, 2 * time.Minute, 59 * time.Minute, 23 * time.Hour, 400 * 24 * time.Hour} {
		for columns := 20; columns <= 40; columns++ {
			for _, rows := range []int{6, 10, 24} {
				inbox := inboxOf(gateJob("j_1", "Backfill", "harbor/api", 0, "Read it."), letters("B")[0])
				inbox.Address, inbox.LostSince, inbox.Reason = longAddress, noon.Add(-lost), "no answer"
				person := sit(t, columns, rows, inbox)
				person.requireFit(t, columns, rows)
				lines := person.lines()
				if !slices.Contains(lines, "  Backfill") || !strings.Contains(lines[0], "No connection") || !strings.HasSuffix(lines[len(lines)-1], "q quit") {
					t.Fatalf("%d by %d, lost for %s: want the open job, that there is no connection, and q quit:\n%s", columns, rows, lost, person.sees())
				}
			}
		}
	}
}

func TestAKeyDoesNothingWhileTheWindowIsTooSmall(t *testing.T) {
	t.Parallel()
	for name, person := range everySituation(t) {
		for _, size := range [][2]int{{19, 40}, {120, 5}, {1, 1}} {
			waits := *person
			waits.resizes(t, size)
			waits.resizes(t, [2]int{120, 40})
			for _, key := range []string{"s", "1", "2", "0", "enter", "esc", "?", "space", "b", "x", "up", "down", "pgup", "pgdown"} {
				presses := *person
				presses.resizes(t, size)
				if small := presses.sees(); size[0] >= 19 && !strings.Contains(small, "small") {
					t.Fatalf("%s: %d by %d is large enough for\n%s", name, size[0], size[1], small)
				}
				presses.types(t, key, key)
				presses.resizes(t, [2]int{120, 40})
				if waits.sees() != presses.sees() {
					t.Fatalf("%s: %s at %d by %d changes the screen from\n%s\nto\n%s", name, key, size[0], size[1], waits.sees(), presses.sees())
				}
			}
			for _, key := range []tea.KeyPressMsg{pressed('q', 0), pressed('c', tea.ModCtrl), pressed('z', tea.ModCtrl)} {
				small := *person
				small.resizes(t, size)
				if _, command := update(small.now, key); command == nil {
					t.Errorf("%s: %s does nothing at %d by %d", name, key, size[0], size[1])
				}
			}
		}
	}
}
