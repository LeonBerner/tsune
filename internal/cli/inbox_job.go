package cli

import (
	"context"
	"math/rand/v2"
	"slices"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/tui"
)

const (
	leastBetweenPages = 2 * time.Second
	// A person who skips through the line does not ask the server about each job.
	leastBetweenJobs = 250 * time.Millisecond
)

type pageAnswer struct {
	job  string
	page *tsunev1.GetJobResponse
	err  error
}

// pageReader reads the job that is open. Only the goroutine of follow uses it.
type pageReader struct {
	job     string
	answers chan pageAnswer
	due     *time.Timer
	stop    context.CancelFunc

	reading  bool
	outdated bool
	// first is true until a read of this job starts, so an answer before that belongs to an older read.
	first bool
	asked time.Time
	// wait is zero after a read that worked.
	wait time.Duration
}

func newPageReader() *pageReader {
	p := &pageReader{answers: make(chan pageAnswer), due: time.NewTimer(regularRead), stop: func() {}}
	p.due.Stop()
	return p
}

func (p *pageReader) readAfter(gap time.Duration) {
	p.due.Reset(max(gap-time.Since(p.asked), 0))
}

// readSoon waits for the end of a read, also of one of the last job, so that there is one at a time.
func (p *pageReader) readSoon() {
	switch {
	case !p.outdated || p.reading || p.wait > 0:
	case p.first:
		p.readAfter(leastBetweenJobs)
	default:
		p.readAfter(leastBetweenPages)
	}
}

func (s *serverOfPerson) jobsToOpen() chan string {
	s.onceOpens.Do(func() { s.opens = make(chan string, 1) })
	return s.opens
}

// Open has one caller, the goroutine of the screens, so there is always a place after it drops the older job.
func (s *serverOfPerson) Open(job string) {
	opens := s.jobsToOpen()
	select {
	case <-opens:
	default:
	}
	opens <- job
}

func (r *inboxReader) opens(job string) {
	p := r.page
	if job == p.job {
		return
	}
	p.stop()
	p.due.Stop()
	p.job, p.outdated, p.first, p.wait = job, job != "", true, 0
	r.inbox.Page = tui.Page{}
	if r.pace.connected {
		p.readSoon()
	}
}

func (r *inboxReader) startsPage(ctx context.Context) {
	p := r.page
	p.reading, p.outdated, p.first, p.asked = true, false, false, time.Now()
	call, stop := context.WithCancel(ctx)
	p.stop = stop
	go r.readPage(ctx, call, r.jobs, p.job)
}

// readPage answers also after the end of call, because the next read waits for it.
func (r *inboxReader) readPage(ctx, call context.Context, jobs tsunev1connect.JobServiceClient, job string) {
	defer r.catch(ctx)
	response, err := jobs.GetJob(call, connect.NewRequest(&tsunev1.GetJobRequest{JobId: job}))
	if err != nil {
		send(ctx, r.page.answers, pageAnswer{job: job, err: err})
		return
	}
	send(ctx, r.page.answers, pageAnswer{job: job, page: response.Msg})
}

func (r *inboxReader) takesForPage(change inboxChange) {
	p := r.page
	if p.job == "" {
		return
	}
	p.outdated = p.outdated || change.ReadAgain || slices.Contains(change.Changed, p.job)
	if change.ReadAgain {
		p.wait = 0
	}
	if r.pace.connected {
		p.readSoon()
	} else {
		p.due.Stop()
	}
}

func (r *inboxReader) getsPage(answer pageAnswer) {
	p := r.page
	p.stop()
	p.reading = false
	if p.first {
		if r.pace.connected {
			p.readSoon()
		}
		return
	}
	r.inbox.Page.Job = answer.job
	if answer.err != nil {
		p.outdated = true
		if r.pace.connected {
			p.wait = min(max(2*p.wait, leastBetweenPages), longestReadWait)
			p.due.Reset(p.wait + rand.N(p.wait/2))
		}
		// A deleted job also leaves the inbox, and the screen says that.
		if !kindIs(answer.err, notFound) {
			r.inbox.Page.Reason = r.server.reason(answer.err)
			r.tell(r.inbox)
		}
		return
	}
	p.wait = 0
	r.inbox.Page.Read, r.inbox.Page.Reason = answer.page, ""
	if r.pace.connected {
		p.readAfter(regularRead)
		p.readSoon()
	}
	r.tell(r.inbox)
}
