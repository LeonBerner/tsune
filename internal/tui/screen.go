package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/protobuf/types/known/timestamppb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

const (
	margin     = "  "
	footLines  = 3
	leastWidth = 20
	leastRoom  = 2

	// A longer line is hard to read.
	widestReason = 76
	// The place is there also with no steps, so the question does not move when they come.
	stepLines = 3
	// The text of GetJob has this place also before it comes, so nothing moves then.
	linesOfFailure = 4
	linesOfHold    = 3

	numberColumns = 5
	wordColumns   = 13
	leastTitle    = 10
	leastRow      = numberColumns + wordColumns + leastTitle
	timeColumns   = 4

	leastQuestion = 6
)

type part struct {
	style ansi.Style
	text  string
}

func widthOf(parts []part) (columns int) {
	for _, part := range parts {
		columns += termtext.Width(part.text)
	}
	return columns
}

func drawn(parts []part) string {
	var text strings.Builder
	for _, part := range parts {
		text.WriteString(painted(part.style, part.text))
	}
	return text.String()
}

// view gets the time, so that the screen can say how long a job waits.
func view(now state, at time.Time) string {
	if now.tooSmall() {
		return ansi.Truncate("Window too small", now.width, "")
	}
	body := now.body(at)
	body = append(body, make([]string, max(now.room()-len(body), 0))...)
	return strings.Join(slices.Concat(now.head(at), body, now.foot(at)), "\n")
}

func (s state) tooSmall() bool { return s.width < leastWidth || s.room() < leastRoom }

func (s state) palette() palette { return paletteOf(s.profile, s.ground) }

func (s state) room() int { return s.height - s.headLines() - footLines }

// columns is never too small to wrap a text, also in a window that is too small to show one.
func (s state) columns() int { return max(s.width, leastWidth) - 2*len(margin) }

// firstLine always fits, because the last choice is never wider than the least window.
func (s state) firstLine(at time.Time) string {
	line := s.headline(at)
	left, short, right := line.left, line.short, line.right
	choices := [][2][]part{{left, right}, {left, nil}, {short, nil}}
	if line.urgent {
		choices = [][2][]part{{left, right}, {short, right}, {nil, right}, {nil, right[:1]}}
	}
	for _, choice := range choices {
		gap := s.columns() - widthOf(choice[0]) - widthOf(choice[1])
		if gap < 0 || gap < len(margin) && len(choice[0]) > 0 && len(choice[1]) > 0 {
			continue
		}
		return margin + drawn(choice[0]) + strings.Repeat(" ", gap) + drawn(choice[1])
	}
	return ""
}

// An urgent right side stays longer than the left one.
type headline struct {
	left, right []part
	// short and count are the two halves of left, or short is the form of left for a narrow window.
	short, count []part
	urgent       bool
}

func (s state) headline(at time.Time) headline {
	colors, strong := s.palette(), bold(nil)
	tsune, address := []part{{strong, "Tsune"}}, []part{{colors.second, cut(s.inbox.Address, s.columns())}}
	list := s.inbox.List
	switch {
	case s.inbox.Ended:
		return headline{left: tsune, short: tsune, right: []part{{strong, "Not connected"}}, urgent: true}
	case list == nil && s.inbox.Reason != "":
		return headline{left: tsune, short: tsune}
	case list == nil && s.inbox.Address != "":
		connecting := []part{{nil, cut("Connecting to "+s.inbox.Address, s.columns())}}
		return headline{left: connecting, short: connecting}
	case list == nil:
		return headline{left: []part{{nil, "Tsune looks for the server."}}, short: tsune}
	}
	line := headline{right: address}
	if !s.inbox.LostSince.IsZero() {
		line.right, line.urgent = []part{{strong, "No connection"}, {strong, " for " + inWords(at.Sub(s.inbox.LostSince))}}, true
	}
	settled := s.settledInList()
	switch needed, all := int(list.GetCounts().GetNeedsPerson())-settled, int(list.GetTotal())-settled; {
	case needed > 0:
		line.short = []part{{bold(colors.needs), "Kit needs you."}}
		line.count = []part{{nil, counted(needed, "job waits", "jobs wait") + " for your answer"}}
	case all > 0:
		line.short = []part{{bold(colors.stopped), "Kit stopped."}}
		line.count = []part{{nil, counted(all, "job", "jobs") + " failed"}}
	default:
		line.short = []part{{strong, "All done."}}
		line.count = []part{{nil, "No job needs you"}}
	}
	line.left = slices.Concat(line.short, []part{{nil, "  "}}, line.count)
	return line
}

