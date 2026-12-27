package cli

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
)

type inboxPlane struct {
	tsunev1connect.UnimplementedJobServiceHandler
	tsunev1connect.UnimplementedServerServiceHandler
	tsunev1connect.UnimplementedIdentityServiceHandler
	tsunev1connect.UnimplementedRunServiceHandler

	mu       sync.Mutex
	revision int32
	jobs     []*tsunev1.Job
	refuses  error
	down     bool
	hold     chan struct{}

	holdsFirst bool

	views       []tsunev1.JobListView
	reads       []time.Time
	open, most  int
	connections int
	changes     map[chan string]struct{}
	cut         chan struct{}

	pages   pageReads
	atGates changeReads
	outputs outputReads
}

func newInboxPlane(jobs ...*tsunev1.Job) *inboxPlane {
	return &inboxPlane{revision: clientRevision.Revision, jobs: jobs, changes: map[chan string]struct{}{}}
}

func (p *inboxPlane) makeChannelsOnTheClockOfTheCaller() {
	p.cut = make(chan struct{})
	if p.holdsFirst {
		p.hold = make(chan struct{})
	}
}

func (p *inboxPlane) handler() http.Handler {
	p.makeChannelsOnTheClockOfTheCaller()
	mux := http.NewServeMux()
	mux.Handle(tsunev1connect.NewJobServiceHandler(p))
	mux.Handle(tsunev1connect.NewServerServiceHandler(p))
	mux.Handle(tsunev1connect.NewIdentityServiceHandler(p))
	mux.Handle(tsunev1connect.NewRunServiceHandler(p))
	return http.StripPrefix("/api", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.locked(func() bool { return p.down }) {
			panic(http.ErrAbortHandler)
		}
		mux.ServeHTTP(w, r)
	}))
}

func (p *inboxPlane) locked(read func() bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return read()
}

func (p *inboxPlane) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

func (p *inboxPlane) goesDown() {
	p.set(func() {
		p.down = true
		close(p.cut)
		p.cut = make(chan struct{})
	})
}

func (p *inboxPlane) says(jobs ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for connection := range p.changes {
		for _, job := range jobs {
			connection <- job
		}
	}
}

func (p *inboxPlane) readTimes() []time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.reads)
}

func (p *inboxPlane) allows(header http.Header) error {
	if header.Get("Authorization") != "Bearer "+secretToken {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("invalid token"))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refuses
}

func (p *inboxPlane) GetServer(context.Context, *connect.Request[tsunev1.GetServerRequest]) (*connect.Response[tsunev1.GetServerResponse], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return connect.NewResponse(&tsunev1.GetServerResponse{ApiRevision: p.revision, OldestClientRevision: 1}), nil
}

func (p *inboxPlane) GetMe(_ context.Context, request *connect.Request[tsunev1.GetMeRequest]) (*connect.Response[tsunev1.GetMeResponse], error) {
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&tsunev1.GetMeResponse{}), nil
}

func (p *inboxPlane) ListJobs(ctx context.Context, request *connect.Request[tsunev1.ListJobsRequest]) (*connect.Response[tsunev1.ListJobsResponse], error) {
	p.mu.Lock()
	p.views = append(p.views, request.Msg.View)
	p.reads = append(p.reads, time.Now())
	p.open++
	p.most = max(p.most, p.open)
	hold := p.hold
	p.mu.Unlock()
	defer p.set(func() { p.open-- })
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return connect.NewResponse(inboxList(p.jobs...)), nil
}

func inboxList(jobs ...*tsunev1.Job) *tsunev1.ListJobsResponse {
	list := &tsunev1.ListJobsResponse{Jobs: slices.Clone(jobs), Total: int32(len(jobs)), Limit: 200, Counts: &tsunev1.JobCounts{}}
	for _, job := range jobs {
		if job.Group == tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON {
			list.Counts.NeedsPerson++
		}
	}
	return list
}

func (p *inboxPlane) WatchJobs(ctx context.Context, request *connect.Request[tsunev1.WatchJobsRequest], stream *connect.ServerStream[tsunev1.WatchJobsResponse]) error {
	if err := p.allows(request.Header()); err != nil {
		return err
	}
	changes := make(chan string, 1000)
	p.mu.Lock()
	p.connections++
	p.changes[changes] = struct{}{}
	cut := p.cut
	p.mu.Unlock()
	defer p.set(func() { delete(p.changes, changes) })
	message := &tsunev1.WatchJobsResponse{}
	for {
		if err := stream.Send(message); err != nil {
			return err
		}
		select {
		case job := <-changes:
			message = &tsunev1.WatchJobsResponse{JobId: job}
		case <-time.After(30 * time.Second):
			message = &tsunev1.WatchJobsResponse{Heartbeat: true}
		case <-cut:
			panic(http.ErrAbortHandler)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func waitingJob(id, title string) *tsunev1.Job {
	return &tsunev1.Job{
		Id: id, Title: title, Repository: "harbor/api", State: tsunev1.JobState_JOB_STATE_WAITING, Group: tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON,
		Gate: &tsunev1.Gate{Step: "approve", Message: "Read " + title, RunId: "r_" + id},
	}
}

func serveQuietStream(w http.ResponseWriter, r *http.Request) (served bool) {
	if r.URL.Path != "/api"+tsunev1connect.JobServiceWatchJobsProcedure {
		return false
	}
	w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
	emptyMessage := make([]byte, 5)
	_, _ = w.Write(emptyMessage)
	_ = http.NewResponseController(w).Flush()
	<-r.Context().Done()
	return true
}

func TestTheSampleStreamIsOneThatAClientReads(t *testing.T) {
	server := httptestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveQuietStream(w, r) }))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := tsunev1connect.NewJobServiceClient(http.DefaultClient, server+"/api").WatchJobs(ctx, connect.NewRequest(&tsunev1.WatchJobsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if !stream.Receive() || stream.Msg().JobId != "" {
		t.Errorf("the client gets %v and %v, want the first message", stream.Msg(), stream.Err())
	}
}
