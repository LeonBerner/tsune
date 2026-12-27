package cli

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobclient"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/LeonBerner/tsune/internal/tui"
)

const (
	// An older server does not say since when a job waits.
	inboxRevision int32 = 11

	// The stream can miss a change that the server could not check with the forge.
	regularRead     = time.Minute
	leastBetween    = time.Second
	firstReadWait   = time.Second
	longestReadWait = 30 * time.Second
)

var errBroken = errors.New("the program broke")

type inboxChange struct {
	jobclient.JobsUpdate
	end error
}

type inboxAnswer struct {
	list *tsunev1.ListJobsResponse
	err  error
}

// inboxReader belongs to the goroutine of follow, and the others only send to its channels.
type inboxReader struct {
	server *serverOfPerson
	tell   func(tui.Inbox)

	found   chan controlPlane
	changes chan inboxChange
	answers chan inboxAnswer
	broken  chan error

	inbox     tui.Inbox
	jobs      tsunev1connect.JobServiceClient
	connected bool
	reading   bool
	outdated  bool
	asked     time.Time
	due       *time.Timer
	// wait is zero after a read that worked.
	wait time.Duration
	page *pageReader
}

func (s *serverOfPerson) Follow(ctx context.Context, tell func(tui.Inbox)) {
	ctx, leave := context.WithCancel(ctx)
	defer leave()
	r := &inboxReader{
		server: s, tell: tell, due: time.NewTimer(regularRead), page: newPageReader(),
		found: make(chan controlPlane), changes: make(chan inboxChange), answers: make(chan inboxAnswer), broken: make(chan error),
	}
	r.due.Stop()
	defer r.due.Stop()
	defer r.page.due.Stop()
	go r.watch(ctx)
	r.follow(ctx)
}

func (r *inboxReader) follow(ctx context.Context) {
	for !r.inbox.Ended {
		select {
		case <-ctx.Done():
			return
		case plane := <-r.found:
			r.finds(plane)
		case change := <-r.changes:
			r.takes(change)
		case answer := <-r.answers:
			r.gets(answer)
		case <-r.due.C:
			r.reading, r.outdated, r.asked = true, false, time.Now()
			go r.read(ctx, r.jobs)
		case job := <-r.server.jobsToOpen():
			r.opens(job)
		case answer := <-r.page.answers:
			r.getsPage(answer)
		case <-r.page.due.C:
			r.startsPage(ctx)
		case err := <-r.broken:
			panic(err)
		}
	}
}

// catch gives a panic to follow, because only the goroutine of the screens can give the terminal back.
func (r *inboxReader) catch(ctx context.Context) {
	if value := recover(); value != nil {
		send(ctx, r.broken, fmt.Errorf("%v\n\n%s", value, debug.Stack()))
	}
}

func send[Value any](ctx context.Context, to chan<- Value, value Value) {
	select {
	case to <- value:
	case <-ctx.Done():
	}
}

func (r *inboxReader) watch(ctx context.Context) {
	defer r.catch(ctx)
	watch := jobclient.WatchJobs(ctx, r.dial, endsWatch)
	for {
		update, end := watch.Next()
		if ctx.Err() != nil {
			return
		}
		send(ctx, r.changes, inboxChange{update, end})
		if end != nil {
			return
		}
	}
}

func (r *inboxReader) dial(ctx context.Context) (jobclient.Streams, error) {
	var streams jobclient.Streams
	// It stays the answer after a panic, because the watch would call streams that are nil.
	err := errBroken
	func() {
		defer r.catch(ctx)
		streams, err = r.connect(ctx)
	}()
	return streams, err
}

func (r *inboxReader) connect(ctx context.Context) (jobclient.Streams, error) {
	plane, err := findControlPlane(r.server.options, r.server.flags)
	if err != nil {
		return nil, err
	}
	r.server.token.Store(plane.token)
	send(ctx, r.found, plane)
	if err := plane.checkRevision(ctx, inboxRevision); err != nil {
		return nil, err
	}
	return newClient(plane, 0, tsunev1connect.NewJobServiceClient), nil
}

func (r *inboxReader) read(ctx context.Context, jobs tsunev1connect.JobServiceClient) {
	defer r.catch(ctx)
	response, err := jobs.ListJobs(ctx, connect.NewRequest(&tsunev1.ListJobsRequest{View: tsunev1.JobListView_JOB_LIST_VIEW_INBOX}))
	if err != nil {
		send(ctx, r.answers, inboxAnswer{err: err})
		return
	}
	send(ctx, r.answers, inboxAnswer{list: response.Msg})
}

func (r *inboxReader) finds(plane controlPlane) {
	r.jobs = newClient(plane, operatorCallTimeout, tsunev1connect.NewJobServiceClient)
	if address := termtext.VisibleControls(plane.shown()); address != r.inbox.Address {
		r.inbox.Address = address
		r.tell(r.inbox)
	}
}

func (r *inboxReader) takes(change inboxChange) {
	if change.end != nil {
		r.fails(change.end, true)
		return
	}
	r.connected = change.Connection.State == jobclient.Connected
	r.outdated = r.outdated || change.ReadAgain || len(change.Changed) > 0
	r.takesForPage(change)
	if !r.connected {
		r.due.Stop()
		if change.Connection.Why != nil {
			r.fails(change.Connection.Why, false)
		}
		return
	}
	if change.ReadAgain {
		r.wait = 0
	}
	if r.outdated && !r.reading && r.wait == 0 {
		r.readAfter(leastBetween)
	}
}

func (r *inboxReader) gets(answer inboxAnswer) {
	r.reading = false
	if answer.err != nil {
		r.outdated = true
		if r.connected {
			r.wait = min(max(2*r.wait, firstReadWait), longestReadWait)
			r.due.Reset(r.wait/2 + rand.N(r.wait))
		}
		r.fails(answer.err, endsWatch(answer.err, true))
		return
	}
	r.wait = 0
	r.inbox.List, r.inbox.ReadAt = answer.list, r.asked
	if r.connected {
		r.inbox.LostSince, r.inbox.Reason = time.Time{}, ""
		r.readAfter(regularRead)
		if r.outdated {
			r.readAfter(leastBetween)
		}
	}
	r.tell(r.inbox)
}

func (r *inboxReader) readAfter(gap time.Duration) {
	r.due.Reset(max(gap-time.Since(r.asked), 0))
}

func (r *inboxReader) fails(err error, forGood bool) {
	r.inbox.Reason, r.inbox.Ended = r.server.reason(err), forGood
	if r.inbox.LostSince.IsZero() {
		r.inbox.LostSince = time.Now()
	}
	r.tell(r.inbox)
}
