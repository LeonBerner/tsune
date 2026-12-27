package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobclient/jobclienttest"
	"github.com/LeonBerner/tsune/internal/tui"
)

type follows struct {
	leave context.CancelFunc
	ended chan struct{}
	opens func(job string)
	reads func(job, run string)
	looks func(run, step string)

	mu   sync.Mutex
	told []tui.Inbox
}

func (f *follows) all() []tui.Inbox {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.told)
}

func (f *follows) last(t *testing.T) tui.Inbox {
	t.Helper()
	synctest.Wait()
	all := f.all()
	if len(all) == 0 {
		t.Fatal("the port tells nothing")
	}
	return all[len(all)-1]
}

func (f *follows) hasEnded() bool {
	synctest.Wait()
	select {
	case <-f.ended:
		return true
	default:
		return false
	}
}

const planeURL = "http://tsune.example.test"

func onAFakeClock(t *testing.T, plane *inboxPlane, token string, test func(t *testing.T, inbox *follows)) {
	t.Helper()
	ownTerminal(t)
	works := commandTransport
	t.Cleanup(func() { commandTransport = works })
	synctest.Test(t, func(t *testing.T) {
		t.Cleanup(func() { time.Sleep(time.Second) })
		transport := jobclienttest.Serve(t, plane.handler())
		commandTransport = func() http.RoundTripper { return countsOpenPageReads{transport, plane} }
		ctx, leave := context.WithCancel(t.Context())
		inbox := &follows{leave: leave, ended: make(chan struct{})}
		var server tui.Server = &serverOfPerson{options: &commandOptions{}, flags: serverFlags{url: planeURL, token: token}}
		inbox.opens, inbox.reads, inbox.looks = server.Open, server.ReadChange, server.ReadOutput
		go func() {
			defer close(inbox.ended)
			server.Follow(ctx, func(now tui.Inbox) {
				inbox.mu.Lock()
				defer inbox.mu.Unlock()
				inbox.told = append(inbox.told, now)
			})
		}()
		defer func() {
			leave()
			<-inbox.ended
		}()
		test(t, inbox)
	})
}

func titlesOf(inbox tui.Inbox) string {
	var titles []string
	for _, job := range inbox.List.GetJobs() {
		titles = append(titles, job.Title)
	}
	return strings.Join(titles, ",")
}

func requireUpToDate(t *testing.T, inbox tui.Inbox, titles string) {
	t.Helper()
	if inbox.List == nil || titlesOf(inbox) != titles || !inbox.LostSince.IsZero() || inbox.Reason != "" || inbox.Ended || inbox.Address != planeURL {
		t.Fatalf("the inbox is %+v, want the jobs %q of %s with no error", inbox, titles, planeURL)
	}
}

func TestTheInboxComesAfterTheAddress(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"), waitingJob("j_2", "two"))
	plane.holdsFirst = true
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		time.Sleep(time.Second)
		if first := inbox.last(t); first.Address != planeURL || first.List != nil || first.Reason != "" || !first.LostSince.IsZero() {
			t.Errorf("before the first list the inbox is %+v, want only the address", first)
		}
		close(plane.hold)
		now := inbox.last(t)
		requireUpToDate(t, now, "one,two")
		if asked := plane.readTimes()[0]; !now.ReadAt.Equal(asked) || !asked.Before(time.Now()) {
			t.Errorf("the list is from %s, want the time of the question to the server, %s", now.ReadAt, asked)
		}
		if slices.ContainsFunc(plane.views, func(view tsunev1.JobListView) bool { return view != tsunev1.JobListView_JOB_LIST_VIEW_INBOX }) {
			t.Errorf("the views are %v, want the inbox", plane.views)
		}
	})
}

func TestAChangeReadsTheInboxAgain(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		requireUpToDate(t, inbox.last(t), "one")
		time.Sleep(10 * time.Second)
		before := len(plane.readTimes())
		plane.set(func() { plane.jobs = append(plane.jobs, waitingJob("j_2", "two")) })
		plane.says("j_2")
		time.Sleep(3 * time.Second)
		requireUpToDate(t, inbox.last(t), "one,two")
		if reads := len(plane.readTimes()) - before; reads != 1 {
			t.Errorf("one change causes %d reads, want 1", reads)
		}
	})
}

