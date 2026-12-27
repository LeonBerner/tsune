package tui

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	besideAQuote = 6
	prose        = "Read the migration with care before it runs, because nobody can take it back after the old table is gone."
)

var tables = map[string]string{
	"the files of a change": `internal/orders/backfill_test.go | 64 ++++++++++++++++++++++++++
 internal/orders/store.go        | 12 +++--
 docs/orders.md                  |  3 +
 3 files changed, 71 insertions(+), 8 deletions(-)`,
	"a table": `| Table      | Rows      | Old column      | New column             |
| ---------- | --------- | --------------- | ---------------------- |
| orders     | 1,204,111 | region_name     | region_id              |

| customers  |    88,010 |                 | region_id              |`,
	"steps with an indent": `1. Stop the workers
    a. wait until each of them has ended its last order, and then look again
        kubectl scale deployment/workers --replicas=0 --namespace=orders-production
2. Run the migration`,
	"wide characters": `  注文テーブル      | 地域の列を追加してから古い列を削除します
  é́ e            | ファイル設定ファイル設定ファイル設定ファイル設定`,
	"characters that join":   strings.Repeat("\u1100", 120) + " | " + strings.Repeat("\u0915\u094d", 60),
	"one word with no space": "  " + strings.Repeat("0123456789", 30),
}

func (p *person) quotes() (lines []string) {
	all, title := p.lines(), p.rowsOfTheHead()
	for title < len(all) && (all[title] == "" || strings.HasPrefix(all[title], "  │") || strings.HasPrefix(all[title], "  ┆")) {
		title++
	}
	for _, line := range all[title:] {
		if text, found := strings.CutPrefix(line, "  │"); found {
			lines = append(lines, strings.TrimPrefix(text, " "))
		}
	}
	return lines
}

func leadingSpaces(text string) int { return len(text) - len(strings.TrimLeft(text, " ")) }

func lostInTheWrap(text string, shown []string, columns int) string {
	for line := range strings.SplitSeq(text, "\n") {
		most := 1
		if width := termtext.Width(line); width > columns {
			most = 2*width/columns + 2
		}
		rest := line
		for part := 0; part == 0 || strings.TrimSpace(rest) != ""; part++ {
			if len(shown) == 0 || part == most {
				return fmt.Sprintf("%q has %d parts, and %q is not there", line, part, rest)
			}
			if termtext.Width(shown[0]) > columns {
				return fmt.Sprintf("%q is wider than %d columns", shown[0], columns)
			}
			spaces, left := leadingSpaces(shown[0]), leadingSpaces(rest)
			after, follows := strings.CutPrefix(rest[left:], shown[0][spaces:])
			if !follows || spaces > left || part == 0 && spaces != left || shown[0] == "" && rest != "" {
				return fmt.Sprintf("part %d of %q is %q, want the start of %q", part+1, line, shown[0], rest)
			}
			rest, shown = after, shown[1:]
		}
	}
	if len(shown) > 0 {
		return fmt.Sprintf("the text ends, and then comes %q", shown)
	}
	return ""
}

func TestAWrappedLineOfTheQuestionKeepsItsSpacesAndCharacters(t *testing.T) {
	for name, table := range tables {
		for _, field := range []string{"message", "details"} {
			t.Run(name+" in the "+field, func(t *testing.T) {
				job := gateJob("j_1", "Backfill", "harbor/api", 0, "")
				if field == "message" {
					job.Gate.Message = table
				} else {
					job.Gate.Details = table
				}
				for columns := 24; columns <= 110; columns++ {
					person := sit(t, columns, 200, inboxOf(job))
					person.types(t, "enter")
					person.requireFit(t, columns, 200)
					if lost := lostInTheWrap(table, person.quotes(), columns-besideAQuote); lost != "" {
						t.Fatalf("%d columns: %s\n%s", columns, lost, strings.TrimSpace(person.sees()))
					}
				}
			})
		}
	}
}

func TestAWrappedSentenceOfTheQuestionBreaksNoWord(t *testing.T) {
	words := strings.Fields(prose)
	for columns := 24; columns <= 110; columns++ {
		person := sit(t, columns, 60, inboxOf(gateJob("j_1", "Backfill", "harbor/api", 0, prose)))
		person.types(t, "enter")
		if got := strings.Fields(strings.Join(person.quotes(), " ")); !slices.Equal(got, words) {
			t.Fatalf("%d columns: the words are %q, want %q", columns, got, words)
		}
	}
}

