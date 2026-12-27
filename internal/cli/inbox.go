package cli

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobclient"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/LeonBerner/tsune/internal/tui"
)

// An older server does not say since when a job waits.
const inboxRevision int32 = 11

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

	inbox  tui.Inbox
	plane  controlPlane
	jobs   tsunev1connect.JobServiceClient
	pace   *readPace
	page   *pageReader
	change *changeReader
	output *outputReader
	board  *jobsReader
}

func (s *serverOfPerson) Follow(ctx context.Context, tell func(tui.Inbox)) {
	ctx, leave := context.WithCancel(ctx)
	defer leave()
	r := &inboxReader{
		server: s, tell: tell, pace: newReadPace(), page: newPageReader(), change: newChangeReader(), output: newOutputReader(), board: newJobsReader(),
		found: make(chan controlPlane), changes: make(chan inboxChange), answers: make(chan inboxAnswer), broken: make(chan error),
	}
	defer r.pace.due.Stop()
	defer r.page.due.Stop()
	defer r.change.due.Stop()
	defer r.output.due.Stop()
	defer r.board.pace.due.Stop()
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
		case <-r.pace.due.C:
			r.pace.starts()
			go r.read(ctx, r.jobs)
		case job := <-r.server.opens.values():
			r.opens(job)
		case answer := <-r.page.answers:
			r.getsPage(answer)
		case <-r.page.due.C:
			r.startsPage(ctx)
		case gate := <-r.server.gates.values():
			r.readsChange(gate)
		case answer := <-r.change.answers:
			r.getsChange(answer)
		case <-r.change.due.C:
			r.startsChange(ctx)
		case of := <-r.server.outputs.values():
			r.readsOutput(of)
		case answer := <-r.output.answers:
			r.getsOutput(answer)
		case <-r.output.due.C:
			r.startsOutput(ctx)
		case looks := <-r.server.looks.values():
			r.readsJobs(looks)
		case answer := <-r.board.answers:
			r.getsJobs(answer)
		case <-r.board.pace.due.C:
			r.startsJobs(ctx)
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
	r.plane = plane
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
	r.pace.hears(change.Connection, change.ReadAgain, len(change.Changed) > 0)
	r.takesForPage(change)
	r.takesForChange(change.ReadAgain)
	r.takesForOutput(change.ReadAgain)
	r.takesForJobs(change)
	if change.Connection.Why != nil {
		r.fails(change.Connection.Why, false)
	}
}

func (r *inboxReader) gets(answer inboxAnswer) {
	r.pace.ends(answer.err == nil)
	if answer.err != nil {
		r.fails(answer.err, endsWatch(answer.err, true))
		return
	}
	r.inbox.List, r.inbox.ReadAt = answer.list, r.pace.asked
	if r.pace.connected {
		r.inbox.LostSince, r.inbox.Reason = time.Time{}, ""
	}
	r.tell(r.inbox)
}

func (r *inboxReader) fails(err error, forGood bool) {
	r.inbox.Reason, r.inbox.Ended = r.server.reason(err), forGood
	if r.inbox.LostSince.IsZero() {
		r.inbox.LostSince = time.Now()
	}
	r.tell(r.inbox)
}
