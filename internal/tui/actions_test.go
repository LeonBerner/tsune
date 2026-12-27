package tui

import (
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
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
	all["a pull request"] = sit(t, 120, 40, inboxOf(append([]*tsunev1.Job{readyPull()}, letters("AB")...)...))
	all["a failed job with a pull request"] = sit(t, 120, 40, inboxOf(failedWithPull()))
	all["an address"] = sit(t, 120, 40, inboxOf(readyPull()))
	all["an address"] = all["an address"].afterTheTimersOf(t, pressedFor("o"))
	all["an address"].gets(t, pullOpened{1, Opening{Reason: "Tsune opens no browser over SSH"}})
	all["a failed step"] = sit(t, 120, 40, withSteps(fiveJobs()[3], "checkout=4s check=failed publish=skipped"))
	all["a question with steps"] = sit(t, 120, 40, withSteps(fiveJobs()[3], works))
	all["a question with steps"].types(t, "enter")
	all["an output"] = readsOutputOf(t, 120, 24, OutputGoesOn, printed(numbered(1, 100)))
	all["the middle of an output"] = readsOutputOf(t, 120, 24, OutputGoesOn, printed(numbered(1, 100)))
	all["the middle of an output"].types(t, "p")
	all["the middle of an output"].gets(t, withOutput(all["the middle of an output"].now.inbox, "checkout", OutputComplete, printed(numbered(1, 100))))
	all["the middle of an output"].types(t, "b")
	all["the working jobs"] = browses(t, 120, 24, "w", manyWorking(40)...)
	all["the working jobs"].types(t, "down")
	all["the ended jobs"] = browses(t, 120, 24, "e", failedWithPull())
	all["a working job"] = browses(t, 120, 24, "w", workingJob("j_w", "Docs", time.Hour))
	all["a working job"].gets(t, withPage(all["a working job"].now.inbox, withSteps(workingJob("j_w", "Docs", time.Hour), works).Page.Read))
	all["a working job"].types(t, "1")
	return all
}

func pressedFor(name string) tea.KeyPressMsg {
	if name == "ctrl+c" || name == "ctrl+z" {
		return pressed(rune(name[len(name)-1]), tea.ModCtrl)
	}
	if key, found := map[string]rune{"home": tea.KeyHome, "end": tea.KeyEnd}[name]; found {
		return tea.KeyPressMsg{Code: key}
	}
	return keyOf(name)
}

func TestAKeyWorksExactlyWhereItsActionSaysSo(t *testing.T) {
	t.Parallel()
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
	for name, person := range situationsOfAnAnswer(t) {
		now := person.now.situation()
		for _, one := range actions {
			for _, key := range one.pressed {
				after := person.afterTheTimersOf(t, pressedFor(key))
				does := slices.ContainsFunc(actions, func(other action) bool { return slices.Contains(other.pressed, key) && other.works(now) })
				changes := after.rawScreen() != person.rawScreen()
				if changes && !does && !slices.Contains(scrolls, key) {
					t.Errorf("%s: %s changes the screen, and no action says so", name, key)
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

func (p *person) afterTheTimersOf(t *testing.T, message tea.Msg) *person {
	t.Helper()
	after := *p
	inBubble(func(*testing.T) {
		for messages := []tea.Msg{message}; len(messages) > 0; messages = messages[1:] {
			if commands, ok := commandsIn(messages[0]); ok {
				for _, command := range commands {
					messages = append(messages, command())
				}
				continue
			}
			var next tea.Cmd
			if after.now, next = update(after.now, messages[0]); next != nil {
				messages = append(messages, next())
			}
		}
	})(t)
	return &after
}

func (p *person) rawScreen() string { return view(p.now, p.at) }

func TestTheHelpChangesNothingBelowIt(t *testing.T) {
	t.Parallel()
	for name, person := range situationsWithEachAction(t) {
		if screen := person.now.situation().screen; screen == noList || screen == inHelp || screen == atAddress || screen == typesNumber {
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
	t.Parallel()
	situations := situationsWithEachAction(t)
	maps.Copy(situations, situationsOfAnAnswer(t))
	for name, person := range situations {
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
	t.Parallel()
	person := sit(t, 120, 40, inboxOf(letters("AB")...))
	person.types(t, "?")
	help := person.sees()
	inHelp := map[string]string{"↑↓": "↑ ↓", "p": "n p", "G": "g G", "1": "1 2 3", "space": "space b", "b": "space b", "w": "w e", "e": "w e"}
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
		"nothing is known": "q quit", "a pull request": "1-2 open   s skip   enter the whole question   o open #212   w working   e ended   ? keys   q quit", "an address": "esc back   q quit", "all done": "w working   e ended   ? keys   q quit", "the help": "esc back   q quit", "a job that left": "? keys   q quit   any other key goes on",
		"a number": "enter go to job 1   1 and another digit   esc drop the number   q quit", "a job": "1-13 open   s skip   enter the whole question   w working   e ended   ? keys   q quit", "one job": "enter the whole question   w working   e ended   ? keys   q quit",
		"no rows": "s skip   enter the whole question   w working   e ended   ? keys   q quit", "no numbers": "enter read  q quit", "a long line": "1-7 open   s skip   ↑↓ move   enter the whole question   w working   e ended   ? keys   q quit", "a change that fits": "a approve   d deny   esc back   ? keys   q quit",
		"a failed step": "enter the whole question   l output   w working   e ended   ? keys   q quit", "an output": "b previous page   ↑↓ move   g start   p previous step   esc back   ? keys   q quit",
		"the middle of an output": "space next page   b previous page   ↑↓ move   g start   G end   n next step   esc back   ? keys   q quit",
		"the working jobs":        "1-17 open   ↑↓ move   e ended   esc back   ? keys   q quit", "the ended jobs": "1 open   w working   esc back   ? keys   q quit", "a working job": "l output   esc back   ? keys   q quit",
		"a change that scrolls": "a approve  d deny  space next  b prev  ↑↓ move  n file  p prev file  esc back  ? keys  q quit",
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

func TestTheKeyThatReadsStaysInANarrowLastLine(t *testing.T) {
	t.Parallel()
	gate := theGate()
	for columns := 20; columns <= 60; columns++ {
		for name, inbox := range map[string]Inbox{"a gate": asksAbout(gate), "a gate and more": inboxOf(append([]*tsunev1.Job{gate}, manyJobs(30)...)...), "a pull request": inboxOf(letters("AB")...)} {
			person := sit(t, columns, 24, inbox)
			if last := person.lines()[23]; !strings.Contains(last, "enter read") && !strings.Contains(last, "enter the whole question") {
				t.Errorf("%s, %d columns: the last line is %q", name, columns, last)
			}
			person.requireFit(t, columns, 24)
			if person.types(t, "enter"); !strings.Contains(person.lines()[23], "esc back") {
				t.Errorf("%s, %d columns: the last line of the whole question is %q", name, columns, person.lines()[23])
			}
			if person.gets(t, inboxOf()); !strings.Contains(person.lines()[23], "? keys") {
				t.Errorf("%s, %d columns: the last line after the job left is %q", name, columns, person.lines()[23])
			}
		}
	}
}
