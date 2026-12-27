package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestTheAnswerAndTheWindowKeepThePlaceOfThePerson(t *testing.T) {
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 100), "\n")
	inbox := inboxOf(job)
	person := sit(t, 80, 24, inbox)
	person.types(t, "enter", "space", "space")
	before := person.topOfTheScroll()
	person.gets(t, withChange(inbox, job, manyFiles(5, 40)))
	if person.topOfTheScroll() != before {
		t.Errorf("the answer moves the question:\n%s", person.sees())
	}
	person.types(t, "n", "n", "n")
	place := person.now
	person.gets(t, withChange(inbox, job, manyFiles(5, 40)))
	if person.now.readAbove != place.readAbove || person.now.change != place.change {
		t.Errorf("the same change moves the place from line %d to %d, or it is laid out again", place.readAbove, person.now.readAbove)
	}
	for _, size := range [][2]int{{49, 30}, {200, 60}, {20, 6}, {80, 24}} {
		person.resizes(t, size)
		person.requireFit(t, size[0], size[1])
	}
	if person.now.readAbove != place.readAbove {
		t.Errorf("the window moves the place from line %d to %d", place.readAbove, person.now.readAbove)
	}
	person.resizes(t, [2]int{120, 40})
	person.types(t, "esc")
	if person.types(t, "enter"); !person.says("detail000") || !person.says("The change") && len(person.details()) == 0 {
		t.Errorf("a person who comes back does not start at the question:\n%s", person.sees())
	}
}

var otherSizes = [][2]int{{49, 30}, {200, 60}, {20, 6}, {7, 3}, {33, 12}, {0, 0}, {120, 60}, {80, 24}}

func TestAnotherSizeOfTheWindowKeepsTheWordAtTheTop(t *testing.T) {
	t.Parallel()
	job := theGate()
	job.Title = strings.Join(numberedWords("title", 30), " ")
	job.Gate.Message = strings.Join(numberedWords("reason", 60), " ")
	job.Gate.Details = strings.Join(numberedWords("detail", 40), "\n\n") + "\n" + strings.Join(numberedWords("more", 100), " ")
	long := manyFiles(2, 6)
	for i, one := range long.Uncommitted {
		one.Hunks[0].Lines = append(one.Hunks[0].Lines, "+"+strings.Join(numberedWords(string(rune('a'+i)), 120), " "), "+設 "+strings.Join(numberedWords("wide"+string(rune('a'+i)), 120), " "))
	}
	reader := sit(t, 80, 24, inboxOf(job))
	reader.types(t, "enter")
	reader.gets(t, withChange(inboxOf(job), job, long))
	for steps := range 25 {
		if steps > 0 {
			reader.types(t, "space")
		}
		copied := *reader
		person := &copied
		rowsAtTheTop := func() (first, second string) {
			var texts []string
			for _, row := range person.rawLines() {
				if at := strings.IndexAny(row, "│┆"); at >= 0 && !strings.Contains(row, "title") && strings.ContainsAny(row, "0123456789") {
					texts = append(texts, strings.ReplaceAll(row[at+len("│ "):], " ", ""))
				}
			}
			texts = append(texts, "", "")
			return texts[0], texts[1]
		}
		before := person.sees()
		first, _ := rowsAtTheTop()
		start := first[:min(len(first), 12)]
		for _, size := range otherSizes {
			person.resizes(t, size)
			person.requireFit(t, size[0], size[1])
			if size[0] < 33 || size[1] < 12 || person.now.readAbove == person.now.rowsOfQuestion()-person.now.linesOfQuestion() {
				continue
			}
			top, next := rowsAtTheTop()
			if at := strings.Index(top+next, start); steps > 0 && (at < 0 || at >= len(top)) {
				t.Fatalf("%d pages down, at %v the row at the top is %q, and it was the one with %q:\n%s", steps, size, top, start, person.sees())
			}
		}
		if person.sees() != before {
			t.Fatalf("%d pages down, back at the first size the screen is\n%s\nwant\n%s", steps, person.sees(), before)
		}
	}
}

func TestTheStartAndATitleThatLeavesKeepTheirPlace(t *testing.T) {
	job := theGate()
	job.Title = strings.Join(numberedWords("title", 40), " ")
	job.Gate.Details = strings.Join(numberedWords("detail", 100), "\n")
	inbox := withChange(inboxOf(job), job, smallChange())
	person := sit(t, 80, 24, inbox)
	person.types(t, "enter", "space", "space", "esc", "enter")
	person.requireNumbers(t, 1)
	person.resizes(t, [2]int{80, 10})
	if !person.says("│ title000") {
		t.Errorf("a person at the start does not see the title that comes into the text:\n%s", person.sees())
	}
	person.requireNumbers(t, 1)
	person.types(t, "down", "down")
	if !person.says("title020") {
		t.Fatalf("two lines down is not in the title:\n%s", person.sees())
	}
	person.resizes(t, [2]int{80, 24})
	person.requireNumbers(t, 1)
}

