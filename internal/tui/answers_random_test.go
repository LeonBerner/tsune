package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

type gateNow struct {
	runs, texts int
	hasOtherJob bool
	waits       bool
}

type evening struct {
	*desk
	random *rand.Rand
	gates  map[string]*gateNow
	old    []Inbox
	done   map[string]bool
	told   map[string]string
	counts map[string]int

	confirmed  string
	isResizing bool
	mayBeEarly bool
	quietSince time.Time
	read       map[string]bool
	hadNotice  bool
	sends      int
	yes        saidYes
	problem    string
	last       []string
}

type saidYes struct {
	to     string
	at     time.Time
	isSure bool
}

func (e *evening) name(id string) string { return fmt.Sprintf("%sx%d", id, e.gates[id].runs) }

func (e *evening) job(id string) *tsunev1.Job {
	name := e.name(id)
	job := gateJob(id, "Title-"+name+".", "harbor/api", 0, fmt.Sprintf("Text-%sv%d.", name, e.gates[id].texts))
	job.Gate.RunId, job.Gate.Step = "run-"+name, "step-"+name+"."
	return job
}

func (e *evening) page(id string) *tsunev1.GetJobResponse {
	page := pageOf(e.job(id), "")
	prompt := map[bool]string{false: "one", true: "two"}[e.gates[id].hasOtherJob]
	page.Job.Gate.Triggers = []*tsunev1.GateTrigger{{Step: "spread", Jobs: []*tsunev1.PlannedJob{{Repo: "harbor/ops", Prompt: "Plan-" + e.name(id) + prompt + "."}}}}
	if !e.gates[id].waits {
		page.Job.State, page.Job.Group = tsunev1.JobState_JOB_STATE_RUNNING, tsunev1.JobGroup_JOB_GROUP_WORKING
		page.Job.Gate.Decision, page.Job.Gate.DecidedBy = tsunev1.GateDecision_GATE_DECISION_APPROVED, "bea"
	}
	return page
}

func (e *evening) news() Inbox {
	var jobs []*tsunev1.Job
	for _, id := range []string{"j_1", "j_2", "j_3"} {
		if e.gates[id].waits {
			jobs = append(jobs, e.job(id))
		}
	}
	if e.random.IntN(5) == 0 {
		jobs = append(jobs, failedJob("j_f", "Broken", "harbor/api", 0))
	}
	e.random.Shuffle(len(jobs), func(i, j int) { jobs[i], jobs[j] = jobs[j], jobs[i] })
	inbox := inboxOf(jobs...)
	if gate := e.gates[e.program.opened]; gate != nil && e.random.IntN(8) > 0 {
		job := e.job(e.program.opened)
		if e.random.IntN(8) > 0 {
			inbox = withChange(inbox, job, smallChange())
		}
		inbox = withPage(inbox, e.page(e.program.opened))
	}
	if e.random.IntN(12) == 0 {
		inbox = lostInbox(inbox)
	}
	inbox = withJobs(inbox, 0, e.page("j_1").Job, e.page("j_2").Job, e.page("j_3").Job, workingJob("j_w", "Docs", 0))
	e.old = append(e.old, inbox)
	return inbox
}

func (e *evening) hears(t *testing.T, news Inbox) {
	if !news.LostSince.IsZero() {
		e.stopsTheYes()
	}
	clear(e.told)
	for _, job := range news.List.GetJobs() {
		e.told[job.GetGate().GetRunId()] = job.GetGate().GetMessage()
	}
	e.gets(t, news)
}

func (e *evening) somebodyChangesAGate() {
	gate := e.gates[[]string{"j_1", "j_2", "j_3"}[e.random.IntN(3)]]
	switch kind := e.random.IntN(4); {
	case !gate.waits:
		gate.runs, gate.waits = gate.runs+1, true
	case kind == 0:
		gate.waits = false
	case kind == 1:
		gate.runs++
	case kind == 2:
		gate.texts++
	case kind == 3:
		gate.hasOtherJob = !gate.hasOtherJob
	}
}

