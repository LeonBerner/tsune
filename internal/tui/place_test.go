package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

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

var otherSizes = [][2]int{{49, 30}, {200, 60}, {20, 6}, {7, 3}, {33, 12}, {0, 0}, {120, 200}, {80, 24}}

func TestAnotherSizeOfTheWindowKeepsTheWordAtTheTop(t *testing.T) {
	job := theGate()
	job.Title = strings.Join(numberedWords("title", 30), " ")
	job.Gate.Message = strings.Join(numberedWords("reason", 60), " ")
	job.Gate.Details = strings.Join(numberedWords("detail", 40), "\n\n") + "\n" + strings.Join(numberedWords("more", 200), " ")
	long := manyFiles(4, 6)
	for i, one := range long.Uncommitted {
		one.Hunks[0].Lines = append(one.Hunks[0].Lines, "+"+strings.Join(numberedWords(string(rune('a'+i)), 300), " "), "+設 "+strings.Join(numberedWords("wide"+string(rune('a'+i)), 300), " "))
	}
	reader := sit(t, 80, 24, inboxOf(job))
	reader.types(t, "enter")
	reader.gets(t, withChange(inboxOf(job), job, long))
	for steps := range 40 {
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