func counted(count int, one, more string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, more)
}

func (s state) body(at time.Time) []string {
	switch {
	case s.inbox.List == nil:
		return s.beforeTheList()
	case s.answer.step == confirming || s.answer.step == sending:
		return s.confirmationScreen()
	case s.pull.step == notOpened:
		return s.addressScreen()
	case s.help:
		return s.keysInWords()
	case s.showsJobs():
		return s.jobsScreen(at)
	case s.open == nil:
		return s.noJob()
	case s.answer.ending.hasWords:
		return s.endingScreen(at)
	case s.readsOutput():
		return s.outputScreen()
	case s.reads:
		head, _ := s.headOfQuestion(at)
		return append(head, s.rowsFrom(s.readAbove, s.linesOfQuestion())...)
	case s.browses():
		return s.jobOfList(at)
	}
	return s.jobScreen(at)
}

func (s state) jobScreen(at time.Time) []string { return append(s.openJob(at), s.shortLines(at)...) }

func (s state) indented(style ansi.Style, texts ...string) (lines []string) {
	for _, text := range texts {
		lines = append(lines, margin+painted(style, text))
	}
	return lines
}

func (s state) indentedRows(rows []string) []string {
	for i := range rows {
		rows[i] = margin + rows[i]
	}
	return rows
}

func (s state) beforeTheList() (lines []string) {
	if s.inbox.Reason == "" {
		return s.belowKit(nil)
	}
	text, room := s.inbox.Reason, s.room()
	if !s.inbox.Ended {
		text = "Not connected: " + text
	}
	if room > 2 {
		lines, room = append(lines, ""), room-1
	}
	reason, all := linesWithMark(text, s.columns(), room)
	lines = append(lines, s.indented(nil, reason...)...)
	if all && !s.inbox.Ended && room-len(reason) >= 2 {
		lines = append(append(lines, ""), s.indented(s.palette().second, cut("Tsune tries again", s.columns()))...)
	}
	return s.belowKit(lines)
}

func (s state) noJob() []string {
	lines := s.whyEnded()
	text, _ := linesWithMark("Start a job with tsune job start, or from an issue", s.columns(), s.room()-len(lines)-1)
	return s.belowKit(slices.Concat(lines, []string{""}, s.indented(nil, text...)))
}

// whyEnded stands above an old list, and it is empty while Tsune still tries.
func (s state) whyEnded() []string {
	const most = 4
	if !s.inbox.Ended {
		return nil
	}
	reason, _ := linesWithMark(s.inbox.Reason, s.columns(), min(most, s.room()/3))
	lines := s.indented(nil, reason...)
	if s.room() >= 3*most {
		lines = append([]string{""}, lines...)
	}
	return lines
}

func (s state) title() string {
	title := oneLine(s.open.GetTitle())
	return margin + painted(bold(nil), cut(named(title), s.columns()))
}

func named(title string) string {
	if termtext.Width(title) == 0 {
		return "No title"
	}
	return title
}

// A gate with no word about jobs looks like one that starts none, so these stand there while Tsune does not know them.
const (
	unknownJobs        = "The jobs are not known"
	unknownJobsInShort = "Jobs not known"
)

func (s state) hasUnknownJobs() bool {
	_, _, asks := s.gate()
	return asks && s.page == nil
}

func (s state) word() string { return margin + drawn(cutParts(s.partsOfWord(), s.columns())) }

func (s state) wordWithJobs() string {
	return margin + drawn(cutParts(s.partsOfWordWithJobs(), s.columns()))
}

// wordOfQuestion says in the head what the answer waits for, because a low window hides the place of the change.
func (s state) wordOfQuestion() string {
	parts := s.partsOfWordWithJobs()
	if s.isNotRead() && !s.hasUnknownJobs() {
		if more := append(slices.Clone(parts), part{nil, "   "}, part{s.palette().second, "The change is not read"}); widthOf(more) <= s.columns() {
			parts = more
		}
	}
	return margin + drawn(cutParts(parts, s.columns()))
}

func (s state) wordAndMore() string {
	parts, gap := s.partsOfWordWithJobs(), "   "
	if len(parts) > 1 {
		gap = ". "
	}
	more := append(parts, part{s.palette().second, gap + "Enter shows more"})
	if widthOf(more) > s.columns() {
		return s.wordWithJobs()
	}
	return margin + drawn(more)
}

