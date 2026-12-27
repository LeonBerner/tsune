package tui

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

const (
	webApp       = "http://127.0.0.1:4711/#/jobs/j_load"
	approveAsks  = "Approve the gate of j_load?"
	denyAsks     = "Deny the gate of j_load?"
	approveIfYes = "The job goes on with the step after the gate"
	denyIfYes    = "The job ends as cancelled, and does no later step"
	tooEarly     = 290 * time.Millisecond
	longEnough   = 310 * time.Millisecond
	notYetSent   = 90 * time.Millisecond
	sentByNow    = 110 * time.Millisecond
)

type askedFor struct {
	job      string
	decision jobwords.Decision
	ctx      context.Context
}

type sentAnswer struct {
	job, run string
	decision jobwords.Decision
}

type gateServer struct {
	page               *tsunev1.GetJobResponse
	change             *tsunev1.GetGateChangeResponse
	none               *NoQuestion
	answered           Answered
	askTakes, sendTake time.Duration
	asks               []askedFor
	sent               []sentAnswer
	sending            context.Context
	isDeaf             bool
	changes            []string
}

func (*gateServer) Follow(ctx context.Context, _ func(Inbox)) { <-ctx.Done() }
func (*gateServer) Open(string)                               {}
func (*gateServer) ReadJobs(bool)                             {}
func (*gateServer) ReadOutput(string, string)                 {}
func (s *gateServer) ReadChange(job, run string)              { s.changes = append(s.changes, job+"/"+run) }

func (s *gateServer) Ask(ctx context.Context, job string, decision jobwords.Decision) (Question, NoQuestion) {
	page, none := s.page, s.none
	s.asks = append(s.asks, askedFor{job, decision, ctx})
	if s.isDeaf {
		ctx = context.Background()
	}
	waits(ctx, s.askTakes)
	if none != nil {
		return nil, *none
	}
	return askedQuestion{s, decision, proto.CloneOf(page), changeOfRun(s.change, page)}, NoQuestion{}
}

type askedQuestion struct {
	server   *gateServer
	decision jobwords.Decision
	page     *tsunev1.GetJobResponse
	change   *tsunev1.GetGateChangeResponse
}

func changeOfRun(change *tsunev1.GetGateChangeResponse, page *tsunev1.GetJobResponse) *tsunev1.GetGateChangeResponse {
	if change == nil {
		change = smallChange()
	}
	change = proto.CloneOf(change)
	change.RunId = page.GetJob().GetGate().GetRunId()
	return change
}

func (q askedQuestion) Page() *tsunev1.GetJobResponse { return q.page }

func (q askedQuestion) Change() *tsunev1.GetGateChangeResponse { return q.change }

func (q askedQuestion) Send(ctx context.Context) Answered {
	q.server.sent = append(q.server.sent, sentAnswer{q.page.GetJob().GetId(), q.page.GetJob().GetGate().GetRunId(), q.decision})
	q.server.sending = ctx
	answered := q.server.answered
	waits(ctx, q.server.sendTake)
	return answered
}

func waits(ctx context.Context, wait time.Duration) {
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
}

type desk struct {
	*gateServer
	program *program
	inbox   Inbox
	came    chan tea.Msg
	watches func()
	turn    sync.Mutex
	ends    int
	pauses  int
}

func newDesk(t *testing.T, columns, rows int, inbox Inbox) *desk {
	t.Helper()
	ctx, stop := context.WithCancelCause(t.Context())
	server := &gateServer{page: inbox.Page.Read, change: inbox.Change.Read, answered: Answered{Outcome: Taken}}
	d := &desk{gateServer: server, program: &program{ctx: ctx, stop: stop, server: server}, inbox: inbox, came: make(chan tea.Msg)}
	t.Cleanup(func() { stop(nil); d.turn.Unlock(); time.Sleep(time.Hour) })
	d.turn.Lock()
	d.gets(t, tea.WindowSizeMsg{Width: columns, Height: rows}, inbox)
	return d
}

func (d *desk) gets(t *testing.T, messages ...tea.Msg) {
	t.Helper()
	for _, message := range messages {
		d.takes(t, message)
		d.passes(t, 0)
	}
}

func (d *desk) takes(t *testing.T, message tea.Msg) {
	t.Helper()
	switch message.(type) {
	case nil:
		return
	case tea.QuitMsg:
		d.ends++
		return
	case tea.SuspendMsg:
		d.pauses++
		return
	}
	if commands, ok := commandsIn(message); ok {
		for _, command := range commands {
			d.runs(command)
		}
		return
	}
	_, next := d.program.Update(message)
	if cause := context.Cause(d.program.ctx); cause != nil {
		t.Fatalf("the message %#v breaks the program: %v", message, cause)
	}
	if d.watches != nil {
		d.watches()
	}
	d.runs(next)
}

