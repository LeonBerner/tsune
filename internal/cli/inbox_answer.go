package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/decision"
	"github.com/LeonBerner/tsune/internal/jobwords"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/LeonBerner/tsune/internal/tui"
)

// The person waits for this read after the time limit of the answer, so it is short.
var timeToReadAgain = 5 * time.Second

var kindOfDecision = map[jobwords.Decision]decision.Kind{jobwords.Approval: decision.Approve, jobwords.Denial: decision.Deny}

// questionOfPerson belongs to the server that gave the question, also if another one runs later.
type questionOfPerson struct {
	server *serverOfPerson
	jobs   tsunev1connect.JobServiceClient
	asked  *decision.Question
}

func (s *serverOfPerson) Ask(ctx context.Context, job string, what jobwords.Decision) (tui.Question, tui.NoQuestion) {
	kind, known := kindOfDecision[what]
	if !known {
		return nil, tui.NoQuestion{Reason: "The terminal cannot send this decision"}
	}
	plane, err := dialControlPlane(ctx, s.options, s.flags, kind.Revision())
	if err != nil {
		return nil, tui.NoQuestion{Reason: s.reason(err)}
	}
	s.token.Store(plane.token)
	jobs := newClient(plane, operatorCallTimeout, tsunev1connect.NewJobServiceClient)
	asked, err := decision.Ask(ctx, jobs, job, kind)
	if err != nil {
		return nil, s.noQuestion(ctx, jobs, foundJob{id: job, plane: plane}, what, err)
	}
	return questionOfPerson{s, jobs, asked}, tui.NoQuestion{}
}

func (s *serverOfPerson) noQuestion(ctx context.Context, jobs tsunev1connect.JobServiceClient, found foundJob, what jobwords.Decision, err error) tui.NoQuestion {
	if other, ok := errors.AsType[*decision.NotAskedError](err); ok {
		reason := other.Reason
		if reason == "" {
			reason = asSentence(what.NotAsked(other.Page.GetJob()))
		}
		return tui.NoQuestion{Page: other.Page, Reason: s.said(reason)}
	}
	if unnamed, ok := errors.AsType[*decision.UnnamedError](err); ok {
		return tui.NoQuestion{Page: unnamed.Page, Reason: s.said("The gate names no run, so your answer could count for another gate. Decide in the web app: " + found.webPage())}
	}
	if _, ok := errors.AsType[*decision.MovedOnError](err); ok {
		return tui.NoQuestion{Page: pageNow(ctx, jobs, found.id), Reason: "The job moved on while Tsune read it"}
	}
	if hidden, ok := errors.AsType[*decision.NotShownError](err); ok {
		return tui.NoQuestion{Reason: s.said(fmt.Sprintf("Tsune cannot show %s: ", hidden.What)) + s.reason(hidden.Err)}
	}
	return tui.NoQuestion{Reason: s.reason(err)}
}

func (s *serverOfPerson) said(text string) string {
	return startOfReason(s.masked(termtext.VisibleControls(text)))
}

func asSentence(text string) string { return strings.ToUpper(text[:1]) + text[1:] }

func (q questionOfPerson) Page() *tsunev1.GetJobResponse { return q.asked.Page }

func (q questionOfPerson) Change() *tsunev1.GetGateChangeResponse { return q.asked.Change }

func (q questionOfPerson) Send(ctx context.Context) tui.Answered {
	_, err := q.asked.Send(ctx, q.jobs, decision.Answer{})
	if err == nil {
		return tui.Answered{Outcome: tui.Taken}
	}
	outcome := tui.Refused
	if known, ok := errors.AsType[*failure](err); !ok || known.leavesOpen() {
		outcome = tui.NotKnown
		if ok && known.fromServer {
			outcome = tui.NotClear
		}
	}
	return tui.Answered{Outcome: outcome, Reason: q.server.reason(err), Page: pageNow(ctx, q.jobs, q.asked.Page.GetJob().GetId())}
}

// pageNow is nil if the server does not say how the job stands.
func pageNow(ctx context.Context, jobs tsunev1connect.JobServiceClient, job string) *tsunev1.GetJobResponse {
	ctx, stop := context.WithTimeout(ctx, timeToReadAgain)
	defer stop()
	response, err := jobs.GetJob(ctx, connect.NewRequest(&tsunev1.GetJobRequest{JobId: job}))
	if err != nil {
		return nil
	}
	return response.Msg
}

// notConfirmed says it in one line, also after the end of the screens.
func notConfirmed(options *commandOptions, flags serverFlags, open *tui.Unconfirmed) string {
	found := foundJob{id: open.Job, flags: hintFlags(options, flags)}
	return fmt.Sprintf("the server may have taken your %s of the gate of %s, but it is not confirmed. To see how the job stands, use %s",
		open.Decision.Noun(), termtext.OneLine(open.Job), found.show())
}
