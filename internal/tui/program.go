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
}

// Page is the last answer about the job that is open, and Read holds the text of others.
type Page struct {
	Job  string
	Read *tsunev1.GetJobResponse
	// Reason says why the last read failed, and then Read has the answer before it.
	Reason string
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

// Panic can hold a secret in its text, so mask it before you print it.
type Panic struct {
	value any
	stack []byte
}

func (p *Panic) Error() string { return fmt.Sprintf("panic: %v\n\n%s", p.value, p.stack) }

func Run(ctx context.Context, server Server, input io.Reader, output io.Writer, environment []string) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	screens := &program{ctx: ctx, stop: stop, server: server}
	shown := tea.NewProgram(screens,
		tea.WithInput(input), tea.WithOutput(output), tea.WithEnvironment(environment),
		tea.WithColorProfile(colorsOf(environment)), tea.WithoutSignalHandler(), tea.WithFilter(pauses(ctx, input)),
	)
	screens.tell = func(inbox Inbox) { shown.Send(inbox) }
	// With tea.WithContext, an end right after a pause leaves the key modes of the terminal on.
	defer context.AfterFunc(ctx, func() { shown.Send(tea.Quit()) })()
	_, err := shown.Run()
	if broken, ok := errors.AsType[*Panic](context.Cause(ctx)); ok {
		return broken
	}
	return err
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
	ctx    context.Context
	stop   context.CancelCauseFunc
	server Server
	tell   func(Inbox)
	now    state
	opened string
	asked  [2]string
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
	p.now, next = update(p.now, message)
	if open := p.now.open.GetId(); open != p.opened {
		p.opened = open
		p.server.Open(open)
	}
	if job, run := p.now.changeToRead(); [2]string{job, run} != p.asked {
		p.asked = [2]string{job, run}
		p.server.ReadChange(job, run)
	}
	return after, p.guarded(next)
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
