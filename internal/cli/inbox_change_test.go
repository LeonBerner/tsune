package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/tui"
)

type changeReads struct {
	takes      time.Duration
	refuses    error
	jobs       []string
	at         []time.Time
	open, most int
}

func (p *inboxPlane) GetGateChange(ctx context.Context, request *connect.Request[tsunev1.GetGateChangeRequest]) (*connect.Response[tsunev1.GetGateChangeResponse], error) {
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	p.mu.Lock()
	reads := &p.atGates
	reads.jobs, reads.at = append(reads.jobs, request.Msg.JobId), append(reads.at, time.Now())
	reads.open++
	reads.most = max(reads.most, reads.open)
	takes, refuses := reads.takes, reads.refuses
	p.mu.Unlock()
	defer p.set(func() { reads.open-- })
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if refuses != nil {
		return nil, refuses
	}
	return connect.NewResponse(&tsunev1.GetGateChangeResponse{RunId: "r_" + request.Msg.JobId, Uncommitted: []*tsunev1.FileChange{{Path: "file of " + request.Msg.JobId}}}), nil
}

func (p *inboxPlane) changesRead() (count int) {
	p.set(func() { count = len(p.atGates.jobs) })
	return count
}

func requireChange(t *testing.T, inbox tui.Inbox, job string) {
	t.Helper()
	change := inbox.Change
	if change.Job != job || change.Run != "r_"+job || change.Reason != "" || change.Read.GetRunId() != "r_"+job || change.Read.Uncommitted[0].Path != "file of "+job {
		t.Fatalf("the change is %+v, want that of %s", change, job)
	}
}

func readsAChange(t *testing.T, test func(t *testing.T, plane *inboxPlane, inbox *follows)) {
	t.Helper()
	plane := newInboxPlane(waitingJob("j_1", "one"), waitingJob("j_2", "two"), waitingJob("j_3", "three"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		requireUpToDate(t, inbox.last(t), "one,two,three")
		inbox.opens("j_1")
		time.Sleep(5 * time.Minute)
		if plane.changesRead() != 0 {
			t.Fatal("the port reads a change before the person asks for it")
		}
		test(t, plane, inbox)
	})
}

func TestTheChangeOfAGateIsReadOnce(t *testing.T) {
	readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		inbox.reads("j_1", "r_j_1")
		time.Sleep(time.Second)
		requireChange(t, inbox.last(t), "j_1")
		inbox.reads("j_1", "r_j_1")
		for range 60 {
			plane.says("j_1", "j_2")
			time.Sleep(10 * time.Second)
		}
		plane.goesDown()
		time.Sleep(time.Minute)
		plane.set(func() { plane.down = false })
		time.Sleep(2 * time.Minute)
		requireChange(t, inbox.last(t), "j_1")
		if reads := plane.changesRead(); reads != 1 {
			t.Errorf("the change of one run is read %d times, want once", reads)
		}
	})
}

func TestAnotherGateEndsTheReadOfAChangeAndGetsItsOwn(t *testing.T) {
	readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.set(func() { plane.atGates.takes = 20 * time.Second })
		inbox.reads("j_1", "r_j_1")
		time.Sleep(100 * time.Millisecond)
		inbox.reads("j_2", "r_j_2")
		time.Sleep(200 * time.Millisecond)
		if change := inbox.last(t).Change; change.Job != "" {
			t.Fatalf("before the answer the change is %+v", change)
		}
		plane.set(func() { plane.atGates.takes = 0 })
		inbox.reads("j_3", "r_j_3")
		time.Sleep(time.Second)
		requireChange(t, inbox.last(t), "j_3")
		inbox.reads("", "")
		plane.says("j_1")
		time.Sleep(5 * time.Minute)
		if change := inbox.last(t).Change; change != (tui.Change{}) || plane.changesRead() != 3 || plane.atGates.most != 1 {
			t.Errorf("after the person left, the change is %+v, after %d reads with %d at a time", change, plane.changesRead(), plane.atGates.most)
		}
	})
}

func TestAFastWayBackToAGateKeepsItsChange(t *testing.T) {
	readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		leavesAndComesBack := func() {
			inbox.reads("", "")
			inbox.reads("j_1", "r_j_1")
		}
		plane.set(func() { plane.atGates.takes = 10 * time.Second })
		inbox.reads("j_1", "r_j_1")
		time.Sleep(time.Second)
		leavesAndComesBack()
		time.Sleep(time.Minute)
		requireChange(t, inbox.last(t), "j_1")
		leavesAndComesBack()
		time.Sleep(time.Minute)
		requireChange(t, inbox.last(t), "j_1")
	})
}

func TestAPersonWhoGoesFromGateToGateFastReadsOnlySomeChanges(t *testing.T) {
	readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		for i := range 60 {
			job := []string{"j_1", "j_2", "j_3"}[i%3]
			inbox.reads(job, "r_"+job)
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(time.Second)
		requireChange(t, inbox.last(t), "j_3")
		if reads := plane.changesRead(); reads > 14 {
			t.Errorf("60 gates in 3 seconds cause %d reads, want at most 4 each second", reads)
		}
	})
}