func processorTime(t *testing.T) time.Duration {
	t.Helper()
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &used); err != nil {
		t.Fatal(err)
	}
	return time.Duration(used.Utime.Nano() + used.Stime.Nano())
}

func TestTheTimeForALongTextGrowsAsItsLength(t *testing.T) {
	timeFor := func(text string) time.Duration {
		job := gateJob("j_1", "Backfill", "harbor/api", 0, "")
		job.Gate.Details = text
		person := sit(t, 80, 24, inboxOf(job))
		start := processorTime(t)
		person.types(t, "enter")
		person.sees()
		return processorTime(t) - start
	}
	begin := time.Now()
	for name, part := range map[string]string{
		"first letters of Hangul": "\u1100", "vowels of Hangul": "\u1161", "last letters of Hangul": "\u11a8", "accents": "\u0301",
		"signs that join the next one": "\u0600", "joined letters of Devanagari": "\u0915\u094d", "flags": "\U0001f1e9", "joined pictures": "\U0001f469\u200d",
		"one word": "x", "wide characters": "設", "spaces": " ", "words": "word ", "short lines": "x\n", "gaps": "x" + strings.Repeat(" ", 300),
	} {
		if t.Failed() && time.Since(begin) > time.Minute {
			t.Fatal("the test did not measure the other kinds of text, because one failed and a minute passed")
		}
		t.Run(name, func(t *testing.T) {
			const smaller, times, most, enough = 15 << 10, 4, 1.7, 3
			short := "x" + strings.Repeat(part, smaller/len(part)) + "x"
			long := "x" + strings.Repeat(part, times*smaller/len(part)) + "x"
			leastShort, leastShorts, leastLong, rounds := time.Hour, time.Hour, time.Hour, 0
			start, used := time.Now(), processorTime(t)
			for processorTime(t)-used < 3*time.Second && (rounds < enough || time.Since(start) < 10*time.Second) {
				var shorts time.Duration
				for i := range times {
					if i == times/2 {
						leastLong = min(leastLong, timeFor(long))
					}
					took := timeFor(short)
					leastShort, shorts = min(leastShort, took), shorts+took
				}
				leastShorts = min(leastShorts, shorts)
				rounds++
				if float64(leastLong) < most*times*float64(leastShort) || rounds >= enough && float64(leastLong) < most*float64(leastShorts) {
					return
				}
			}
			t.Errorf("a text that is %d times as long takes %.1f times as long: %s and %s after %d rounds", times, float64(leastLong)/float64(leastShort), leastShort, leastLong, rounds)
		})
	}
}

func numberedWords(name string, count int) (words []string) {
	for i := range count {
		words = append(words, fmt.Sprintf("%s%03d", name, i))
	}
	return words
}

func TestOnlyTheWholeQuestionShowsALongTitleInFull(t *testing.T) {
	title := strings.Join(numberedWords("title", 24), " ")
	job := gateJob("j_1", title, "harbor/api", 0, "Read the migration.")
	for _, columns := range []int{49, 80, 120} {
		person := sit(t, columns, 24, inboxOf(job))
		before := person.sees()
		if open := person.open(); !strings.HasPrefix(open, "title000 title001") || !strings.HasSuffix(open, cutMark) || person.lines()[person.rowsOfTheHead()+2] != "  harbor/api   just now" {
			t.Errorf("%d columns: the first screen does not have the title on one line with the mark %s:\n%s", columns, cutMark, before)
		}
		person.types(t, "enter")
		person.requireFit(t, columns, 24)
		if !strings.HasPrefix(person.open(), "title000 title001") || !person.says(title) || strings.Contains(person.sees(), cutMark) {
			t.Errorf("%d columns: the whole question does not show the whole title:\n%s", columns, person.sees())
		}
		if got := regexp.MustCompile(`title[0-9]{3}\b`).FindAllString(person.sees(), -1); len(got) != 24 {
			t.Errorf("%d columns: the screen has %d whole words of the title, want 24:\n%s", columns, len(got), person.sees())
		}
		if !person.says("Approve?") || !person.says("Read the migration.") {
			t.Errorf("%d columns: the long title hides the question:\n%s", columns, person.sees())
		}
		person.types(t, "esc")
		if person.sees() != before {
			t.Errorf("%d columns: after esc the screen is\n%s\nwant\n%s", columns, person.sees(), before)
		}
	}
}

