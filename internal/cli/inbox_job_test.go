package cli

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/tui"
)

type pageRead struct {
	job string
	at  time.Time
}

type pageReads struct {
	step       string
	takes      time.Duration
	refuses    error
	reads      []pageRead
	open, most int
}

func (p *inboxPlane) GetJob(ctx context.Context, request *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error) {
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.pages.reads = append(p.pages.reads, pageRead{request.Msg.JobId, time.Now()})
	takes, step, refuses := p.pages.takes, p.pages.step, p.pages.refuses
	at := slices.IndexFunc(p.jobs, func(job *tsunev1.Job) bool { return job.Id == request.Msg.JobId })
	var page *tsunev1.GetJobResponse
	if at >= 0 {
		page = &tsunev1.GetJobResponse{Job: proto.CloneOf(p.jobs[at]), Progress: []*tsunev1.StepProgress{{Name: step, State: tsunev1.StepState_STEP_STATE_RUNNING}}}
	}
	p.mu.Unlock()
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	switch {
	case refuses != nil:
		return nil, refuses
	case page == nil:
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such job"))
	}
	return connect.NewResponse(page), nil
}

type countsOpenPageReads struct {
	http.RoundTripper
	plane *inboxPlane
}

func (c countsOpenPageReads) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Path == "/api"+tsunev1connect.JobServiceGetJobProcedure {
		pages := &c.plane.pages
		c.plane.set(func() {
			pages.open++
			pages.most = max(pages.most, pages.open)
		})
		defer c.plane.set(func() { pages.open-- })
	}
	return c.RoundTripper.RoundTrip(request)
}

func (p *inboxPlane) pageReads() []pageRead {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.pages.reads)
}

func requirePage(t *testing.T, inbox tui.Inbox, job, step string) {
	t.Helper()
	page := inbox.Page
	if page.Job != job || page.Read.GetJob().GetId() != job || page.Read.Progress[0].Name != step || page.Reason != "" {
		t.Fatalf("the page is %+v, want the step %q of the job %s", page, step, job)
	}
}

func opensAJob(t *testing.T, test func(t *testing.T, plane *inboxPlane, inbox *follows)) {
	t.Helper()
	plane := newInboxPlane(waitingJob("j_1", "one"), waitingJob("j_2", "two"), waitingJob("j_3", "three"))
	plane.pages.step = "plan"
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		requireUpToDate(t, inbox.last(t), "one,two,three")
		time.Sleep(10 * time.Second)
		if len(plane.pageReads()) != 0 {
			t.Fatal("the port reads a job before one is open")
		}
		inbox.opens("j_1")
		requirePage(t, inbox.last(t), "j_1", "plan")
		test(t, plane, inbox)
	})
}

func TestAChangeOfTheOpenJobReadsItAgainAndAnotherOneDoesNot(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		time.Sleep(10 * time.Second)
		plane.says("j_2")
		time.Sleep(5 * time.Second)
		if reads := plane.pageReads(); len(reads) != 1 {
			t.Fatalf("a change of another job causes the reads %v", reads)
		}
		plane.set(func() { plane.pages.step = "check" })
		plane.says("j_1")
		requirePage(t, inbox.last(t), "j_1", "check")
	})
}

func TestManyChangesReadTheOpenJobAtMostOnceIn2SecondsAndOnceAfterTheLast(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.set(func() { plane.pages.takes = 700 * time.Millisecond })
		for range 100 {
			plane.says("j_1")
			time.Sleep(100 * time.Millisecond)
		}
		plane.set(func() { plane.pages.step = "last" })
		plane.says("j_1")
		time.Sleep(5 * time.Second)
		requirePage(t, inbox.last(t), "j_1", "last")
		reads := plane.pageReads()
		if len(reads) < 5 || len(reads) > 8 || plane.pages.most != 1 {
			t.Errorf("10 seconds of changes cause %d reads with %d at a time, want about 6 and one at a time", len(reads), plane.pages.most)
		}
		for i := 1; i < len(reads); i++ {
			if gap := reads[i].at.Sub(reads[i-1].at); gap < 2*time.Second {
				t.Errorf("there are %s between two reads, want 2 seconds or more", gap)
			}
		}
		time.Sleep(30 * time.Second)
		if after := plane.pageReads(); len(after) != len(reads) {
			t.Errorf("%d reads come after the last change was read", len(after)-len(reads))
		}
	})
}

