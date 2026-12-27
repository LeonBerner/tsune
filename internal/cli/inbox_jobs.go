package cli

import (
	"context"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/tui"
)

// jobsReader reads the working and the ended jobs while the person looks at them. Only the goroutine of follow uses it.
type jobsReader struct {
	looks   bool
	answers chan inboxAnswer
	pace    *readPace
}

func newJobsReader() *jobsReader {
	return &jobsReader{answers: make(chan inboxAnswer), pace: newReadPace()}
}

func (s *serverOfPerson) ReadJobs(looks bool) { s.looks.put(looks) }

func (r *inboxReader) readsJobs(looks bool) {
	j := r.board
	if looks == j.looks {
		return
	}
	j.looks, r.inbox.Jobs = looks, tui.Jobs{}
	j.pace.due.Stop()
	j.pace.connected, j.pace.outdated, j.pace.wait = r.pace.connected, looks, 0
	if looks && j.pace.connected && !j.pace.reading {
		j.pace.readAfter(leastBetweenJobs)
	}
}

func (r *inboxReader) startsJobs(ctx context.Context) {
	r.board.pace.starts()
	go r.readJobs(ctx, r.jobs)
}

func (r *inboxReader) readJobs(ctx context.Context, jobs tsunev1connect.JobServiceClient) {
	defer r.catch(ctx)
	response, err := jobs.ListJobs(ctx, connect.NewRequest(&tsunev1.ListJobsRequest{
		View: tsunev1.JobListView_JOB_LIST_VIEW_BOARD, DoneLimit: record.DefaultBoardDoneLimit,
	}))
	if err != nil {
		send(ctx, r.board.answers, inboxAnswer{err: err})
		return
	}
	send(ctx, r.board.answers, inboxAnswer{list: response.Msg})
}

func (r *inboxReader) takesForJobs(change inboxChange) {
	if r.board.looks {
		r.board.pace.hears(change.Connection, change.ReadAgain, len(change.Changed) > 0)
	}
}

func (r *inboxReader) getsJobs(answer inboxAnswer) {
	j, shown := r.board, &r.inbox.Jobs
	if !j.looks {
		j.pace.reading = false
		return
	}
	j.pace.ends(answer.err == nil)
	if answer.err != nil {
		shown.Reason = r.server.reason(answer.err)
	} else {
		*shown = tui.Jobs{List: answer.list, ReadAt: j.pace.asked}
	}
	r.tell(r.inbox)
}