func (e *evening) Ask(ctx context.Context, id string, decision jobwords.Decision) (Question, NoQuestion) {
	e.turn.Lock()
	takes, fails, hears := e.delay(), e.random.IntN(12) == 0, ctx
	if e.random.IntN(3) == 0 {
		hears = context.Background()
	}
	e.turn.Unlock()
	waits(hears, takes)
	e.turn.Lock()
	defer e.turn.Unlock()
	page := e.page(id)
	switch {
	case fails:
		return nil, NoQuestion{Reason: "no answer"}
	case !e.gates[id].waits:
		return nil, NoQuestion{Page: page, Reason: "It does not wait at a gate"}
	}
	if ctx.Err() == nil {
		e.told[page.GetJob().GetGate().GetRunId()] = page.GetJob().GetGate().GetMessage()
	}
	return &askedOnce{evening: e, id: id, decision: decision, page: page}, NoQuestion{}
}

func (e *evening) delay() time.Duration {
	return []time.Duration{0, 0, 47 * time.Millisecond, 700 * time.Millisecond, 3 * time.Second}[e.random.IntN(5)]
}

type askedOnce struct {
	*evening
	id       string
	decision jobwords.Decision
	page     *tsunev1.GetJobResponse
	isSent   bool
}

func (q *askedOnce) Page() *tsunev1.GetJobResponse { return q.page }

func (q *askedOnce) Change() *tsunev1.GetGateChangeResponse { return changeOfRun(nil, q.page) }

func (q *askedOnce) Send(ctx context.Context) Answered {
	q.turn.Lock()
	defer q.turn.Unlock()
	e, name := q.evening, strings.TrimPrefix(q.page.GetJob().GetGate().GetRunId(), "run-")
	e.sends++
	switch what := fmt.Sprintf("%s %d", name, q.decision); {
	case q.isSent:
		e.fails("one question is sent two times")
	case e.done[name]:
		e.fails("an answer goes out for %s, which has one", name)
	case what != e.yes.to:
		e.fails("the server gets %q, and the person said yes to %q", what, e.yes.to)
	case time.Since(e.yes.at) < aloneForAYes:
		e.fails("the server gets %q only %s after the yes", what, time.Since(e.yes.at))
	case e.told["run-"+name] != "" && e.told["run-"+name] != q.page.GetJob().GetGate().GetMessage():
		e.fails("the server gets an answer to %q, and the last news was %q", q.page.GetJob().GetGate().GetMessage(), e.told["run-"+name])
	}
	asked := q.page.GetJob().GetGate()
	for text := range e.read {
		if prompt := asked.GetTriggers()[0].GetJobs()[0].GetPrompt(); text != asked.GetMessage() && text != prompt {
			e.fails("the server gets an answer to %q and %q, and the person read %q", asked.GetMessage(), prompt, text)
		}
	}
	q.isSent, e.yes = true, saidYes{}
	takes, isLost := e.delay(), e.random.IntN(6) == 0
	e.turn.Unlock()
	waits(ctx, takes)
	e.turn.Lock()
	gate := e.gates[q.id]
	if !gate.waits || e.name(q.id) != name {
		e.done[name] = true
		e.counts["refused"]++
		return Answered{Outcome: Refused, Reason: "The gate is decided", Page: e.page(q.id)}
	}
	if isLost {
		gate.waits = e.random.IntN(2) == 0
		e.counts["lost"]++
		return Answered{Outcome: []Outcome{NotKnown, NotClear}[e.random.IntN(2)], Reason: "no answer"}
	}
	gate.waits, e.done[name] = false, true
	e.counts["taken"]++
	return Answered{Outcome: Taken}
}

func (e *evening) fails(text string, values ...any) {
	if e.problem == "" {
		e.problem = fmt.Sprintf(text, values...)
	}
}