func (s state) partsOfWordWithJobs() []part {
	parts := s.partsOfWord()
	if !s.hasUnknownJobs() {
		return parts
	}
	with := func(text string) []part {
		return append(slices.Clone(parts), part{nil, "   "}, part{s.palette().second, text})
	}
	if parts := with(unknownJobs); widthOf(parts) <= s.columns() {
		return parts
	}
	return with(unknownJobsInShort)
}

func (s state) partsOfWord() []part {
	kind := jobwords.QuestionOf(s.open).Kind
	parts := []part{{bold(s.toneOf(kind)), kind.Word()}}
	if s.browses() {
		parts = []part{{bold(s.toneInJobs(s.open)), jobwords.StateWord(s.open)}}
		if kind != jobwords.Failed {
			return parts
		}
	}
	switch kind {
	case jobwords.Merge:
		return s.whatToMerge()
	case jobwords.Failed:
		if step, _ := jobwords.FailureOf(s.page); oneLine(step) != "" {
			parts[0].text += " at " + oneLine(step)
		}
	case jobwords.Approve:
		if starts := jobwords.StartsOf(s.page.GetJob().GetGate()); starts != "" {
			parts = append(parts, part{nil, "   "}, part{s.palette().second, starts})
		}
	}
	return parts
}

func (s state) toneOf(kind jobwords.QuestionKind) ansi.Style {
	if kind == jobwords.Failed || kind == jobwords.OverBudget {
		return s.palette().stopped
	}
	return s.palette().needs
}

func (s state) about(at time.Time) string {
	const between = "   "
	var rest []string
	if number := s.open.GetPullRequest().GetNumber(); number > 0 {
		rest = append(rest, fmt.Sprintf("#%d", number))
	}
	if s.open.GetPullRequest() != nil {
		rest = append(rest, jobwords.Risk(s.open.GetMergeGate().GetRisk()))
	}
	switch passed := age(sinceWhen(s.open), at); {
	case passed == "" || s.movedOn():
	case passed == "now":
		rest = append(rest, "just now")
	case s.open.GetGroup() == tsunev1.JobGroup_JOB_GROUP_WORKING:
		rest = append(rest, "started "+passed+" ago")
	case s.open.GetGroup() != tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON:
		rest = append(rest, passed+" ago")
	default:
		rest = append(rest, "waits "+passed)
	}
	if end := s.open.GetGate().GetTimeoutAt(); end != nil && jobwords.QuestionOf(s.open).Kind == jobwords.Approve && !s.movedOn() {
		rest = append(rest, timesOut(end.AsTime().Sub(at)))
	}
	rest = slices.DeleteFunc(rest, func(text string) bool { return text == "" })
	repository := cut(oneLine(s.open.GetRepository()), max(s.columns()-termtext.Width(between+strings.Join(rest, between)), leastTitle))
	if repository != "" {
		rest = append([]string{repository}, rest...)
	}
	return margin + painted(s.palette().second, cut(strings.Join(rest, between), s.columns()))
}

// sinceWhen is the time that matters in the group of the job.
func sinceWhen(job *tsunev1.Job) *timestamppb.Timestamp {
	switch job.GetGroup() {
	case tsunev1.JobGroup_JOB_GROUP_WORKING:
		return job.GetCreatedAt()
	case tsunev1.JobGroup_JOB_GROUP_ENDED:
		return job.GetUpdatedAt()
	}
	return job.GetWaitingSince()
}

func timesOut(left time.Duration) string {
	if left <= 0 {
		return "times out now"
	}
	return "times out in " + inWords(left)
}

// headOfJob drops the empty lines and the place of the steps only in a window that has no room for them.
func (s state) headOfJob(at time.Time, room int) []string {
	for _, head := range [][]string{
		slices.Concat([]string{"", s.title(), s.about(at), ""}, s.placeOfSteps(), []string{"", s.word()}),
		{s.title(), s.about(at), s.word()},
	} {
		if len(head) <= room {
			return head
		}
	}
	return []string{s.title(), s.word()}
}

func (s state) openJob(at time.Time) []string {
	above := s.whyEnded()
	room := s.room() - len(above)
	why := jobwords.WhyOf(s.open, s.page)
	leastReason := min(len(asked(why.Known)), 1)
	if why.HasMore {
		leastReason = 1
	}
	head := s.headOfJob(at, room-leastReason)
	lines := slices.Concat(above, head, s.reason(why, room-len(head)))
	if _, _, asks := s.gate(); !asks {
		return lines
	}
	if s.room()-len(lines) > s.linesOfOthers() {
		return append(lines, margin+painted(s.palette().second, s.whatEnterShows()))
	}
	// No other job loses its row for this, so the question itself says that there is more.
	lines[len(above)+len(head)-1] = s.wordAndMore()
	return lines
}