func TestChangesDuringAReadCauseOneMoreRead(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		requireUpToDate(t, inbox.last(t), "one")
		time.Sleep(10 * time.Second)
		before := len(plane.readTimes())
		hold := make(chan struct{})
		plane.set(func() { plane.hold = hold })
		plane.says("j_1")
		time.Sleep(3 * time.Second)
		for i := range 50 {
			plane.says(fmt.Sprintf("j_%d", i))
			synctest.Wait()
		}
		if reads := len(plane.readTimes()) - before; reads != 1 {
			t.Errorf("%d reads run while the first one waits, want 1", reads)
		}
		plane.set(func() { plane.hold, plane.jobs = nil, []*tsunev1.Job{waitingJob("j_3", "three")} })
		close(hold)
		time.Sleep(5 * time.Second)
		requireUpToDate(t, inbox.last(t), "three")
		if reads := len(plane.readTimes()) - before; reads != 2 || plane.most != 1 {
			t.Errorf("50 changes during a read cause %d reads with %d at a time, want one more than the first and one at a time", reads, plane.most)
		}
	})
}

func TestAQuietServerIsReadEach60Seconds(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		time.Sleep(10*time.Minute + 30*time.Second)
		reads := plane.readTimes()
		if len(reads) < 10 || len(reads) > 12 {
			t.Fatalf("a quiet server gets %d reads in 10 minutes, want one each 60 seconds", len(reads))
		}
		for i := 2; i < len(reads); i++ {
			if gap := reads[i].Sub(reads[i-1]); gap < 59*time.Second || gap > 61*time.Second {
				t.Errorf("there are %s between two reads, want 60 seconds", gap)
			}
		}
		if plane.connections != 1 {
			t.Errorf("a quiet server gets %d connections, want 1", plane.connections)
		}
		plane.set(func() { plane.jobs = nil })
		time.Sleep(61 * time.Second)
		requireUpToDate(t, inbox.last(t), "")
	})
}

func TestAFailedReadKeepsTheListAndTriesAgainWithGrowingWaits(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		read := inbox.last(t)
		requireUpToDate(t, read, "one")
		time.Sleep(10 * time.Second)
		plane.set(func() { plane.refuses = connect.NewError(connect.CodeUnavailable, errors.New("the database is away")) })
		before := len(plane.readTimes())
		plane.says("j_1")
		time.Sleep(10 * time.Minute)
		failed := inbox.last(t)
		if titlesOf(failed) != "one" || !failed.ReadAt.Equal(read.ReadAt) || !strings.Contains(failed.Reason, "the database is away") || failed.Ended {
			t.Errorf("after a failed read the inbox is %+v, want the old list with its time and the reason", failed)
		}
		if since := time.Since(failed.LostSince); since < 10*time.Minute-5*time.Second || since > 10*time.Minute {
			t.Errorf("the list is out of date since %s, want the time of the first failed read, 10 minutes ago", failed.LostSince)
		}
		tries := plane.readTimes()[before:]
		if len(tries) < 12 || len(tries) > 60 {
			t.Fatalf("%d reads in 10 minutes, want waits that grow up to 30 seconds", len(tries))
		}
		if first, last := tries[1].Sub(tries[0]), tries[len(tries)-1].Sub(tries[len(tries)-2]); first > 5*time.Second || last < 2*first || last > 46*time.Second {
			t.Errorf("the first wait is %s and the last one is %s, want waits that grow up to 30 seconds", first, last)
		}
		plane.set(func() { plane.refuses = nil })
		time.Sleep(46 * time.Second)
		requireUpToDate(t, inbox.last(t), "one")
	})
}

func TestALostConnectionKeepsTheListUntilTheServerIsBack(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		requireUpToDate(t, inbox.last(t), "one")
		time.Sleep(10 * time.Second)
		plane.goesDown()
		time.Sleep(5 * time.Minute)
		lost := inbox.last(t)
		if titlesOf(lost) != "one" || lost.Reason == "" || lost.Ended {
			t.Errorf("without a connection the inbox is %+v, want the old list and a reason", lost)
		}
		if since := time.Since(lost.LostSince); since < 5*time.Minute-time.Second || since > 5*time.Minute {
			t.Errorf("the connection is lost since %s, want 5 minutes ago", lost.LostSince)
		}
		plane.set(func() { plane.down, plane.jobs = false, []*tsunev1.Job{waitingJob("j_2", "two")} })
		time.Sleep(50 * time.Second)
		requireUpToDate(t, inbox.last(t), "two")
	})
}