var (
	confirmedGate = regexp.MustCompile(`(Approve|Deny)thegateof(j_[0-9])\?`)
	stepOnScreen  = regexp.MustCompile(`step-(j_[0-9]x[0-9]+)\.`)
	titleOnScreen = regexp.MustCompile(`Title-(j_[0-9]x[0-9]+)\.`)
	textOnScreen  = regexp.MustCompile(`Text-j_[0-9]x[0-9]+v[0-9]+\.|Plan-j_[0-9]x[0-9]+(one|two)\.`)
	resultOfSend  = regexp.MustCompile(`Approved\.|Denied\.|sendsyour|refused|mayhave`)
)

func (e *evening) confirmation(screen string) string {
	gate, step := confirmedGate.FindStringSubmatch(screen), stepOnScreen.FindStringSubmatch(screen)
	if gate == nil || step == nil || !strings.HasPrefix(step[1], gate[2]+"x") || !e.keyWorks("y") {
		return ""
	}
	decision := jobwords.Approval
	if gate[1] == "Deny" {
		decision = jobwords.Denial
	}
	return fmt.Sprintf("%s %d", step[1], decision)
}

func (e *evening) looks() {
	person := e.person()
	screen := joined(person.sees())
	e.reads(screen)
	confirmed := e.confirmation(screen)
	if e.program.now.browses() {
		e.counts["lists"]++
		if confirmed != "" || e.program.now.answer.step != noAnswer {
			e.fails("an answer starts in the other lists")
		}
	}
	if confirmed != "" && confirmed != e.confirmed && !e.isResizing {
		e.quietSince = time.Now()
		e.counts["confirmations"]++
	}
	if confirmed != "" && confirmed != e.confirmed && e.isResizing {
		e.mayBeEarly = true
	}
	if confirmed == "" && e.isResizing {
		e.yes.isSure = false
	} else if confirmed != e.yes.to && e.yes.isSure && !strings.Contains(screen, "sendsyour") {
		e.stopsTheYes()
	}
	e.confirmed = confirmed
	if title := titleOnScreen.FindStringSubmatch(screen); title != nil && !e.program.now.browses() && e.done[title[1]] && !resultOfSend.MatchString(screen) {
		e.fails("the answered question %s is on the screen", title[1])
	}
	if width, height := e.program.now.width, e.program.now.height; len(person.lines()) > max(height, 1) || slices.ContainsFunc(person.lines(), func(line string) bool { return len([]rune(line)) > max(width, 1) }) {
		e.fails("the screen is larger than %d by %d", width, height)
	}
}

func (e *evening) reads(screen string) {
	hasNotice := strings.Contains(screen, joined(asksNew))
	if !e.program.now.reads || hasNotice && !e.hadNotice {
		e.read = map[string]bool{}
	}
	e.hadNotice = hasNotice
	texts := textOnScreen.FindAllString(screen, -1)
	for _, text := range texts {
		e.read[text] = true
	}
	if len(e.read) > 2 {
		e.counts["changed"]++
	}
}

func (e *evening) presses(t *testing.T, key tea.KeyPressMsg) {
	name, confirmed := key.String(), e.confirmed
	isQuiet, mayBeEarly := time.Since(e.quietSince) >= quietForAYes, e.mayBeEarly
	e.mayBeEarly = false
	e.stopsTheYes()
	if name == "y" && confirmed != "" && isQuiet {
		e.yes = saidYes{confirmed, time.Now(), !mayBeEarly}
	}
	e.quietSince = time.Now()
	e.gets(t, key)
	if name == "y" && confirmed != "" && !isQuiet {
		e.counts["early"]++
	}
}

func (e *evening) stopsTheYes() {
	if e.yes.to != "" {
		e.counts["stopped"]++
	}
	e.yes = saidYes{}
}

const (
	quietForAYes = 300 * time.Millisecond
	aloneForAYes = 100 * time.Millisecond
)