func (p *person) requireNumbers(t *testing.T, first int) {
	t.Helper()
	if want := fmt.Sprintf("Lines %d to ", first); !p.says(want) {
		t.Fatalf("the screen does not say %q:\n%s", want, p.sees())
	}
}

func TestAnAnswerThatAddsRowsAboveKeepsThePlace(t *testing.T) {
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 30), "\n")
	inbox := withChange(inboxOf(job), job, manyFiles(5, 40))
	page := &tsunev1.GetJobResponse{Job: proto.CloneOf(job)}
	page.Job.Gate.Triggers = []*tsunev1.GateTrigger{{Step: "apply", Jobs: []*tsunev1.PlannedJob{{Repo: "harbor/api", Title: "One"}, {Repo: "harbor/api", Title: "Two"}}}}
	for _, keys := range [][]string{{}, {"space"}, {"space", "space"}, {"n", "n", "n", "down", "down"}} {
		person := sit(t, 80, 24, inbox)
		person.types(t, append([]string{"enter"}, keys...)...)
		before, rows := person.topOfTheScroll(), person.now.rowsOfQuestion()
		person.gets(t, withPage(inbox, page))
		if person.now.rowsOfQuestion() <= rows {
			t.Fatalf("the page adds no row to the question:\n%s", person.sees())
		}
		if first := strings.Split(before, "\n")[:3]; !slices.Equal(strings.Split(person.topOfTheScroll(), "\n")[:3], first) {
			t.Errorf("after %q the page moves the place:\n%s\nwant at the top\n%s", keys, person.sees(), before)
		}
	}

	person := sit(t, 80, 24, inboxOf(job))
	person.types(t, "enter", "space")
	person.resizes(t, [2]int{80, 80})
	before := person.topOfTheScroll()
	person.gets(t, inbox)
	if got := person.topOfTheScroll(); !strings.HasPrefix(got, before[:200]) {
		t.Errorf("all of the question was on the screen, and the change moves it:\n%s", person.sees())
	}
}

func TestAChangeThatComesWhileTheWindowIsTooSmallHasItsPlace(t *testing.T) {
	job := theGate()
	inbox := withChange(inboxOf(job), job, smallChange())
	for _, rows := range []int{6, 7, 8, 9, 24} {
		person := sit(t, 80, rows, inboxOf(job))
		person.types(t, "enter", "space", "space", "space", "space", "space")
		person.resizes(t, [2]int{80, 3})
		person.gets(t, inbox, inbox)
		if person.resizes(t, [2]int{80, 24}); !person.says("The change   3 files") {
			t.Errorf("%d rows: the change is not on the screen:\n%s", rows, person.sees())
		}
	}
}

func TestAPersonWhoLeftTheEndOfTheQuestionCanGoOnInAnotherWindow(t *testing.T) {
	t.Parallel()
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 100), " ")
	inbox := withChange(inboxOf(job), job, manyFiles(3, 40))
	for name, message := range map[string]tea.Msg{"a key": keyOf("?"), "news": inbox, "another size": tea.WindowSizeMsg{Width: 60, Height: 20}, "enter": keyOf("enter")} {
		person := sit(t, 30, 8, inbox)
		person.types(t, "enter")
		for range 200 {
			person.types(t, "space")
		}
		person.types(t, "esc")
		person.resizes(t, [2]int{120, 30})
		before := person.sees()
		if person.gets(t, message); name == "news" && person.sees() != before {
			t.Errorf("the same news changes the screen from\n%s\nto\n%s", before, person.sees())
		}
		person.types(t, "esc", "enter")
		if !person.says("Read the change.") {
			t.Errorf("after %s, Enter does not show the start of the question:\n%s", name, person.sees())
		}
	}
}

func TestALaterSizeGoesBackToTheLastPlaceOfAKey(t *testing.T) {
	t.Parallel()
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 400), " ")
	inbox := withChange(inboxOf(job), job, manyFiles(3, 40))
	page := &tsunev1.GetJobResponse{Job: proto.CloneOf(job)}
	page.Job.Gate.Triggers = []*tsunev1.GateTrigger{{Step: "apply", Jobs: []*tsunev1.PlannedJob{{Repo: "harbor/api", Title: "One"}}}}
	tall := sit(t, 40, 20, inbox)
	tall.types(t, "enter", "space", "space")
	tall.resizes(t, [2]int{200, 400})
	tall.types(t, "esc", "enter")
	tall.resizes(t, [2]int{40, 20})
	tall.requireNumbers(t, 1)
	for name, between := range map[string][]tea.Msg{
		"only sizes":              {},
		"news":                    {inbox},
		"the page":                {withPage(inbox, page)},
		"the keys":                {keyOf("?"), tea.WindowSizeMsg{Width: 60, Height: 30}, keyOf("esc")},
		"a key that does nothing": {keyOf("x")},
		"a window with all of it": {tea.WindowSizeMsg{Width: 200, Height: 400}, keyOf("up"), keyOf("down")},
	} {
		person := sit(t, 40, 20, inbox)
		person.types(t, "enter", "space", "space", "space", "down")
		before := person.topOfTheScroll()
		person.gets(t, tea.WindowSizeMsg{Width: 150, Height: 30})
		person.gets(t, between...)
		if person.gets(t, tea.WindowSizeMsg{Width: 40, Height: 20}); person.topOfTheScroll() != before {
			t.Errorf("%s: back at the first size the top is\n%s\nwant\n%s", name, person.topOfTheScroll(), before)
		}
	}
}

