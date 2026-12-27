//go:build darwin || linux

package tui

import (
	"context"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

func (tellsOnce) Open(string) {}

func (tellsOnce) ReadOutput(string, string) {}

func (tellsOnce) ReadJobs(bool) {}

type notesOpenJobs struct {
	inboxes chan Inbox
	opened  []string
	changes []string
	outputs []string
	looks   []bool
}

func (s *notesOpenJobs) Follow(ctx context.Context, tell func(Inbox)) {
	for {
		select {
		case inbox := <-s.inboxes:
			tell(inbox)
		case <-ctx.Done():
			return
		}
	}
}

func (s *notesOpenJobs) Open(job string) { s.opened = append(s.opened, job) }

func (s *notesOpenJobs) ReadJobs(looks bool) { s.looks = append(s.looks, looks) }

func (s *notesOpenJobs) ReadOutput(run, step string) { s.outputs = append(s.outputs, run+"/"+step) }

func TestTheServerLearnsWhichJobIsOpen(t *testing.T) {
	person := terminaltest.Sit(t)
	terminaltest.SetSize(t, person.Terminal, 80, 24)
	readSignalsOutsideTheFakeClock(t)
	synctest.Test(t, func(t *testing.T) {
		keys, typed := io.Pipe()
		server := &notesOpenJobs{inboxes: make(chan Inbox)}
		ended := make(chan error, 1)
		go func() { ended <- Run(t.Context(), server, nil, keys, person.Terminal, []string{"TERM=xterm-256color"}) }()
		want := func(jobs ...string) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			if !slices.Equal(server.opened, jobs) {
				t.Errorf("the server learns %q, want %q", server.opened, jobs)
			}
		}
		presses := func(key string) { _, _ = typed.Write([]byte(key)) }
		jobs := letters("AB")
		want()
		server.inboxes <- inboxOf(jobs...)
		want("j_A")
		server.inboxes <- inboxOf(jobs...)
		want("j_A")
		presses("w")
		want("j_A", "")
		presses("\x1b")
		want("j_A", "", "j_A")
		if !slices.Equal(server.looks, []bool{true, false}) {
			t.Errorf("the server learns %v about the other lists, want that the person looks and then leaves", server.looks)
		}
		presses("s")
		want("j_A", "", "j_A", "j_B")
		server.inboxes <- inboxOf()
		want("j_A", "", "j_A", "j_B")
		presses("x")
		want("j_A", "", "j_A", "j_B", "")
		presses("q")
		if err := <-ended; err != nil {
			t.Error(err)
		}
		_ = typed.Close()
	})
}

func (tellsOnce) Ask(context.Context, string, jobwords.Decision) (Question, NoQuestion) {
	return nil, NoQuestion{}
}

func (*notesOpenJobs) Ask(context.Context, string, jobwords.Decision) (Question, NoQuestion) {
	return nil, NoQuestion{}
}
