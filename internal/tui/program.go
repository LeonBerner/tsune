package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

// Server is the server that the person named, or the one of this machine.
type Server interface {
	// Follow tells the whole inbox again after each change, until ctx is done or the inbox has Ended.
	Follow(ctx context.Context, tell func(Inbox))
	// Open names the job of the next Page, also before Follow, and it gets an empty name when no job is open.
	Open(job string)
	// ReadChange names the gate of the next Change by its job and its run, and it gets empty names when nobody reads one.
	ReadChange(job, run string)
	// ReadOutput names the run and the step of the next Output, and it gets empty names when nobody reads one.
	ReadOutput(run, step string)
	// ReadJobs says whether somebody looks at the working or the ended jobs, and Inbox has Jobs only then.
	ReadJobs(looks bool)
	// Ask reads the question of a gate again, and it ends when ctx ends. With no Question, NoQuestion says why.
	Ask(ctx context.Context, job string, decision jobwords.Decision) (Question, NoQuestion)
}

// Inbox is what is known now. List holds the text of others, and Address and Reason are safe to show on a terminal.
type Inbox struct {
	Address string
	// List is the last list that was read, also while there is no connection. It is nil before the first one.
	List   *tsunev1.ListJobsResponse
	ReadAt time.Time
	// LostSince is zero while the list is up to date with the server.
	LostSince time.Time
	Reason    string
	// Ended says that no new try can repair Reason.
	Ended bool
	Page  Page
	// Change is empty until the person reads the question of a gate.
	Change Change
	// Output is empty until the person reads a step.
	Output Output
	Jobs   Jobs
}

// Jobs is the last answer about the jobs that work and the newest ones that ended, and List holds the text of others.
type Jobs struct {
	// List is nil before the first answer.
	List   *tsunev1.ListJobsResponse
	ReadAt time.Time
	// Reason says why the last read failed, and it is safe to show on a terminal.
	Reason string
}

// Page is the last answer about the job that is open, and Read holds the text of others.
type Page struct {
	Job  string
	Read *tsunev1.GetJobResponse
	// Reason says why the last read failed, and then Read has the answer before it.
	Reason string
	// Gone says that the server has no such job for this person any more.
	Gone bool
	// WebApp is the address of the job in the web app, and it is safe to show on a terminal.
	WebApp string
}

// Change is the last answer about the change of a gate, and Read holds the text of others.
type Change struct {
	Job, Run string
	Read     *tsunev1.GetGateChangeResponse
	// Reason says why there is no Read, and it is safe to show on a terminal.
	Reason string
	// Ended says that no new try can repair Reason.
	Ended bool
}

type OutputState int

const (
	// OutputNotRead says that no answer came yet.
	OutputNotRead OutputState = iota
	// OutputHasMore says that the server has more than Printed.
	OutputHasMore
	// OutputGoesOn says that the run can still print.
	OutputGoesOn
	OutputComplete
	// OutputGone says that the server has no output of the whole run, and that the run ended.
	OutputGone
)

// Output is what a step of a run printed until now.
type Output struct {
	Run, Step string
	Printed   Printed
	State     OutputState
	// Reason says why the last read failed, and it is safe to show on a terminal.
	Reason string
	// Ended says that no new try can repair Reason.
	Ended bool
}

// Panic can hold a secret in its text, so mask it before you print it.
type Panic struct {
	value any
	stack []byte
}

func (p *Panic) Error() string { return fmt.Sprintf("panic: %v\n\n%s", p.value, p.stack) }

func Run(ctx context.Context, server Server, browser Browser, input io.Reader, output io.Writer, environment []string) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	screens := &program{ctx: ctx, stop: stop, server: server, browser: browser}
	shown := tea.NewProgram(screens,
		tea.WithInput(input), tea.WithOutput(output), tea.WithEnvironment(environment),
		tea.WithColorProfile(colorsOf(environment)), tea.WithoutSignalHandler(), tea.WithFilter(pauses(ctx, input)),
	)
	screens.tell = func(inbox Inbox) { shown.Send(inbox) }
	// With tea.WithContext, an end right after a pause leaves the key modes of the terminal on.
	defer context.AfterFunc(ctx, func() { shown.Send(tea.Quit()) })()
	_, err := shown.Run()
	if broken, ok := errors.AsType[*Panic](context.Cause(ctx)); ok {
		err = broken
	}
	return errors.Join(err, screens.unconfirmed())
}