func TestAQuietOpenJobIsReadEach60Seconds(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		time.Sleep(5*time.Minute + 30*time.Second)
		if reads := plane.pageReads(); len(reads) != 6 {
			t.Errorf("a quiet job gets %d reads in 5 minutes, want one each 60 seconds", len(reads))
		}
	})
}

func TestAnotherJobEndsASlowReadAndGetsItsOwn(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.set(func() { plane.pages.takes = 20 * time.Second })
		inbox.opens("j_2")
		time.Sleep(time.Second)
		if page := inbox.last(t).Page; page.Job == "j_2" {
			t.Fatalf("before the answer the page is %+v", page)
		}
		plane.set(func() { plane.pages.takes = 0 })
		inbox.opens("j_3")
		requirePage(t, inbox.last(t), "j_3", "plan")
		time.Sleep(30 * time.Second)
		requirePage(t, inbox.last(t), "j_3", "plan")
		if plane.pages.most != 1 {
			t.Errorf("%d reads run at a time, want 1", plane.pages.most)
		}
	})
}

func TestAPersonWhoSkipsFastAsksOnlyForSomeJobs(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		before := len(plane.pageReads())
		for i := range 60 {
			inbox.opens([]string{"j_2", "j_3", "j_1"}[i%3])
			time.Sleep(50 * time.Millisecond)
		}
		inbox.opens("j_2")
		time.Sleep(time.Second)
		requirePage(t, inbox.last(t), "j_2", "plan")
		if reads := len(plane.pageReads()) - before; reads > 14 {
			t.Errorf("61 jobs in 3 seconds cause %d reads, want at most 4 each second", reads)
		}
	})
}

func TestTheReadsStopWhenNoJobIsOpen(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		inbox.opens("")
		before := len(plane.pageReads())
		plane.says("j_1")
		time.Sleep(5 * time.Minute)
		if reads := len(plane.pageReads()) - before; reads != 0 {
			t.Errorf("%d reads come after the job closed", reads)
		}
	})
}

func TestAFailedReadOfTheOpenJobSaysWhyAndTriesAgain(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		time.Sleep(10 * time.Second)
		plane.set(func() {
			plane.pages.refuses = connect.NewError(connect.CodeUnavailable, errors.New("the database is away, and the token is "+secretToken))
		})
		before := len(plane.pageReads())
		plane.says("j_1")
		now := inbox.last(t)
		if page := now.Page; page.Job != "j_1" || !strings.Contains(page.Reason, "the database is away") || strings.Contains(page.Reason, secretToken) || page.Read == nil {
			t.Errorf("after a failed read the page is %+v, want the reason with no token, and the old answer", page)
		}
		requireUpToDate(t, now, "one,two,three")
		time.Sleep(5 * time.Minute)
		if tries := len(plane.pageReads()) - before; tries < 8 || tries > 20 {
			t.Errorf("%d reads in 5 minutes, want waits that grow up to 30 seconds", tries)
		}
		plane.set(func() { plane.pages.refuses = nil })
		time.Sleep(46 * time.Second)
		requirePage(t, inbox.last(t), "j_1", "plan")
	})
}

func TestAnotherJobDoesNotWaitForTheFailuresOfTheLastOne(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.set(func() {
			plane.pages.refuses = connect.NewError(connect.CodeUnavailable, errors.New("the database is away"))
		})
		plane.says("j_1")
		time.Sleep(time.Minute)
		if page := inbox.last(t).Page; page.Reason == "" {
			t.Fatalf("the reads fail, and the page is %+v", page)
		}
		plane.set(func() { plane.pages.refuses = nil })
		inbox.opens("j_2")
		time.Sleep(time.Second)
		requirePage(t, inbox.last(t), "j_2", "plan")
	})
}

