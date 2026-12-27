package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
)

const (
	soon      = 5 * time.Second
	regularly = 2 * time.Minute
)

type waitedPlane struct {
	tsunev1connect.UnimplementedJobServiceHandler

	mu      sync.Mutex
	server  getServer
	page    *tsunev1.GetJobResponse
	seq     int64
	streams map[chan *tsunev1.WatchJobResponse]struct{}
	cut     chan struct{}
	answers http.Handler
	opened  int
	reads   []time.Time

	whenRead    func(ctx context.Context, read int) error
	whenWatched func(ctx context.Context, stream int) error
	// afterList runs one time, with the lock, when the answer with the last page of ListJobEvents is ready.
	afterList func()

	interrupt context.CancelFunc
}

func newWaitedPlane(page *tsunev1.GetJobResponse) *waitedPlane {
	return &waitedPlane{server: atRevision(clientRevision), page: page, seq: 4, streams: map[chan *tsunev1.WatchJobResponse]struct{}{}}
}

func (p *waitedPlane) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

func (p *waitedPlane) handler() http.Handler {
	p.cut = make(chan struct{})
	mux := onlyServerService(func() (*tsunev1.GetServerResponse, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.server()
	})
	path, jobs := tsunev1connect.NewJobServiceHandler(p)
	mux.Handle("/api"+path, http.StripPrefix("/api", jobs))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		answers := p.answers
		p.mu.Unlock()
		if answers == nil {
			answers = mux
		}
		answers.ServeHTTP(w, r)
	})
}

func (p *waitedPlane) allows(header http.Header) error {
	if header.Get("Authorization") != "Bearer "+secretToken {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("invalid token"))
	}
	return nil
}

func (p *waitedPlane) ListJobs(_ context.Context, request *connect.Request[tsunev1.ListJobsRequest]) (*connect.Response[tsunev1.ListJobsResponse], error) {
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	answer := &tsunev1.ListJobsResponse{}
	if request.Msg.IdPrefix != "" && strings.HasPrefix(p.page.GetJob().GetId(), request.Msg.IdPrefix) {
		answer.Jobs, answer.Total = []*tsunev1.Job{p.page.Job}, 1
	}
	return connect.NewResponse(answer), nil
}

func (p *waitedPlane) isHere(id string) error {
	if p.page == nil || id != p.page.Job.Id {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("job %q not found", id))
	}
	return nil
}

func (p *waitedPlane) GetJob(ctx context.Context, request *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error) {
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.reads = append(p.reads, time.Now())
	read, hook := len(p.reads), p.whenRead
	err := p.isHere(request.Msg.JobId)
	page := proto.CloneOf(p.page)
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if hook != nil {
		if err := hook(ctx, read); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(page), nil
}

func (p *waitedPlane) subscribe(id string, since *int64) (tells chan *tsunev1.WatchJobResponse, from, last int64, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.isHere(id); err != nil {
		return nil, 0, 0, err
	}
	from = p.seq
	if since != nil {
		if from = *since; from > p.seq {
			return nil, 0, 0, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("since_seq %d is not in the log of job %q, which ends at %d", from, id, p.seq))
		}
	}
	tells = make(chan *tsunev1.WatchJobResponse, 10_000)
	p.streams[tells] = struct{}{}
	return tells, from, p.seq, nil
}