// Without this, the library runs tmux to find the colors, and it ignores a NO_COLOR such as yes.
func colorsOf(environment []string) colorprofile.Profile {
	colors := colorprofile.Env(environment)
	if slices.ContainsFunc(environment, func(entry string) bool {
		value, found := strings.CutPrefix(entry, "NO_COLOR=")
		return found && value != ""
	}) {
		return min(colors, colorprofile.ASCII)
	}
	return colors
}

type program struct {
	ctx     context.Context
	stop    context.CancelCauseFunc
	server  Server
	browser Browser
	tell    func(Inbox)
	now     state
	opened  string
	asked   [2]string
	reads   [2]string
	// looks is the last thing that ReadJobs said.
	looks bool
	// called is the last step of an answer that had a call, and leave ends the call of Ask.
	called [2]int
	leave  context.CancelFunc
	// pulled is the last attempt to open a page that had a call.
	pulled int
}

func (p *program) Init() tea.Cmd {
	return tea.Batch(p.guarded(p.follow), p.guarded(p.tick), tea.RequestBackgroundColor)
}

// timePassed draws the screen again, because it says how long each job waits.
type timePassed struct{}

func (p *program) tick() tea.Msg {
	select {
	case <-time.After(30 * time.Second):
		return timePassed{}
	case <-p.ctx.Done():
		return nil
	}
}

func (p *program) follow() tea.Msg {
	p.server.Follow(p.ctx, p.tell)
	return nil
}

func (p *program) Update(message tea.Msg) (after tea.Model, next tea.Cmd) {
	defer p.stopOnPanic()
	// The library draws the model also after a panic, so it is never nil.
	after = p
	if _, ok := message.(timePassed); ok {
		return after, p.guarded(p.tick)
	}
	// An answer that ends because the program ends is not what the server said.
	if p.ctx.Err() != nil {
		return after, nil
	}
	p.now, next = update(p.now, message)
	if open := p.now.open.GetId(); open != p.opened {
		p.opened = open
		p.server.Open(open)
	}
	if job, run := p.now.changeToRead(); [2]string{job, run} != p.asked {
		p.asked = [2]string{job, run}
		p.server.ReadChange(job, run)
	}
	if read := [2]string{p.now.output.run, p.now.output.step}; read != p.reads {
		p.reads = read
		p.server.ReadOutput(read[0], read[1])
	}
	if looks := p.now.browses(); looks != p.looks {
		p.looks = looks
		p.server.ReadJobs(looks)
	}
	return after, tea.Batch(p.guarded(next), p.guarded(p.calls()), p.guarded(p.opensPull()))
}

func (p *program) opensPull() tea.Cmd {
	asked := p.now.pull
	if asked.attempt == p.pulled {
		return nil
	}
	p.pulled = asked.attempt
	return func() tea.Msg { return pullOpened{asked.attempt, p.browser.Open(p.ctx, asked.address)} }
}

// calls gives each step of an answer that needs the server its one call.
func (p *program) calls() tea.Cmd {
	now := p.now.answer
	if step := [2]int{now.attempt, int(now.step)}; step == p.called {
		return nil
	} else {
		p.called = step
	}
	if p.leave != nil {
		p.leave()
		p.leave = nil
	}
	switch now.step {
	case asking:
		ctx, leave := context.WithCancel(p.ctx)
		job := p.now.open.GetId()
		p.leave = leave
		return func() tea.Msg {
			question, none := p.server.Ask(ctx, job, now.decision)
			return questionCame{now.attempt, question, none}
		}
	case sending:
		return func() tea.Msg { return answerCame{now.attempt, now.question.Send(p.ctx)} }
	}
	return nil
}

func (p *program) unconfirmed() error {
	if p.now.answer.step != sending {
		return nil
	}
	return &Unconfirmed{p.now.open.GetId(), p.now.answer.decision}
}

func (p *program) View() (shown tea.View) {
	defer p.stopOnPanic()
	shown.AltScreen = true
	shown.Content = view(p.now, time.Now())
	return shown
}

func (p *program) guarded(command tea.Cmd) tea.Cmd {
	if command == nil {
		return nil
	}
	return func() tea.Msg {
		defer p.stopOnPanic()
		return command()
	}
}

// The library prints a panic to os.Stderr with each secret in it, so code that can hold one must not panic into it.
func (p *program) stopOnPanic() {
	if value := recover(); value != nil {
		p.stop(&Panic{value, debug.Stack()})
	}
}