func TestChangesDoNotShortenTheWaitAfterAFailedRead(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		time.Sleep(10 * time.Second)
		plane.set(func() {
			plane.pages.refuses = connect.NewError(connect.CodeUnavailable, errors.New("the database is away"))
		})
		before := len(plane.pageReads())
		for range 600 {
			plane.says("j_1")
			time.Sleep(100 * time.Millisecond)
		}
		if reads := len(plane.pageReads()) - before; reads < 3 || reads > 8 {
			t.Errorf("600 changes in a minute of failures cause %d reads, want 3 to 8", reads)
		}
	})
}

func TestALostConnectionStopsTheReadsOfTheOpenJob(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		time.Sleep(10 * time.Second)
		plane.goesDown()
		time.Sleep(5 * time.Minute)
		now := inbox.last(t)
		if now.LostSince.IsZero() {
			t.Fatal("the connection is not lost")
		}
		requirePage(t, now, "j_1", "plan")
	})
}

type readsUntilTheEnd struct {
	tsunev1connect.JobServiceClient
}

func (readsUntilTheEnd) GetJob(ctx context.Context, _ *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAPersonWhoGoesAwayAndBackDoesNotSeeTheEndOfTheFirstRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader := &inboxReader{server: &serverOfPerson{}, page: newPageReader(), pace: &readPace{due: time.NewTimer(regularRead), connected: true}, jobs: readsUntilTheEnd{}}
		reader.tell = func(inbox tui.Inbox) { t.Errorf("the screen gets the page %+v", inbox.Page) }
		reader.opens("j_1")
		<-reader.page.due.C
		reader.startsPage(t.Context())
		reader.opens("j_2")
		reader.opens("j_1")
		reader.getsPage(<-reader.page.answers)
		before := time.Now()
		<-reader.page.due.C
		if waited := time.Since(before); waited > leastBetweenJobs {
			t.Errorf("the next read starts after %s, want at most %s", waited, leastBetweenJobs)
		}
	})
}

func TestADeletedJobIsNoFailedRead(t *testing.T) {
	opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		time.Sleep(10 * time.Second)
		plane.set(func() { plane.jobs = plane.jobs[1:] })
		plane.says("j_1")
		time.Sleep(3 * time.Second)
		now := inbox.last(t)
		requireUpToDate(t, now, "two,three")
		requirePage(t, now, "j_1", "plan")
		if !now.Page.Gone {
			t.Error("the page does not say that the job is gone")
		}
	})
}

func TestTheOpenJobIsReadAgainAfterALostConnection(t *testing.T) {
	for _, opens := range []string{"j_1", "j_2"} {
		opensAJob(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
			time.Sleep(10 * time.Second)
			plane.goesDown()
			time.Sleep(time.Minute)
			inbox.opens(opens)
			before := len(plane.pageReads())
			time.Sleep(time.Minute)
			plane.set(func() { plane.down, plane.pages.step = false, "check" })
			time.Sleep(50 * time.Second)
			requirePage(t, inbox.last(t), opens, "check")
			if reads := len(plane.pageReads()) - before; reads != 1 {
				t.Errorf("the connection came back, and %s gets %d reads, want 1", opens, reads)
			}
		})
	}
}

func TestAJobThatOpensBeforeTheConnectionIsRead(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	plane.down, plane.pages.step = true, "plan"
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		synctest.Wait()
		inbox.opens("j_1")
		time.Sleep(time.Minute)
		plane.set(func() { plane.down = false })
		time.Sleep(50 * time.Second)
		requirePage(t, inbox.last(t), "j_1", "plan")
	})
}

func TestTheProgramShowsTheStepsOfTheOpenJob(t *testing.T) {
	ownTerminal(t)
	plane := newInboxPlane(waitingJob("j_1", "First job"), waitingJob("j_2", "Second job"))
	plane.pages.step = "implement"
	url := httptestServer(t, plane.handler())
	program := openProgram(t, 80, 24, "--url", url, "--token", secretToken)
	program.wantOpen(t, "First job", "implement", "works")
	plane.set(func() { plane.pages.step = "publish" })
	program.Type(t, "s")
	program.wantOpen(t, "Second job", "publish", "works")
	program.quit(t)
}