func TestAFailedReadOfAChangeSaysWhyAndTriesAgain(t *testing.T) {
	readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.set(func() {
			plane.atGates.refuses = connect.NewError(connect.CodeUnavailable, errors.New("the database is away, and the token is "+secretToken))
		})
		inbox.reads("j_1", "r_j_1")
		time.Sleep(time.Second)
		change := inbox.last(t).Change
		if change.Job != "j_1" || change.Run != "r_j_1" || !strings.Contains(change.Reason, "the database is away") || strings.Contains(change.Reason, secretToken) || change.Ended || change.Read != nil {
			t.Errorf("after a failed read the change is %+v, want the reason with no token, and a new try", change)
		}
		for range 600 {
			plane.says("j_1")
			time.Sleep(500 * time.Millisecond)
		}
		if tries := plane.changesRead(); tries < 8 || tries > 20 {
			t.Errorf("%d reads in 5 minutes, want waits that grow up to 30 seconds", tries)
		}
		plane.set(func() { plane.atGates.refuses = nil })
		inbox.reads("j_2", "r_j_2")
		time.Sleep(time.Second)
		requireChange(t, inbox.last(t), "j_2")
	})
}

func TestARefusedReadOfAChangeSaysWhyAndEnds(t *testing.T) {
	for name, code := range map[string]connect.Code{"no checkpoint": connect.CodeFailedPrecondition, "no such job": connect.CodeNotFound, "no permission": connect.CodePermissionDenied} {
		t.Run(name, func(t *testing.T) {
			readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
				plane.set(func() { plane.atGates.refuses = connect.NewError(code, errors.New("the server refuses this")) })
				inbox.reads("j_1", "r_j_1")
				time.Sleep(5 * time.Minute)
				now := inbox.last(t)
				if change := now.Change; !change.Ended || change.Reason != "the server refuses this" || plane.changesRead() != 1 {
					t.Errorf("after %d reads the change is %+v, want one read and its end", plane.changesRead(), change)
				}
				requireUpToDate(t, now, "one,two,three")
			})
		})
	}
}

func TestAChangeIsReadWhenTheConnectionComesBack(t *testing.T) {
	readsAChange(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.goesDown()
		time.Sleep(time.Minute)
		inbox.reads("j_1", "r_j_1")
		time.Sleep(time.Minute)
		if change := inbox.last(t).Change; change != (tui.Change{}) {
			t.Fatalf("with no connection the change is %+v", change)
		}
		plane.set(func() { plane.down = false })
		time.Sleep(time.Minute)
		requireChange(t, inbox.last(t), "j_1")
		if reads := plane.changesRead(); reads != 1 {
			t.Errorf("the change is read %d times, want once", reads)
		}
	})
}

func TestTheScreenNeverWaitsForThePort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := &serverOfPerson{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for _, job := range []string{"j_1", "j_2", "j_3"} {
				server.Open(job)
				server.ReadChange(job, "r_"+job)
			}
		}()
		<-done
		if job, next := <-server.opens.values(), <-server.gates.values(); job != "j_3" || next != (gate{"j_3", "r_j_3"}) {
			t.Errorf("the port learns %q and %v, want the last ones", job, next)
		}
	})
}

type changesUntilTheEnd struct {
	tsunev1connect.JobServiceClient
}

func (changesUntilTheEnd) GetGateChange(ctx context.Context, _ *connect.Request[tsunev1.GetGateChangeRequest]) (*connect.Response[tsunev1.GetGateChangeResponse], error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAPersonWhoGoesBackToAGateDoesNotSeeTheEndOfTheFirstRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader := &inboxReader{server: &serverOfPerson{}, change: newChangeReader(), pace: &readPace{due: time.NewTimer(regularRead), connected: true}, jobs: changesUntilTheEnd{}}
		reader.tell = func(inbox tui.Inbox) { t.Errorf("the screen gets the change %+v", inbox.Change) }
		one, two := gate{"j_1", "r_1"}, gate{"j_2", "r_2"}
		reader.readsChange(one)
		<-reader.change.due.C
		reader.startsChange(t.Context())
		reader.readsChange(two)
		reader.readsChange(one)
		reader.getsChange(<-reader.change.answers)
		before := time.Now()
		<-reader.change.due.C
		if waited := time.Since(before); waited > leastBetweenJobs {
			t.Errorf("the next read starts after %s, want at most %s", waited, leastBetweenJobs)
		}
	})
}

func TestTheProgramShowsTheChangeOfAGate(t *testing.T) {
	ownTerminal(t)
	plane := newInboxPlane(waitingJob("j_1", "First job"), waitingJob("j_2", "Second job"))
	url := httptestServer(t, plane.handler())
	program := openProgram(t, 80, 24, "--url", url, "--token", secretToken)
	program.wantOpen(t, "First job", "Enter shows the change")
	program.Type(t, "\r")
	program.wantOpen(t, "│ First job", "│ Read First job", "The change   1 file", "│ file of j_1")
	program.Type(t, "\x1b")
	program.wantOpen(t, "First job", "  1 file", "Then 1")
	program.Type(t, "s")
	program.wantOpen(t, "Second job", "Enter shows the change")
	program.quit(t)
}