func (p *person) sawAfterEach(t *testing.T, key string, pattern *regexp.Regexp) (seen map[string]bool) {
	t.Helper()
	seen = map[string]bool{}
	for range 1000 {
		before := p.sees()
		for _, found := range pattern.FindAllString(before, -1) {
			seen[found] = true
		}
		if p.types(t, key); p.sees() == before {
			return seen
		}
	}
	t.Fatalf("%s moves the question without an end:\n%s", key, p.sees())
	return nil
}

func TestALongTitleInALowWindowHidesNoPartOfTheQuestion(t *testing.T) {
	titles, details := numberedWords("title", 24), numberedWords("detail", 30)
	job := gateJob("j_1", strings.Join(titles, " "), "harbor/api", 0, "")
	job.Gate.Details = strings.Join(details, "\n")
	want := slices.Sorted(slices.Values(slices.Concat(titles, details)))
	for _, size := range [][2]int{{80, 24}, {49, 24}, {49, 14}, {40, 12}, {30, 10}, {24, 8}} {
		for _, key := range []string{"down", "space", "pgdown"} {
			person := sit(t, size[0], size[1], inboxOf(job))
			person.types(t, "enter")
			seen := person.sawAfterEach(t, key, regexp.MustCompile(`(title|detail)[0-9]{3}`))
			if got := slices.Sorted(maps.Keys(seen)); !slices.Equal(got, want) {
				t.Errorf("%d by %d: a person who goes on with %s sees only %q", size[0], size[1], key, got)
			}
		}
	}
}

func longQuestion(lines int) Inbox {
	job := gateJob("j_1", "Backfill", "harbor/api", 0, "")
	job.Gate.Details = strings.Join(numberedWords("detail", lines), "\n")
	return withPage(inboxOf(append(letters("ABCD"), job)...), asksAbout(job).Page.Read)
}

func readsALongQuestion(t *testing.T, columns, rows int) *person {
	t.Helper()
	person := sit(t, columns, rows, longQuestion(100))
	for range 4 {
		person.types(t, "s")
	}
	if person.types(t, "enter"); len(person.details()) == 0 {
		t.Fatalf("the question does not start with its details:\n%s", person.sees())
	}
	return person
}

func (p *person) details() (numbers []int) {
	for _, found := range regexp.MustCompile(`detail([0-9]{3})`).FindAllStringSubmatch(p.sees(), -1) {
		number, _ := strconv.Atoi(found[1])
		numbers = append(numbers, number)
	}
	return numbers
}

func TestAPageKeepsOneLineOfTheOldOne(t *testing.T) {
	for _, keys := range [][2]string{{"space", "b"}, {"pgdown", "pgup"}} {
		for _, size := range [][2]int{{80, 24}, {49, 24}, {120, 40}, {60, 14}} {
			t.Run(fmt.Sprintf("%s and %s at %d by %d", keys[0], keys[1], size[0], size[1]), func(t *testing.T) {
				person := readsALongQuestion(t, size[0], size[1])
				top := person.sees()
				end := *person
				for range 200 {
					end.types(t, "down")
				}
				bottom := end.sees()

				steps := 0
				for ; person.sees() != bottom && steps < 100; steps++ {
					before := person.details()
					person.types(t, keys[0])
					after, last := person.details(), before[len(before)-1]
					if atEnd := person.sees() == bottom; atEnd && after[0] > last || !atEnd && (after[0] != last || len(after) != len(before)) {
						t.Fatalf("%s goes from the lines %v to %v, want a page that starts with line %d", keys[0], before, after, last)
					}
				}
				if want := 100/len(numbersOn(top)) + 3; steps < 2 || steps > want {
					t.Fatalf("%d times %s go to the end, want 2 to %d", steps, keys[0], want)
				}
				person.types(t, keys[0], keys[0], keys[0])
				if person.sees() != bottom {
					t.Fatalf("%s goes past the end:\n%s", keys[0], person.sees())
				}
				if person.types(t, "up"); person.sees() == bottom {
					t.Fatalf("after %s at the end, the first key up does nothing", keys[0])
				}
				person.types(t, "down")

				for steps = 0; person.sees() != top && steps < 100; steps++ {
					before := person.details()
					person.types(t, keys[1])
					after := person.details()
					if last := after[len(after)-1]; person.sees() == top && last < before[0] || person.sees() != top && last != before[0] {
						t.Fatalf("%s goes from the lines %v to %v, want a page that ends with line %d", keys[1], before, after, before[0])
					}
				}
				person.types(t, keys[1], keys[1], keys[1])
				if person.sees() != top {
					t.Fatalf("%s goes past the start:\n%s", keys[1], person.sees())
				}
				if person.types(t, "down"); person.sees() == top {
					t.Fatalf("after %s at the start, the first key down does nothing", keys[1])
				}
			})
		}
	}
}