func TestALineThatNeedsFewerRowsKeepsItsLastRowAtTheTop(t *testing.T) {
	marked := strings.Repeat("e\u0301\u0302\u0303", 40)
	person := readsChange(t, 30, 12, notCommitted(file(changed, "a", hunk(1, 1, "+"+marked+"end", "+the line below", "+x", "+x", "+x", "+x", "+x", "+x", "+x", "+x", "+x"))))
	for !strings.Contains(person.topOfTheScroll(), "end") || !strings.Contains(strings.Split(person.topOfTheScroll(), "\n")[0], "end") {
		person.types(t, "down")
	}
	person.resizes(t, [2]int{70, 12})
	if first, _, _ := strings.Cut(person.topOfTheScroll(), "\n"); !strings.Contains(first, "end") {
		t.Errorf("the row at the top is %q, want the line that ends with end:\n%s", first, person.sees())
	}
}

func TestARowThatStartsWithASpaceKeepsItsWordAtTheTop(t *testing.T) {
	t.Parallel()
	for _, space := range []string{" ", "\u3000", "\u2800"} {
		requireTheWordAtTheTop(t, space)
	}
}

func requireTheWordAtTheTop(t *testing.T, space string) {
	t.Helper()
	line := strings.Join(numberedWords("word", 60), space)
	found := 0
	for columns := 31; columns < 60; columns += 4 {
		person := readsChange(t, columns, 12, notCommitted(file(changed, "a", hunk(1, 1, "+"+line, "+"+line, "+"+line))))
		rows := func() []string { return append(strings.Split(person.topOfTheScroll(), "\n"), "") }
		person.types(t, "n")
		for range 25 {
			person.types(t, "down")
			_, text, _ := strings.Cut(rows()[0], "┆ ")
			if !strings.HasPrefix(text, space+"word") {
				continue
			}
			found++
			word, before := text[len(space):len(space)+7], person.now
			for other := columns - 10; other < columns+20; other += 3 {
				person.resizes(t, [2]int{other, 12})
				_, top, _ := strings.Cut(strings.ReplaceAll(rows()[0], "│", "┆"), "┆ ")
				_, next, _ := strings.Cut(rows()[1], "┆ ")
				if at := strings.Index(top+next, word); at < 0 || at >= len(top) {
					t.Fatalf("%d and then %d columns: the row at the top is %q, want the one with %s:\n%s", columns, other, top, word, person.sees())
				}
			}
			person.now, person.seen = before, nil
		}
	}
	if found < 5 {
		t.Errorf("only %d rows start with the space %+q", found, space)
	}
}

func TestTheHeadingOfTheChangeStaysAtTheTopWhenTheChangeComes(t *testing.T) {
	t.Parallel()
	job := theGate()
	job.Gate.Details = strings.Join(numberedWords("detail", 30), "\n")
	for _, up := range []int{1, 2} {
		person := sit(t, 80, 10, inboxOf(job))
		person.types(t, "enter")
		for !strings.HasPrefix(strings.TrimSpace(strings.Split(person.topOfTheScroll(), "\n")[0]), "The change") {
			before := person.now.readAbove
			if person.types(t, "down"); person.now.readAbove == before {
				person.resizes(t, [2]int{80, person.now.height - up})
			}
		}
		person.gets(t, withChange(inboxOf(job), job, smallChange()))
		if first, _, _ := strings.Cut(person.topOfTheScroll(), "\n"); !strings.Contains(first, "The change   3 files") {
			t.Errorf("the row at the top is %q:\n%s", first, person.sees())
		}
	}
}

func TestNewsDoNotMoveAPersonInARowWithOnlySpaces(t *testing.T) {
	job := theGate()
	for _, sign := range []string{"x", "設"} {
		inbox := withChange(inboxOf(job), job, notCommitted(file(changed, "a", hunk(1, 1, "+"+sign+strings.Repeat(" ", 900)+sign))))
		person := sit(t, 49, 12, inbox)
		person.types(t, "enter", "n", "space", "down", "down", "down")
		first, _, _ := strings.Cut(person.topOfTheScroll(), "\n")
		before := person.now.readAbove
		if person.gets(t, inbox, inbox); person.now.readAbove != before || strings.TrimSpace(first) != "+ ┆" {
			t.Errorf("the row %q was row %d at the top, and now it is row %d", first, before, person.now.readAbove)
		}
	}
}