func (p *waitedPlane) WatchJob(ctx context.Context, request *connect.Request[tsunev1.WatchJobRequest], stream *connect.ServerStream[tsunev1.WatchJobResponse]) error {
	if err := p.allows(request.Header()); err != nil {
		return err
	}
	p.mu.Lock()
	p.opened++
	opened, hook, cut := p.opened, p.whenWatched, p.cut
	p.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, opened); err != nil {
			return err
		}
	}
	tells, from, last, err := p.subscribe(request.Msg.JobId, request.Msg.SinceSeq)
	if err != nil {
		return err
	}
	defer p.set(func() { delete(p.streams, tells) })
	_ = stream.Send(&tsunev1.WatchJobResponse{Seq: from})
	for seq := from + 1; seq <= last; seq++ {
		_ = stream.Send(changedAt(seq))
	}
	for {
		select {
		case told := <-tells:
			if told == nil {
				return connect.NewError(connect.CodeNotFound, fmt.Errorf("job %q not found", request.Msg.JobId))
			}
			_ = stream.Send(told)
		case <-time.After(30 * time.Second):
			_ = stream.Send(&tsunev1.WatchJobResponse{Seq: last, Heartbeat: true})
		case <-cut:
			panic(http.ErrAbortHandler)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func changedAt(seq int64) *tsunev1.WatchJobResponse {
	return &tsunev1.WatchJobResponse{Seq: seq, Event: &tsunev1.JobEvent{Seq: seq, Type: "job.changed", Body: "{}"}}
}

func (p *waitedPlane) tellLocked(message *tsunev1.WatchJobResponse) {
	for stream := range p.streams {
		stream <- message
	}
}

func (p *waitedPlane) becomes(page *tsunev1.GetJobResponse) {
	p.set(func() {
		p.page = page
		p.seq++
		p.tellLocked(changedAt(p.seq))
	})
}

func (p *waitedPlane) becomesInItsRun(page *tsunev1.GetJobResponse) {
	p.set(func() {
		p.page = page
		p.tellLocked(&tsunev1.WatchJobResponse{Seq: p.seq, RunId: lastRun})
	})
}

func (p *waitedPlane) becomesWithNoWord(page *tsunev1.GetJobResponse) {
	p.set(func() { p.page = page })
}

func (p *waitedPlane) writesOutput(every, length time.Duration) {
	for end := time.Now().Add(length); time.Now().Before(end); time.Sleep(every) {
		p.set(func() { p.tellLocked(&tsunev1.WatchJobResponse{Seq: p.seq, RunId: lastRun}) })
	}
}

func (p *waitedPlane) isDeleted() {
	p.set(func() {
		p.page = nil
		p.tellLocked(nil)
	})
}

func (p *waitedPlane) breaksOff(answers http.Handler) {
	p.set(func() {
		p.answers = answers
		close(p.cut)
		p.cut = make(chan struct{})
	})
}

func readsAndStaysSilent(_ http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	<-r.Context().Done()
}

func (p *waitedPlane) goesDown() { p.breaksOff(http.HandlerFunc(nothingListens)) }

func (p *waitedPlane) comesBack() { p.set(func() { p.answers = nil }) }

func (p *waitedPlane) readCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.reads)
}

func (p *waitedPlane) streamCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.opened
}

type endedWait struct {
	commandRun
	after time.Duration
}

func (p *waitedPlane) waits(t *testing.T, during func(), more ...string) endedWait {
	t.Helper()
	return p.waitsWith(t, during, slices.Concat([]string{"job", "wait", jobID, "--url", watchedServer.url, "--token", secretToken}, more)...)
}

func (p *waitedPlane) waitsWith(t *testing.T, during func(), args ...string) endedWait {
	t.Helper()
	return p.waitsOn(t, p.handler(), during, args...)
}

