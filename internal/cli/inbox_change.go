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

// gate is empty when the person reads no change.
type gate struct{ job, run string }

type changeAnswer struct {
	gate   gate
	change *tsunev1.GetGateChangeResponse
	err    error
}

// changeReader reads the change of a gate only once, because the change of a run stays the same.
// Only the goroutine of follow uses it.
type changeReader struct {
	gate    gate
	answers chan changeAnswer
	due     *time.Timer
	stop    context.CancelFunc

	needed, reading bool
	// first has the meaning of pageReader.first.
	first bool
	asked time.Time
	// wait is zero until a read fails.
	wait time.Duration
}

func newChangeReader() *changeReader {
	c := &changeReader{answers: make(chan changeAnswer), due: time.NewTimer(regularRead), stop: func() {}}
	c.due.Stop()
	return c
}

func (c *changeReader) readSoon() {
	if c.needed && !c.reading && c.wait == 0 {
		c.due.Reset(max(leastBetweenJobs-time.Since(c.asked), 0))
	}
}

func (s *serverOfPerson) ReadChange(job, run string) { s.gates.put(gate{job, run}) }

func (r *inboxReader) readsChange(next gate) {
	c := r.change
	if next == c.gate {
		return
	}
	c.stop()
	c.due.Stop()
	c.gate, c.needed, c.first, c.wait = next, next.job != "", true, 0
	r.inbox.Change = tui.Change{}
	if r.pace.connected {
		c.readSoon()
	}
}

func (r *inboxReader) startsChange(ctx context.Context) {
	c := r.change
	c.reading, c.first, c.asked = true, false, time.Now()
	call, stop := context.WithCancel(ctx)
	c.stop = stop
	go r.readChange(ctx, call, r.jobs, c.gate)
}

// readChange answers also after the end of call, as readPage does.
func (r *inboxReader) readChange(ctx, call context.Context, jobs tsunev1connect.JobServiceClient, gate gate) {
	defer r.catch(ctx)
	response, err := jobs.GetGateChange(call, connect.NewRequest(&tsunev1.GetGateChangeRequest{JobId: gate.job}))
	if err != nil {
		send(ctx, r.change.answers, changeAnswer{gate: gate, err: err})
		return
	}
	send(ctx, r.change.answers, changeAnswer{gate: gate, change: response.Msg})
}

func (r *inboxReader) takesForChange(readAgain bool) {
	c := r.change
	if !r.pace.connected {
		c.due.Stop()
		return
	}
	if readAgain {
		c.wait = 0
	}
	c.readSoon()
}

func (r *inboxReader) getsChange(answer changeAnswer) {
	c := r.change
	c.stop()
	c.reading = false
	if c.first {
		if r.pace.connected {
			c.readSoon()
		}
		return
	}
	r.inbox.Change = tui.Change{Job: answer.gate.job, Run: answer.gate.run, Read: answer.change}
	c.needed = answer.err != nil && !endsWatch(answer.err, true)
	if answer.err != nil {
		r.inbox.Change.Reason, r.inbox.Change.Ended = r.server.reason(answer.err), !c.needed
	}
	if c.needed && r.pace.connected {
		c.wait = min(max(2*c.wait, leastBetweenPages), longestReadWait)
		c.due.Reset(c.wait + rand.N(c.wait/2))
	}
	r.tell(r.inbox)
}