func numbersOn(screen string) []string {
	return regexp.MustCompile(`detail[0-9]{3}`).FindAllString(screen, -1)
}

func TestAPageGoesOnInEachWindow(t *testing.T) {
	for _, columns := range []int{20, 49} {
		for rows := 6; rows <= 40; rows += 5 {
			person := readsALongQuestion(t, columns, rows)
			for _, key := range []string{"space", "b", "pgdown", "pgup"} {
				if seen := person.sawAfterEach(t, key, regexp.MustCompile(`detail[0-9]{3}`)); len(seen) != 100 {
					t.Fatalf("%d by %d: a person who goes through the question with %s sees %d of 100 lines", columns, rows, key, len(seen))
				}
				person.requireFit(t, columns, rows)
			}
		}
	}
}

var (
	pageForward = regexp.MustCompile(`(?i)\bspace\b|\bpg ?do?w?n\b|\bpage down\b`)
	pageBack    = regexp.MustCompile(`\bb\b|(?i:\bpg ?up\b|\bpage up\b)`)
)

func TestThePageKeysWorkOnlyInAQuestionThatDoesNotFit(t *testing.T) {
	situations := everySituation(t)
	situations["a list with hidden rows"] = sit(t, 80, 24, inboxOf(manyJobs(30)...))
	for name, person := range situations {
		if name == "a job that left" || name == "a long question" {
			continue
		}
		before, lines := person.sees(), person.lines()
		if last := lines[len(lines)-1]; pageForward.MatchString(last) || pageBack.MatchString(last) {
			t.Errorf("%s: the last line is %q, but there is no page to turn", name, last)
		}
		for _, key := range []string{"space", "b", "pgdown", "pgup"} {
			now := *person
			if now.types(t, key); now.sees() != before {
				t.Errorf("%s: %s changes the screen from\n%s\nto\n%s", name, key, before, now.sees())
			}
		}
	}
}

func TestTheLastLineOfALongQuestionNamesThePageKeys(t *testing.T) {
	for _, columns := range []int{49, 60, 80, 120} {
		person := readsALongQuestion(t, columns, 24)
		person.requireFit(t, columns, 24)
		last := person.lines()[23]
		if !pageForward.MatchString(last) || !pageBack.MatchString(last) || !strings.Contains(last, "esc") || !strings.Contains(last, "q quit") {
			t.Errorf("%d columns: the last line is %q, want a key for the next page and one for the page before, esc and q", columns, last)
		}
	}
}

func TestTheHelpNamesThePageKeysForTheQuestion(t *testing.T) {
	names := map[string]*regexp.Regexp{
		"space": regexp.MustCompile(`(?i)\bspace\b`), "b": regexp.MustCompile(`\bb\b`),
		"Page Down": regexp.MustCompile(`(?i)\bpg ?do?w?n\b|\bpage down\b`), "Page Up": regexp.MustCompile(`(?i)\bpg ?up\b|\bpage up\b`),
	}
	for _, columns := range []int{49, 80, 120} {
		for place, person := range map[string]*person{
			"the first screen": sit(t, columns, 24, inboxOf(letters("ABCD")...)), "a long question": readsALongQuestion(t, columns, 24),
		} {
			t.Run(fmt.Sprintf("%s, %d columns", place, columns), func(t *testing.T) {
				person.types(t, "space")
				before := person.sees()
				person.types(t, "?")
				person.requireFit(t, columns, 24)
				help := person.sees()
				if strings.Contains(help, cutMark) {
					t.Errorf("the help is cut:\n%s", help)
				}
				for _, key := range []string{"1", "s", "enter", "esc", "[?]", "ctrl[+]z", "q"} {
					if !regexp.MustCompile(`(?m)^ +` + key + ` `).MatchString(help) {
						t.Errorf("no line of the help starts with the key %s:\n%s", key, help)
					}
				}
				for name, pattern := range names {
					if entry := entryOf(person.lines(), pattern); !strings.Contains(entry, "question") {
						t.Errorf("the help says %q about %s, want that it is for the question:\n%s", entry, name, help)
					}
				}
				person.types(t, "space", "b", "pgdown", "pgup")
				if person.sees() != help {
					t.Errorf("a page key changes the help to\n%s", person.sees())
				}
				person.types(t, "?")
				if person.sees() != before {
					t.Errorf("after the help the screen is\n%s\nwant\n%s", person.sees(), before)
				}
			})
		}
	}
}