func (p *waitedPlane) waitsOn(t *testing.T, handler http.Handler, during func(), args ...string) endedWait {
	t.Helper()
	useInMemory(t, handler)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.interrupt = cancel
	var stdout, stderr bytes.Buffer
	var got commandRun
	var end time.Time
	done := make(chan struct{})
	go func() {
		defer close(done)
		got.code = Execute(ctx, args, strings.NewReader(""), &stdout, &stderr, "test")
		end = time.Now()
	}()
	synctest.Wait()
	if during != nil {
		during()
	}
	changed := time.Now()
	select {
	case <-done:
	case <-time.After(3 * time.Hour):
		cancel()
		<-done
		t.Fatalf("the command still waits 3 hours after the last change, stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
	synctest.Wait()
	got.stdout, got.stderr = stdout.String(), stderr.String()
	if strings.Contains(got.stdout+got.stderr, secretToken) {
		t.Errorf("the command shows the token: %+v", got)
	}
	return endedWait{got, end.Sub(changed)}
}

func (w endedWait) requireEnd(t *testing.T, code int, within time.Duration) {
	t.Helper()
	if w.code != code {
		t.Errorf("exit code = %d, want %d; stdout = %q, stderr = %q", w.code, code, w.stdout, w.stderr)
	}
	if w.after < 0 || w.after > within {
		t.Errorf("the command ended %s after the last change, want 0 to %s", w.after, within)
	}
}

func (w endedWait) result(t *testing.T) string {
	t.Helper()
	requireNoControls(t, w.stdout)
	text, isOfTheJob := strings.CutPrefix(w.stdout, jobID+": ")
	if !isOfTheJob || strings.Count(w.stdout, "\n") != 1 || !strings.HasSuffix(w.stdout, "\n") {
		t.Errorf("stdout = %q, want one line that starts with the ID of the job", w.stdout)
	}
	return strings.TrimSuffix(text, "\n")
}

func (w endedWait) notes(t *testing.T) (notes []string) {
	t.Helper()
	requireNoControls(t, w.stderr)
	if w.stderr != "" && !strings.HasSuffix(w.stderr, "\n") {
		t.Errorf("stderr = %q, want whole lines", w.stderr)
	}
	for line := range strings.Lines(w.stderr) {
		notes = append(notes, strings.TrimSuffix(line, "\n"))
	}
	if !slices.Contains([]int{0, 8, 9}, w.code) && len(notes) > 0 {
		notes = notes[:len(notes)-1]
	}
	for i, line := range notes {
		text, isOfTheJob := strings.CutPrefix(line, jobID+": ")
		if !isOfTheJob {
			t.Errorf("stderr has the line %q, want the ID of the job at its start", line)
		}
		notes[i] = text
	}
	return notes
}

func (w endedWait) requireFailure(t *testing.T, form []string, code int, name string) string {
	t.Helper()
	if w.stdout != "" || w.code != code {
		t.Errorf("exit code = %d and stdout = %q, want %d and nothing", w.code, w.stdout, code)
	}
	if form != nil {
		return requireErrorObject(t, w.commandRun, code, name)
	}
	lines := strings.Split(strings.TrimSuffix(w.stderr, "\n"), "\n")
	said, isError := strings.CutPrefix(lines[len(lines)-1], "tsune: ")
	if !isError {
		t.Errorf("the last line of stderr is %q, want \"tsune: <message>\"", lines[len(lines)-1])
	}
	return said
}

func onlyNotes(t *testing.T, got endedWait, starts ...string) {
	t.Helper()
	notes := got.notes(t)
	if !slices.EqualFunc(notes, starts, strings.HasPrefix) {
		t.Errorf("stderr has the lines %q, want one line for each of %q", notes, starts)
	}
}

func worksAt(step string) *tsunev1.GetJobResponse {
	page := jobIn(jobID, stateRunning, inWorking)
	page.Runs = []*tsunev1.Run{runIn(lastRun, tsunev1.RunState_RUN_STATE_RUNNING)}
	page.Progress = []*tsunev1.StepProgress{
		{Name: "checkout", State: tsunev1.StepState_STEP_STATE_SUCCEEDED, RunId: lastRun},
		{Name: step, State: tsunev1.StepState_STEP_STATE_RUNNING, RunId: lastRun},
		{Name: "publish", State: tsunev1.StepState_STEP_STATE_PENDING},
	}
	return page
}

func isQueued(reasons ...*tsunev1.WaitReason) *tsunev1.GetJobResponse {
	page := jobIn(jobID, stateQueued, inWorking)
	page.Wait = &tsunev1.QueueWait{Reasons: reasons}
	return page
}

func isDone() *tsunev1.GetJobResponse { return jobIn(jobID, stateDone, inEnded) }

func hasFailed() *tsunev1.GetJobResponse {
	page := jobIn(jobID, stateFailed, inFailed)
	page.Runs = []*tsunev1.Run{failedAt("test", "exit status 2")}
	return page
}

func withPull(page *tsunev1.GetJobResponse, state tsunev1.PullRequestState) *tsunev1.GetJobResponse {
	page.Job.PullRequest = &tsunev1.PullRequest{Number: 7, Url: pullURL, State: state}
	return page
}

func noRunner() *tsunev1.WaitReason {
	return &tsunev1.WaitReason{Reason: &tsunev1.WaitReason_NoRunnerOnline{NoRunnerOnline: &tsunev1.NoRunnerOnline{}}}
}

func lacksLabel(label string) *tsunev1.WaitReason {
	return &tsunev1.WaitReason{Reason: &tsunev1.WaitReason_RunnerLacks{RunnerLacks: &tsunev1.RunnerLacks{Labels: []string{label}}}}
}
