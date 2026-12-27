// Package decision sends a decision only for what the person read, for each client of the API.
package decision

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

type Kind int

const (
	Approve Kind = iota + 1
	Deny
	SendBack
	Merge
	AllowPush
)

// Revision is the oldest one whose server shows the whole question, and an older server hides a part with no word.
func (k Kind) Revision() int32 {
	switch k {
	case Merge:
		return 12
	case Approve, AllowPush:
		return 14
	}
	return 9
}

// Fits says if the job waits for this decision now.
func (k Kind) Fits(job *tsunev1.Job) bool {
	next := jobwords.NextOf(job)
	switch k {
	case Approve, Deny:
		return next == jobwords.DecideGate || next == jobwords.DecideGateOrSendBack
	case SendBack:
		return next == jobwords.DecideGateOrSendBack
	case Merge:
		return next == jobwords.ReviewPullRequest
	case AllowPush:
		return next == jobwords.DecideHeldPush
	}
	return false
}

func (k Kind) nameIn(page *tsunev1.GetJobResponse) string {
	switch k {
	case Merge:
		return judgedCommit(page)
	case AllowPush:
		return page.GetJob().GetHeldPush().GetRunId()
	}
	return page.GetJob().GetGate().GetRunId()
}

func (k Kind) refusedIn(page *tsunev1.GetJobResponse) string {
	switch {
	case k == Approve:
		return page.GetJob().GetGate().GetApprovalRefused()
	case k == AllowPush && len(page.GetRerunSteps()) == 0:
		return "Nobody can allow this push now, because the job has no saved change that a run can start from. If the pipeline is gone, put it back first."
	case k == AllowPush && !StepOfHeldPushRuns(page):
		return fmt.Sprintf("Nobody can allow this push now, because step %q is no longer in the pipeline, or a gate before it has no approval for this change.", page.GetJob().GetHeldPush().GetStep())
	}
	return ""
}

// StepOfHeldPushRuns needs a page of a server that has the revision of AllowPush, because an older one names no step.
func StepOfHeldPushRuns(page *tsunev1.GetJobResponse) bool {
	return slices.Contains(page.GetRerunSteps(), page.GetJob().GetHeldPush().GetStep())
}

func judgedCommit(page *tsunev1.GetJobResponse) string {
	if page.GetJob().GetMergeGate() == nil {
		return ""
	}
	for _, run := range slices.Backward(page.GetRuns()) {
		if run.GetHeadSha() != "" {
			return run.GetHeadSha()
		}
	}
	return ""
}

type Jobs interface {
	GetJob(context.Context, *connect.Request[tsunev1.GetJobRequest]) (*connect.Response[tsunev1.GetJobResponse], error)
	GetGateChange(context.Context, *connect.Request[tsunev1.GetGateChangeRequest]) (*connect.Response[tsunev1.GetGateChangeResponse], error)
	ApproveGate(context.Context, *connect.Request[tsunev1.ApproveGateRequest]) (*connect.Response[tsunev1.ApproveGateResponse], error)
	DenyGate(context.Context, *connect.Request[tsunev1.DenyGateRequest]) (*connect.Response[tsunev1.DenyGateResponse], error)
	SendBackGate(context.Context, *connect.Request[tsunev1.SendBackGateRequest]) (*connect.Response[tsunev1.SendBackGateResponse], error)
	MergePullRequest(context.Context, *connect.Request[tsunev1.MergePullRequestRequest]) (*connect.Response[tsunev1.MergePullRequestResponse], error)
	RerunJob(context.Context, *connect.Request[tsunev1.RerunJobRequest]) (*connect.Response[tsunev1.RerunJobResponse], error)
}

// Question can hold escape sequences of an agent, so pass each line through termtext.OneLine, and start no line of the screen with it.
type Question struct {
	Kind Kind
	Page *tsunev1.GetJobResponse
	// Change is nil for a merge and for a held push, because the API does not show their change.
	Change *tsunev1.GetGateChangeResponse
	// Read is the run that the decision names, or for a merge the whole ID of the commit.
	Read string

	jobID string
}

type Answer struct {
	// Text is the reason, or the message of SendBack.
	Text string
	// Budget is only for AllowPush.
	Budget *tsunev1.Budget
}

// NotAskedError says that the job does not ask for this decision now, or that the server takes no such answer.
type NotAskedError struct {
	Page *tsunev1.GetJobResponse
	// Reason is why the server takes no such answer. It can hold escape sequences, so pass it through termtext.OneLine.
	Reason string
}

func (e *NotAskedError) Error() string { return "the job does not ask for this decision now" }

