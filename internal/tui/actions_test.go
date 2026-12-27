package tui

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func situationsWithEachAction(t *testing.T) map[string]*person {
	t.Helper()
	all := everySituation(t)
	all["one job"] = sit(t, 120, 40, inboxOf(letters("A")...))
	all["no numbers"] = sit(t, 25, 12, inboxOf(manyJobs(3)...))
	all["no rows"] = sit(t, 120, 9, inboxOf(manyJobs(40)...))
	all["a long line"] = sit(t, 120, 24, inboxOf(manyJobs(40)...))
	all["a change that scrolls"] = readsChange(t, 120, 24, manyFiles(3, 40))
	all["the middle of a change"] = readsChange(t, 120, 24, manyFiles(3, 40))
	all["the middle of a change"].types(t, "n", "n", "n")
	all["a change that fits"] = readsChange(t, 120, 100, smallChange())
	return all
}

func pressedFor(name string) tea.KeyPressMsg {
	if name == "ctrl+c" || name == "ctrl+z" {
		return pressed(rune(name[len(name)-1]), tea.ModCtrl)
	}
	return keyOf(name)
}

func TestAKeyWorksExactlyWhereItsActionSaysSo(t *testing.T) {
	seen := map[string]bool{}
	for name, person := range situationsWithEachAction(t) {
		now := person.now.situation()
		if now.screen == typesNumber || now.screen == atNotice {
			continue
		}
		for _, one := range actions {
			for _, key := range one.pressed {
				does := slices.ContainsFunc(actions, func(other action) bool { return slices.Contains(other.pressed, key) && other.works(now) })
				after, command := update(person.now, pressedFor(key))
				changes := !reflect.DeepEqual(after, person.now) || command != nil
				if changes && !does {
					t.Errorf("%s: %s does something, and no action says so", name, key)
				}
				if changes && does {
					seen[key] = true
				}
			}
		}
	}
	for _, one := range actions {
		for _, key := range one.pressed {
			if !seen[key] {
				t.Errorf("%s does nothing on each of these screens", key)
			}
		}
	}
}

func TestTheHelpChangesNothingBelowIt(t *testing.T) {
	for name, person := range situationsWithEachAction(t) {
		if screen := person.now.situation().screen; screen == noList || screen == inHelp || screen == typesNumber {
			continue
		}
		before := person.sees()
		if person.types(t, "?"); !person.says("these keys") {
			t.Errorf("%s: ? does not show the keys:\n%s", name, person.sees())
		}
		if person.types(t, "down", "down", "up", "down", "s", "1", "enter", "space", "esc"); person.sees() != before {
			t.Errorf("%s: after the help the screen is\n%s\nwant\n%s", name, person.sees(), before)
		}
	}
}

func TestOneKeyHasOnlyOneActionOnAScreen(t *testing.T) {
	for name, person := range situationsWithEachAction(t) {
		owner := map[string]int{}
		for i, one := range actions {
			for _, key := range one.pressed {
				if other, taken := owner[key]; taken && one.works(person.now.situation()) {
					t.Errorf("%s: %s belongs to the actions %d and %d", name, key, other, i)
				}
				if one.works(person.now.situation()) {
					owner[key] = i
				}
			}
		}
	}
}

func TestTheLastLineAndTheHelpKnowEachAction(t *testing.T) {
	person := sit(t, 120, 40, inboxOf(letters("AB")...))
	person.types(t, "?")
	help := person.sees()
	inHelp := map[string]string{"↑↓": "↑ ↓", "p": "n p", "1": "1 2 3"}
	for _, one := range actions {
		if one.command == nil && one.name == "" || one.works == nil {
			t.Errorf("the action %q has no word or no condition", one.inHelp.name)
		}
		name := one.name
		if other, found := inHelp[name]; found {
			name = other
		}
		if name == "" {
			name = one.inHelp.name
		}
		if !regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + ` `).MatchString(help) {
			t.Errorf("the help does not know %s:\n%s", name, help)
		}
	}
	for name, want := range map[string]string{
		"nothing is known": "q quit", "all done": "? keys   q quit", "the help": "esc back   q quit", "a job that left": "? keys   q quit   any other key goes on",
		"a number": "enter go to job 1   1 and another digit   esc drop the number   q quit", "a job": "1-13 open   s skip   enter the whole question   ? keys   q quit", "one job": "enter the whole question   ? keys   q quit",
		"no rows": "s skip   enter the whole question   ? keys   q quit", "no numbers": "? keys  q quit", "a long line": "1-7 open   s skip   ↑↓ move   enter the whole question   ? keys   q quit", "a change that fits": "esc back   ? keys   q quit",
		"a change that scrolls": "space next page   b previous page   ↑↓ move   n next file   p previous file   esc back   ? keys   q quit",
	} {
		person, found := situationsWithEachAction(t)[name]
		if !found {
			t.Fatalf("there is no screen %q", name)
		}
		lines := person.lines()
		if got := strings.TrimSpace(lines[len(lines)-1]); got != want {
			t.Errorf("%s: the last line is %q, want %q", name, got, want)
		}
	}
}