func entryOf(lines []string, key *regexp.Regexp) string {
	at := slices.IndexFunc(lines, key.MatchString)
	if at < 0 {
		return ""
	}
	for at > 0 && strings.HasPrefix(lines[at], "   ") {
		at--
	}
	entry := lines[at]
	for _, line := range lines[at+1:] {
		if !strings.HasPrefix(line, "   ") {
			break
		}
		entry += " " + strings.TrimSpace(line)
	}
	return entry
}

func TestAPageKeyAfterTheJobLeftReachesNoOtherQuestion(t *testing.T) {
	first := longQuestion(100).List.Jobs[4]
	next := longQuestion(100).List.Jobs[4]
	next.Id, next.Title, next.Gate.RunId = "j_2", "Another job", "r_2"
	for _, key := range []string{"space", "b", "pgdown", "pgup"} {
		person := sit(t, 80, 24, inboxOf(first, next))
		person.types(t, "enter", "space")
		person.gets(t, inboxOf(next))
		person.wantNotice(t, answered)
		person.types(t, key)
		if person.says(answered) {
			if person.open() != first.Title {
				t.Errorf("%s: the notice is about %q, want %q", key, person.open(), first.Title)
			}
			continue
		}
		if person.open() != next.Title || strings.Contains(person.lines()[23], "esc") || len(person.quotes()) > 0 {
			t.Errorf("%s opens the question of the next job, want its first screen:\n%s", key, person.sees())
		}
	}
}

func TestTheLastLineSaysTheWholeQuestionInAWideWindow(t *testing.T) {
	for _, count := range []int{1, 2, 5, 30} {
		for columns := 76; columns <= 160; columns++ {
			if last := sit(t, columns, 24, inboxOf(manyJobs(count)...)).lines()[23]; !strings.Contains(last, "enter the whole question") {
				t.Errorf("%d jobs, %d columns: the last line is %q", count, columns, last)
			}
		}
	}
}

func TestTheTitlesOfTheLineStartAndEndAtTheSameColumns(t *testing.T) {
	jobs := manyJobs(7)
	for i, wait := range []int{0, 0, 9, 14, 3 * 60, 120 * 24 * 60} {
		jobs[i].WaitingSince.Seconds -= int64(wait*60) - 3600
	}
	jobs[6].WaitingSince = nil
	for _, job := range jobs[1:] {
		job.Title = strings.Repeat("long title ", 30)
	}
	for columns := 36; columns <= 160; columns++ {
		person := sit(t, columns, 40, inboxOf(jobs...))
		places := map[[2]int]bool{}
		rows := 0
		for _, line := range person.lines() {
			if !rowOfAJob.MatchString(line) {
				continue
			}
			rows++
			start, end := strings.Index(line, "long"), strings.Index(line, cutMark)
			if start < 0 || end < 0 {
				t.Fatalf("%d columns: the row %q has no long title with the mark %s", columns, line, cutMark)
			}
			places[[2]int{start, termtext.Width(line[:end])}] = true
			if room := columns - start - termtext.Width(line[start:end]); room > 10 {
				t.Fatalf("%d columns: the title of %q leaves %d columns, want at most 10 for the time", columns, line, room)
			}
		}
		if rows != 6 || len(places) != 1 {
			t.Fatalf("%d columns: the titles of %d rows start and end at %v, want one place for 6 rows:\n%s", columns, rows, places, person.sees())
		}
	}
}
