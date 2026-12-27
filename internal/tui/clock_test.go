//go:build darwin || linux

package tui

import (
	"context"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/LeonBerner/tsune/internal/terminaltest"
)

type tellsOnce struct {
	inbox Inbox
	left  chan struct{}
}

func (s tellsOnce) Follow(ctx context.Context, tell func(Inbox)) {
	defer close(s.left)
	tell(s.inbox)
	<-ctx.Done()
}

func readSignalsOutsideTheFakeClock(t *testing.T) {
	t.Helper()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGWINCH)
	t.Cleanup(func() { signal.Stop(signals) })
}

const beforeTheKey = "=== the test types q now ==="

func TestTheTimesOnTheScreenGoOnWithNoNews(t *testing.T) {
	person := terminaltest.Sit(t)
	terminaltest.SetSize(t, person.Terminal, 80, 24)
	readSignalsOutsideTheFakeClock(t)
	synctest.Test(t, func(t *testing.T) {
		keys, typed := io.Pipe()
		inbox := inboxOf(gateJob("j_1", "Backfill", "harbor/api", 0, "Read it."))
		inbox.List.Jobs[0].WaitingSince.Seconds = time.Now().Add(-10*time.Minute - 30*time.Second).Unix()
		inbox.ReadAt = time.Now()
		server := tellsOnce{inbox, make(chan struct{})}
		ended := make(chan error, 1)
		go func() { ended <- Run(t.Context(), server, nil, keys, person.Terminal, []string{"TERM=xterm-256color"}) }()
		time.Sleep(7*time.Minute + 31*time.Second)
		synctest.Wait()
		if _, err := person.Terminal.WriteString(beforeTheKey); err != nil {
			t.Error(err)
		}
		_, _ = typed.Write([]byte("q"))
		if err := <-ended; err != nil {
			t.Error(err)
		}
		_ = typed.Close()
		synctest.Wait()
		select {
		case <-server.left:
		default:
			t.Error("the program ended, but it still follows the server")
		}
	})
	drawn, _, found := strings.Cut(person.AllBytes(t), beforeTheKey)
	if !found {
		t.Fatal("the terminal lost the mark of the test")
	}
	shown := terminaltest.Replay(drawn, 80, 24)
	if !strings.Contains(shown.Text(), "waits 18m") {
		t.Errorf("after 7 minutes and 30 seconds with no news the screen is\n%s\nwant that the job waits 18m", shown.Text())
	}
}