func commandsIn(message tea.Msg) (commands []tea.Cmd, are bool) {
	value, kind := reflect.ValueOf(message), reflect.TypeFor[[]tea.Cmd]()
	if !value.CanConvert(kind) {
		return nil, false
	}
	return value.Convert(kind).Interface().([]tea.Cmd), true
}

func (d *desk) runs(command tea.Cmd) {
	if command == nil {
		return
	}
	go func() {
		message := command()
		select {
		case d.came <- message:
		case <-d.program.ctx.Done():
		}
	}()
}

func (d *desk) passes(t *testing.T, wait time.Duration) {
	t.Helper()
	end := time.Now().Add(wait)
	for {
		message, came := d.next(0)
		if left := time.Until(end); !came && left <= 0 {
			return
		} else if !came {
			message, came = d.next(left)
		}
		if came {
			d.takes(t, message)
		}
	}
}

func (d *desk) next(within time.Duration) (message tea.Msg, came bool) {
	d.turn.Unlock()
	defer d.turn.Lock()
	synctest.Wait()
	if within > 0 {
		select {
		case message = <-d.came:
			return message, true
		case <-time.After(within):
			return nil, false
		}
	}
	select {
	case message = <-d.came:
		return message, true
	default:
		return nil, false
	}
}

func (d *desk) types(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		d.gets(t, keyOf(key))
	}
}

func (d *desk) saysYes(t *testing.T) {
	t.Helper()
	d.types(t, "y")
	d.passes(t, sentByNow)
}

func (d *desk) person() *person        { return &person{now: d.program.now, at: noon} }
func (d *desk) sees() string           { return d.person().sees() }
func (d *desk) says(texts string) bool { return d.person().says(texts) }

func (d *desk) lastLine() string {
	lines := d.person().lines()
	return lines[len(lines)-1]
}

func (d *desk) wantSays(t *testing.T, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !d.says(text) {
			t.Errorf("the screen does not say %q:\n%s", text, d.sees())
		}
	}
}

func (d *desk) wantNotSays(t *testing.T, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if d.says(text) {
			t.Errorf("the screen says %q:\n%s", text, d.sees())
		}
	}
}

func (d *desk) wantSent(t *testing.T, want ...sentAnswer) {
	t.Helper()
	if !slices.Equal(d.sent, want) {
		t.Errorf("the server gets %v, want %v. The screen is\n%s", d.sent, want, d.sees())
	}
}

func (d *desk) confirms() bool { return d.says("the gate of") && d.says("?") && d.keyWorks("y") }

func (d *desk) keyWorks(key string) bool { return namesKey(d.lastLine(), key) }

func namesKey(line, key string) bool {
	return slices.ContainsFunc(strings.Split(strings.TrimSpace(line), "  "), func(part string) bool { return strings.HasPrefix(strings.TrimSpace(part), key+" ") })
}

func gateWith(change func(*tsunev1.Gate)) *tsunev1.Job {
	job := theGate()
	job.Gate.Step = "approve-spec"
	if change != nil {
		change(job.Gate)
	}
	return job
}

func startsTwoJobs(gate *tsunev1.Gate) {
	gate.Triggers = []*tsunev1.GateTrigger{{Step: "spread", From: "jobs.json", Jobs: jobsThatFollow()}}
}

func readyFor(job *tsunev1.Job, others ...*tsunev1.Job) Inbox {
	page := pageOf(job, "")
	inbox := withPage(withChange(inboxOf(append([]*tsunev1.Job{jobOf(page)}, others...)...), job, smallChange()), page)
	inbox.Page.WebApp = webApp
	return inbox
}

func atTheQuestion(t *testing.T, columns, rows int, job *tsunev1.Job, others ...*tsunev1.Job) *desk {
	t.Helper()
	d := newDesk(t, columns, rows, readyFor(job, others...))
	d.types(t, "enter")
	return d
}

func atTheConfirmation(t *testing.T, key string, others ...*tsunev1.Job) *desk {
	t.Helper()
	d := atTheQuestion(t, 80, 40, gateWith(nil), others...)
	if d.types(t, key); !d.confirms() {
		t.Fatalf("%s shows no confirmation:\n%s", key, d.sees())
	}
	return d
}

func theAnswer(decision jobwords.Decision) sentAnswer {
	return sentAnswer{"j_load", "r_j_load", decision}
}

func inBubble(test func(*testing.T)) func(*testing.T) {
	return func(t *testing.T) { synctest.Test(t, test) }
}