func (e *evening) goesOneStep(t *testing.T) (what string) {
	e.isResizing = false
	kind := e.random.IntN(100)
	if e.yes.to != "" && e.random.IntN(2) == 0 {
		kind = 50 + e.random.IntN(50)
	}
	switch {
	case kind < 50:
		key := []string{"a", "a", "a", "d", "d", "y", "y", "y", "y", "enter", "enter", "enter", "esc", "n", "s", "x", "1", "2", "?", "up", "down", "pgdown", "space", "b", "w"}[e.random.IntN(25)]
		if e.program.now.browses() && e.random.IntN(2) == 0 {
			key = []string{"esc", "esc", "1", "w"}[e.random.IntN(4)]
		}
		if e.confirmed != "" && e.random.IntN(2) == 0 {
			key = "y"
		}
		e.presses(t, keyOf(key))
		return key
	case kind < 72:
		wait := []time.Duration{0, 41 * time.Millisecond, 133 * time.Millisecond, 311 * time.Millisecond, 311 * time.Millisecond, 717 * time.Millisecond, 4 * time.Second}[e.random.IntN(7)]
		e.passes(t, wait)
		what = "wait " + wait.String()
	case kind < 84:
		e.hears(t, e.news())
		what = "news"
	case kind < 87 && len(e.old) > 0:
		e.hears(t, e.old[e.random.IntN(len(e.old))])
		what = "an old list"
	case kind < 91:
		e.somebodyChangesAGate()
		what = "somebody changes a gate"
	case kind < 94:
		e.quietSince = time.Now()
		e.stopsTheYes()
		e.gets(t, tea.PasteMsg{Content: []string{"y", "y\n", "a\ny\n"}[e.random.IntN(3)]})
		what = "a paste with marks"
	case kind < 97:
		text := []string{"say\ry\r", "a\ry\ry\r", "\ry", "dyy\r", "yes\r", "y\r"}[e.random.IntN(6)]
		for _, letter := range text {
			key := pressed(letter, 0)
			if letter == '\r' {
				key = keyOf("enter")
			}
			e.presses(t, key)
		}
		return fmt.Sprintf("a paste of %q", text)
	default:
		size := [][2]int{{80, 40}, {80, 40}, {80, 24}, {49, 16}, {120, 50}, {30, 10}, {10, 3}}[e.random.IntN(7)]
		e.isResizing = true
		e.gets(t, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		what = fmt.Sprintf("%d by %d", size[0], size[1])
	}
	if e.yes.isSure && time.Since(e.yes.at) > aloneForAYes {
		e.fails("a yes to %q stood alone for %s, and it sends nothing", e.yes.to, time.Since(e.yes.at))
	}
	return what
}

func answersForAWhile(t *testing.T, seed uint64, steps int, counts map[string]int) {
	t.Helper()
	e := &evening{random: rand.New(rand.NewPCG(seed, 7)), gates: map[string]*gateNow{}, done: map[string]bool{}, told: map[string]string{}, counts: counts}
	for _, id := range []string{"j_1", "j_2", "j_3"} {
		e.gates[id] = &gateNow{runs: 1, waits: true}
	}
	e.desk = newDesk(t, 80, 40, Inbox{Address: address})
	e.program.server = e
	e.watches = e.looks
	for range steps {
		if e.last = append(e.last, e.goesOneStep(t)); e.problem != "" {
			t.Fatalf("seed %d, step %d: %s\nthe last steps are %q\nthe screen is\n%s", seed, len(e.last), e.problem, e.last[max(0, len(e.last)-15):], e.sees())
		}
	}
}

func TestAnyOrderOfKeysNewsAndAnswersSendsOnlyWhatAPersonConfirmed(t *testing.T) {
	t.Parallel()
	const evenings, steps = 25, 400
	counts := map[string]int{}
	for seed := range uint64(evenings) {
		if inBubble(func(t *testing.T) { answersForAWhile(t, seed, steps, counts) })(t); t.Failed() {
			return
		}
	}
	for name, least := range map[string]int{"confirmations": 25, "taken": 5, "refused": 1, "lost": 1, "early": 20, "stopped": 10, "changed": 10, "lists": 50} {
		if counts[name] < least {
			t.Errorf("only %d %s in %d evenings, want at least %d, so the test proves too little: %v", counts[name], name, evenings, least, counts)
		}
	}
	t.Log(counts)
}