func TestAServerThatStartsLaterIsFound(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	plane.down = true
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		time.Sleep(2 * time.Minute)
		if away := inbox.last(t); away.List != nil || away.Reason == "" || away.Ended {
			t.Errorf("with no server the inbox is %+v, want a reason, no list and more tries", away)
		}
		plane.set(func() { plane.down = false })
		time.Sleep(50 * time.Second)
		requireUpToDate(t, inbox.last(t), "one")
	})
}

func (p *inboxPlane) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.reads) + p.connections
}

func TestAnErrorThatNoTryCanRepairEndsTheInbox(t *testing.T) {
	old := func(plane *inboxPlane) { plane.revision = 10 }
	denies := func(plane *inboxPlane) {
		plane.refuses = connect.NewError(connect.CodePermissionDenied, errors.New("this token cannot read jobs"))
	}
	refuses := func(plane *inboxPlane) {
		plane.refuses = connect.NewError(connect.CodeUnauthenticated, errors.New("the token ended"))
	}
	for name, test := range map[string]struct {
		change func(plane *inboxPlane)
		token  string
		says   string
	}{
		"a server that is too old": {old, secretToken, "update the server"},
		"a refused token":          {func(*inboxPlane) {}, "another-token", "invalid token"},
		"no permission":            {denies, secretToken, "cannot read jobs"},
	} {
		t.Run("at the start, "+name, func(t *testing.T) {
			plane := newInboxPlane(waitingJob("j_1", "one"))
			test.change(plane)
			onAFakeClock(t, plane, test.token, func(t *testing.T, inbox *follows) {
				time.Sleep(2 * time.Second)
				if end := inbox.last(t); !end.Ended || end.List != nil || !strings.Contains(end.Reason, test.says) || !inbox.hasEnded() {
					t.Fatalf("the inbox is %+v, want the end with %q", end, test.says)
				}
				told, asked := len(inbox.all()), plane.count()
				time.Sleep(10 * time.Minute)
				if len(inbox.all()) != told || plane.count() != asked {
					t.Error("the port goes on after the end")
				}
			})
		})
	}
	for name, test := range map[string]struct {
		change func(plane *inboxPlane)
		says   string
	}{
		"an older server in its place": {old, "update the server"}, "a token that ended": {refuses, "the token ended"},
	} {
		t.Run("later, "+name, func(t *testing.T) {
			plane := newInboxPlane(waitingJob("j_1", "one"))
			onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
				requireUpToDate(t, inbox.last(t), "one")
				plane.goesDown()
				time.Sleep(time.Minute)
				plane.set(func() {
					plane.down = false
					test.change(plane)
				})
				time.Sleep(50 * time.Second)
				if end := inbox.last(t); !end.Ended || titlesOf(end) != "one" || !strings.Contains(end.Reason, test.says) || !inbox.hasEnded() {
					t.Errorf("the inbox is %+v, want the end with %q and the old list", end, test.says)
				}
			})
		})
	}
}

func TestARefusedReadEndsTheInboxAlsoWhileTheConnectionWorks(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		requireUpToDate(t, inbox.last(t), "one")
		plane.set(func() {
			plane.refuses = connect.NewError(connect.CodePermissionDenied, errors.New("this token cannot read jobs"))
		})
		plane.says("j_1")
		time.Sleep(3 * time.Second)
		if end := inbox.last(t); !end.Ended || titlesOf(end) != "one" || !strings.Contains(end.Reason, "cannot read jobs") || !inbox.hasEnded() {
			t.Errorf("the inbox is %+v, want the end with the reason and the old list", end)
		}
	})
}

func TestAPersonWhoLeavesEndsTheReadAtOnce(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	plane.holdsFirst = true
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		time.Sleep(time.Second)
		left := time.Now()
		inbox.leave()
		<-inbox.ended
		if took := time.Since(left); took > 0 {
			t.Errorf("the port ends after %s, want at once", took)
		}
		told := len(inbox.all())
		time.Sleep(5 * time.Minute)
		if len(inbox.all()) != told {
			t.Error("the port tells something after the person left")
		}
	})
}