// UnnamedError says that the server names no run or no commit, so the decision could count for another one.
type UnnamedError struct{ Page *tsunev1.GetJobResponse }

func (e *UnnamedError) Error() string { return "the server does not name what the decision is about" }

// NotShownError says that a part of the question is not known, so nobody can decide about it here.
type NotShownError struct {
	What string
	Err  error
}

func (e *NotShownError) Error() string { return e.What }
func (e *NotShownError) Unwrap() error { return e.Err }

// MovedOnError says that the job asks about another run or commit than the one that the person read.
type MovedOnError struct{ Read, Now string }

func (e *MovedOnError) Error() string { return "the job moved on" }

// ShortestCommit is the least of a commit ID that names one commit.
const ShortestCommit = 7

// Ask reads the question. After that, nothing reads it again.
func Ask(ctx context.Context, jobs Jobs, jobID string, kind Kind) (*Question, error) {
	response, err := jobs.GetJob(ctx, connect.NewRequest(&tsunev1.GetJobRequest{JobId: jobID}))
	if err != nil {
		return nil, err
	}
	page := response.Msg
	if !kind.Fits(page.GetJob()) {
		return nil, &NotAskedError{Page: page}
	}
	if reason := kind.refusedIn(page); reason != "" {
		return nil, &NotAskedError{Page: page, Reason: reason}
	}
	question := &Question{Kind: kind, Page: page, Read: kind.nameIn(page), jobID: jobID}
	if question.Read == "" {
		return nil, &UnnamedError{page}
	}
	switch kind {
	case Approve, Deny, SendBack:
		if question.Change, err = changeOf(ctx, jobs, jobID, question.Read); err != nil {
			return nil, err
		}
	case AllowPush:
		if len(page.GetJob().GetHeldPush().GetFindings()) == 0 {
			return nil, &NotShownError{What: "what the push guard found", Err: errors.New("the server names no finding")}
		}
	}
	return question, nil
}

func changeOf(ctx context.Context, jobs Jobs, jobID, run string) (*tsunev1.GetGateChangeResponse, error) {
	const what = "the change that the gate is about"
	response, err := jobs.GetGateChange(ctx, connect.NewRequest(&tsunev1.GetGateChangeRequest{JobId: jobID}))
	if err != nil {
		return nil, &NotShownError{What: what, Err: err}
	}
	change := response.Msg
	switch {
	case change.GetRunId() != run:
		return nil, &MovedOnError{Read: run, Now: change.GetRunId()}
	case change.GetNoRepository():
		return nil, &NotShownError{What: what, Err: errors.New("its workspace has no Git repository")}
	}
	return change, nil
}

// Names checks a run or a commit that the person read earlier. A commit can be the start of its ID.
func (q *Question) Names(read string) error {
	startOfCommit := q.Kind == Merge && len(read) >= ShortestCommit && strings.HasPrefix(q.Read, strings.ToLower(read))
	if read == q.Read || startOfCommit {
		return nil
	}
	return &MovedOnError{Read: read, Now: q.Read}
}

// Send sends the decision one time, and gives the answer or the error of the server as it is.
func (q *Question) Send(ctx context.Context, jobs Jobs, answer Answer) (proto.Message, error) {
	if q.Read == "" || q.jobID == "" {
		return nil, errors.New("only a question of Ask has a decision to send")
	}
	switch q.Kind {
	case Approve:
		return send(ctx, jobs.ApproveGate, &tsunev1.ApproveGateRequest{JobId: q.jobID, RunId: q.Read, Reason: answer.Text})
	case Deny:
		return send(ctx, jobs.DenyGate, &tsunev1.DenyGateRequest{JobId: q.jobID, RunId: q.Read, Reason: answer.Text})
	case SendBack:
		return send(ctx, jobs.SendBackGate, &tsunev1.SendBackGateRequest{JobId: q.jobID, RunId: q.Read, Message: answer.Text})
	case Merge:
		return send(ctx, jobs.MergePullRequest, &tsunev1.MergePullRequestRequest{JobId: q.jobID, HeadSha: q.Read})
	case AllowPush:
		return send(ctx, jobs.RerunJob, &tsunev1.RerunJobRequest{
			JobId: q.jobID, FromStep: q.Page.GetJob().GetHeldPush().GetStep(), AllowHeldPush: true, RunId: q.Read, Budget: answer.Budget,
		})
	}
	return nil, errors.New("this kind of decision does not exist")
}

func send[Request, Response any](ctx context.Context, call func(context.Context, *connect.Request[Request]) (*connect.Response[Response], error), request *Request) (proto.Message, error) {
	response, err := call(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return any(response.Msg).(proto.Message), nil
}
