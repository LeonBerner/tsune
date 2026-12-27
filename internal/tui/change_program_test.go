//go:build darwin || linux

package tui

import (
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/LeonBerner/tsune/internal/terminaltest"
)

func (tellsOnce) ReadChange(string, string) {}

func (s *notesOpenJobs) ReadChange(job, run string) { s.changes = append(s.changes, job+"/"+run) }

func TestTheServerLearnsWhoseChangeThePersonReads(t *testing.T) {
	person := terminaltest.Sit(t)
	terminaltest.SetSize(t, person.Terminal, 80, 24)
	readSignalsOutsideTheFakeClock(t)
	synctest.Test(t, func(t *testing.T) {
		keys, typed := io.Pipe()
		server := &notesOpenJobs{inboxes: make(chan Inbox)}
		ended := make(chan error, 1)
		go func() { ended <- Run(t.Context(), server, nil, keys, person.Terminal, []string{"TERM=xterm-256color"}) }()
		want := func(changes ...string) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			if !slices.Equal(server.changes, changes) {
				t.Errorf("the server learns %q, want %q", server.changes, changes)
			}
		}
		presses := func(key string) { _, _ = typed.Write([]byte(key)) }
		first, second := gateJob("j_1", "One", "harbor/api", 0, ""), gateJob("j_2", "Two", "harbor/api", 0, "")
		failure := letters("A")[0]
		server.inboxes <- inboxOf(first, second, failure)
		want()
		presses("\r")
		want("j_1/r_j_1")
		presses("\x1b")
		want("j_1/r_j_1")
		presses("\r")
		server.inboxes <- withChange(inboxOf(first, second, failure), first, smallChange())
		want("j_1/r_j_1")
		presses("\x1b")
		want("j_1/r_j_1")
		presses("s")
		want("j_1/r_j_1", "/")
		presses("s")
		want("j_1/r_j_1", "/")
		presses("\r")
		want("j_1/r_j_1", "/")
		presses("\x1b")
		want("j_1/r_j_1", "/")
		server.inboxes <- withSteps(failure, "checkout=4s check=failed")
		want("j_1/r_j_1", "/")
		presses("l")
		want("j_1/r_j_1", "/")
		presses("p")
		want("j_1/r_j_1", "/")
		presses("\x1b")
		want("j_1/r_j_1", "/")
		if outputs := []string{"r_1/check", "r_1/checkout", "/"}; !slices.Equal(server.outputs, outputs) {
			t.Errorf("the server learns of the outputs %q, want %q", server.outputs, outputs)
		}
		presses("q")
		if err := <-ended; err != nil {
			t.Error(err)
		}
		_ = typed.Close()
	})
}
