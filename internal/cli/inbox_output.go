package cli

import (
	"context"
	"math/rand/v2"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/tui"
)

const (
	betweenOutputs = time.Second
	// The largest page that the server gives.
	bytesOfAnOutput = 128 << 10
)

// stepOfRun is empty when the person reads no output.
type stepOfRun struct{ run, step string }

type outputAnswer struct {
	page *tsunev1.GetRunOutputResponse
	err  error
}

// outputReader keeps what it read of a step until the person reads another one, so a way back reads only the rest.
// Only the goroutine of follow uses it.
type outputReader struct {
	of      stepOfRun
	text    *tui.Recorder
	cursor  int64
	answers chan outputAnswer
	due     *time.Timer
	stop    context.CancelFunc

	looks, complete, reading bool
	// first has the meaning of pageReader.first.
	first bool
	asked time.Time
	told  time.Time
	gap   time.Duration
	// wait is zero until a read fails.
	wait time.Duration
}

func newOutputReader() *outputReader {
	o := &outputReader{answers: make(chan outputAnswer), due: time.NewTimer(regularRead), stop: func() {}}
	o.due.Stop()
	return o
}

func (o *outputReader) readSoon() {
	if o.looks && !o.complete && !o.reading && o.wait == 0 {
		o.due.Reset(max(o.gap-time.Since(o.asked), 0))
	}
}

func (s *serverOfPerson) ReadOutput(run, step string) { s.outputs.put(stepOfRun{run, step}) }

func (r *inboxReader) readsOutput(next stepOfRun) {
	o := r.output
	looks := next != stepOfRun{}
	if looks == o.looks && (!looks || next == o.of) {
		return
	}
	o.stop()
	o.due.Stop()
	o.looks, o.first, o.gap, o.wait = looks, true, leastBetweenJobs, 0
	if looks && next != o.of {
		o.of, o.text, o.cursor, o.complete = next, &tui.Recorder{}, 0, false
		r.inbox.Output = tui.Output{Run: next.run, Step: next.step}
		r.tellOutput()
	}
	if r.pace.connected {
		o.readSoon()
	}
}

func (r *inboxReader) tellOutput() {
	r.output.told = time.Now()
	r.tell(r.inbox)
}

func (r *inboxReader) startsOutput(ctx context.Context) {
	o := r.output
	o.reading, o.first, o.asked = true, false, time.Now()
	call, stop := context.WithCancel(ctx)
	o.stop = stop
	runs := newClient(r.plane, operatorCallTimeout, tsunev1connect.NewRunServiceClient)
	go r.readOutput(ctx, call, runs, &tsunev1.GetRunOutputRequest{RunId: o.of.run, Step: o.of.step, AfterCursor: o.cursor, MaxBytes: bytesOfAnOutput})
}

// readOutput answers also after the end of call, as readPage does.
func (r *inboxReader) readOutput(ctx, call context.Context, runs tsunev1connect.RunServiceClient, request *tsunev1.GetRunOutputRequest) {
	defer r.catch(ctx)
	response, err := runs.GetRunOutput(call, connect.NewRequest(request))
	if err != nil {
		send(ctx, r.output.answers, outputAnswer{err: err})
		return
	}
	send(ctx, r.output.answers, outputAnswer{page: response.Msg})
}

func (r *inboxReader) takesForOutput(readAgain bool) {
	o := r.output
	if !r.pace.connected {
		o.due.Stop()
		return
	}
	if readAgain {
		o.wait = 0
	}
	o.readSoon()
}

func (r *inboxReader) getsOutput(answer outputAnswer) {
	o := r.output
	o.stop()
	o.reading = false
	if !o.first {
		if answer.err != nil {
			r.failsOutput(answer.err)
		} else {
			r.addsOutput(answer.page)
		}
	}
	if r.pace.connected {
		o.readSoon()
	}
}

func (r *inboxReader) failsOutput(err error) {
	o, shown := r.output, &r.inbox.Output
	o.complete = endsWatch(err, true)
	shown.Printed, shown.Reason, shown.Ended = o.text.Printed(), r.server.reason(err), o.complete
	if !o.complete && r.pace.connected {
		o.wait = min(max(2*o.wait, leastBetweenPages), longestReadWait)
		o.due.Reset(o.wait + rand.N(o.wait/2))
	}
	r.tellOutput()
}

func (r *inboxReader) addsOutput(page *tsunev1.GetRunOutputResponse) {
	o, shown := r.output, &r.inbox.Output
	before, moved := *shown, page.GetNextCursor() > o.cursor
	o.text.Add(page.GetOutput())
	if page.GetTruncated() {
		o.text.Add("\n[a part of the output is missing here, because it is too long for one answer of the server]\n")
	}
	o.cursor, o.wait, o.gap = max(o.cursor, page.GetNextCursor()), 0, betweenOutputs
	switch state := page.GetRunState(); {
	case page.GetHasMore():
		shown.State = tui.OutputHasMore
		if moved {
			o.gap = 0
		}
	case state == tsunev1.RunState_RUN_STATE_QUEUED, state == tsunev1.RunState_RUN_STATE_RUNNING:
		shown.State = tui.OutputGoesOn
	case o.cursor == 0:
		shown.State, o.complete = tui.OutputGone, true
	default:
		shown.State, o.complete = tui.OutputComplete, true
	}
	shown.Printed, shown.Reason = o.text.Printed(), ""
	// A person cannot read faster than this, and each message draws the screen again.
	isBetweenPages := o.gap == 0 && time.Since(o.told) < betweenOutputs
	if isNews := page.GetOutput() != "" || shown.State != before.State || before.Reason != ""; isNews && !isBetweenPages {
		r.tellOutput()
	}
}
