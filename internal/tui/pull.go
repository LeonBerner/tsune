package tui

import (
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

// A terminal repeats a held key only after a delay, and a person can set a long one.
const untilOpensAgain = 2 * time.Second

type pullStep int

const (
	noPull pullStep = iota
	opening
	opened
	// notOpened shows the address until the person goes back.
	notOpened
)

// pull is the pull request that the person opened last.
type pull struct {
	step pullStep
	// attempt tells the late message of an older page apart, and each one gets one call.
	attempt      int
	job, address string
	number       int32
	result       Opening
	// held is true until the key is quiet or another key comes, and holds makes an older timer worthless.
	held  bool
	holds int
}

type pullOpened struct {
	attempt int
	result  Opening
}

type keyWasQuiet struct{ holds int }

func (s state) hasPage() bool { return s.open.GetPullRequest().GetUrl() != "" }

func (s state) asksToMerge() bool { return jobwords.QuestionOf(s.open).Kind == jobwords.Merge }

func (s state) opensPull() state {
	if s.pull.held || s.pull.step == opening && s.pull.job == s.open.GetId() {
		return s
	}
	asked := s.open.GetPullRequest()
	s.pull.step, s.pull.attempt = opening, s.pull.attempt+1
	s.pull.job, s.pull.address, s.pull.number = s.open.GetId(), asked.GetUrl(), asked.GetNumber()
	return s
}

func (s state) holdsKey() (state, tea.Cmd) {
	s.pull.held, s.pull.holds = true, s.pull.holds+1
	holds := s.pull.holds
	return s, tea.Tick(untilOpensAgain, func(time.Time) tea.Msg { return keyWasQuiet{holds} })
}

// takesOtherKey also takes the words about a page that is open from the status line.
func (s state) takesOtherKey() state {
	s.pull.held = false
	if s.pull.step == opened {
		s.pull.step = noPull
	}
	return s
}

// takesPull never puts an address over another job or over an answer.
func (s state) takesPull(came pullOpened) state {
	if s.pull.step != opening || s.pull.attempt != came.attempt {
		return s
	}
	s.pull.result = came.result
	s.pull.result.Unsafe = s.pull.result.Unsafe || !isPlainASCII(s.pull.address)
	switch {
	case s.open.GetId() != s.pull.job || s.answer.step != noAnswer:
		s.pull.step = noPull
	case came.result.Opened:
		s.pull.step = opened
	default:
		s.pull.step, s.help, s.typed = notOpened, false, ""
	}
	return s
}

func pullInWords(number int32) string {
	if number > 0 {
		return fmt.Sprintf("pull request #%d", number)
	}
	return "the pull request"
}

func pullInShort(number int32) string {
	if number > 0 {
		return fmt.Sprintf("#%d", number)
	}
	return "the pull request"
}

func (s state) statusOfPull() string {
	if s.open.GetId() != s.pull.job {
		return ""
	}
	switch long, short := pullInWords(s.pull.number), pullInShort(s.pull.number); s.pull.step {
	case opening:
		return s.firstThatFits("Tsune opens "+long+" in the browser", "Tsune opens "+short, "Tsune opens it")
	case opened:
		return s.firstThatFits("Tsune sent "+long+" to the browser", "The browser has "+short, "Browser has it")
	}
	return ""
}

// whatToMerge names the host of the page, because a server can name any one.
func (s state) whatToMerge() []part {
	word := part{bold(s.toneOf(jobwords.Merge)), jobwords.Merge.Word()}
	short := pullInShort(s.open.GetPullRequest().GetNumber())
	texts := []string{"Read and merge " + short + " on the forge", "Merge " + short + " on the forge", "On the forge"}
	if host, opens := PageHost(s.open.GetPullRequest().GetUrl()); opens {
		texts = []string{"Press o to open " + short + " on " + host, "Open " + short + " on " + host, "Press o to open " + short, "Press o"}
	}
	for _, text := range texts {
		if parts := []part{word, {nil, "   "}, {nil, text}}; widthOf(parts) <= s.columns() {
			return parts
		}
	}
	return []part{word}
}

// addressScreen shows no part of an address, because a part can lead to another page.
func (s state) addressScreen() []string {
	result, address := s.pull.result, s.rowsOfAddress()
	why := s.wrappedLines(result.Reason)
	if result.Unsafe {
		why = append(why, s.wrappedLines("The server gave this address for "+pullInWords(s.pull.number)+":")...)
	} else {
		why = append(why, s.wrappedLines("Open "+pullInWords(s.pull.number)+" yourself:")...)
	}
	for _, all := range [][]string{slices.Concat([]string{""}, why, []string{""}, address), slices.Concat(why, address)} {
		if len(all) <= s.room() {
			return all
		}
	}
	lines, _ := linesWithMark("The window is too small for the address. Make it larger", s.columns(), s.room())
	return s.indented(nil, lines...)
}

// rowsOfAddress starts a long address at the edge, so that a person copies no blanks with it.
func (s state) rowsOfAddress() (rows []string) {
	address := s.pull.address
	if s.pull.result.Unsafe {
		return s.behindBar(address, s.room()/2)
	}
	if termtext.Width(address) <= s.columns() {
		return []string{margin + address}
	}
	for chunk := range slices.Chunk([]byte(address), s.width) {
		rows = append(rows, string(chunk))
	}
	return rows
}

func (s state) behindBar(text string, most int) (rows []string) {
	lines := quoted(inFull(text), s.columns()-termtext.Width(quoteBar))
	for _, line := range lines[:min(len(lines), max(most, 1))] {
		rows = append(rows, margin+painted(s.palette().second, quoteBar)+line)
	}
	if last := len(rows) - 1; len(lines) > len(rows) {
		rows[last] = margin + painted(s.palette().second, quoteBar) + cut(lines[last]+" "+moreMark, s.columns()-termtext.Width(quoteBar))
	}
	return rows
}

// aboutPull is for the whole question, and the address has a bar because it comes from the server.
func (s state) aboutPull(pull *tsunev1.PullRequest) []string {
	const most = 20
	heading := "Pull request"
	if number := pull.GetNumber(); number > 0 {
		heading += fmt.Sprintf(" #%d", number)
	}
	return slices.Concat(s.indented(bold(nil), heading), s.behindBar(pull.GetUrl(), most))
}