func (s state) linesOfOthers() int {
	const emptyLineAndCount = 2
	if others := s.line().total; others > 0 {
		return emptyLineAndCount + others
	}
	return 0
}

func (s state) whatEnterShows() string {
	var parts []string
	if strings.TrimSpace(s.open.GetGate().GetDetails()) != "" {
		parts = append(parts, "details")
	}
	if s.planned != nil {
		parts = append(parts, "jobs")
	}
	const gap = "   "
	known, unknown := "", ""
	switch {
	case s.change != nil:
		known = s.change.summary + gap
	case s.isAnswered() && s.inbox.Change.Reason != "":
		known = "Tsune could not read the change" + gap
	default:
		parts = append(parts, "change")
	}
	if s.hasUnknownJobs() {
		known, unknown = known+unknownJobs+gap, unknownJobs+gap
	}
	if len(parts) == 0 {
		choices := []string{strings.TrimSuffix(known, gap)}
		if unknown != "" {
			choices = append(choices, unknownJobs, unknownJobsInShort)
		}
		return s.firstThatFits(choices...)
	}
	shows := []string{"Enter shows the " + listed(parts, " the "), "Enter shows the " + listed(parts, " ")}
	choices := []string{known + shows[0]}
	if known != "" {
		choices = append(choices, known+"Enter shows more", unknown+shows[0])
	}
	choices = append(choices, unknown+shows[1])
	if unknown != "" {
		choices = append(choices, unknown+"Enter shows more", unknownJobs, unknownJobsInShort)
	}
	return s.firstThatFits(choices...)
}

// firstThatFits cuts the last choice.
func (s state) firstThatFits(choices ...string) string {
	for _, choice := range choices {
		if termtext.Width(choice) <= s.columns() {
			return choice
		}
	}
	return cut(choices[len(choices)-1], s.columns())
}

func listed(parts []string, before string) string {
	last := len(parts) - 1
	if last == 0 {
		return parts[0]
	}
	return strings.Join(parts[:last], ","+before) + " and" + before + parts[last]
}

func (s state) isAnswered() bool {
	job, run, asks := s.gate()
	return asks && s.inbox.Change.Job == job && s.inbox.Change.Run == run
}

func (s state) placeOfSteps() []string {
	lines := s.steps()
	return append(lines, make([]string, stepLines-len(lines))...)
}

func (s state) steps() []string {
	page := s.inbox.Page
	failed := page.Job == s.open.GetId() && page.Reason != ""
	if failed && (s.page == nil || s.inbox.LostSince.IsZero() && s.notice() == noNotice) {
		lines, _ := linesWithMark("Tsune could not read the steps: "+page.Reason, s.columns(), stepLines-1)
		lines = s.indented(nil, lines...)
		if !s.inbox.Ended {
			lines = append(lines, s.indented(s.palette().second, cut("Tsune tries again", s.columns()))...)
		}
		return lines
	}
	return s.indented(nil, stepRow(s.page.GetProgress(), s.columns(), s.palette())...)
}

// asked leaves out the empty texts.
func asked(texts []string) (lines []string) {
	for _, text := range texts {
		if line := oneLine(text); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// reason cuts only the text of GetJob to its place, because the other text is there from the start.
func (s state) reason(why jobwords.Why, room int) []string {
	width, place := min(s.columns(), widestReason), linesOfHold
	if jobwords.QuestionOf(s.open).Kind == jobwords.Failed {
		place = linesOfFailure
	}
	wrap := func(texts []string, most int) []string {
		if len(texts) == 0 {
			return nil
		}
		lines, _ := linesWithMark(strings.Join(texts, "\n"), width, most)
		return s.indented(nil, lines...)
	}
	more := asked([]string{why.More})
	known := wrap(asked(why.Known), max(room-len(more), min(room, 1)))
	lines := append(known, wrap(more, min(place, room-len(known)))...)
	if !why.HasMore {
		return lines
	}
	free := room - len(lines) - s.linesOfOthers()
	return append(lines, make([]string, between(0, free, place-(len(lines)-len(known))))...)
}

// rowsShown is the number of rows with a number, and each of these numbers works.
func (s state) rowsShown() int {
	if s.browses() == (s.open != nil) || s.reads || s.tooSmall() {
		return 0
	}
	all, space := s.line(), s.linesForRows()
	switch {
	case s.columns() < leastRow:
		return 0
	case all.total <= space:
		return len(all.jobs)
	case space < 2:
		return 0
	}
	return min(space-1, len(all.jobs))
}

func (s state) linesForRows() int {
	if s.browses() {
		above, below := s.aroundJobs()
		return s.room() - len(above) - len(below)
	}
	const emptyLineAndCount = 2
	return s.room() - len(s.openJob(time.Time{})) - emptyLineAndCount
}

func (s state) shortLines(at time.Time) []string {
	all, second := s.line(), s.palette().second
	if all.total == 0 || s.linesForRows() < 0 {
		return nil
	}
	lines := []string{"", margin + painted(bold(nil), "Then") + " " + painted(second, fmt.Sprint(all.total))}
	return append(lines, s.shownRows(at)...)
}

func (s state) shownRows(at time.Time) (lines []string) {
	all, shown, second := s.line(), s.rowsShown(), s.palette().second
	for i, job := range all.jobs[s.above : s.above+shown] {
		lines = append(lines, s.row(i+1, job, at))
	}
	if below := all.total - s.above - shown; shown > 0 && shown < all.total {
		more := fmt.Sprintf("and %d more", below)
		if s.above > 0 {
			more = fmt.Sprintf("%d above, and %d more", s.above, below)
		}
		lines = append(lines, s.indented(second, cut(more, s.columns()))...)
	}
	return lines
}

func (s state) row(number int, job *tsunev1.Job, at time.Time) string {
	word, tone := jobwords.QuestionOf(job).Kind.Word(), s.toneOf(jobwords.QuestionOf(job).Kind)
	if s.browses() {
		word, tone = jobwords.StateWord(job), s.toneInJobs(job)
	}
	columns := s.width - numberColumns - wordColumns - len(margin)
	const besideTime = len(margin) + timeColumns
	hasTime := columns-besideTime >= leastTitle
	if hasTime {
		columns -= besideTime
	}
	title := cut(named(oneLine(job.GetTitle())), columns)
	row := painted(bold(nil), fmt.Sprintf("%3d", number)) + margin + painted(tone, word) +
		strings.Repeat(" ", wordColumns-len(word)) + title
	passed := cut(age(sinceWhen(job), at), timeColumns)
	if !hasTime || passed == "" {
		return row
	}
	return row + strings.Repeat(" ", columns-termtext.Width(title)+besideTime-termtext.Width(passed)) + painted(s.palette().second, passed)
}

// headOfQuestion stays while a person scrolls, and the question starts with the whole title if the head has no room for it.
func (s state) headOfQuestion(at time.Time) (head []string, wholeTitle bool) {
	above := s.whyEnded()
	title, columns := named(oneLine(s.open.GetTitle())), s.columns()-termtext.Width(quoteBar)
	inFull, inOneLine := s.titleBehindBar(slices.Collect(wrapped(title, columns))), s.titleBehindBar([]string{cut(title, columns)})
	for _, title := range [][]string{inFull, inOneLine} {
		head := slices.Concat([]string{""}, title, []string{s.about(at), "", s.wordOfQuestion()})
		if s.room()-len(above)-len(head) >= leastQuestion {
			return append(above, head...), len(title) == len(inFull)
		}
	}
	return append(above, inOneLine...), len(inFull) == 1
}

func (s state) titleBehindBar(rows []string) (lines []string) {
	mark := quoteBar
	for _, row := range rows {
		lines = append(lines, margin+painted(s.palette().second, mark)+painted(bold(nil), row))
		mark = barOfTheRest
	}
	return lines
}

func (s state) linesOfQuestion() int {
	head, _ := s.headOfQuestion(time.Time{})
	return max(s.room()-len(head), 0)
}

func (s state) rowsOfQuestion() (rows int) {
	for _, section := range s.sections() {
		rows += section.count()
	}
	return rows
}

func (s state) rowsFrom(first, count int) (rows []string) {
	for _, section := range s.sections() {
		if all := section.count(); first < all && len(rows) < count {
			last := min(first+count-len(rows), all)
			if section.long != nil {
				rows = append(rows, s.indentedRows(section.long.draw(first, last-first, s.palette()))...)
			} else {
				rows = append(rows, section.rows[first:last]...)
			}
		}
		first = max(first-section.count(), 0)
	}
	return rows
}

func (s state) sections() (all []section) {
	second := s.palette().second
	quote := func(kind sectionKind, texts ...string) {
		one := section{kind: kind}
		for _, text := range texts {
			if strings.TrimSpace(text) == "" {
				continue
			}
			for _, line := range quoted(text, s.columns()-termtext.Width(quoteBar)) {
				one.rows = append(one.rows, margin+painted(second, quoteBar)+line)
			}
			one.rows = append(one.rows, "")
		}
		all = append(all, one)
	}
	if _, wholeTitle := s.headOfQuestion(time.Time{}); !wholeTitle {
		quote(titleSection, oneLine(s.open.GetTitle()))
	}
	why := jobwords.WhyOf(s.open, s.page)
	quote(reasonSection, append(slices.Clone(why.Known), why.More)...)
	if jobwords.QuestionOf(s.open).Kind == jobwords.Approve {
		quote(detailsSection, s.open.GetGate().GetDetails())
	}
	if refused := s.page.GetJob().GetGate().GetApprovalRefused(); refused != "" {
		quote(refusedSection, refused)
		refusal := &all[len(all)-1]
		refusal.rows = append(s.indented(bold(nil), cut("Nobody can approve this gate now", s.columns())), refusal.rows...)
	}
	switch {
	case s.planned != nil:
		all = append(all, section{kind: startsSection, long: s.planned})
	case s.hasUnknownJobs():
		all = append(all, section{kind: startsSection, rows: append(s.withoutJobs(), "")})
	}
	if id := oneLine(s.open.GetId()); id != "" {
		lines := slices.Collect(wrapped("tsune job show "+id+" says more about this job", s.columns()))
		all = append(all, section{kind: jobSection, rows: s.indented(second, lines...)})
	}
	if pull := s.open.GetPullRequest(); pull.GetUrl() != "" {
		all = append(all, section{kind: pullSection, rows: append([]string{""}, s.aboutPull(pull)...)})
	}
	if s.needsWebApp() {
		all = append(all, section{kind: webAppSection, rows: s.wrappedLines("", strings.TrimSpace("Answer this question in the web app: "+s.inbox.Page.WebApp))})
	}
	switch _, _, asks := s.gate(); {
	case s.change != nil:
		all = append(all, section{kind: changeSection, long: s.change})
	case asks:
		all = append(all, section{kind: changeSection, rows: append([]string{""}, s.withoutChange()...)})
	}
	return all
}

// withoutJobs stands in the place of the jobs.
func (s state) withoutJobs() []string {
	const jobs = "the jobs that an approval starts"
	page := s.inbox.Page
	text, again := "Tsune reads "+jobs+".", false
	switch {
	case page.Job == s.open.GetId() && page.Reason != "":
		text, again = "Tsune could not read "+jobs+": "+page.Reason, !s.inbox.Ended
	case s.inbox.Ended:
		text = "Tsune did not read " + jobs + ", because the connection ended."
	case !s.inbox.LostSince.IsZero():
		text = "Tsune reads " + jobs + " when the connection is back."
	}
	return s.inPlaceOf("The jobs", text, again)
}

// withoutChange stands in the place of the change, and it never says that nothing changed.
func (s state) withoutChange() []string {
	_, run, _ := s.gate()
	change, answered := s.inbox.Change, s.isAnswered()
	text, again := "Tsune reads the change.", false
	switch {
	case run == "":
		text = "The change is unknown, because the server does not name the run."
	case answered && change.Read != nil:
		text = "The job is at another run now, so its change does not belong to this question."
	case answered && change.Reason != "":
		text, again = "Tsune could not read the change: "+change.Reason, !change.Ended && !s.inbox.Ended
	case s.inbox.Ended:
		text = "Tsune did not read the change, because the connection ended."
	case !s.inbox.LostSince.IsZero():
		text = "Tsune reads the change when the connection is back."
	}
	return s.inPlaceOf("The change", text, again)
}

func (s state) inPlaceOf(heading, text string, again bool) []string {
	const most = 40
	return append(s.indented(bold(nil), heading), s.sentence(text, again, most)...)
}

// sentence has a bar before each later row, because the reason of a server can stand there.
func (s state) sentence(text string, again bool, most int) []string {
	second := s.palette().second
	lines, _ := linesWithMark(text, s.columns()-termtext.Width(barOfTheRest), most)
	for i := range lines[1:] {
		lines[i+1] = painted(second, barOfTheRest) + lines[i+1]
	}
	lines = s.indented(nil, lines...)
	if again {
		lines = append(lines, s.indented(second, cut("Tsune tries again", s.columns()))...)
	}
	return lines
}
